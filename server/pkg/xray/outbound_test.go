package xray

import (
	"encoding/json"
	"testing"

	"github.com/xtls/xray-core/infra/conf"
	"v2ray-server/pkg/types"
)

func buildOutboundWithXrayConf(t *testing.T, raw types.Map) {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal outbound: %v", err)
	}
	var oc conf.OutboundDetourConfig
	if err := json.Unmarshal(data, &oc); err != nil {
		t.Fatalf("unmarshal OutboundDetourConfig: %v", err)
	}
	oc.Tag = proxyTag
	if _, err := oc.Build(); err != nil {
		t.Fatalf("xray-core Build() failed: %v\njson=%s", err, data)
	}
}

func TestBuildOutboundAllProtocols(t *testing.T) {
	tlsTransport := types.Transport{
		Network:  types.NetworkTCP,
		Security: types.SecurityTLS,
		TLS:      &types.TLSConfig{ServerName: "example.com"},
	}

	cases := []struct {
		name string
		node *types.ParsedNode
	}{
		{
			name: "vmess",
			node: &types.ParsedNode{
				Protocol:  types.ProtocolVMess,
				Address:   "1.2.3.4",
				Port:      443,
				RawConfig: types.Map{"uuid": "5c040f1d-0000-0000-0000-000000000001", "security": "auto"},
				Transport: types.Transport{Network: types.NetworkTCP},
			},
		},
		{
			name: "vless-tls",
			node: &types.ParsedNode{
				Protocol:  types.ProtocolVLESS,
				Address:   "1.2.3.4",
				Port:      443,
				RawConfig: types.Map{"uuid": "5c040f1d-0000-0000-0000-000000000002", "flow": "xtls-rprx-vision"},
				Transport: tlsTransport,
			},
		},
		{
			name: "vless-xhttp-padding",
			node: &types.ParsedNode{
				Protocol:  types.ProtocolVLESS,
				Address:   "1.2.3.4",
				Port:      443,
				RawConfig: types.Map{"uuid": "5c040f1d-0000-0000-0000-000000000003"},
				Transport: types.Transport{
					Network:  types.NetworkXHTTP,
					Security: types.SecurityTLS,
					TLS:      &types.TLSConfig{ServerName: "example.com"},
					XHTTP: &types.XHTTPConfig{
						Path:          "/",
						XPaddingBytes: types.Map{"min": float64(100), "max": float64(1000)},
					},
				},
			},
		},
		{
			name: "trojan-tls",
			node: &types.ParsedNode{
				Protocol:  types.ProtocolTrojan,
				Address:   "1.2.3.4",
				Port:      443,
				RawConfig: types.Map{"password": "secret"},
				Transport: tlsTransport,
			},
		},
		{
			name: "shadowsocks",
			node: &types.ParsedNode{
				Protocol:  types.ProtocolShadowsocks,
				Address:   "1.2.3.4",
				Port:      8388,
				RawConfig: types.Map{"method": "aes-128-gcm", "password": "secret"},
				Transport: types.Transport{Network: types.NetworkTCP},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buildOutboundWithXrayConf(t, BuildOutbound(tc.node))
		})
	}
}

func TestBlockOutbound(t *testing.T) {
	buildOutboundWithXrayConf(t, BlockOutbound())
}
