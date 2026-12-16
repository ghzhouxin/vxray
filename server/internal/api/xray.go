package api

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"v2ray-server/internal/dto"
	"v2ray-server/internal/service"
	"v2ray-server/pkg/response"
)

type XrayHandler struct{ services *service.Container }

func NewXrayHandler(services *service.Container) *XrayHandler {
	return &XrayHandler{services: services}
}

func (h *XrayHandler) buildRuntimeStatus() dto.XrayStatusResponse {
	xraySvc := h.services.Xray
	tunState := xraySvc.TunStatus()
	return dto.XrayStatusResponse{
		Running:      xraySvc.Status(),
		TunEnabled:   tunState == service.TunEnabled,
		TunState:     tunState.String(),
		ProxyEnabled: h.services.Proxy.IsEnabled(),
		RoutingMode:  xraySvc.RoutingMode(),
		XrayVersion:  xraySvc.Version(),
		Traffic:      xraySvc.SampleTraffic(),
		CurrentNode:  service.ToNodeInfo(xraySvc.GetActiveNode()),
		SpeedTest:    h.services.Node.ActiveSpeedTestProgress(),
	}
}

func (h *XrayHandler) Runtime(c *gin.Context) {
	resp := h.buildRuntimeStatus()
	response.Success(c, &resp)
}

// StreamEvents 经 SSE 统一推送运行时状态（1s）与实时落库日志（200ms 批），彻底替代前端轮询。
func (h *XrayHandler) StreamEvents(c *gin.Context) {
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

	if !sendEvent("runtime", h.buildRuntimeStatus()) {
		return
	}

	logCh, unsubLogs := h.services.Log.Subscribe()
	defer unsubLogs()
	accessCh, unsubAccess := h.services.Log.SubscribeAccess()
	defer unsubAccess()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !sendEvent("runtime", h.buildRuntimeStatus()) {
				return
			}
		case entries, ok := <-logCh:
			if !ok {
				return
			}
			if !sendEvent("logs", toLogDTOs(entries)) {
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

func (h *XrayHandler) SetRoutingMode(c *gin.Context) {
	var req dto.SetRoutingModeRequest
	if !bindJSON(c, &req) {
		return
	}
	if handleError(c, h.services.Xray.SetRoutingMode(req.Mode)) {
		return
	}
	response.Success(c, gin.H{"routing_mode": h.services.Xray.RoutingMode()})
}

func (h *XrayHandler) StartRuntime(c *gin.Context) {
	if handleError(c, h.services.Xray.Start()) {
		return
	}
	response.SuccessMessage(c, "xray started")
}

func (h *XrayHandler) StopRuntime(c *gin.Context) {
	if handleError(c, h.services.Xray.Stop()) {
		return
	}
	response.SuccessMessage(c, "xray stopped")
}

func (h *XrayHandler) GetConfig(c *gin.Context) {
	content, err := h.services.Xray.GetConfig()
	if handleError(c, err) {
		return
	}
	response.Success(c, gin.H{"content": content})
}

func (h *XrayHandler) GetDefaultConfig(c *gin.Context) {
	content, err := h.services.Xray.GetDefaultConfig()
	if handleError(c, err) {
		return
	}
	response.Success(c, gin.H{"content": content})
}

func (h *XrayHandler) SaveConfig(c *gin.Context) {
	var req dto.SaveConfigRequest
	if !bindJSON(c, &req) {
		return
	}
	if handleError(c, h.services.Xray.SaveConfig(req.Content)) {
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

func (h *XrayHandler) SpeedTestWebsites(c *gin.Context) {
	if handleError(c, h.services.Xray.SpeedTestWebsites()) {
		return
	}
	response.Success(c, nil)
}

func (h *XrayHandler) AutoWebsiteSpeedTest(c *gin.Context) {
	bus, err := h.services.Xray.StartAutoWebsiteSpeedTest()
	if handleError(c, err) {
		return
	}
	ch, unsub := bus.Subscribe()
	defer unsub()
	streamProgressSSE(c, ch)
}

func (h *XrayHandler) CancelAutoWebsiteSpeedTest(c *gin.Context) {
	response.Success(c, gin.H{"cancelled": h.services.Xray.CancelAutoWebsiteSpeedTest()})
}
