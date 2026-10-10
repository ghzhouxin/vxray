package service

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"v2ray-server/internal/config"
	"v2ray-server/internal/constants"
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
	userStartAttempts      = 10
	userStartRetryInterval = 400 * time.Millisecond
)

// TunService 编排 root 与 user 两个 Manager：root 跑 TUN 配置，
// user 在 TUN 关闭或回滚时恢复用户态代理。
type TunService struct {
	root          *xray.Manager
	user          *xray.Manager
	cfg           *config.State
	logger        *TaggedLogger
	state         atomic.Int32
	onRootStarted func() // root xray 启动/重启成功后的回调（下发活动节点出站）
}

func NewTunService(root, user *xray.Manager, cfg *config.State, logSvc *LogService) *TunService {
	return &TunService{
		root:          root,
		user:          user,
		cfg:           cfg,
		logger:        logSvc.NewTaggedLogger(constants.TagTun),
		onRootStarted: func() {}, // 默认空实现：调用点无需判空
	}
}

func (s *TunService) SetRootStartedCallback(cb func()) { s.onRootStarted = cb }

func (s *TunService) Enable() error {
	if s.Status() == TunEnabled {
		return nil
	}
	if !s.casState(TunDisabled, TunTransitioning) {
		return ErrTunBusy
	}

	paths := s.cfg.SystemMeta().Paths
	if err := xray.InjectTunInbound(paths.XrayConfigPath, paths.TunConfigPath); err != nil {
		return s.enableFailed("注入 TUN 配置失败", err)
	}
	if s.user.Running() {
		if err := s.user.Stop(); err != nil {
			return s.enableFailed("停止用户态 xray 失败", err)
		}
	}
	if err := s.root.Start(paths.TunConfigPath); err != nil {
		return s.enableFailed("启动 root xray 失败", err)
	}

	s.state.Store(int32(TunEnabled))
	s.onRootStarted()
	s.logger.Info("TUN 模式已开启", nil)
	return nil
}

// enableFailed 开启失败回滚：恢复用户态代理（fallbackToUser 负责把状态落到 Disabled）。
func (s *TunService) enableFailed(reason string, cause error) error {
	s.logger.Error("开启 TUN 失败", map[string]any{"reason": reason, "error": cause.Error()})
	s.fallbackToUser()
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
		return fmt.Errorf("stop root xray: %w", err)
	}
	// 状态保持 Transitioning 直到用户态代理真正恢复：fallbackToUser 负责落到 Disabled。
	if err := s.fallbackToUser(); err != nil {
		return fmt.Errorf("restart user xray: %w", err)
	}
	s.logger.Info("TUN 模式已关闭", nil)
	return nil
}

// waitSocksFree 等待 socks 端口释放再恢复 user xray，避免端口被垂死 root 进程
// 短暂持有导致 user xray bind 失败。
func (s *TunService) waitSocksFree() {
	ports, err := s.cfg.XrayPorts()
	if err != nil || ports.SOCKSPort == 0 {
		return
	}
	if !xray.WaitPortClosed(ports.SOCKSPort, 3*time.Second) {
		s.logger.Info("socks 端口未及时释放，继续恢复用户态 xray", nil)
	}
}

// fallbackToUser 从 root 模式回退到用户态：幂等停 root → 等端口释放 → 恢复 user。
// 供 Enable 失败回滚、Disable、root 崩溃回退三处复用。
//
// 本函数独占整段状态转换：进入即置 Transitioning，退出（defer）才落到 Disabled。
// 若调用方提前置 Disabled，并发 Enable 会在回退尚未结束时抢到 Disabled→Transitioning，
// 两条转换重叠——状态机正是为避免这件事而存在。
func (s *TunService) fallbackToUser() error {
	s.state.Store(int32(TunTransitioning))
	defer s.state.Store(int32(TunDisabled))
	if s.root.Running() {
		if err := s.root.Stop(); err != nil {
			s.logger.Error("回退停止 root xray 失败", map[string]any{"error": err.Error()})
		}
	}
	s.waitSocksFree()
	if s.user.Running() {
		return nil
	}
	// 垂死 root 进程交还 socks 端口存在时间窗口，此时启动会因 EADDRINUSE 立即退出。
	// 退避重试吸收这段窗口，避免把一次瞬时端口冲突上报成「TUN 关闭失败」并把用户
	// 置于无代理状态。
	configPath := s.cfg.SystemMeta().Paths.XrayConfigPath
	var err error
	for attempt := 0; attempt < userStartAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(userStartRetryInterval)
		}
		if err = s.user.Start(configPath); err == nil {
			return nil
		}
	}
	s.logger.Error("恢复用户态 xray 失败", map[string]any{"error": err.Error(), "attempts": userStartAttempts})
	return err
}

// handleRootCrash root Manager 崩溃回调：清状态并恢复用户态代理。
func (s *TunService) handleRootCrash() {
	if !s.casState(TunEnabled, TunTransitioning) {
		return
	}
	s.logger.Error("root xray 意外退出，回退用户态模式", nil)
	s.fallbackToUser()
}

func (s *TunService) Shutdown() {
	// 无条件尝试停止 root：Enable 进行中应用退出时也要卸载 root 副作用
	if err := s.root.Stop(); err != nil {
		s.logger.Error("关闭 TUN root xray 失败", map[string]any{"error": err.Error()})
	}
	s.state.Store(int32(TunDisabled))
}

// restartRoot 重新注入 TUN 配置并重启 root xray（仅用于显式重启），启动成功后回调用以重下发活动节点。
func (s *TunService) restartRoot() error {
	paths := s.cfg.SystemMeta().Paths
	if err := xray.InjectTunInbound(paths.XrayConfigPath, paths.TunConfigPath); err != nil {
		return fmt.Errorf("reinject tun config: %w", err)
	}
	if err := s.root.Restart(paths.TunConfigPath); err != nil {
		return fmt.Errorf("restart root xray: %w", err)
	}
	s.onRootStarted()
	s.logger.Info("root xray 已重启", nil)
	return nil
}

func (s *TunService) Status() TunState {
	return TunState(s.state.Load())
}

func (s *TunService) IsEnabled() bool {
	return s.Status() == TunEnabled
}

func (s *TunService) casState(old, new TunState) bool {
	return s.state.CompareAndSwap(int32(old), int32(new))
}
