package api

import (
	"v2ray-server/internal/model"
	"v2ray-server/pkg/response"

	"github.com/gin-gonic/gin"
)

func (h *handler) listLogs(c *gin.Context) {
	var req logQueryRequest
	if !bindQuery(c, &req) {
		return
	}

	filter := model.LogFilter{
		Level:    req.Level,
		Tags:     parseStringListQuery(c, "tags"),
		Keyword:  req.Keyword,
		Limit:    req.Limit,
		BeforeID: req.BeforeID,
	}

	logs, nextBeforeID, err := h.services.Log.List(filter)
	if h.handleError(c, err) {
		return
	}

	response.Success(c, logListResponse{
		Items:        logs,
		NextBeforeID: nextBeforeID,
		HasMore:      nextBeforeID > 0,
	})
}

func (h *handler) clearLogs(c *gin.Context) {
	deletedCount, err := h.services.Log.Clear()
	if h.handleError(c, err) {
		return
	}
	response.Success(c, gin.H{"message": "logs cleared", "deleted_count": deletedCount})
}

func (h *handler) listAccessLogs(c *gin.Context) {
	response.Success(c, gin.H{"items": h.services.Log.ListAccess()})
}

func (h *handler) clearAccessLogs(c *gin.Context) {
	h.services.Log.ClearAccess()
	response.Success(c, gin.H{"message": "access logs cleared"})
}
