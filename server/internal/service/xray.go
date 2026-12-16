package service

import (
	"context"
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
	"v2ray-server/pkg/speedtest"
	"v2ray-server/pkg/types"
	"v2ray-server/pkg/xray"

	"gorm.io/gorm"
)

type TrafficSnapshot struct {
	UpSpeed   int64 `json:"up_speed"`
	DownSpeed int64 `json:"down_speed"`
	UpTotal   int64 `json:"up_total"`
	DownTotal int64 `json:"down_total"`
}

// XrayService 统一管理 user/root 两个 xray 进程实例、TUN 模式切换、gRPC 热更新、
// 实时流量统计以及网站测速/自动优选。
type XrayService struct {
	parentCtx       context.Context
	user            *xray.Manager
	root            *xray.Manager
	api             *xray.APIClient
	proxy           *proxy.Manager
	nodeRepo        *repository.NodeRepository
	cfg             *config.State
	logger          *TaggedLogger
	tunLog          *TaggedLogger
	speedTest       *speedtest.SpeedTest
	version         string
	tunState        atomic.Int32
	proxyWasEnabled atomic.Bool
	crashMu         sync.Mutex
	lastCrashAt     time.Time
	websiteSlot     TaskSlot
	trafficMu       sync.Mutex
	traffic         TrafficSnapshot
	lastTrafficAt   time.Time
}

const (
	crashRestartWindow = 60 * time.Second
	userPortWait       = 5 * time.Second
)

func NewXrayService(
	parentCtx context.Context,
	nodeRepo *repository.NodeRepository,
	cfg *config.State,
	logSvc *LogService,
	userMgr *xray.Manager,
	rootMgr *xray.Manager,
	proxyMgr *proxy.Manager,
) *XrayService {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	meta := cfg.SystemMeta().Xray
	return &XrayService{
		parentCtx: parentCtx,
		user:      userMgr,
		root:      rootMgr,
		api:       xray.NewAPIClient(meta.APIPort),
		proxy:     proxyMgr,
		nodeRepo:  nodeRepo,
		cfg:       cfg,
		logger:    logSvc.NewTaggedLogger(constants.TagXray),
		tunLog:    logSvc.NewTaggedLogger(constants.TagTun),
		speedTest: speedtest.New(cfg),
		version:   xray.XrayVersion(meta.Binary),
	}
}

func (s *XrayService) Version() string     { return s.version }
func (s *XrayService) RoutingMode() string { return s.cfg.RoutingMode() }
func (s *XrayService) apiPort() int        { return s.cfg.SystemMeta().Xray.APIPort }

func (s *XrayService) Close() error {
	s.api.Close()
	return s.Stop()
}

// SampleTraffic 采集一次出站流量并计算实时速率；800ms 内重复调用直接返回缓存，避免多端并发把计数器清零。
func (s *XrayService) SampleTraffic() TrafficSnapshot {
	s.trafficMu.Lock()
	defer s.trafficMu.Unlock()

	if !s.Status() {
		s.traffic.UpSpeed = 0
		s.traffic.DownSpeed = 0
		s.lastTrafficAt = time.Time{}
		return s.traffic
	}

	now := time.Now()
	if !s.lastTrafficAt.IsZero() && now.Sub(s.lastTrafficAt) < 800*time.Millisecond {
		return s.traffic
	}

	delta, err := s.api.QueryTraffic(true)
	if err != nil {
		s.traffic.UpSpeed = 0
		s.traffic.DownSpeed = 0
		return s.traffic
	}

	elapsed := 1.0
	if !s.lastTrafficAt.IsZero() {
		if sec := now.Sub(s.lastTrafficAt).Seconds(); sec > 0.1 {
			elapsed = sec
		}
	}
	s.lastTrafficAt = now
	s.traffic.UpSpeed = int64(float64(delta.Uplink) / elapsed)
	s.traffic.DownSpeed = int64(float64(delta.Downlink) / elapsed)
	s.traffic.UpTotal += delta.Uplink
	s.traffic.DownTotal += delta.Downlink
	return s.traffic
}

func (s *XrayService) Traffic() TrafficSnapshot {
	s.trafficMu.Lock()
	defer s.trafficMu.Unlock()
	return s.traffic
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

// ActiveOutbound 返回当前活动节点的出站配置；无活动节点时返回 blackhole 兜底。
func (s *XrayService) ActiveOutbound() types.Map {
	if node := s.GetActiveNode(); node != nil {
		return xray.BuildOutbound(nodeToParsed(node))
	}
	return types.Map{"protocol": "blackhole"}
}

// applyOutbound 把 node 的出站热下发给运行中的 xray；node 为 nil 时下发 blackhole 兜底。
func (s *XrayService) applyOutbound(node *model.Node) error {
	outbound := types.Map{"protocol": "blackhole"}
	if node != nil {
		outbound = xray.BuildOutbound(nodeToParsed(node))
	}
	return s.api.ApplyProxy(outbound)
}

// prepareConfig 统一生成用户态或 TUN 态运行时配置（不修改用户原始 config.json）。
func (s *XrayService) prepareConfig(enableTun bool) (string, error) {
	paths := s.cfg.SystemMeta().Paths
	dst := paths.RuntimeConfigPath
	if enableTun {
		dst = paths.TunConfigPath
	}
	err := xray.PrepareRuntimeConfig(paths.XrayConfigPath, dst, xray.RuntimeOptions{
		EnableTun:    enableTun,
		RoutingMode:  s.cfg.RoutingMode(),
		InitialProxy: s.ActiveOutbound(),
	})
	return dst, err
}

func (s *XrayService) waitPortsFree(configPath string, timeout time.Duration) {
	if busy := xray.WaitPortsFree(configPath, timeout); len(busy) > 0 {
		s.logger.Info("部分端口未及时释放，继续启动", map[string]any{"busy": fmt.Sprint(busy)})
	}
}

func (s *XrayService) startProcess(mgr *xray.Manager, configPath string, wait time.Duration) error {
	s.waitPortsFree(configPath, wait)
	return mgr.Start(configPath)
}

func (s *XrayService) Start() error {
	if s.TunTransitioning() {
		return ErrTunBusy
	}
	if s.TunEnabled() {
		return nil
	}
	s.logger.Info("启动 Xray", nil)
	configPath, err := s.prepareConfig(false)
	if err != nil {
		s.logger.Error("生成 Xray 运行配置失败", map[string]any{"error": err.Error()})
		return err
	}
	if err := s.startProcess(s.user, configPath, userPortWait); err != nil {
		s.logger.Error("启动 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

// handleCrash 由 user Manager 崩溃回调触发：
// 60s 窗口内首次崩溃自动重启一次，再崩只记日志（防循环）；TUN 模式或过渡期间不介入。
func (s *XrayService) handleCrash() {
	if s.TunEnabled() || s.TunTransitioning() {
		s.logger.Error("用户态 xray 意外退出（TUN 模式或切换中，不自动重启）", nil)
		return
	}
	s.crashMu.Lock()
	if time.Since(s.lastCrashAt) < crashRestartWindow {
		s.crashMu.Unlock()
		s.logger.Error("用户态 xray 意外退出（窗口期内多次崩溃，放弃自动重启）", nil)
		return
	}
	s.lastCrashAt = time.Now()
	s.crashMu.Unlock()

	s.logger.Error("用户态 xray 意外退出，自动重启", nil)
	if err := s.Start(); err != nil {
		s.logger.Error("自动重启用户态 xray 失败", map[string]any{"error": err.Error()})
	}
}

func (s *XrayService) Stop() error {
	if s.TunEnabled() || s.TunTransitioning() {
		s.shutdownTun() // 停 root 即可，无需先恢复 user 再停
	}
	s.logger.Info("停止 Xray", nil)
	if err := s.user.Stop(); err != nil {
		s.logger.Error("停止 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

func (s *XrayService) Restart() error {
	if s.TunTransitioning() {
		return ErrTunBusy
	}
	if s.TunEnabled() {
		s.logger.Info("重启 root xray", nil)
		if err := s.restartRoot(); err != nil {
			s.logger.Error("重启 root xray 失败", map[string]any{"error": err.Error()})
			return err
		}
		return nil
	}
	s.logger.Info("重启 Xray", nil)
	configPath, err := s.prepareConfig(false)
	if err != nil {
		s.logger.Error("生成 Xray 运行配置失败", map[string]any{"error": err.Error()})
		return err
	}
	if err := s.user.Stop(); err != nil {
		s.logger.Error("停止 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	if err := s.startProcess(s.user, configPath, userPortWait); err != nil {
		s.logger.Error("重启 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

func (s *XrayService) Status() bool {
	return s.user.Running() || s.TunEnabled()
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
	// 用户可能删掉 api 块或写回静态 proxy 出站——这两个不变量由注入保证；保存后立即重建，
	// 否则 gRPC 热切换会失效（切节点报错、下发活动节点出站失败）且难排查。
	if err := xray.InjectAPIConfig(s.cfg.SystemMeta().Paths.XrayConfigPath, s.apiPort()); err != nil {
		s.logger.Error("重建 xray api 配置失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

func (s *XrayService) GetActiveNode() *model.Node {
	nodeID := s.cfg.ActiveNodeID()
	if nodeID == 0 {
		return nil
	}
	node, err := s.nodeRepo.FindByID(nodeID)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			s.logger.Error("获取活动节点失败", map[string]any{"node_id": nodeID, "error": err.Error()})
		}
		return nil
	}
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
		return fmt.Errorf("active node %d not found", id)
	}
	if err := s.cfg.SetActiveNodeID(id); err != nil {
		s.logger.Error("持久化活动节点失败", map[string]any{"node_id": id, "error": err.Error()})
	}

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

var ErrWebsiteSpeedTestRunning = errors.New("website_speedtest_running")

func websiteTargetURLs(targets []config.SpeedTestTarget) []string {
	urls := make([]string, len(targets))
	for i, t := range targets {
		urls[i] = t.URL
	}
	return urls
}

// SpeedTestWebsites 经独立临时 xray 实例对全部目标网站测速（复用与自动优选相同的底层引擎，
// 不依赖主 xray 运行、不占用 socks 端口、不受本地分流规则干扰）。
func (s *XrayService) SpeedTestWebsites() error {
	ctx, cancel, bus, ok := s.websiteSlot.TryStart(s.parentCtx, nil)
	if !ok {
		return ErrWebsiteSpeedTestRunning
	}
	defer func() {
		bus.Publish(OperationProgress{}, true)
		s.websiteSlot.Finish(bus, cancel)
	}()

	targets := s.cfg.UserSettings().SpeedTest.WebsiteTargets
	if len(targets) == 0 {
		return nil
	}

	start := time.Now()
	rawResults := s.speedTest.TestTargetsViaOutbound(ctx, s.ActiveOutbound(), websiteTargetURLs(targets))
	persisted, passed, _ := evaluateWebsiteTargets(targets, rawResults, start.Unix())

	if err := s.cfg.UpdateWebsiteTargets(persisted); err != nil {
		s.logger.Error("保存网站测速结果到 DB 失败", map[string]any{"error": err.Error()})
		return fmt.Errorf("persist website speedtest results: %w", err)
	}

	s.logger.Info("网站测速完成", map[string]any{
		"node_id": s.cfg.ActiveNodeID(), "total": len(persisted),
		"success": passed, "failed": len(persisted) - passed,
		"duration_ms": time.Since(start).Milliseconds(),
	})
	return nil
}

const progressTypeWebsiteAuto = "website_auto_speedtest"

// StartAutoWebsiteSpeedTest 在后台按延迟升序遍历全量可用节点，用独立临时 xray 实例测目标网站
// （不打断当前活动节点），找到首个达标节点后落库测速结果并切换活动节点。
func (s *XrayService) StartAutoWebsiteSpeedTest() (*ProgressBus, error) {
	ctx, cancel, bus, ok := s.websiteSlot.TryStart(s.parentCtx, nil)
	if !ok {
		return nil, ErrWebsiteSpeedTestRunning
	}

	go s.runAutoWebsiteSpeedTest(ctx, cancel, bus)
	return bus, nil
}

func (s *XrayService) CancelAutoWebsiteSpeedTest() bool {
	return s.websiteSlot.Cancel()
}

func (s *XrayService) runAutoWebsiteSpeedTest(ctx context.Context, cancel context.CancelFunc, bus *ProgressBus) {
	defer s.websiteSlot.Finish(bus, cancel)

	publish := func(p OperationProgress, terminal bool) {
		p.Type = progressTypeWebsiteAuto
		bus.Publish(p, terminal)
	}

	candidates, err := s.nodeRepo.FindTopNodes(0)
	if err != nil {
		publish(OperationProgress{Status: "failed", Error: err.Error(), Message: "读取可用节点失败"}, true)
		return
	}
	if len(candidates) == 0 {
		publish(OperationProgress{Status: "empty", Message: "暂无可用节点"}, true)
		return
	}

	targets := s.cfg.UserSettings().SpeedTest.WebsiteTargets
	if len(targets) == 0 {
		publish(OperationProgress{Status: "empty", Message: "未配置测速网站"}, true)
		return
	}
	urls := websiteTargetURLs(targets)
	threshold := max(1, len(targets)*3/4)
	total := len(candidates)

	publish(OperationProgress{Status: "running", Total: total, Message: "开始自动优选节点"}, false)

	for i, node := range candidates {
		if ctx.Err() != nil {
			publish(OperationProgress{Status: "cancelled", Total: total, Completed: i, Message: "已取消自动优选"}, true)
			return
		}
		publish(OperationProgress{Status: "running", Total: total, Completed: i + 1, NodeID: node.ID, Message: node.Name}, false)

		rawResults := s.speedTest.TestTargetsViaOutbound(ctx, xray.BuildOutbound(nodeToParsed(node)), urls)
		if ctx.Err() != nil {
			publish(OperationProgress{Status: "cancelled", Total: total, Completed: i + 1, Message: "已取消自动优选"}, true)
			return
		}

		persisted, passed, pinnedOK := evaluateWebsiteTargets(targets, rawResults, time.Now().Unix())
		if passed < threshold || !pinnedOK {
			continue
		}

		_ = s.cfg.UpdateWebsiteTargets(persisted)
		if err := s.SetActiveNode(node.ID); err != nil {
			publish(OperationProgress{
				Status: "failed", Total: total, Completed: i + 1,
				NodeID: node.ID, Error: err.Error(), Message: "切换优选节点失败",
			}, true)
			return
		}
		publish(OperationProgress{
			Status: "success", Total: total, Completed: i + 1,
			Success: passed, Failed: len(targets) - passed, NodeID: node.ID,
			Message: fmt.Sprintf("已切换到优选节点 %s（%d/%d 通过）", node.Name, passed, len(targets)),
		}, true)
		return
	}

	publish(OperationProgress{Status: "failed", Total: total, Completed: total, Message: "未找到达标节点，保持当前节点不变"}, true)
}

func evaluateWebsiteTargets(targets []config.SpeedTestTarget, results []speedtest.Result, now int64) ([]config.SpeedTestTarget, int, bool) {
	passed := 0
	pinnedOK := true
	persisted := make([]config.SpeedTestTarget, len(targets))
	for i, t := range targets {
		r := results[i]
		if r.Error == "" && r.Latency > 0 {
			passed++
		} else if t.Pinned {
			pinnedOK = false
		}
		persisted[i] = config.SpeedTestTarget{
			Name: t.Name, URL: t.URL, Icon: t.Icon, Pinned: t.Pinned,
			Latency: r.Latency, Error: r.Error, TestedAt: now,
		}
	}
	return persisted, passed, pinnedOK
}
