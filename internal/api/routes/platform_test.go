package routes

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"choice-matrix-backend/internal/config"
	"choice-matrix-backend/internal/sso"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPlatformHTTPRoles(t *testing.T) {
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
	tx := db.Begin()
	defer tx.Rollback()
	if err := tx.Exec(`SET LOCAL search_path=pg_temp,pg_catalog;
 CREATE TEMP TABLE users(id bigserial PRIMARY KEY,external_id text unique,role text,nickname text,avatar_url text,created_at timestamptz,updated_at timestamptz);
 CREATE TEMP TABLE auth_sessions(id text PRIMARY KEY,user_id bigint,external_id text,verified_at timestamptz,expires_at timestamptz,created_at timestamptz);
 CREATE TEMP TABLE terms(id bigint,project_id bigint,description text);
 CREATE TEMP TABLE term_platforms(term_id bigint,platform_id bigint,module text,key text);
 INSERT INTO users(external_id,role) VALUES('test','translator');
 INSERT INTO terms VALUES(5,1,'');
 INSERT INTO term_platforms VALUES(5,3,'','allowed');
 `).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Create(&sso.Session{ID: fmt.Sprintf("%x", sha256.Sum256([]byte("local"))), UserID: 1, ExternalID: "test", ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":200,"data":{"user":{"id":"test"},"role_in_project":"translator","project_id_string":"test"}}`)
	}))
	defer identity.Close()
	router := gin.New()
	RegisterRoutes(router, tx, config.Config{FrontendURL: "http://localhost", HeliosInternalURL: identity.URL, HeliosProjectID: "test", HeliosAllowedRoles: []string{"translator"}})
	for _, tc := range []struct{ path, body, reason string }{
		{"platforms", `{"name":"x","code":"x"}`, "无权修改"},
		{"terms/platforms", `{"action":"split","ids":[3],"scope":{"mode":"explicit","ids":[5]}}`, "无权操作"},
		{"terms/5/update", `{"platform_id":3,"key":"blocked"}`, "修改 Key"},
		{"terms/batch-update", `{"terms":[{"id":5,"platform_id":3,"key":"blocked"}]}`, "修改 Key"},
		{"terms/import-json", `{}`, "无权操作"},
	} {
		req := httptest.NewRequest("POST", "/api/v1/projects/1/"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost")
		req.Header.Set("X-CSRF-Token", "test")
		req.AddCookie(&http.Cookie{Name: sso.SessionCookie, Value: "local"})
		req.AddCookie(&http.Cookie{Name: sso.CSRFCookie, Value: "test"})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var payload struct {
			Code    int
			Message string
		}
		if json.Unmarshal(w.Body.Bytes(), &payload) != nil || payload.Code == 200 || !strings.Contains(payload.Message, tc.reason) {
			t.Fatalf("%s: %s", tc.path, w.Body.String())
		}
	}
}
