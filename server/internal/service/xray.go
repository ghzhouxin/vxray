package service

import (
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

type XrayService struct {
	manager     *xray.Manager
	nodeRepo    *repository.NodeRepository
	cfg         *config.State
	logger      *TaggedLogger
	speedTest   *speedtest.SpeedTest
	tun         *TunService // nil = 不支持 TUN（测试环境）
	crashMu     sync.Mutex
	lastCrashAt time.Time
	websiteMu   sync.Mutex
	websiteTest bool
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
	}
}

func (s *XrayService) tunEnabled() bool {
	return s.tun != nil && s.tun.IsEnabled()
}

// applyOutbound 把 node 的出站热下发给运行中的 xray；node 为 nil 时下发 blackhole 兜底。
func (s *XrayService) applyOutbound(node *model.Node) error {
	outbound := types.Map{"protocol": "blackhole"}
	if node != nil {
		outbound = xray.BuildOutbound(nodeToParsed(node))
	}
	return xray.ApplyProxy(constants.XrayAPIPort, outbound)
}

// applyActiveOutbound 下发当前活动节点出站，失败只记日志（启动路径不因此判定失败）。
func (s *XrayService) applyActiveOutbound() {
	if err := s.applyOutbound(s.GetActiveNode()); err != nil {
		s.logger.Error("下发活动节点出站失败", map[string]any{"error": err.Error()})
	}
}

func (s *XrayService) Start() error {
	if s.tunEnabled() {
		return nil
	}
	s.logger.Info("启动 Xray", nil)
	configPath := s.cfg.SystemMeta().Paths.XrayConfigPath
	if err := s.manager.Start(configPath); err != nil {
		s.logger.Error("启动 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	s.applyActiveOutbound()
	return nil
}

// handleCrash 由 user Manager 崩溃回调触发：
// 60s 窗口内首次崩溃自动重启一次，再崩只记日志（防循环）；TUN 模式下仅记日志。
func (s *XrayService) handleCrash() {
	if s.tunEnabled() {
		s.logger.Error("用户态 xray 意外退出（TUN 模式，不自动重启）", nil)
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
	if s.tunEnabled() {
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
	if s.tunEnabled() {
		s.logger.Info("重启 root xray", nil)
		if err := s.tun.restartRoot(); err != nil {
			s.logger.Error("重启 root xray 失败", map[string]any{"error": err.Error()})
			return err
		}
		return nil
	}
	s.logger.Info("重启 Xray", nil)
	configPath := s.cfg.SystemMeta().Paths.XrayConfigPath
	if err := s.manager.Restart(configPath); err != nil {
		s.logger.Error("重启 Xray 失败", map[string]any{"error": err.Error()})
		return err
	}
	s.applyActiveOutbound()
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
	if err := xray.InjectAPIConfig(s.cfg.SystemMeta().Paths.XrayConfigPath, constants.XrayAPIPort); err != nil {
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

	// xray 未运行（user/root 均未起）时仅持久化，启动时 applyActiveOutbound 生效。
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

// SpeedTestWebsites 对全部网站测速目标经当前活动节点 socks 端口测速并持久化结果。
func (s *XrayService) SpeedTestWebsites() error {
	s.websiteMu.Lock()
	if s.websiteTest {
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
