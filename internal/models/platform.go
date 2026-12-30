package models

import "time"

type ProjectPlatform struct {
	ID          uint      `json:"id"`
	ProjectID   uint      `json:"project_id"`
	Name        string    `json:"name"`
	Code        string    `json:"code"`
	Description string    `json:"description"`
	Sort        int       `json:"sort"`
	Enabled     bool      `json:"enabled"`
	IsDefault   bool      `json:"is_default"`
	Count       int64     `gorm:"->" json:"count"`
	CreatedAt   time.Time `json:"-"`
	UpdatedAt   time.Time `json:"-"`
}

type TermPlatform struct {
	ProjectID  uint      `json:"-"`
	TermID     uint      `json:"-"`
	PlatformID uint      `json:"platform_id"`
	Module     string    `json:"module"`
	Key        string    `json:"key"`
	UpdatedAt  time.Time `json:"-"`
}
