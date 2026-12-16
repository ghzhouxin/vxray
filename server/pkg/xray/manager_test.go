package xray

import (
	"net"
	"path/filepath"
	"testing"
	"time"

	"v2ray-server/pkg/utils"
)

func TestRootPidsEmptyConfigPath(t *testing.T) {
	if pids := rootPids(""); pids != nil {
		t.Fatalf("expected nil pids for empty configPath, got %v", pids)
	}
	if pids := rootPids("   "); pids != nil {
		t.Fatalf("expected nil pids for whitespace configPath, got %v", pids)
	}
}

func TestListenAddrsOfAndWaitAddrsFree(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	occupiedPort := ln.Addr().(*net.TCPAddr).Port

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := map[string]any{
		"api": map[string]any{
			"listen": "127.0.0.1:18890",
		},
		"inbounds": []any{
			map[string]any{"protocol": "socks", "listen": "127.0.0.1", "port": occupiedPort},
			map[string]any{"protocol": "http", "listen": "127.0.0.1", "port": "18889"},
			map[string]any{"protocol": "tun"},
		},
	}
	if err := utils.WriteJSON(cfgPath, cfg); err != nil {
		_ = ln.Close()
		t.Fatalf("write config: %v", err)
	}

	addrs := ListenAddrsOf(cfgPath)
	if len(addrs) != 3 {
		_ = ln.Close()
		t.Fatalf("expected 3 listen addrs, got %v", addrs)
	}

	occupied := []ListenAddr{{Host: "127.0.0.1", Port: occupiedPort}}
	if busy := WaitAddrsFree(occupied, 150*time.Millisecond); len(busy) != 1 {
		_ = ln.Close()
		t.Fatalf("expected occupied port to be reported busy, got %v", busy)
	}

	_ = ln.Close()
	if busy := WaitAddrsFree(occupied, time.Second); len(busy) != 0 {
		t.Fatalf("expected port to become free after close, got %v", busy)
	}
}

func TestInjectTunInboundAndAPIConfig(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "config.json")
	dst := filepath.Join(dir, "tun-config.json")

	raw := map[string]any{
		"inbounds": []any{
			map[string]any{"tag": "socks-in", "protocol": "socks", "port": 18888, "listen": "127.0.0.1"},
		},
		"outbounds": []any{
			map[string]any{"tag": "proxy", "protocol": "vless"},
			map[string]any{"tag": "direct", "protocol": "freedom"},
		},
	}
	if err := utils.WriteJSON(src, raw); err != nil {
		t.Fatalf("write src: %v", err)
	}
	if err := InjectAPIConfig(src, 18890); err != nil {
		t.Fatalf("InjectAPIConfig: %v", err)
	}
	if err := PrepareRuntimeConfig(src, dst, RuntimeOptions{EnableTun: true, RoutingMode: "rule"}); err != nil {
		t.Fatalf("PrepareRuntimeConfig: %v", err)
	}

	var tunCfg map[string]any
	if err := utils.ReadJSON(dst, &tunCfg); err != nil {
		t.Fatalf("read tunCfg: %v", err)
	}
	inbounds, _ := tunCfg["inbounds"].([]any)
	if len(inbounds) != 2 {
		t.Fatalf("expected 2 inbounds after tun injection, got %d", len(inbounds))
	}
	outbounds, _ := tunCfg["outbounds"].([]any)
	if len(outbounds) != 2 {
		t.Fatalf("expected initial proxy + direct outbounds in tun config, got %v", outbounds)
	}
}
