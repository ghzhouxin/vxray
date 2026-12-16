package service

import (
	"errors"
	"fmt"
	"time"

	"v2ray-server/pkg/xray"
)

type TunState int32

const (
	TunDisabled TunState = iota
	TunTransitioning
	TunEnabled
)

func (s TunState) String() string {
	switch s {
	case TunDisabled:
		return "disabled"
	case TunTransitioning:
		return "transitioning"
	case TunEnabled:
		return "enabled"
	default:
		return "unknown"
	}
}

var ErrTunBusy = errors.New("tun mode is transitioning, please wait")

const (
	// tunHandoverWait 覆盖 macOS 跨 UID（root ↔ user）交接时的 2*MSL（30s）TIME_WAIT 窗口；
	// 端口空闲时会立即返回，不增加正常切换耗时。
	tunHandoverWait        = 35 * time.Second
	userStartDeadline      = 10 * time.Second
	userStartRetryInterval = 500 * time.Millisecond
)

func (s *XrayService) TunStatus() TunState    { return TunState(s.tunState.Load()) }
func (s *XrayService) TunEnabled() bool       { return s.TunStatus() == TunEnabled }
func (s *XrayService) TunTransitioning() bool { return s.TunStatus() == TunTransitioning }
func (s *XrayService) TunPreflight() xray.TunPreflight {
	return xray.CheckTunPreflight(s.cfg.SystemMeta().Xray.Binary)
}

func (s *XrayService) casTunState(old, new TunState) bool {
	return s.tunState.CompareAndSwap(int32(old), int32(new))
}

func (s *XrayService) EnableTun() error {
	if s.TunEnabled() {
		return nil
	}
	if !s.casTunState(TunDisabled, TunTransitioning) {
		return ErrTunBusy
	}

	tunConfig, err := s.prepareConfig(true)
	if err != nil {
		return s.enableTunFailed("注入 TUN 配置失败", err)
	}
	if s.proxy != nil && s.proxy.IsEnabled() {
		if _, err := s.proxy.Toggle(false); err != nil {
			s.tunLog.Error("开启 TUN 前自动关闭系统代理失败", map[string]any{"error": err.Error()})
		} else {
			s.proxyWasEnabled.Store(true)
			s.tunLog.Info("开启 TUN 前已自动关闭系统代理", nil)
		}
	}
	if s.user.Running() {
		if err := s.user.Stop(); err != nil {
			return s.enableTunFailed("停止用户态 xray 失败", err)
		}
	}
	if err := s.startProcess(s.root, tunConfig, tunHandoverWait); err != nil {
		return s.enableTunFailed("启动 root xray 失败", err)
	}

	s.tunState.Store(int32(TunEnabled))
	s.tunLog.Info("TUN 模式已开启", nil)
	return nil
}

func (s *XrayService) enableTunFailed(reason string, cause error) error {
	s.tunLog.Error("开启 TUN 失败", map[string]any{"reason": reason, "error": cause.Error()})
	_ = s.fallbackToUser()
	return fmt.Errorf("%s: %w", reason, cause)
}

func (s *XrayService) DisableTun() error {
	if s.TunStatus() == TunDisabled {
		return nil
	}
	if !s.casTunState(TunEnabled, TunTransitioning) {
		return ErrTunBusy
	}

	if err := s.root.Stop(); err != nil {
		s.tunState.Store(int32(TunEnabled)) // root 仍存活，回滚状态
		s.tunLog.Error("关闭 TUN 失败：root xray 未能停止", map[string]any{"error": err.Error()})
		return fmt.Errorf("stop root xray: %w", err)
	}
	if err := s.fallbackToUser(); err != nil {
		return fmt.Errorf("restart user xray: %w", err)
	}
	s.tunLog.Info("TUN 模式已关闭", nil)
	return nil
}

// fallbackToUser 幂等停 root → 生成带当前活动节点的运行配置 → 等端口释放 → 恢复 user → 恢复系统代理。
// 进入即置 Transitioning，退出（defer）才落到 Disabled，防止并发 EnableTun 在回退未完成时重入。
func (s *XrayService) fallbackToUser() error {
	s.tunState.Store(int32(TunTransitioning))
	defer s.tunState.Store(int32(TunDisabled))

	if err := s.root.Stop(); err != nil {
		s.tunLog.Error("回退停止 root xray 失败", map[string]any{"error": err.Error()})
	}
	userConfig, err := s.prepareConfig(false)
	if err != nil {
		s.tunLog.Error("生成用户态运行配置失败", map[string]any{"error": err.Error()})
		return err
	}
	s.waitPortsFree(userConfig, tunHandoverWait)

	if err := s.startUserWithRetry(userConfig, userStartDeadline); err != nil {
		s.tunLog.Error("恢复用户态 xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	if s.proxy != nil && s.proxyWasEnabled.Swap(false) {
		if _, err := s.proxy.Toggle(true); err != nil {
			s.tunLog.Error("TUN 关闭后自动恢复系统代理失败", map[string]any{"error": err.Error()})
		} else {
			s.tunLog.Info("TUN 关闭后已自动恢复系统代理", nil)
		}
	}
	return nil
}

func (s *XrayService) startUserWithRetry(configPath string, deadline time.Duration) error {
	end := time.Now().Add(deadline)
	for {
		if s.user.Running() {
			return nil
		}
		err := s.user.Start(configPath)
		if err == nil || s.user.Running() {
			return nil
		}
		if time.Now().Add(userStartRetryInterval).After(end) {
			return err
		}
		time.Sleep(userStartRetryInterval)
	}
}

func (s *XrayService) handleRootCrash() {
	if !s.casTunState(TunEnabled, TunTransitioning) {
		return
	}
	s.tunLog.Error("root xray 意外退出，回退用户态模式", nil)
	_ = s.fallbackToUser()
}

func (s *XrayService) shutdownTun() {
	if s.root == nil {
		return
	}
	if err := s.root.Stop(); err != nil {
		s.tunLog.Error("关闭 TUN root xray 失败", map[string]any{"error": err.Error()})
	}
	s.tunState.Store(int32(TunDisabled))
}

func (s *XrayService) restartRoot() error {
	tunConfig, err := s.prepareConfig(true)
	if err != nil {
		return fmt.Errorf("reinject tun config: %w", err)
	}
	if err := s.root.Stop(); err != nil {
		return fmt.Errorf("stop root xray: %w", err)
	}
	if err := s.startProcess(s.root, tunConfig, tunHandoverWait); err != nil {
		return fmt.Errorf("start root xray: %w", err)
	}
	s.tunLog.Info("root xray 已重启", nil)
	return nil
}
