package models

import "time"

// TermStatus mirrors frontend status values
type TermStatus string

const (
	TermStatusDraft     TermStatus = "draft"
	TermStatusPending   TermStatus = "pending"
	TermStatusReview    TermStatus = "review"
	TermStatusPublished TermStatus = "published"
)

// Term is the core i18n entry (a key in a specific module of a project).
// Module and Key cache the first reference for legacy consumers.
type Term struct {
	Platforms   []TermPlatform `gorm:"-" json:"platforms,omitempty"`
	PlatformID  uint           `gorm:"-" json:"platform_id,omitempty"`
	ID          uint           `gorm:"primaryKey" json:"id"`
	ProjectID   uint           `gorm:"not null" json:"project_id"`   // FK -> i18n_projects.id
	Module      string         `gorm:"size:100" json:"module"`       // e.g. "common", "auth". Empty means global.
	Key         string         `gorm:"size:255;not null" json:"key"` // e.g. "confirm", "username_placeholder"
	Description string         `gorm:"type:text" json:"description"`
	Status      TermStatus     `gorm:"size:20;default:'draft'" json:"status"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`

	// Associations
	Translations []Translation `gorm:"foreignKey:TermID" json:"translations,omitempty"`
	HistoryLogs  []HistoryLog  `gorm:"foreignKey:TermID" json:"history_logs,omitempty"`
}

func (Term) TableName() string { return "terms" }
