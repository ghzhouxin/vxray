package dto

import "v2ray-server/internal/service"

type XrayStatusResponse struct {
	Running      bool                       `json:"running"`
	TunEnabled   bool                       `json:"tun_enabled"`
	TunState     string                     `json:"tun_state"`
	ProxyEnabled bool                       `json:"proxy_enabled"`
	RoutingMode  string                     `json:"routing_mode"`
	XrayVersion  string                     `json:"xray_version,omitempty"`
	Traffic      service.TrafficSnapshot    `json:"traffic"`
	CurrentNode  *service.NodeInfo          `json:"current_node,omitempty"`
	SpeedTest    *service.OperationProgress `json:"speed_test,omitempty"`
}

type SaveConfigRequest struct {
	Content string `json:"content"`
}

type SetRoutingModeRequest struct {
	Mode string `json:"mode"`
}
