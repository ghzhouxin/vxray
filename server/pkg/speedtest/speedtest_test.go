package speedtest

import (
	"testing"

	"v2ray-server/pkg/types"
)

func TestWithBoundInterface(t *testing.T) {
	orig := types.Map{
		"protocol": "vmess",
		"streamSettings": types.Map{
			"network": "ws",
		},
	}
	bound := withBoundInterface(orig, "en0")
	ss, ok := bound["streamSettings"].(types.Map)
	if !ok {
		t.Fatalf("expected streamSettings map, got %T", bound["streamSettings"])
	}
	sockopt, ok := ss["sockopt"].(types.Map)
	if !ok || sockopt["interface"] != "en0" {
		t.Fatalf("expected sockopt.interface=en0, got %v", ss["sockopt"])
	}
	// 确认不污染原始 map
	origSS := orig["streamSettings"].(types.Map)
	if _, exists := origSS["sockopt"]; exists {
		t.Fatalf("expected original streamSettings untouched, got %v", origSS)
	}

	// 无 streamSettings 时也能注入
	bare := types.Map{"protocol": "shadowsocks"}
	bareBound := withBoundInterface(bare, "en0")
	if bareBound["streamSettings"].(types.Map)["sockopt"].(types.Map)["interface"] != "en0" {
		t.Fatalf("expected sockopt.interface on bare outbound")
	}
}
