package dto

import "time"

type LogFilter struct {
	Level    string `form:"level"`
	Tags     string `form:"tags"`
	Keyword  string `form:"keyword"`
	Limit    int    `form:"limit"`
	BeforeID uint   `form:"before_id"`
}

type LogDTO struct {
	ID        uint      `json:"id"`
	Level     string    `json:"level"`
	Tag       string    `json:"tag"`
	Message   string    `json:"message"`
	Detail    string    `json:"detail"`
	Count     int       `json:"count"`
	CreatedAt time.Time `json:"created_at"`
}

type LogListResponse struct {
	Items        []LogDTO `json:"items"`
	NextBeforeID uint     `json:"next_before_id"`
	HasMore      bool     `json:"has_more"`
}
