package database

import (
	"fmt"

	"v2ray-server/internal/constants"
	"v2ray-server/internal/model"
	"v2ray-server/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Init(path string) (*gorm.DB, error) {
	dsn := fmt.Sprintf("%s?_busy_timeout=%d&_journal_mode=WAL", path, constants.SQLiteBusyTimeoutMs)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(&model.Subscription{}, &model.Node{}, &model.Log{}, &model.Setting{}); err != nil {
		return nil, fmt.Errorf("auto migrate: %w", err)
	}
	if err := repository.PrepareNodeIndexes(db); err != nil {
		return nil, err
	}
	if err := repository.PrepareLogIndexes(db); err != nil {
		return nil, err
	}
	reclaimFreePages(db)
	return db, nil
}

// reclaimFreePages 在存在大量历史删除留下的空闲页（> 2000 页 ≈ 8MB）时自动执行 VACUUM 归还磁盘空间。
func reclaimFreePages(db *gorm.DB) {
	const freelistThreshold = 2000
	var freePages int64
	if err := db.Raw("PRAGMA freelist_count").Scan(&freePages).Error; err != nil || freePages <= freelistThreshold {
		return
	}
	_ = db.Exec("VACUUM").Error
}

func Close(db *gorm.DB) error {
	if db == nil {
		return nil
	}

	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get sql db: %w", err)
	}

	if sqlDB == nil {
		return nil
	}

	return sqlDB.Close()
}
