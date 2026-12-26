package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"v2ray-server/internal/config"
	"v2ray-server/internal/constants"
	"v2ray-server/internal/model"
	"v2ray-server/internal/repository"
	"v2ray-server/pkg/proxy"
	"v2ray-server/pkg/types"
	"v2ray-server/pkg/xray"

	"gorm.io/gorm"
)

// XrayService 统一管理 user/root 两个 xray 进程实例、TUN 模式切换、配置生成与 gRPC 热更新。
// opMu 串行化全部生命周期操作（Start/Stop/Restart/EnableTun/DisableTun/崩溃恢复）。
type XrayService struct {
	opMu            sync.Mutex
	user            *xray.Manager
	root            *xray.Manager
	api             *xray.APIClient
	relay           *xray.PortRelay
	proxy           *proxy.Manager
	nodeRepo        *repository.NodeRepository
	cfg             *config.State
	logger          *TaggedLogger
	tunLog          *TaggedLogger
	version         string
	tunState        atomic.Int32
	proxyWasEnabled atomic.Bool
	lastCrashAt     time.Time // 受 opMu 保护
	activeMu        sync.RWMutex
	activeLoaded    bool
	activeNode      *model.Node
}

const (
	crashRestartWindow = 60 * time.Second
	userPortWait       = 5 * time.Second
)

func NewXrayService(
	nodeRepo *repository.NodeRepository,
	cfg *config.State,
	logSvc *LogService,
	userMgr *xray.Manager,
	rootMgr *xray.Manager,
	proxyMgr *proxy.Manager,
) *XrayService {
	meta := cfg.SystemMeta().Xray
	return &XrayService{
		user:     userMgr,
		root:     rootMgr,
		api:      xray.NewAPIClient(meta.APIPort),
		relay:    xray.NewPortRelay(),
		proxy:    proxyMgr,
		nodeRepo: nodeRepo,
		cfg:      cfg,
		logger:   logSvc.NewTaggedLogger(constants.TagXray),
		tunLog:   logSvc.NewTaggedLogger(constants.TagTun),
		version:  xray.XrayVersion(meta.Binary),
	}
}

func (s *XrayService) Version() string     { return s.version }
func (s *XrayService) RoutingMode() string { return s.cfg.RoutingMode() }
func (s *XrayService) apiPort() int        { return s.cfg.SystemMeta().Xray.APIPort }

func (s *XrayService) Close() error {
	s.api.Close()
	return s.Stop()
}

// lockOp 获取生命周期互斥锁；若当前处于 TUN 过渡期则立即返回 ErrTunBusy，不阻塞调用方。
func (s *XrayService) lockOp() error {
	if s.TunTransitioning() {
		return ErrTunBusy
	}
	if !s.opMu.TryLock() {
		if s.TunTransitioning() {
			return ErrTunBusy
		}
		s.opMu.Lock()
		if s.TunTransitioning() {
			s.opMu.Unlock()
			return ErrTunBusy
		}
	}
	return nil
}

func (s *XrayService) SetRoutingMode(mode string) error {
	if err := s.cfg.SetRoutingMode(mode); err != nil {
		return err
	}
	s.logger.Info("切换路由模式", map[string]any{"mode": mode})
	if !s.Status() {
		return nil
	}
	return s.Restart()
}

func outboundFor(node *model.Node) types.Map {
	if node != nil {
		return xray.BuildOutbound(node.ToParsed())
	}
	return xray.BlockOutbound()
}

// applyOutbound 把 node 的出站热下发给运行中的 xray；node 为 nil 时下发阻断出站。
func (s *XrayService) applyOutbound(node *model.Node) error {
	return s.api.ApplyProxy(outboundFor(node))
}

// prepareConfig 统一生成用户态或 TUN 态运行时配置（不修改用户原始 config.json）。
// TUN 模式下分配独立 API 端口与内部 inbound 端口，避免与用户态 xray 跨 UID 争抢端口。
func (s *XrayService) prepareConfig(enableTun bool) (string, int, []xray.PortForward, error) {
	paths := s.cfg.SystemMeta().Paths
	dst := paths.RuntimeConfigPath
	apiPort := s.apiPort()
	if enableTun {
		dst = paths.TunConfigPath
		p, err := xray.FreeTCPPort()
		if err != nil {
			return "", 0, nil, err
		}
		apiPort = p
	}
	forwards, err := xray.PrepareRuntimeConfig(paths.XrayConfigPath, dst, xray.RuntimeOptions{
		EnableTun:    enableTun,
		RoutingMode:  s.cfg.RoutingMode(),
		APIPort:      apiPort,
		InitialProxy: outboundFor(s.GetActiveNode()),
	})
	return dst, apiPort, forwards, err
}

func (s *XrayService) waitPortsFree(configPath string, timeout time.Duration) {
	if busy := xray.WaitPortsFree(configPath, timeout); len(busy) > 0 {
		s.logger.Info("部分端口未及时释放，继续启动", map[string]any{"busy": fmt.Sprint(busy)})
	}
}

// launchLocked 统一启动入口（须持有 opMu）：生成运行时配置 → 等待端口释放 → 启动对应 Manager。
func (s *XrayService) launchLocked(tun bool, portWait time.Duration, retry bool) error {
	configPath, apiPort, forwards, err := s.prepareConfig(tun)
	if err != nil {
		return fmt.Errorf("prepare runtime config: %w", err)
	}
	s.waitPortsFree(configPath, portWait)

	mgr := s.user
	if tun {
		mgr = s.root
	}
	if retry {
		err = startManagerWithRetry(mgr, configPath, userStartDeadline)
	} else {
		err = mgr.Start(configPath)
	}
	if err != nil {
		return err
	}
	if tun {
		if err := s.relay.Start(forwards); err != nil {
			_ = s.root.Stop()
			return fmt.Errorf("start tun port relay: %w", err)
		}
	}
	s.api.SetPort(apiPort)
	return nil
}

func startManagerWithRetry(mgr *xray.Manager, configPath string, deadline time.Duration) error {
	end := time.Now().Add(deadline)
	for {
		if mgr.Running() {
			return nil
		}
		err := mgr.Start(configPath)
		if err == nil || mgr.Running() {
			return nil
		}
		if time.Now().Add(userStartRetryInterval).After(end) {
			return err
		}
		time.Sleep(userStartRetryInterval)
	}
}

func (s *XrayService) Start() error {
	if err := s.lockOp(); err != nil {
		return err
	}
	defer s.opMu.Unlock()

	if s.TunEnabled() {
		return nil
	}
	s.logger.Info("启动 Xray", nil)
	if err := s.launchLocked(false, userPortWait, false); err != nil {
		s.logger.Error("启动 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

// handleCrash 由 user Manager 崩溃回调触发：
// 60s 窗口内首次崩溃自动重启一次，再崩只记日志（防循环）；TUN 模式或切换期间不介入。
func (s *XrayService) handleCrash() {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if s.TunEnabled() || s.TunTransitioning() || s.user.Running() {
		s.logger.Error("用户态 xray 意外退出（TUN 模式或已恢复，不自动重启）", nil)
		return
	}
	if time.Since(s.lastCrashAt) < crashRestartWindow {
		s.logger.Error("用户态 xray 意外退出（窗口期内多次崩溃，放弃自动重启）", nil)
		return
	}
	s.lastCrashAt = time.Now()

	s.logger.Error("用户态 xray 意外退出，自动重启", nil)
	if err := s.launchLocked(false, userPortWait, false); err != nil {
		s.logger.Error("自动重启用户态 xray 失败", map[string]any{"error": err.Error()})
	}
}

func (s *XrayService) Stop() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.relay.Stop()
	if s.TunEnabled() || (s.root != nil && s.root.Running()) {
		s.shutdownTunLocked() // 停 root 即可，无需先恢复 user 再停
	}
	s.logger.Info("停止 Xray", nil)
	if err := s.user.Stop(); err != nil {
		s.logger.Error("停止 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

func (s *XrayService) Restart() error {
	if err := s.lockOp(); err != nil {
		return err
	}
	defer s.opMu.Unlock()

	if s.TunEnabled() {
		s.logger.Info("重启 root xray", nil)
		if err := s.restartRootLocked(); err != nil {
			s.logger.Error("重启 root xray 失败", map[string]any{"error": err.Error()})
			return err
		}
		return nil
	}
	s.logger.Info("重启 Xray", nil)
	if err := s.user.Stop(); err != nil {
		s.logger.Error("停止 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	if err := s.launchLocked(false, userPortWait, false); err != nil {
		s.logger.Error("重启 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

func (s *XrayService) Status() bool {
	return (s.user != nil && s.user.Running()) || (s.root != nil && s.root.Running())
}

func (s *XrayService) GetConfig() (string, error) { return s.cfg.XrayConfigContent() }

func (s *XrayService) GetDefaultConfig() (string, error) {
	return s.cfg.DefaultXrayConfigContent()
}

func (s *XrayService) SaveConfig(content string) error {
	s.logger.Info("保存 Xray 配置", nil)
	var cfg map[string]any
	if err := json.Unmarshal([]byte(content), &cfg); err != nil {
		return fmt.Errorf("unmarshal xray config: %w", err)
	}
	if err := s.cfg.WriteXrayConfig(cfg); err != nil {
		s.logger.Error("保存 Xray 配置失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

func (s *XrayService) InvalidateActiveNodeCache() {
	s.activeMu.Lock()
	s.activeLoaded = false
	s.activeNode = nil
	s.activeMu.Unlock()
}

func (s *XrayService) GetActiveNode() *model.Node {
	nodeID := s.cfg.ActiveNodeID()
	if nodeID == 0 {
		return nil
	}
	s.activeMu.RLock()
	if s.activeLoaded && (s.activeNode == nil || s.activeNode.ID == nodeID) {
		node := s.activeNode
		s.activeMu.RUnlock()
		return node
	}
	s.activeMu.RUnlock()

	node, err := s.nodeRepo.FindByID(nodeID)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			s.logger.Error("获取活动节点失败", map[string]any{"node_id": nodeID, "error": err.Error()})
			return nil
		}
		node = nil
	}
	s.activeMu.Lock()
	s.activeNode = node
	s.activeLoaded = true
	s.activeMu.Unlock()
	return node
}

func (s *XrayService) SetActiveNode(id uint) error {
	node, err := s.nodeRepo.FindByID(id)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			s.logger.Error("查询活动节点失败", map[string]any{"node_id": id, "error": err.Error()})
			return err
		}
		s.logger.Error("活动节点不存在", map[string]any{"node_id": id})
		return fmt.Errorf("active node %d not found: %w", id, err)
	}
	if err := s.cfg.SetActiveNodeID(id); err != nil {
		s.logger.Error("持久化活动节点失败", map[string]any{"node_id": id, "error": err.Error()})
	}
	s.activeMu.Lock()
	s.activeNode = node
	s.activeLoaded = true
	s.activeMu.Unlock()

	// xray 未运行（user/root 均未起）时仅持久化，启动时写入运行配置生效。
	if !s.Status() {
		s.logger.Info("活动节点已切换（将在 xray 启动时生效）", map[string]any{"node_id": id, "node_name": node.Name})
		return nil
	}
	if err := s.applyOutbound(node); err != nil {
		s.logger.Error("切换活动节点失败", map[string]any{"node_id": id, "error": err.Error()})
		return err
	}
	s.logger.Info("活动节点已切换", map[string]any{
		"node_id":   id,
		"node_name": node.Name,
		"protocol":  node.Protocol,
	})
	return nil
}

func (s *XrayService) XrayPorts() (*config.XrayPorts, error) {
	return s.cfg.XrayPorts()
}
