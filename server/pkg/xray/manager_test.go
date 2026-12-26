package xray

import (
	"io"
	"net"
	"path/filepath"
	"strconv"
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

func TestPrepareRuntimeConfig(t *testing.T) {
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
	forwards, err := PrepareRuntimeConfig(src, dst, RuntimeOptions{
		EnableTun:   true,
		RoutingMode: "rule",
		APIPort:     18890,
	})
	if err != nil {
		t.Fatalf("PrepareRuntimeConfig: %v", err)
	}
	if len(forwards) != 1 || forwards[0].Listen != "127.0.0.1:18888" {
		t.Fatalf("expected 1 forward for 127.0.0.1:18888, got %+v", forwards)
	}
	if forwards[0].Target == forwards[0].Listen {
		t.Fatalf("expected isolated internal target port, got %+v", forwards[0])
	}

	var tunCfg map[string]any
	if err := utils.ReadJSON(dst, &tunCfg); err != nil {
		t.Fatalf("read tunCfg: %v", err)
	}
	apiCfg, _ := tunCfg["api"].(map[string]any)
	if apiCfg["listen"] != "127.0.0.1:18890" {
		t.Fatalf("expected api.listen 127.0.0.1:18890, got %v", apiCfg)
	}
	inbounds, _ := tunCfg["inbounds"].([]any)
	if len(inbounds) != 2 {
		t.Fatalf("expected 2 inbounds after tun injection, got %d", len(inbounds))
	}
	socksIn, _ := inbounds[0].(map[string]any)
	if got := net.JoinHostPort(socksIn["listen"].(string), strconv.Itoa(utils.PortOf(socksIn["port"]))); got != forwards[0].Target {
		t.Fatalf("expected socks inbound rewritten to %s, got %s", forwards[0].Target, got)
	}
	outbounds, _ := tunCfg["outbounds"].([]any)
	if len(outbounds) != 2 {
		t.Fatalf("expected initial proxy + direct outbounds in tun config, got %v", outbounds)
	}

	// 验证原始用户 config.json 未被修改
	var srcCfg map[string]any
	if err := utils.ReadJSON(src, &srcCfg); err != nil {
		t.Fatalf("read srcCfg: %v", err)
	}
	if _, hasAPI := srcCfg["api"]; hasAPI {
		t.Fatalf("expected source config.json to remain untouched, got api=%v", srcCfg["api"])
	}
}

func TestPortRelayForwardsAndReleases(t *testing.T) {
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen backend: %v", err)
	}
	defer backend.Close()
	go func() {
		for {
			c, err := backend.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	listenPort, err := FreeTCPPort()
	if err != nil {
		t.Fatalf("FreeTCPPort: %v", err)
	}
	listenAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(listenPort))

	relay := NewPortRelay()
	defer relay.Stop()
	if err := relay.Start([]PortForward{{Listen: listenAddr, Target: backend.Addr().String()}}); err != nil {
		t.Fatalf("relay.Start: %v", err)
	}

	conn, err := net.DialTimeout("tcp", listenAddr, time.Second)
	if err != nil {
		t.Fatalf("dial relay: %v", err)
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		_ = conn.Close()
		t.Fatalf("write: %v", err)
	}
	_ = conn.(*net.TCPConn).CloseWrite()
	resp, err := io.ReadAll(conn)
	_ = conn.Close()
	if err != nil || string(resp) != "ping" {
		t.Fatalf("expected echo 'ping', got %q (err=%v)", string(resp), err)
	}

	// 停止后同 UID 应能立即重新绑定原端口
	relay.Stop()
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		t.Fatalf("expected %s immediately re-bindable after Stop: %v", listenAddr, err)
	}
	_ = ln.Close()
}
