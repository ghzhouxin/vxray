package repository

import (
	"strings"
	"time"

	"v2ray-server/internal/constants"
	"v2ray-server/internal/model"

	"gorm.io/gorm"
)

type LogRepository struct {
	db *gorm.DB
}

func NewLogRepository(db *gorm.DB) *LogRepository { return &LogRepository{db: db} }

func (r *LogRepository) CreateBatch(logs []model.Log) error {
	if len(logs) == 0 {
		return nil
	}
	return r.db.CreateInBatches(logs, len(logs)).Error
}

func (r *LogRepository) DeleteBefore(cutoff time.Time) (int64, error) {
	result := r.db.Where("created_at < ?", cutoff).Delete(&model.Log{})
	return result.RowsAffected, result.Error
}

func (r *LogRepository) FindByFilter(filter model.LogFilter) ([]model.Log, uint, error) {
	var logs []model.Log
	query := r.db.Model(&model.Log{})
	if filter.Level != "" {
		query = query.Where("level = ?", filter.Level)
	}
	if len(filter.Tags) > 0 {
		query = query.Where("tag IN ?", filter.Tags)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		query = query.Where("message LIKE ? OR detail LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	if filter.BeforeID > 0 {
		query = query.Where("id < ?", filter.BeforeID)
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = constants.DefaultLogPageSize
	} else {
		limit = min(limit, 500)
	}

	if err := query.Order("id DESC").Limit(limit + 1).Find(&logs).Error; err != nil {
		return nil, 0, err
	}

	var nextBeforeID uint
	if len(logs) > limit {
		nextBeforeID = logs[limit-1].ID
		logs = logs[:limit]
	}
	return logs, nextBeforeID, nil
}

func (r *LogRepository) DeleteAll() (int64, error) {
	result := r.db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Log{})
	return result.RowsAffected, result.Error
}
