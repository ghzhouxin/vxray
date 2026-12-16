package service

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"v2ray-server/internal/config"
	"v2ray-server/internal/database"
	"v2ray-server/internal/repository"
	"v2ray-server/pkg/types"
	"v2ray-server/pkg/xray"
)

func newTestTunEnv(t *testing.T, userBinary string) (*TunService, *XrayService, func()) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("VXRAY_HOME", home)
	t.Setenv("VXRAY_XRAY_BINARY", userBinary)

	dbPath := filepath.Join(home, "data", "vxray.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		t.Fatalf("mkdir db: %v", err)
	}
	db, err := database.Init(dbPath)
	if err != nil {
		t.Fatalf("db init: %v", err)
	}

	cfg, err := config.Load(repository.NewSettingRepository(db))
	if err != nil {
		_ = database.Close(db)
		t.Fatalf("config load: %v", err)
	}

	// 测试配置不含 socks inbound，使 awaitStartup 在假二进制存活时直接通过
	if err := cfg.WriteXrayConfig(map[string]any{"inbounds": []any{}, "outbounds": []any{}}); err != nil {
		_ = database.Close(db)
		t.Fatalf("write xray config: %v", err)
	}

	logSvc := NewLogService(db)
	userMgr := xray.NewManager(xray.Options{Binary: userBinary})
	rootMgr := xray.NewManager(xray.Options{Binary: userBinary, AsRoot: true})

	tunSvc := NewTunService(rootMgr, userMgr, nil, cfg, logSvc)
	xraySvc := NewXrayService(repository.NewNodeRepository(db), cfg, logSvc, userMgr, tunSvc)

	cleanup := func() {
		_ = userMgr.Stop()
		logSvc.Close()
		_ = database.Close(db)
	}
	return tunSvc, xraySvc, cleanup
}

func TestFallbackToUserInvokesUserStartedCallback(t *testing.T) {
	// 包一层脚本忽略 "run -c ..." 参数并长驻，充当测试用 user xray
	fakeBin := filepath.Join(t.TempDir(), "fake-xray")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0755); err != nil {
		t.Fatalf("write fake xray: %v", err)
	}
	tunSvc, _, cleanup := newTestTunEnv(t, fakeBin)
	defer cleanup()

	var called atomic.Int32
	tunSvc.SetProxyOutboundProvider(func() types.Map {
		called.Add(1)
		return types.Map{"protocol": "blackhole"}
	})

	if err := tunSvc.fallbackToUser(); err != nil {
		t.Fatalf("fallbackToUser failed: %v", err)
	}
	if called.Load() != 1 {
		t.Fatalf("expected proxyOutbound called once, got %d", called.Load())
	}
	if tunSvc.Status() != TunDisabled {
		t.Fatalf("expected TunDisabled after fallback, got %s", tunSvc.Status())
	}
}

func TestXrayServiceGuardsTunTransitioning(t *testing.T) {
	tunSvc, xraySvc, cleanup := newTestTunEnv(t, "/bin/sleep")
	defer cleanup()

	tunSvc.state.Store(int32(TunTransitioning))
	if err := xraySvc.Start(); !errors.Is(err, ErrTunBusy) {
		t.Fatalf("expected ErrTunBusy during TunTransitioning Start, got %v", err)
	}
	if err := xraySvc.Restart(); !errors.Is(err, ErrTunBusy) {
		t.Fatalf("expected ErrTunBusy during TunTransitioning Restart, got %v", err)
	}
}
