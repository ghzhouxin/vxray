package subscription

import (
	"cmp"

	"v2ray-server/pkg/types"
)

func parseVLESS(nodeURL string) (*types.ParsedNode, error) {
	p, err := parseStandardURL(nodeURL, "vless", "uuid")
	if err != nil {
		return nil, err
	}
	rawConfig := types.Map{"uuid": p.cred}
	if flow := validateFlow(p.query.Get("flow")); flow != "" {
		rawConfig["flow"] = flow
	}
	if pe := cmp.Or(p.query.Get("packetEncoding"), p.query.Get("packet-encoding")); pe != "" {
		rawConfig["packetEncoding"] = pe
	}
	return newParsedNode(
		p.name,
		types.ProtocolVLESS,
		p.host,
		p.port,
		rawConfig,
		buildTransport(p.query, ""),
	), nil
}

// validateFlow 仅允许 xtls-rprx-vision[-udp443]，xray-core VLessOutboundConfig.Build() 的约束。
func validateFlow(flow string) string {
	switch flow {
	case "", FlowXTLSRprxVision, FlowXTLSRprxVision + "-udp443":
		return flow
	}
	return ""
}
