package api

import (
	"strings"

	"v2ray-server/internal/dto"
	"v2ray-server/internal/model"
	"v2ray-server/internal/service"
	"v2ray-server/pkg/response"

	"github.com/gin-gonic/gin"
)

type LogHandler struct{ services *service.Container }

func NewLogHandler(services *service.Container) *LogHandler { return &LogHandler{services: services} }

func (h *LogHandler) List(c *gin.Context) {
	var req dto.LogFilter
	if !bindQuery(c, &req) {
		return
	}

	var tags []string
	if req.Tags != "" {
		for _, part := range strings.Split(req.Tags, ",") {
			if t := strings.TrimSpace(part); t != "" {
				tags = append(tags, t)
			}
		}
	}

	filter := model.LogFilter{
		Level:    req.Level,
		Tags:     tags,
		Keyword:  req.Keyword,
		Limit:    req.Limit,
		BeforeID: req.BeforeID,
	}

	logs, nextBeforeID, err := h.services.Log.List(filter)
	if handleError(c, err) {
		return
	}

	response.Success(c, dto.LogListResponse{
		Items:        toLogDTOs(logs),
		NextBeforeID: nextBeforeID,
		HasMore:      nextBeforeID > 0,
	})
}

func (h *LogHandler) Clear(c *gin.Context) {
	deletedCount, err := h.services.Log.Clear()
	if handleError(c, err) {
		return
	}
	response.Success(c, gin.H{"message": "logs cleared", "deleted_count": deletedCount})
}

func (h *LogHandler) ListAccess(c *gin.Context) {
	response.Success(c, gin.H{"items": h.services.Log.ListAccess()})
}

func (h *LogHandler) ClearAccess(c *gin.Context) {
	h.services.Log.ClearAccess()
	response.Success(c, gin.H{"message": "access logs cleared"})
}
