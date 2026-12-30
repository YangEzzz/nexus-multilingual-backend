package repository

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"choice-matrix-backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type LocaleReleaseRepository struct{ db *gorm.DB }

func NewLocaleReleaseRepository(db *gorm.DB) *LocaleReleaseRepository {
	return &LocaleReleaseRepository{db: db}
}

func cloneLocaleData(previous models.LocaleData) models.LocaleData {
	copy := make(models.LocaleData, len(previous))
	for language, modules := range previous {
		copy[language] = make(map[string]map[string]string, len(modules))
		for module, entries := range modules {
			copy[language][module] = make(map[string]string, len(entries))
			for key, value := range entries {
				copy[language][module][key] = value
			}
		}
	}
	return copy
}

// mergePublishedTerms only overlays non-empty translations. Absence never deletes
// a value from the previous public release.
func mergePublishedTerms(data models.LocaleData, terms []models.Term, allowed map[string]bool) {
	for _, term := range terms {
		for _, translation := range term.Translations {
			if !allowed[translation.LanguageCode] || strings.TrimSpace(translation.Content) == "" {
				continue
			}
			if data[translation.LanguageCode] == nil {
				data[translation.LanguageCode] = make(map[string]map[string]string)
			}
			if data[translation.LanguageCode][term.Module] == nil {
				data[translation.LanguageCode][term.Module] = make(map[string]string)
			}
			data[translation.LanguageCode][term.Module][term.Key] = translation.Content
		}
	}
}

func renderLocaleJSON(modules map[string]map[string]string) (string, error) {
	root := make(map[string]interface{})
	for key, value := range modules[""] {
		root[key] = value
	}
	for module, entries := range modules {
		if module == "" {
			continue
		}
		if _, collision := root[module]; collision {
			return "", fmt.Errorf("全局 key %q 与模块名冲突", module)
		}
		root[module] = entries
	}
	content, err := json.MarshalIndent(root, "", "  ")
	return string(content), err
}

func (r *LocaleReleaseRepository) Latest(projectID, id uint) (*models.LocaleRelease, error) {
	var release models.LocaleRelease
	p, err := target(r.db, projectID, id)
	if err != nil {
		return nil, err
	}
	err = r.db.Where("project_id = ? AND platform_id=?", projectID, p.ID).Order("version DESC").Preload("Files").First(&release).Error
	return &release, err
}

func (r *LocaleReleaseRepository) Publish(projectID, userID, id uint) (*models.LocaleRelease, error) {
	var release models.LocaleRelease
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// Serialize concurrent publishes of the same project.
		var project models.I18nProject
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&project, projectID).Error; err != nil {
			return err
		}
		var previous models.LocaleRelease
		p, err := target(tx, projectID, id)
		if err != nil {
			return err
		}
		if !p.Enabled {
			return fmt.Errorf("端已停用")
		}
		err = tx.Where("project_id = ? AND platform_id=?", projectID, p.ID).Order("version DESC").First(&previous).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		data := cloneLocaleData(previous.Data)
		var languages []models.Language
		if err := tx.Where("project_id = ?", projectID).Find(&languages).Error; err != nil {
			return err
		}
		if len(languages) == 0 {
			return fmt.Errorf("项目尚未配置语言")
		}
		allowed := make(map[string]bool)
		for _, language := range languages {
			allowed[language.Code] = true
			if data[language.Code] == nil {
				data[language.Code] = make(map[string]map[string]string)
			}
		}
		// Languages in an earlier release remain available, just like older keys.
		for language := range data {
			allowed[language] = true
		}
		var terms []models.Term
		if err := tx.Where("project_id=? AND id IN (SELECT term_id FROM term_platforms WHERE platform_id=? AND key<>'')", projectID, p.ID).
			Preload("Translations").Order("id ASC").Find(&terms).Error; err != nil {
			return err
		}
		if err := hydrate(tx, terms, p.ID); err != nil {
			return err
		}
		live := map[[2]string]bool{}
		published := []models.Term{}
		for _, t := range terms {
			live[[2]string{t.Module, t.Key}] = true
			if t.Status == models.TermStatusPublished {
				published = append(published, t)
			}
		}
		for _, modules := range data {
			for module, keys := range modules {
				for key := range keys {
					if !live[[2]string{module, key}] {
						delete(keys, key)
					}
				}
				if len(keys) == 0 {
					delete(modules, module)
				}
			}
		}
		mergePublishedTerms(data, published, allowed)
		release = models.LocaleRelease{
			ProjectID: projectID, PlatformID: p.ID, Version: previous.Version + 1,
			Data: data, PublishedBy: userID,
		}
		if err := tx.Create(&release).Error; err != nil {
			return err
		}
		for language, modules := range data {
			content, err := renderLocaleJSON(modules)
			if err != nil {
				return err
			}
			hash := sha256.Sum256([]byte(content))
			file := models.LocaleReleaseFile{
				ReleaseID: release.ID, LanguageCode: language,
				Content: content, SHA256: hex.EncodeToString(hash[:]),
			}
			if err := tx.Create(&file).Error; err != nil {
				return err
			}
			release.Files = append(release.Files, file)
		}
		return tx.Create(&models.ProjectHistoryLog{
			ProjectID: projectID,
			UserID:    userID,
			Action:    fmt.Sprintf("发布了 %s 线上语言文件 v%d", p.Name, release.Version),
			ItemCount: len(published),
		}).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	return &release, err
}

func (r *LocaleReleaseRepository) PublicFile(projectCode, languageCode string, id uint) (*models.LocaleReleaseFile, error) {
	var file models.LocaleReleaseFile
	q := r.db.Model(&models.LocaleReleaseFile{}).Joins("JOIN locale_releases lr ON lr.id=locale_release_files.release_id JOIN project_platforms p ON p.id=lr.platform_id AND p.project_id=lr.project_id")
	if id == 0 {
		q = q.Where("p.is_default")
	} else {
		q = q.Where("p.id=?", id)
	}
	err := q.
		Joins("JOIN i18n_projects ON i18n_projects.id = lr.project_id").
		Where("i18n_projects.code = ? AND locale_release_files.language_code = ?", projectCode, languageCode).
		Order("lr.version DESC").First(&file).Error
	return &file, err
}
