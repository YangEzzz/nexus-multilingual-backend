package repository

import (
	"choice-matrix-backend/internal/models"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
)

type PlatformChange struct {
	Previous   []models.TermPlatform `json:"previous"`
	Action     string                `json:"action"`
	PlatformID uint                  `json:"platform_id"`
	Source     uint                  `json:"source"`
	IDs        []uint                `json:"ids"`
	Scope      TermBulkScope         `json:"scope"`
	Preview    bool                  `json:"preview"`
	Links      []models.TermPlatform `json:"links"`
}

type ChangeResult struct {
	Success int      `json:"success"`
	Skipped int      `json:"skipped"`
	Failed  int      `json:"failed"`
	Reasons []string `json:"reasons"`
	NewID   uint     `json:"new_id"`
}

func (r *TermRepository) Platforms(pid uint) ([]models.ProjectPlatform, error) {
	list := []models.ProjectPlatform{}
	err := r.db.Select("*, (SELECT count(*) FROM term_platforms WHERE platform_id=project_platforms.id) AS count").Where("project_id=?", pid).Order("sort,id").Find(&list).Error
	return list, err
}

func lockProject(tx *gorm.DB, pid uint) error {
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", pid).First(&models.I18nProject{}).Error
}

func (r *TermRepository) Configure(pid, uid uint, p models.ProjectPlatform, remove bool) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, pid); err != nil {
			return err
		}
		role := roleOf(tx, uid)
		if role != "admin" && role != "owner" && role != "productor" {
			return fmt.Errorf("无权修改端配置")
		}
		p.ProjectID = pid
		p.IsDefault = false
		p.Name = strings.TrimSpace(p.Name)
		p.Code = strings.TrimSpace(p.Code)
		action := "新增端 "
		if p.ID != 0 {
			var old models.ProjectPlatform
			if err := tx.Where("project_id=? AND id=?", pid, p.ID).First(&old).Error; err != nil {
				return err
			}
			p.IsDefault = old.IsDefault
			p.CreatedAt = old.CreatedAt
			action = "编辑端 " + old.Name + " → "
			if !p.Enabled || remove {
				var n int64
				if err := tx.Model(&models.ProjectPlatform{}).Where("project_id=? AND enabled AND id<>?", pid, p.ID).Count(&n).Error; err != nil {
					return err
				}
				if n == 0 {
					return fmt.Errorf("至少保留一个启用端")
				}
				if old.Enabled {
					action = "停用端 "
				}
			}
			if remove {
				var n int64
				if err := tx.Model(&models.TermPlatform{}).Where("platform_id=?", p.ID).Count(&n).Error; err != nil {
					return err
				}
				if n > 0 {
					return fmt.Errorf("仍关联 %d 条词条，禁止删除", n)
				}
				if err := tx.Model(&models.LocaleRelease{}).Where("platform_id=?", p.ID).Count(&n).Error; err != nil {
					return err
				}
				if n > 0 || p.IsDefault {
					return fmt.Errorf("默认端或有发布历史的端仅可停用")
				}
				if err := tx.Delete(&old).Error; err != nil {
					return err
				}
				action = "删除端 "
				p = old
			}
		}
		if !remove {
			if p.Name == "" || p.Code == "" {
				return fmt.Errorf("请填写端名称和标识")
			}
			if err := tx.Save(&p).Error; err != nil {
				return fmt.Errorf("保存失败，请检查端标识是否重复及字段长度")
			}
		} else if p.ID == 0 {
			return fmt.Errorf("无效端")
		}
		return tx.Create(&models.ProjectHistoryLog{ProjectID: pid, UserID: uid, Action: action + p.Name + " (" + p.Code + ")"}).Error
	})
}

func target(db *gorm.DB, pid, id uint) (models.ProjectPlatform, error) {
	var ps []models.ProjectPlatform
	q := db.Where("project_id=?", pid)
	if id != 0 {
		q = q.Where("id=?", id)
	}
	if err := q.Find(&ps).Error; err != nil {
		return models.ProjectPlatform{}, err
	}
	if len(ps) != 1 {
		return models.ProjectPlatform{}, fmt.Errorf("请选择当前项目的目标端")
	}
	return ps[0], nil
}

func hydrate(db *gorm.DB, terms []models.Term, id uint) error {
	if len(terms) == 0 {
		return nil
	}
	ids := make([]uint, len(terms))
	byID := map[uint]*models.Term{}
	for i := range terms {
		t := &terms[i]
		ids[i] = t.ID
		byID[t.ID] = t
		t.Platforms = nil
	}
	var links []models.TermPlatform
	if err := db.Where("term_id IN ?", ids).Order("platform_id").Find(&links).Error; err != nil {
		return err
	}
	for _, l := range links {
		t := byID[l.TermID]
		t.Platforms = append(t.Platforms, l)
		if l.PlatformID == id || id == 0 && len(t.Platforms) == 1 {
			t.Module = l.Module
			t.Key = l.Key
			t.PlatformID = l.PlatformID
		}
	}
	return nil
}

// Only legacy consumers (dashboard, historical activity) read the cached pair.
// Never derive a platform reference from it after migration.
func syncCache(tx *gorm.DB, id uint) error {
	return tx.Exec("UPDATE terms SET (module,key)=(SELECT module,key FROM term_platforms WHERE term_id=? ORDER BY platform_id LIMIT 1),updated_at=now() WHERE id=?", id, id).Error
}

func technical(role string) bool { return role == "admin" || role == "owner" || role == "developer" }

func roleOf(tx *gorm.DB, uid uint) string {
	var u models.User
	if tx.First(&u, uid).Error != nil {
		return ""
	}
	return u.Role
}

func replaceLinks(tx *gorm.DB, t models.Term, next []models.TermPlatform, uid uint, role string, action string) error {
	if len(next) == 0 {
		return fmt.Errorf("至少保留一个关联端")
	}
	old := map[uint]models.TermPlatform{}
	for _, l := range t.Platforms {
		old[l.PlatformID] = l
	}
	seen := map[uint]bool{}
	for i := range next {
		l := &next[i]
		l.ProjectID = t.ProjectID
		l.TermID = t.ID
		if l.PlatformID == 0 || seen[l.PlatformID] {
			return fmt.Errorf("无效或重复端")
		}
		seen[l.PlatformID] = true
		prev, exists := old[l.PlatformID]
		if exists && prev.Key == l.Key && prev.Module == l.Module {
			continue
		}
		l.Module = strings.TrimSpace(l.Module)
		l.Key = strings.TrimSpace(l.Key)
		if !technical(role) && (role != "productor" || exists || l.Module != "" || l.Key != "") {
			return fmt.Errorf("无权编辑端或 Key")
		}
		p, err := target(tx, t.ProjectID, l.PlatformID)
		if err != nil {
			return err
		}
		if !p.Enabled {
			return fmt.Errorf("%s 已停用", p.Name)
		}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "term_id"}, {Name: "platform_id"}}, DoUpdates: clause.AssignmentColumns([]string{"module", "key", "updated_at"})}).Create(l).Error; err != nil {
			return fmt.Errorf("%s 的模块 / Key 重复或过长：%s / %s", p.Name, l.Module, l.Key)
		}
	}
	for id := range old {
		if !seen[id] {
			if !technical(role) && role != "productor" {
				return fmt.Errorf("无权移除关联")
			}
			if err := tx.Where("term_id=? AND platform_id=?", t.ID, id).Delete(&models.TermPlatform{}).Error; err != nil {
				return err
			}
		}
	}
	if err := syncCache(tx, t.ID); err != nil {
		return err
	}
	detail := fmt.Sprintf("%s 端 %v → %v", action, linkIDs(t.Platforms), linkIDs(next))
	for _, l := range next {
		prev, exists := old[l.PlatformID]
		if exists && (prev.Key != l.Key || prev.Module != l.Module) {
			detail += fmt.Sprintf(" #%d %s/%s → %s/%s", l.PlatformID, prev.Module, prev.Key, l.Module, l.Key)
		}
	}
	return tx.Create(&models.HistoryLog{TermID: t.ID, UserID: uid, Action: fmt.Sprintf("%.500s", detail)}).Error
}

func linkIDs(ls []models.TermPlatform) []uint {
	ids := []uint{}
	for _, l := range ls {
		ids = append(ids, l.PlatformID)
	}
	return ids
}

func createLinked(tx *gorm.DB, t *models.Term, uid uint, role string) error {
	if !technical(role) {
		return fmt.Errorf("无权创建词条")
	}
	next := t.Platforms
	t.Platforms = nil
	if next == nil {
		if strings.TrimSpace(t.Key) == "" {
			return fmt.Errorf("请填写 Key")
		}
		p, err := target(tx, t.ProjectID, t.PlatformID)
		if err != nil {
			return err
		}
		next = []models.TermPlatform{{PlatformID: p.ID, Module: t.Module, Key: t.Key}}
	}
	t.Key = ""
	t.Module = ""
	if err := tx.Create(t).Error; err != nil {
		return err
	}
	if err := replaceLinks(tx, *t, next, uid, role, "新增关联"); err != nil {
		return err
	}
	t.Platforms = next
	t.PlatformID = next[0].PlatformID
	t.Key = next[0].Key
	t.Module = next[0].Module
	return nil
}

func split(tx *gorm.DB, t models.Term, ids []uint, uid uint) (uint, error) {
	if len(ids) == 0 || len(ids) >= len(t.Platforms) {
		return 0, fmt.Errorf("拆分后原词条至少保留一个端")
	}
	n := models.Term{ProjectID: t.ProjectID, Description: t.Description, Status: t.Status}
	for _, v := range t.Translations {
		n.Translations = append(n.Translations, models.Translation{LanguageCode: v.LanguageCode, Content: v.Content})
	}
	if err := tx.Create(&n).Error; err != nil {
		return 0, err
	}
	res := tx.Model(&models.TermPlatform{}).Where("term_id=? AND platform_id IN ?", t.ID, ids).Update("term_id", n.ID)
	if res.Error != nil || res.RowsAffected != int64(len(ids)) {
		return 0, fmt.Errorf("拆分端不匹配")
	}
	for _, id := range []uint{t.ID, n.ID} {
		if err := syncCache(tx, id); err != nil {
			return 0, err
		}
		if err := tx.Create(&models.HistoryLog{TermID: id, UserID: uid, Action: fmt.Sprintf("从 #%d 拆分端 %v 至 #%d", t.ID, ids, n.ID)}).Error; err != nil {
			return 0, err
		}
	}
	return n.ID, nil
}

var previewRollback = errors.New("preview")

func (r *TermRepository) Change(pid, uid uint, c PlatformChange) (out ChangeResult, err error) {
	err = r.db.Transaction(func(tx *gorm.DB) error {
		role := roleOf(tx, uid)
		if !technical(role) && (role != "productor" || c.Action == "split" || c.Source != 0) {
			return fmt.Errorf("无权执行此操作")
		}
		if err := lockProject(tx, pid); err != nil {
			return err
		}
		ts, err := loadScopedTerms(tx, pid, c.Scope, true)
		if err != nil {
			return err
		}
		if c.Scope.Mode == "explicit" && len(ts) != len(c.Scope.IDs) {
			return fmt.Errorf("所选词条不属于当前项目或端，请刷新")
		}
		if c.Action == "split" || c.Action == "edit" {
			if c.Preview {
				return fmt.Errorf("仅批量操作支持预览")
			}
			if len(ts) != 1 {
				return fmt.Errorf("请选择当前项目的一个词条")
			}
			// A stale editor must not detach references added by another user.
			if c.Previous != nil {
				current := ts[0].Platforms
				if len(current) != len(c.Previous) {
					return fmt.Errorf("端关联已变化，请刷新")
				}
				for i, l := range current {
					prev := c.Previous[i]
					if prev.PlatformID != l.PlatformID || prev.Key != l.Key || prev.Module != l.Module {
						return fmt.Errorf("端配置已变化，请刷新")
					}
				}
			}
			if c.Action == "split" {
				out.NewID, err = split(tx, ts[0], c.IDs, uid)
				return err
			}
			return replaceLinks(tx, ts[0], c.Links, uid, role, "编辑关联及模块 / Key")
		}
		if c.PlatformID == 0 || c.Action != "add" && c.Action != "remove" {
			return fmt.Errorf("无效操作")
		}
		if _, err := target(tx, pid, c.PlatformID); err != nil {
			return err
		}
		for _, t := range ts {
			var next []models.TermPlatform
			found, source := false, false
			add := models.TermPlatform{PlatformID: c.PlatformID}
			for _, l := range t.Platforms {
				if l.PlatformID == c.Source {
					add.Module = l.Module
					add.Key = l.Key
					source = true
				}
				if l.PlatformID == c.PlatformID {
					found = true
				} else {
					next = append(next, l)
				}
			}
			if found == (c.Action == "add") {
				out.Skipped++
				continue
			}
			err := tx.Transaction(func(sub *gorm.DB) error {
				if c.Action == "add" {
					if c.Source != 0 && !source {
						return fmt.Errorf("未关联来源端")
					}
					next = append(next, add)
				}
				action := "批量移除"
				if c.Action == "add" {
					action = "批量添加"
				}
				return replaceLinks(sub, t, next, uid, role, action)
			})
			if err != nil {
				out.Failed++
				out.Reasons = append(out.Reasons, fmt.Sprintf("#%d %s", t.ID, err))
			} else {
				out.Success++
			}
		}
		if c.Preview {
			return previewRollback
		}
		return nil
	})
	if err == previewRollback {
		err = nil
	}
	return
}

type ImportRequest struct {
	PlatformID uint              `json:"platform_id"`
	Language   string            `json:"language_code" binding:"required"`
	Data       map[string]string `json:"data"`
	Items      []ImportJSONItem  `json:"items"`
	Shared     string            `json:"shared"`
	Preview    bool              `json:"preview"`
}

type ImportResult struct {
	Created  int           `json:"created"`
	Updated  int           `json:"updated"`
	Skipped  int           `json:"skipped"`
	Shared   int           `json:"shared"`
	Affected map[uint]bool `json:"affected"`
}

func (r *TermRepository) Import(pid, uid uint, in ImportRequest) (out ImportResult, err error) {
	if len(in.Items) == 0 {
		for k, v := range in.Data {
			in.Items = append(in.Items, ImportJSONItem{Key: k, Content: v})
		}
	}
	if len(in.Items) == 0 {
		return out, fmt.Errorf("导入内容不能为空")
	}
	out.Affected = map[uint]bool{}
	err = r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, pid); err != nil {
			return err
		}
		role := roleOf(tx, uid)
		if !technical(role) {
			return fmt.Errorf("无权导入")
		}
		p, err := target(tx, pid, in.PlatformID)
		if err != nil {
			return err
		}
		if !p.Enabled {
			return fmt.Errorf("目标端已停用")
		}
		seen := map[[2]string]bool{}
		for _, item := range in.Items {
			key, module := strings.TrimSpace(item.Key), strings.TrimSpace(item.Module)
			if key == "" || item.Content == "" {
				continue
			}
			identity := [2]string{module, key}
			if seen[identity] {
				return fmt.Errorf("导入文件中模块与 Key 重复：%s / %s", module, key)
			}
			seen[identity] = true
			var ts []models.Term
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("project_id=? AND id IN (SELECT term_id FROM term_platforms WHERE platform_id=? AND module=? AND key=?)", pid, p.ID, module, key).Preload("Translations").Find(&ts).Error; err != nil {
				return err
			}
			if len(ts) == 0 {
				if in.Preview {
					out.Created++
					out.Updated++
					continue
				}
				t := models.Term{ProjectID: pid, PlatformID: p.ID, Key: key, Module: module, Status: models.TermStatusPending, Translations: []models.Translation{{LanguageCode: in.Language, Content: item.Content}}}
				if err := createLinked(tx, &t, uid, role); err != nil {
					return err
				}
				out.Created++
			} else {
				if err := hydrate(tx, ts, p.ID); err != nil {
					return err
				}
				t := ts[0]
				if termTranslationMap(t)[in.Language] == item.Content {
					continue
				}
				if len(t.Platforms) > 1 {
					out.Shared++
					for _, l := range t.Platforms {
						out.Affected[l.PlatformID] = true
					}
					if in.Shared != "split" || in.Preview {
						out.Skipped++
						continue
					}
					t.ID, err = split(tx, t, []uint{p.ID}, uid)
					if err != nil {
						return err
					}
				}
				if in.Preview {
					out.Updated++
					continue
				}
				if err := r.updateInTx(tx, &t, map[string]string{in.Language: item.Content}, uid, "按端导入 "+p.Name, true); err != nil {
					return err
				}
			}
			out.Updated++
		}

		return nil
	})
	return
}

func (r *TermRepository) Owns(pid uint, ids []uint) bool {
	var n int64
	return len(ids) > 0 && r.db.Model(&models.Term{}).Where("project_id=? AND id IN ?", pid, ids).Count(&n).Error == nil && int(n) == len(ids)
}
