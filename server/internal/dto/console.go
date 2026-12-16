package dto

import "v2ray-server/internal/service"

type ConsoleSnapshot struct {
	NodeSummary   service.NodeSummary      `json:"node_summary"`
	Runtime       ConsoleRuntimeDTO        `json:"runtime"`
	Subscriptions []SubscriptionDTO        `json:"subscriptions"`
	Protocols     []service.ProtocolOption `json:"protocols"`
}

type ConsoleRuntimeDTO struct {
	Running     bool                    `json:"running"`
	TunEnabled  bool                    `json:"tun_enabled"`
	TunState    string                  `json:"tun_state"`
	RoutingMode string                  `json:"routing_mode"`
	XrayVersion string                  `json:"xray_version,omitempty"`
	Traffic     service.TrafficSnapshot `json:"traffic"`
	Proxy       ProxyDTO                `json:"proxy"`
	CurrentNode *service.NodeInfo       `json:"current_node,omitempty"`
}

type ProxyDTO struct {
	Enabled   bool `json:"enabled"`
	HTTPPort  int  `json:"http_port"`
	SOCKSPort int  `json:"socks_port"`
}
