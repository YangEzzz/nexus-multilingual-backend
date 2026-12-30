package database

import (
	"choice-matrix-backend/migrations"
	"log"
	"net"
	"net/url"

	"choice-matrix-backend/internal/config"
	"choice-matrix-backend/internal/models"
	"choice-matrix-backend/internal/sso"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var DB *gorm.DB

func ConnectDB(cfg config.Config) {
	dbURL := &url.URL{Scheme: "postgres", User: url.UserPassword(cfg.DBUser, cfg.DBPass), Host: net.JoinHostPort(cfg.DBHost, cfg.DBPort), Path: "/" + cfg.DBName}
	query := dbURL.Query()
	query.Set("sslmode", "disable")
	dbURL.RawQuery = query.Encode() + "&timezone=Asia/Shanghai"
	dsn := dbURL.String()

	var err error
	DB, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}

	// 优化连接池设置，避免本地并发查询时反复耗时建立新连接
	sqlDB, err := DB.DB()
	if err == nil {
		sqlDB.SetMaxIdleConns(10)  // 限制最大空闲连接
		sqlDB.SetMaxOpenConns(100) // 限制最大打开连接数
	}

	log.Println("Database connection successfully opened")

	// Auto-migrate models if configured
	if cfg.AutoMigrate {
		err = DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.AutoMigrate(
				&models.User{},
				&models.I18nProject{},
				&models.AvailableLanguage{},
				&models.Language{},
				&models.Term{},
				&models.Translation{},
				&models.HistoryLog{},
				&models.ProjectHistoryLog{},
				&models.AICredential{},
				&models.LocaleRelease{},
				&models.LocaleReleaseFile{},
				&sso.LoginTransaction{}, &sso.Session{},
			); err != nil {
				return err
			}
			return tx.Exec(migrations.Platforms).Error
		})
		if err != nil {
			log.Fatalf("Failed to migrate database: %v", err)
		}
		if err := seedAvailableLanguages(DB); err != nil {
			log.Fatalf("Failed to seed available languages: %v", err)
		}
		log.Println("Database migration completed")
	} else {
		log.Println("Database auto-migration skipped (AUTO_MIGRATE=false)")
	}
}
