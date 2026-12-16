package service

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"v2ray-server/internal/config"
	"v2ray-server/internal/constants"
	"v2ray-server/pkg/proxy"
	"v2ray-server/pkg/types"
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
	// portHandoverWait 覆盖 macOS 跨 UID（root ↔ user）交接时的 2*MSL（30s）TIME_WAIT 窗口；
	// 端口空闲时会立即返回，不增加正常切换耗时。
	portHandoverWait       = 35 * time.Second
	userStartDeadline      = 10 * time.Second
	userStartRetryInterval = 500 * time.Millisecond
)

// TunService 编排 root 与 user 两个 Manager：root 跑 TUN 配置，
// user 在 TUN 关闭或回滚时恢复用户态代理。
type TunService struct {
	root            *xray.Manager
	user            *xray.Manager
	proxy           *proxy.Manager
	cfg             *config.State
	logger          *TaggedLogger
	state           atomic.Int32
	proxyWasEnabled atomic.Bool
	proxyOutbound   func() types.Map
}

func NewTunService(root, user *xray.Manager, proxyMgr *proxy.Manager, cfg *config.State, logSvc *LogService) *TunService {
	return &TunService{
		root:          root,
		user:          user,
		proxy:         proxyMgr,
		cfg:           cfg,
		logger:        logSvc.NewTaggedLogger(constants.TagTun),
		proxyOutbound: func() types.Map { return nil },
	}
}

func (s *TunService) Preflight() xray.TunPreflight {
	return xray.CheckTunPreflight(s.cfg.SystemMeta().Xray.Binary)
}

func (s *TunService) SetProxyOutboundProvider(fn func() types.Map) {
	if fn != nil {
		s.proxyOutbound = fn
	}
}

func (s *TunService) prepareConfig(enableTun bool) (string, error) {
	paths := s.cfg.SystemMeta().Paths
	dst := paths.RuntimeConfigPath
	if enableTun {
		dst = paths.TunConfigPath
	}
	err := xray.PrepareRuntimeConfig(paths.XrayConfigPath, dst, xray.RuntimeOptions{
		EnableTun:    enableTun,
		RoutingMode:  s.cfg.RoutingMode(),
		InitialProxy: s.proxyOutbound(),
	})
	return dst, err
}

func (s *TunService) Enable() error {
	if s.Status() == TunEnabled {
		return nil
	}
	if !s.casState(TunDisabled, TunTransitioning) {
		return ErrTunBusy
	}

	tunConfig, err := s.prepareConfig(true)
	if err != nil {
		return s.enableFailed("注入 TUN 配置失败", err)
	}
	if s.proxy != nil && s.proxy.IsEnabled() {
		if _, err := s.proxy.Toggle(false); err != nil {
			s.logger.Error("开启 TUN 前自动关闭系统代理失败", map[string]any{"error": err.Error()})
		} else {
			s.proxyWasEnabled.Store(true)
			s.logger.Info("开启 TUN 前已自动关闭系统代理", nil)
		}
	}
	if s.user.Running() {
		if err := s.user.Stop(); err != nil {
			return s.enableFailed("停止用户态 xray 失败", err)
		}
	}
	s.waitPortsFree(tunConfig)
	if err := s.root.Start(tunConfig); err != nil {
		return s.enableFailed("启动 root xray 失败", err)
	}

	s.state.Store(int32(TunEnabled))
	s.logger.Info("TUN 模式已开启", nil)
	return nil
}

func (s *TunService) enableFailed(reason string, cause error) error {
	s.logger.Error("开启 TUN 失败", map[string]any{"reason": reason, "error": cause.Error()})
	_ = s.fallbackToUser()
	return fmt.Errorf("%s: %w", reason, cause)
}

func (s *TunService) Disable() error {
	if s.Status() == TunDisabled {
		return nil
	}
	if !s.casState(TunEnabled, TunTransitioning) {
		return ErrTunBusy
	}

	if err := s.root.Stop(); err != nil {
		s.state.Store(int32(TunEnabled)) // root 仍存活，回滚状态
		s.logger.Error("关闭 TUN 失败：root xray 未能停止", map[string]any{"error": err.Error()})
		return fmt.Errorf("stop root xray: %w", err)
	}
	if err := s.fallbackToUser(); err != nil {
		return fmt.Errorf("restart user xray: %w", err)
	}
	s.logger.Info("TUN 模式已关闭", nil)
	return nil
}

func (s *TunService) waitPortsFree(configPath string) {
	if busy := xray.WaitPortsFree(configPath, portHandoverWait); len(busy) > 0 {
		s.logger.Info("部分端口未及时释放，继续启动", map[string]any{"busy": fmt.Sprint(busy)})
	}
}

// fallbackToUser 幂等停 root → 生成带当前活动节点的运行配置 → 等端口释放 → 恢复 user → 恢复系统代理。
// 进入即置 Transitioning，退出（defer）才落到 Disabled，防止并发 Enable 在回退未完成时重入。
func (s *TunService) fallbackToUser() error {
	s.state.Store(int32(TunTransitioning))
	defer s.state.Store(int32(TunDisabled))

	if err := s.root.Stop(); err != nil {
		s.logger.Error("回退停止 root xray 失败", map[string]any{"error": err.Error()})
	}
	userConfig, err := s.prepareConfig(false)
	if err != nil {
		s.logger.Error("生成用户态运行配置失败", map[string]any{"error": err.Error()})
		return err
	}
	s.waitPortsFree(userConfig)

	if err := s.startUserWithRetry(userConfig, userStartDeadline); err != nil {
		s.logger.Error("恢复用户态 xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	if s.proxy != nil && s.proxyWasEnabled.Swap(false) {
		if _, err := s.proxy.Toggle(true); err != nil {
			s.logger.Error("TUN 关闭后自动恢复系统代理失败", map[string]any{"error": err.Error()})
		} else {
			s.logger.Info("TUN 关闭后已自动恢复系统代理", nil)
		}
	}
	return nil
}

func (s *TunService) startUserWithRetry(configPath string, deadline time.Duration) error {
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

func (s *TunService) handleRootCrash() {
	if !s.casState(TunEnabled, TunTransitioning) {
		return
	}
	s.logger.Error("root xray 意外退出，回退用户态模式", nil)
	_ = s.fallbackToUser()
}

func (s *TunService) Shutdown() {
	if err := s.root.Stop(); err != nil {
		s.logger.Error("关闭 TUN root xray 失败", map[string]any{"error": err.Error()})
	}
	s.state.Store(int32(TunDisabled))
}

func (s *TunService) restartRoot() error {
	tunConfig, err := s.prepareConfig(true)
	if err != nil {
		return fmt.Errorf("reinject tun config: %w", err)
	}
	if err := s.root.Restart(tunConfig); err != nil {
		return fmt.Errorf("restart root xray: %w", err)
	}
	s.logger.Info("root xray 已重启", nil)
	return nil
}

func (s *TunService) Status() TunState      { return TunState(s.state.Load()) }
func (s *TunService) IsEnabled() bool       { return s.Status() == TunEnabled }
func (s *TunService) IsTransitioning() bool { return s.Status() == TunTransitioning }
func (s *TunService) casState(old, new TunState) bool {
	return s.state.CompareAndSwap(int32(old), int32(new))
}
