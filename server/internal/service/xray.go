package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"v2ray-server/internal/config"
	"v2ray-server/internal/constants"
	"v2ray-server/internal/model"
	"v2ray-server/internal/repository"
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

type XrayService struct {
	manager       *xray.Manager
	nodeRepo      *repository.NodeRepository
	cfg           *config.State
	logger        *TaggedLogger
	speedTest     *speedtest.SpeedTest
	tun           *TunService // nil = 不支持 TUN（测试环境）
	version       string
	crashMu       sync.Mutex
	lastCrashAt   time.Time
	websiteMu     sync.Mutex
	websiteTest   bool
	autoBus       *ProgressBus
	autoCancel    context.CancelFunc
	trafficMu     sync.Mutex
	traffic       TrafficSnapshot
	lastTrafficAt time.Time
}

const crashRestartWindow = 60 * time.Second

func NewXrayService(nodeRepo *repository.NodeRepository, cfg *config.State, logSvc *LogService, manager *xray.Manager, tun *TunService) *XrayService {
	return &XrayService{
		manager:   manager,
		nodeRepo:  nodeRepo,
		cfg:       cfg,
		logger:    logSvc.NewTaggedLogger(constants.TagXray),
		speedTest: speedtest.New(cfg),
		tun:       tun,
		version:   xray.XrayVersion(cfg.SystemMeta().Xray.Binary),
	}
}

func (s *XrayService) Version() string     { return s.version }
func (s *XrayService) RoutingMode() string { return s.cfg.RoutingMode() }
func (s *XrayService) apiPort() int        { return s.cfg.SystemMeta().Xray.APIPort }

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

	delta, err := xray.QueryTraffic(s.apiPort(), true)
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

func (s *XrayService) tunEnabled() bool {
	return s.tun != nil && s.tun.IsEnabled()
}

func (s *XrayService) tunTransitioning() bool {
	return s.tun != nil && s.tun.IsTransitioning()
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
	return xray.ApplyProxy(s.apiPort(), outbound)
}

func (s *XrayService) prepareUserConfig() (string, error) {
	paths := s.cfg.SystemMeta().Paths
	if err := xray.PrepareRuntimeConfig(paths.XrayConfigPath, paths.RuntimeConfigPath, xray.RuntimeOptions{
		RoutingMode:  s.cfg.RoutingMode(),
		InitialProxy: s.ActiveOutbound(),
	}); err != nil {
		return "", err
	}
	return paths.RuntimeConfigPath, nil
}

func (s *XrayService) Start() error {
	if s.tunTransitioning() {
		return ErrTunBusy
	}
	if s.tunEnabled() {
		return nil
	}
	s.logger.Info("启动 Xray", nil)
	configPath, err := s.prepareUserConfig()
	if err != nil {
		s.logger.Error("生成 Xray 运行配置失败", map[string]any{"error": err.Error()})
		return err
	}
	xray.WaitPortsFree(configPath, 5*time.Second)
	if err := s.manager.Start(configPath); err != nil {
		s.logger.Error("启动 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

// handleCrash 由 user Manager 崩溃回调触发：
// 60s 窗口内首次崩溃自动重启一次，再崩只记日志（防循环）；TUN 模式或过渡期间不介入。
func (s *XrayService) handleCrash() {
	if s.tunEnabled() || s.tunTransitioning() {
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
	if s.tunEnabled() || s.tunTransitioning() {
		s.tun.Shutdown() // 停 root 即可，无需先恢复 user 再停
	}
	s.logger.Info("停止 Xray", nil)
	if err := s.manager.Stop(); err != nil {
		s.logger.Error("停止 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

func (s *XrayService) Restart() error {
	if s.tunTransitioning() {
		return ErrTunBusy
	}
	if s.tunEnabled() {
		s.logger.Info("重启 root xray", nil)
		if err := s.tun.restartRoot(); err != nil {
			s.logger.Error("重启 root xray 失败", map[string]any{"error": err.Error()})
			return err
		}
		return nil
	}
	s.logger.Info("重启 Xray", nil)
	configPath, err := s.prepareUserConfig()
	if err != nil {
		s.logger.Error("生成 Xray 运行配置失败", map[string]any{"error": err.Error()})
		return err
	}
	if err := s.manager.Restart(configPath); err != nil {
		s.logger.Error("重启 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	return nil
}

func (s *XrayService) Status() bool {
	return s.manager.Running() || s.tunEnabled()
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

func (s *XrayService) isWebsiteTestingLocked() bool {
	return s.websiteTest || (s.autoBus != nil && s.autoBus.IsRunning())
}

// SpeedTestWebsites 对全部网站测速目标经当前活动节点 socks 端口测速并持久化结果。
func (s *XrayService) SpeedTestWebsites() error {
	s.websiteMu.Lock()
	if s.isWebsiteTestingLocked() {
		s.websiteMu.Unlock()
		return ErrWebsiteSpeedTestRunning
	}
	s.websiteTest = true
	s.websiteMu.Unlock()
	defer func() {
		s.websiteMu.Lock()
		s.websiteTest = false
		s.websiteMu.Unlock()
	}()

	ports, err := s.cfg.XrayPorts()
	if err != nil {
		return fmt.Errorf("read xray ports: %w", err)
	}
	if ports.SOCKSPort == 0 {
		return errors.New("no socks port available")
	}
	socksPort := ports.SOCKSPort

	settings := s.cfg.UserSettings()
	targets := settings.SpeedTest.WebsiteTargets
	results := make([]config.SpeedTestTarget, len(targets))
	start := time.Now()
	now := start.Unix()

	// 网站测速固定小并发：所有 target 经同一活动节点出站，高并发会互相争抢带宽污染延迟值
	sem := make(chan struct{}, min(len(targets), 4))
	var wg sync.WaitGroup
	for i, target := range targets {
		sem <- struct{}{}
		wg.Add(1)
		go func(idx int, t config.SpeedTestTarget) {
			defer func() {
				<-sem
				wg.Done()
			}()
			result := s.speedTest.TestTargetViaProxy(socksPort, t.URL)
			results[idx] = config.SpeedTestTarget{
				Name: t.Name, URL: t.URL, Icon: t.Icon, Pinned: t.Pinned,
				Latency: result.Latency, Error: result.Error,
				TestedAt: now,
			}
		}(i, target)
	}
	wg.Wait()

	if err := s.cfg.UpdateWebsiteTargets(results); err != nil {
		s.logger.Error("保存网站测速结果到 DB 失败", map[string]any{"error": err.Error()})
		return fmt.Errorf("persist website speedtest results: %w", err)
	}

	success, failed := 0, 0
	for _, r := range results {
		if r.Error == "" {
			success++
		} else {
			failed++
		}
	}
	s.logger.Info("网站测速完成", map[string]any{
		"node_id": s.cfg.ActiveNodeID(), "total": len(results),
		"success": success, "failed": failed,
		"duration_ms": time.Since(start).Milliseconds(),
	})
	return nil
}

const progressTypeWebsiteAuto = "website_auto_speedtest"

// StartAutoWebsiteSpeedTest 在后台按延迟升序遍历全量可用节点，用独立临时 xray 实例测目标网站
// （不打断当前活动节点），找到首个达标节点后落库测速结果并切换活动节点。
func (s *XrayService) StartAutoWebsiteSpeedTest() (*ProgressBus, error) {
	s.websiteMu.Lock()
	if s.isWebsiteTestingLocked() {
		s.websiteMu.Unlock()
		return nil, ErrWebsiteSpeedTestRunning
	}
	ctx, cancel := context.WithCancel(context.Background())
	bus := NewProgressBus()
	bus.Start()
	s.autoBus = bus
	s.autoCancel = cancel
	s.websiteMu.Unlock()

	go s.runAutoWebsiteSpeedTest(ctx, cancel, bus)
	return bus, nil
}

func (s *XrayService) CancelAutoWebsiteSpeedTest() bool {
	s.websiteMu.Lock()
	cancel := s.autoCancel
	running := s.autoBus != nil && s.autoBus.IsRunning()
	s.websiteMu.Unlock()
	if running && cancel != nil {
		cancel()
		return true
	}
	return false
}

func (s *XrayService) runAutoWebsiteSpeedTest(ctx context.Context, cancel context.CancelFunc, bus *ProgressBus) {
	defer func() {
		cancel()
		s.websiteMu.Lock()
		if s.autoBus == bus {
			s.autoCancel = nil
		}
		s.websiteMu.Unlock()
	}()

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
	urls := make([]string, len(targets))
	for i, t := range targets {
		urls[i] = t.URL
	}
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
