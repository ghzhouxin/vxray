package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"v2ray-server/internal/config"
	"v2ray-server/internal/database"
	"v2ray-server/internal/repository"
	"v2ray-server/pkg/xray"
)

func newTestXrayEnv(t *testing.T, userBinary string) (*XrayService, func()) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("VXRAY_HOME", home)
	t.Setenv("VXRAY_XRAY_BINARY", userBinary)
	t.Setenv("VXRAY_XRAY_API_PORT", "28890")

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

	xraySvc := NewXrayService(repository.NewNodeRepository(db), cfg, logSvc, userMgr, rootMgr, nil)

	cleanup := func() {
		_ = xraySvc.Close()
		logSvc.Close()
		_ = database.Close(db)
	}
	return xraySvc, cleanup
}

func TestFallbackToUserRestoresUserXray(t *testing.T) {
	fakeBin := filepath.Join(t.TempDir(), "fake-xray")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0755); err != nil {
		t.Fatalf("write fake xray: %v", err)
	}
	xraySvc, cleanup := newTestXrayEnv(t, fakeBin)
	defer cleanup()

	xraySvc.opMu.Lock()
	err := xraySvc.fallbackToUserLocked()
	xraySvc.opMu.Unlock()
	if err != nil {
		t.Fatalf("fallbackToUserLocked failed: %v", err)
	}
	if !xraySvc.Status() {
		t.Fatalf("expected user xray running after fallback")
	}
	if xraySvc.TunStatus() != TunDisabled {
		t.Fatalf("expected TunDisabled after fallback, got %s", xraySvc.TunStatus())
	}
}

func TestXrayServiceGuardsTunTransitioning(t *testing.T) {
	xraySvc, cleanup := newTestXrayEnv(t, "/bin/sleep")
	defer cleanup()

	xraySvc.tunState.Store(int32(TunTransitioning))
	if err := xraySvc.Start(); !errors.Is(err, ErrTunBusy) {
		t.Fatalf("expected ErrTunBusy during TunTransitioning Start, got %v", err)
	}
	if err := xraySvc.Restart(); !errors.Is(err, ErrTunBusy) {
		t.Fatalf("expected ErrTunBusy during TunTransitioning Restart, got %v", err)
	}
}
