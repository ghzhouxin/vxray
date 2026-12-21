package api

import (
	"v2ray-server/internal/config"
	"v2ray-server/internal/model"
	"v2ray-server/internal/service"
)

// —— 统一运行时状态（GET /api/console 与 SSE event: runtime 共用同一契约） ——

type proxyInfo struct {
	Enabled   bool `json:"enabled"`
	HTTPPort  int  `json:"http_port"`
	SOCKSPort int  `json:"socks_port"`
}

type runtimeStatus struct {
	Running     bool                       `json:"running"`
	TunEnabled  bool                       `json:"tun_enabled"`
	TunState    string                     `json:"tun_state"`
	RoutingMode string                     `json:"routing_mode"`
	XrayVersion string                     `json:"xray_version,omitempty"`
	Proxy       proxyInfo                  `json:"proxy"`
	CurrentNode *service.NodeInfo          `json:"current_node,omitempty"`
	SpeedTest   *service.OperationProgress `json:"speed_test,omitempty"`
}

func buildRuntimeStatus(services *service.Container) runtimeStatus {
	xraySvc := services.Xray
	tunState := xraySvc.TunStatus()
	proxy := proxyInfo{Enabled: services.Proxy.IsEnabled()}
	if ports, err := xraySvc.XrayPorts(); err == nil && ports != nil {
		proxy.HTTPPort = ports.HTTPPort
		proxy.SOCKSPort = ports.SOCKSPort
	}
	return runtimeStatus{
		Running:     xraySvc.Status(),
		TunEnabled:  tunState == service.TunEnabled,
		TunState:    tunState.String(),
		RoutingMode: xraySvc.RoutingMode(),
		XrayVersion: xraySvc.Version(),
		Proxy:       proxy,
		CurrentNode: service.ToNodeInfo(xraySvc.GetActiveNode()),
		SpeedTest:   services.Node.ActiveSpeedTestProgress(),
	}
}

type consoleSnapshot struct {
	NodeSummary   service.NodeSummary      `json:"node_summary"`
	Runtime       runtimeStatus            `json:"runtime"`
	Subscriptions []model.Subscription     `json:"subscriptions"`
	Protocols     []service.ProtocolOption `json:"protocols"`
}

// —— 请求与列表响应 ——

type configResponse struct {
	Settings config.UserSettings `json:"settings"`
	System   config.SystemMeta   `json:"system"`
}

type nodeListResponse struct {
	Items      []service.NodeInfo `json:"items"`
	NextCursor string             `json:"next_cursor"`
}

type nodeActionFilterRequest struct {
	SubscriptionID  uint     `json:"subscription_id"`
	Protocol        string   `json:"protocol"`
	Keyword         string   `json:"keyword"`
	LatencyStatuses []string `json:"latency_statuses"`
}

type nodeSpeedTestRequest struct {
	IDs    []uint                  `json:"ids"`
	Filter nodeActionFilterRequest `json:"filter"`
}

type subscriptionRequest struct {
	Name string `json:"name" binding:"required"`
	URL  string `json:"url" binding:"required"`
}

type subscriptionBatchRequest struct {
	IDs []uint `json:"ids"`
}

type logQueryRequest struct {
	Level    string `form:"level"`
	Tags     string `form:"tags"`
	Keyword  string `form:"keyword"`
	Limit    int    `form:"limit"`
	BeforeID uint   `form:"before_id"`
}

type logListResponse struct {
	Items        []model.Log `json:"items"`
	NextBeforeID uint        `json:"next_before_id"`
	HasMore      bool        `json:"has_more"`
}

type proxyToggleRequest struct {
	Enabled bool `json:"enabled"`
}

type saveConfigRequest struct {
	Content string `json:"content"`
}

type setRoutingModeRequest struct {
	Mode string `json:"mode"`
}
