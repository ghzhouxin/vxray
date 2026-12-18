package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"v2ray-server/internal/constants"
	"v2ray-server/internal/model"
	"v2ray-server/internal/service"
	"v2ray-server/pkg/response"
)

const ctxLogServiceKey = "vxray.log_service"

func parseUintParam(c *gin.Context, key string) (uint, bool) {
	id, err := strconv.ParseUint(c.Param(key), 10, 32)
	if err != nil {
		response.BadRequest(c, "invalid "+key)
		return 0, false
	}
	return uint(id), true
}

func parseUintQuery(c *gin.Context, key string) uint {
	if id, err := strconv.ParseUint(c.Query(key), 10, 32); err == nil {
		return uint(id)
	}
	return 0
}

func parseIntQuery(c *gin.Context, key string) int {
	if val, err := strconv.Atoi(c.Query(key)); err == nil && val > 0 {
		return val
	}
	return 0
}

func handleError(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.NotFound(c, "资源不存在")
	case errors.Is(err, service.ErrTunBusy):
		response.Conflict(c, "TUN 模式正在切换中，请稍候", nil)
	case errors.Is(err, service.ErrNodeSpeedTestRunning):
		response.Conflict(c, "已有节点测速任务执行中", nil)
	case errors.Is(err, service.ErrWebsiteSpeedTestRunning):
		response.Conflict(c, "网站测速进行中", nil)
	case errors.Is(err, service.ErrSubscriptionRefreshRunning):
		response.Conflict(c, "已有订阅更新任务执行中", nil)
	case errors.As(err, &syntaxErr), errors.As(err, &typeErr):
		response.BadRequest(c, "JSON 格式错误: "+err.Error())
	default:
		if v, exists := c.Get(ctxLogServiceKey); exists {
			if logSvc, ok := v.(*service.LogService); ok && logSvc != nil {
				logSvc.Error(constants.TagApp, fmt.Sprintf("API 内部错误: %s %s", c.Request.Method, c.Request.URL.Path), map[string]any{
					"method": c.Request.Method,
					"path":   c.Request.URL.Path,
					"error":  err.Error(),
				})
				response.InternalError(c, err.Error())
				return true
			}
		}
		log.Printf("api: internal error: %v", err)
		response.InternalError(c, err.Error())
	}
	return true
}

func bindJSON(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		response.BadRequest(c, err.Error())
		return false
	}
	return true
}

func bindQuery(c *gin.Context, req any) bool {
	if err := c.ShouldBindQuery(req); err != nil {
		response.BadRequest(c, err.Error())
		return false
	}
	return true
}

func parseStringListQuery(c *gin.Context, key string) []string {
	raw := c.QueryArray(key + "[]")
	if len(raw) == 0 {
		raw = c.QueryArray(key)
	}
	var out []string
	for _, item := range raw {
		for _, part := range strings.Split(item, ",") {
			if s := strings.TrimSpace(part); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func buildNodeFilter(c *gin.Context) model.NodeFilter {
	return model.NodeFilter{
		Protocol:        c.Query("protocol"),
		Keyword:         c.Query("keyword"),
		SubscriptionID:  parseUintQuery(c, "subscription_id"),
		LatencyStatuses: parseStringListQuery(c, "latency_statuses"),
		Cursor:          c.Query("cursor"),
		Limit:           parseIntQuery(c, "limit"),
	}
}

func initSSE(c *gin.Context) {
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.WriteHeader(http.StatusOK)
	c.Writer.Flush()
}

func streamProgressSSE(c *gin.Context, ch <-chan service.OperationProgress) {
	initSSE(c)

	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case progress, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(progress)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}
