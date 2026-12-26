package api

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"v2ray-server/pkg/response"
)

// streamEvents 经 SSE 统一推送运行时状态（2s）、实时落库日志（200ms 批）与流量路由记录，替代前端轮询。
func (h *handler) streamEvents(c *gin.Context) {
	initSSE(c)

	sendEvent := func(name string, payload any) bool {
		data, err := json.Marshal(payload)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", name, data); err != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}

	if !sendEvent("runtime", buildRuntimeStatus(h.services)) {
		return
	}

	logCh, unsubLogs := h.services.Log.Subscribe()
	defer unsubLogs()
	accessCh, unsubAccess := h.services.Log.SubscribeAccess()
	defer unsubAccess()

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !sendEvent("runtime", buildRuntimeStatus(h.services)) {
				return
			}
		case entries, ok := <-logCh:
			if !ok {
				return
			}
			if !sendEvent("logs", entries) {
				return
			}
		case entry, ok := <-accessCh:
			if !ok {
				return
			}
			if !sendEvent("access", entry) {
				return
			}
		}
	}
}

func (h *handler) setRoutingMode(c *gin.Context) {
	var req setRoutingModeRequest
	if !bindJSON(c, &req) {
		return
	}
	if h.handleError(c, h.services.Xray.SetRoutingMode(req.Mode)) {
		return
	}
	response.Success(c, gin.H{"routing_mode": h.services.Config.RoutingMode()})
}

func (h *handler) startXray(c *gin.Context) {
	if h.handleError(c, h.services.Xray.Start()) {
		return
	}
	response.SuccessMessage(c, "xray started")
}

func (h *handler) stopXray(c *gin.Context) {
	if h.handleError(c, h.services.Xray.Stop()) {
		return
	}
	response.SuccessMessage(c, "xray stopped")
}

func (h *handler) getXrayConfig(c *gin.Context) {
	content, err := h.services.Config.XrayConfigContent()
	if h.handleError(c, err) {
		return
	}
	response.Success(c, gin.H{"content": content})
}

func (h *handler) getDefaultXrayConfig(c *gin.Context) {
	content, err := h.services.Config.DefaultXrayConfigContent()
	if h.handleError(c, err) {
		return
	}
	response.Success(c, gin.H{"content": content})
}

func (h *handler) getRuntimeXrayConfig(c *gin.Context) {
	content, file, err := h.services.Xray.GetRuntimeConfig()
	if h.handleError(c, err) {
		return
	}
	response.Success(c, gin.H{"content": content, "file": file})
}

func (h *handler) saveXrayConfig(c *gin.Context) {
	var req saveConfigRequest
	if !bindJSON(c, &req) {
		return
	}
	if h.handleError(c, h.services.Xray.SaveConfig(req.Content)) {
		return
	}
	if !h.services.Xray.Status() {
		response.Success(c, gin.H{"restarted": false})
		return
	}
	if err := h.services.Xray.Restart(); err != nil {
		response.Success(c, gin.H{"restarted": false, "warning": "配置已保存，但重启 Xray 失败: " + err.Error()})
		return
	}
	response.Success(c, gin.H{"restarted": true})
}

func (h *handler) speedTestWebsites(c *gin.Context) {
	if h.handleError(c, h.services.Node.SpeedTestWebsites()) {
		return
	}
	response.Success(c, nil)
}

func (h *handler) autoWebsiteSpeedTest(c *gin.Context) {
	bus, err := h.services.Node.StartAutoWebsiteSpeedTest()
	if h.handleError(c, err) {
		return
	}
	streamProgressSSE(c, bus)
}

func (h *handler) cancelAutoWebsiteSpeedTest(c *gin.Context) {
	response.Success(c, gin.H{"cancelled": h.services.Node.CancelAutoWebsiteSpeedTest()})
}

func (h *handler) probeEgress(c *gin.Context) {
	info, err := h.services.Node.ProbeEgress(c.Request.Context())
	if h.handleError(c, err) {
		return
	}
	response.Success(c, info)
}

func (h *handler) enableTun(c *gin.Context) {
	if h.handleError(c, h.services.Xray.EnableTun()) {
		return
	}
	response.SuccessMessage(c, "tun enabled")
}

func (h *handler) disableTun(c *gin.Context) {
	if h.handleError(c, h.services.Xray.DisableTun()) {
		return
	}
	response.SuccessMessage(c, "tun disabled")
}

func (h *handler) tunPreflight(c *gin.Context) {
	response.Success(c, h.services.Xray.TunPreflight())
}
