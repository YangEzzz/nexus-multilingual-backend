package repository

import (
	"archive/zip"
	"bytes"
	"choice-matrix-backend/internal/utils"
	"database/sql"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"choice-matrix-backend/internal/models"
	"choice-matrix-backend/migrations"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// A transaction pinned to pg_temp cannot resolve any persistent business tables.
// Use synthetic rows and sequences only, including for the migration rehearsal.
func TestPlatformLifecycle(t *testing.T) {
	dsn := os.Getenv("NEXUS_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEXUS_TEST_DSN for PostgreSQL integration tests")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("test database unavailable")
	}
	pool, _ := db.DB()
	defer pool.Close()
	tx := db.Begin(&sql.TxOptions{})
	defer tx.Rollback()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	require := func(ok bool, msg string) {
		t.Helper()
		if !ok {
			t.Fatal(msg)
		}
	}
	check(tx.Exec("SET LOCAL search_path=pg_temp,pg_catalog; SET LOCAL statement_timeout='8s'; SET LOCAL lock_timeout='1s'").Error)
	check(tx.Exec(`
 CREATE TEMP TABLE users(id bigserial primary key,role text);
 CREATE TEMP TABLE i18n_projects(id bigserial primary key,code text);
 CREATE TEMP TABLE languages(id bigserial primary key, project_id bigint,code text,is_source boolean);
 CREATE TEMP TABLE terms(id bigserial primary key,project_id bigint,module varchar(100),key varchar(255) not null,description text,status text,created_at timestamptz,updated_at timestamptz);
 CREATE UNIQUE INDEX idx_project_module_key ON terms(project_id,module,key);
 CREATE TEMP TABLE translations(id bigserial primary key,term_id bigint,language_code text,content text,unique(term_id,language_code));
 CREATE TEMP TABLE history_logs(id bigserial primary key,term_id bigint,user_id bigint,action text,created_at timestamptz);
 CREATE TEMP TABLE project_history_logs(id bigserial primary key,project_id bigint,user_id bigint,action text,created_at timestamptz,item_count int,term_keys jsonb);
 CREATE TEMP TABLE locale_releases(id bigserial primary key,project_id bigint,version int,data jsonb,published_by bigint,created_at timestamptz,CONSTRAINT idx_locale_release_version UNIQUE(project_id,version));
 CREATE TEMP TABLE locale_release_files(id bigserial primary key,release_id bigint,language_code text,content text,sha256 text);
 INSERT INTO users(role) VALUES('admin'),('translator'),('productor'),('developer');
 INSERT INTO i18n_projects(code) VALUES('a'),('b');
 INSERT INTO languages(project_id,code,is_source) VALUES(1,'cn',true),(1,'en',false);
 INSERT INTO terms(project_id,module,key,status,description) SELECT 1,'common','k'||i,'published','context' FROM generate_series(1,100)i;
 INSERT INTO translations(term_id,language_code,content) SELECT id,'cn','查看详情' FROM terms;
 INSERT INTO translations(term_id,language_code,content) SELECT id,'en','Details' FROM terms;
 INSERT INTO history_logs(term_id,user_id,action) VALUES(1,1,'legacy');
 INSERT INTO locale_releases(project_id,version,data,published_by) VALUES(1,1,'{}',1);
 INSERT INTO locale_release_files(release_id,language_code,content) VALUES(1,'en','legacy');
 `).Error)
	migration := strings.ReplaceAll(migrations.Platforms, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE IF NOT EXISTS")
	check(tx.Exec(migration).Error)
	check(tx.Exec(migration).Error)
	r := NewTermRepository(tx)
	releases := NewLocaleReleaseRepository(tx)
	ps, err := r.Platforms(1)
	check(err)
	require(len(ps) == 1 && ps[0].Count == 100, "migration duplicated links")
	a := ps[0].ID
	file, err := releases.PublicFile("a", "en", 0)
	check(err)
	require(file.Content == "legacy", "old URL changed")
	page, err := r.ListByProjectPage(1, TermListFilter{PageSize: 100})
	check(err)
	require(page.Total == 100 && len(page.Items) == 100, "migration count")
	for _, v := range page.Items {
		require(v.Key == fmt.Sprintf("k%d", v.ID) && len(v.Translations) == 2 && len(v.Platforms) == 1, "migration data")
	}
	require(len(page.Items[99].HistoryLogs) == 1, "history lost")
	check(r.Configure(1, 1, models.ProjectPlatform{Name: "Mobile", Code: "m", Enabled: true, Sort: 1}, false))
	ps, err = r.Platforms(1)
	check(err)
	b := ps[1].ID
	require(ps[1].Count == 0, "new platform populated")
	scope := TermBulkScope{Mode: "explicit", IDs: []uint{1}}
	change := PlatformChange{Scope: scope, Action: "add", PlatformID: b, Source: a}
	res, err := r.Change(1, 4, change)
	check(err)
	require(res.Success == 1, "copy")
	res, err = r.Change(1, 4, change)
	check(err)
	require(res.Skipped == 1, "duplicate")
	term := models.Term{ID: 1, ProjectID: 1, PlatformID: b, Module: "err", Key: "00401", Description: "context"}
	check(r.Update(&term, map[string]string{"en": "View"}, 1, "update"))
	for _, id := range []uint{0, a, b} {
		list, err := r.ListByProjectPage(1, TermListFilter{PlatformID: id, Search: "00401"})
		check(err)
		require((id == a && list.Total == 0) || (id != a && list.Total == 1), "filtered key")
	}
	for _, id := range []uint{a, b} {
		scope.Filter.PlatformID = id
		ts, n, err := r.TermsForScope(1, scope)
		check(err)
		require(n == 0 && len(ts) == 1 && termTranslationMap(ts[0])["en"] == "View", "shared content")
		require(id == a && ts[0].Key == "k1" || id == b && ts[0].Key == "00401", "export key")
		jsonFile, err := utils.BuildLanguageJSON(ts, "en")
		check(err)
		require(bytes.Contains(jsonFile, []byte(ts[0].Key)) && bytes.Contains(jsonFile, []byte("View")), "copy")
		archive, err := utils.BuildLanguageJSONArchive(ts, []string{"en"})
		check(err)
		workbook, err := utils.BuildTermXLSX(ts, []models.Language{{Code: "en", Name: "English"}})
		check(err)
		for _, buf := range [][]byte{archive, workbook} {
			z, err := zip.NewReader(bytes.NewReader(buf), int64(len(buf)))
			check(err)
			found := false
			for _, entry := range z.File {
				f, err := entry.Open()
				check(err)
				body, err := io.ReadAll(f)
				check(err)
				check(f.Close())
				if bytes.Contains(body, []byte(ts[0].Key)) && bytes.Contains(body, []byte("View")) {
					found = true
				}
			}
			require(found, "wrong archived resource")
		}
	}
	check(r.Publish(1, 1))
	rel, err := releases.Publish(1, 1, a)
	check(err)
	require(rel.Version == 2, "legacy version")
	rel, err = releases.Publish(1, 1, b)
	check(err)
	require(rel.Version == 1 && rel.Data["en"]["err"]["00401"] == "View", "independent release")
	latest, err := releases.Latest(1, a)
	check(err)
	require(latest.Version == 2 && latest.Data["en"]["common"]["k1"] == "View", "release isolation")
	change.Action = "split"
	change.IDs = []uint{b}
	for _, u := range []uint{2, 3} {
		_, err = r.Change(1, u, change)
		require(err != nil, "unauthorized split")
	}
	term.Key = "blocked"
	require(r.Update(&term, nil, 2, "bad") != nil, "unauthorized key")
	foreign, err := r.Platforms(2)
	check(err)
	change.Action = "add"
	change.PlatformID = foreign[0].ID
	_, err = r.Change(1, 1, change)
	require(err != nil, "cross-project")
	for i, k := range []string{"", "", "k1", "k1"} {
		t2 := models.Term{ProjectID: 1, Platforms: []models.TermPlatform{{PlatformID: b, Module: "common", Key: k}}}
		err = r.Create(&t2, 1)
		if i == 3 {
			break
		}
		check(err)
	}
	require(err != nil, "duplicate key accepted")
	blank, err := r.ListByProjectPage(1, TermListFilter{PlatformID: b, MissingKey: true})
	check(err)
	require(blank.Total == 2, "blank filter")
	exported, missing, err := r.TermsForScope(1, TermBulkScope{Mode: "filtered", Filter: TermListFilter{PlatformID: b}})
	check(err)
	require(len(exported) == 2 && missing == 2, "missing keys exported")
	require(r.Configure(1, 1, ps[1], true) != nil, "removed linked platform")
	ps[1].Enabled = false
	check(r.Configure(1, 1, ps[1], false))
	ps[0].Enabled = false
	require(r.Configure(1, 1, ps[0], false) != nil, "disabled last")
	require(r.Create(&models.Term{ProjectID: 1, Platforms: []models.TermPlatform{{PlatformID: b, Key: "inactive"}}}, 1) != nil, "added disabled")
	ps[1].Enabled = true
	ps[1].Code = "renamed"
	check(r.Configure(1, 1, ps[1], false))
	file, err = releases.PublicFile("a", "en", b)
	check(err)
	require(strings.Contains(file.Content, "00401"), "rename broke link")
	in := ImportRequest{PlatformID: b, Language: "cn", Items: []ImportJSONItem{{Module: "err", Key: "00401", Content: "查看详细信息"}}}
	out, err := r.Import(1, 1, in)
	check(err)
	require(out.Skipped == 1, "unsafe shared import")
	in.Shared = "split"
	in.Preview = true
	out, err = r.Import(1, 1, in)
	check(err)
	require(out.Shared == 1, "preview")
	in.Preview = false
	out, err = r.Import(1, 1, in)
	check(err)
	require(out.Shared == 1, "split import")
	list, err := r.ListByProjectPage(1, TermListFilter{PlatformID: b, Search: "00401"})
	check(err)
	n := list.Items[0]
	require(n.ID != 1 && termTranslationMap(n)["cn"] == "查看详细信息" && termTranslationMap(n)["en"] == "View" && n.Status != models.TermStatusPublished, "split copy")
	orig, err := r.FindByID(1)
	check(err)
	require(orig.Key == "k1" && termTranslationMap(*orig)["cn"] == "查看详情", "source changed")
	change.PlatformID = b
	change.Source = 0
	res, err = r.Change(1, 3, change)
	check(err)
	require(res.Success == 1, "product add")
	change.Action = "remove"
	res, err = r.Change(1, 3, change)
	check(err)
	require(res.Success == 1, "remove")
	change.PlatformID = a
	res, err = r.Change(1, 3, change)
	check(err)
	require(res.Failed == 1, "last link")
	check(tx.Exec(migration).Error)
	ps, err = r.Platforms(1)
	check(err)
	require(ps[0].Count == 100, "backfill reattached split")
	file, err = releases.PublicFile("a", "en", b)
	check(err)
	require(strings.Contains(file.Content, "00401"), "split changed public file")
	n.Key = "new"
	check(r.Update(&n, nil, 4, "rename"))
	rel, err = releases.Publish(1, 1, b)
	check(err)
	require(rel.Version == 2 && rel.Data["en"]["err"]["00401"] == "", "stale key")
	change.Action = "add"
	change.PlatformID = b
	change.Preview = true
	res, err = r.Change(1, 1, change)
	check(err)
	require(res.Success == 1, "preview add")
	change.Preview = false
	res, err = r.Change(1, 1, change)
	check(err)
	require(res.Success == 1, "preview wrote links")
	change.Action = "split"
	change.IDs = []uint{a, b}
	_, err = r.Change(1, 1, change)
	require(err != nil, "split all")
	change.IDs = []uint{b}
	res, err = r.Change(1, 4, change)
	check(err)
	require(res.NewID > 1, "direct split")
	check(r.Configure(1, 1, models.ProjectPlatform{Code: "unused", Name: "unused", Sort: 3}, false))
	ps, err = r.Platforms(1)
	check(err)
	check(r.Configure(1, 1, ps[2], true))
}
