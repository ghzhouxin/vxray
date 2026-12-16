package model

import (
	"time"
)

type Log struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Level     string    `json:"level" gorm:"column:level;index"`
	Tag       string    `json:"tag" gorm:"column:tag;index"`
	Message   string    `json:"message"`
	Detail    string    `json:"detail"`
	Count     int       `json:"count" gorm:"not null;default:1"`
	CreatedAt time.Time `json:"created_at" gorm:"index"`
}

func (Log) TableName() string {
	return "logs"
}

type LogFilter struct {
	Level    string
	Tags     []string
	Keyword  string
	Limit    int
	BeforeID uint
}
