package xray

import (
	"fmt"

	"v2ray-server/pkg/types"
	"v2ray-server/pkg/utils"
)

// BlockOutbound 返回阻断出站配置。
func BlockOutbound() types.Map {
	return types.Map{
		"protocol": "freedom",
		"settings": types.Map{
			"firewall": []types.Map{{"action": "block"}},
		},
	}
}

// BuildOutbound 根据 ParsedNode 的协议和 Transport 构建 xray-core outbound config。
func BuildOutbound(n *types.ParsedNode) types.Map {
	outbound := types.Map{
		"protocol": n.Protocol,
		"settings": buildSettings(n),
	}
	if ss := buildStreamSettings(n.Transport); ss != nil {
		outbound["streamSettings"] = ss
	}
	return outbound
}

func buildSettings(n *types.ParsedNode) types.Map {
	s := types.Map{"address": n.Address, "port": n.Port}
	switch n.Protocol {
	case types.ProtocolVMess:
		s["id"] = n.RawConfig["uuid"]
		s["security"] = n.RawConfig["security"]
	case types.ProtocolVLESS:
		s["id"] = n.RawConfig["uuid"]
		s["encryption"] = "none"
		if flow, ok := n.RawConfig["flow"]; ok {
			s["flow"] = flow
		}
	case types.ProtocolTrojan:
		s["password"] = n.RawConfig["password"]
	case types.ProtocolShadowsocks:
		s["method"] = n.RawConfig["method"]
		s["password"] = n.RawConfig["password"]
	default:
		return types.Map{}
	}
	return s
}

func buildStreamSettings(t types.Transport) types.Map {
	// 空 Network 意味着 Transport 未初始化，不添加 streamSettings
	// 避免 xray-core 因 {"network":""} 拒绝启动
	if t.Network == "" {
		return nil
	}
	ss := types.Map{"network": t.Network}

	switch t.Security {
	case types.SecurityTLS:
		ss["security"] = types.SecurityTLS
		if t.TLS != nil {
			ss["tlsSettings"] = buildTLSSettings(t.TLS)
		} else {
			// security=tls 但无 TLS 配置：提供空 tlsSettings，让 xray-core 用默认值
			ss["tlsSettings"] = types.Map{}
		}
	case types.SecurityReality:
		ss["security"] = types.SecurityReality
		if t.Reality != nil {
			ss["realitySettings"] = buildRealitySettings(t.Reality)
		}
	}

	fillStreamSettings(ss, t)
	return ss
}

func buildTLSSettings(cfg *types.TLSConfig) types.Map {
	m := types.Map{}
	if cfg.ServerName != "" {
		m["serverName"] = cfg.ServerName
	}
	if cfg.Fingerprint != "" {
		m["fingerprint"] = cfg.Fingerprint
	}
	if len(cfg.ALPN) > 0 {
		m["alpn"] = cfg.ALPN
	}
	if cfg.ECHConfigList != "" {
		m["echConfigList"] = cfg.ECHConfigList
	}
	if cfg.VerifyPeerCertByName != "" {
		m["verifyPeerCertByName"] = cfg.VerifyPeerCertByName
	}
	if cfg.PinnedPeerCertSha256 != "" {
		m["pinnedPeerCertSha256"] = cfg.PinnedPeerCertSha256
	}
	return m
}

func buildRealitySettings(cfg *types.RealityConfig) types.Map {
	m := types.Map{}
	if cfg.ServerName != "" {
		m["serverName"] = cfg.ServerName
	}
	if cfg.PublicKey != "" {
		m["publicKey"] = cfg.PublicKey
	}
	if cfg.ShortID != "" {
		m["shortId"] = cfg.ShortID
	}
	if cfg.Fingerprint != "" {
		m["fingerprint"] = cfg.Fingerprint
	}
	if cfg.SpiderX != "" {
		m["spiderX"] = cfg.SpiderX
	}
	if cfg.Mldsa65Verify != "" {
		m["mldsa65Verify"] = cfg.Mldsa65Verify
	}
	return m
}

func fillStreamSettings(ss types.Map, t types.Transport) {
	switch t.Network {
	case types.NetworkWS, types.NetworkHTTPUpgrade:
		if t.WebSocket != nil {
			opts := types.Map{}
			if t.WebSocket.Path != "" {
				opts["path"] = t.WebSocket.Path
			}
			if t.WebSocket.Host != "" {
				opts["host"] = t.WebSocket.Host // 顶层 host（xray v26 格式）
			}
			if len(opts) > 0 {
				if t.Network == types.NetworkHTTPUpgrade {
					ss["httpupgradeSettings"] = opts
				} else {
					ss["wsSettings"] = opts
				}
			}
		}
	case types.NetworkGRPC:
		if t.GRPC != nil {
			grpc := types.Map{}
			if t.GRPC.ServiceName != "" {
				grpc["serviceName"] = t.GRPC.ServiceName
			}
			if t.GRPC.Authority != "" {
				grpc["authority"] = t.GRPC.Authority
			}
			if t.GRPC.MultiMode {
				grpc["multiMode"] = true
			}
			if len(grpc) > 0 {
				ss["grpcSettings"] = grpc
			}
		}
	case types.NetworkXHTTP:
		if t.XHTTP != nil {
			xh := types.Map{}
			if t.XHTTP.Mode != "" {
				xh["mode"] = t.XHTTP.Mode
			}
			if t.XHTTP.Path != "" {
				xh["path"] = t.XHTTP.Path
			}
			if t.XHTTP.Host != "" {
				xh["host"] = t.XHTTP.Host
			}
			if t.XHTTP.Extra != nil {
				xh["extra"] = t.XHTTP.Extra
			}
			if pb := formatInt32Range(t.XHTTP.XPaddingBytes); pb != "" {
				xh["xPaddingBytes"] = pb
			}
			if t.XHTTP.XPaddingKey != "" {
				xh["xPaddingKey"] = t.XHTTP.XPaddingKey
			}
			if len(xh) > 0 {
				ss["xhttpSettings"] = xh
			}
		}
	case types.NetworkTCP:
		if t.TCP != nil && t.TCP.HeaderType == "http" {
			request := types.Map{}
			if t.TCP.Path != "" {
				request["path"] = []string{t.TCP.Path}
			}
			if t.TCP.Host != "" {
				request["headers"] = types.Map{"Host": []string{t.TCP.Host}}
			}
			ss["tcpSettings"] = types.Map{
				"header": types.Map{"type": "http", "request": request},
			}
		}
	}
}

func formatInt32Range(m types.Map) string {
	if len(m) == 0 {
		return ""
	}
	minVal := utils.PortOf(m["min"])
	maxVal := utils.PortOf(m["max"])
	if minVal <= 0 {
		return ""
	}
	if maxVal > minVal {
		return fmt.Sprintf("%d-%d", minVal, maxVal)
	}
	return fmt.Sprintf("%d", minVal)
}
