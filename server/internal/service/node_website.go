package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"v2ray-server/internal/config"
	"v2ray-server/pkg/speedtest"
	"v2ray-server/pkg/xray"
)

const progressTypeWebsiteAuto = "website_auto_speedtest"

var (
	ErrWebsiteSpeedTestRunning = errors.New("website_speedtest_running")
	ErrNoActiveNode            = errors.New("no_active_node")
)

func toSpeedTargets(targets []config.SpeedTestTarget, respectPinned bool) []speedtest.Target {
	out := make([]speedtest.Target, len(targets))
	for i, t := range targets {
		out[i] = speedtest.Target{URL: t.URL, Required: respectPinned && t.Pinned}
	}
	return out
}

// SpeedTestWebsites 经独立临时 xray 实例对全部目标网站测速（复用与自动优选相同的底层引擎，
// 不依赖主 xray 运行、不占用 socks 端口、不受本地分流规则干扰）。
func (s *NodeService) SpeedTestWebsites() error {
	ctx, cancel, bus, ok := s.websiteSlot.TryStart(s.parentCtx, nil)
	if !ok {
		return ErrWebsiteSpeedTestRunning
	}
	defer func() {
		bus.Publish(OperationProgress{}, true)
		s.websiteSlot.Finish(bus, cancel)
	}()

	active := s.xraySvc.GetActiveNode()
	if active == nil {
		return ErrNoActiveNode
	}
	targets := s.cfg.UserSettings().SpeedTest.WebsiteTargets
	if len(targets) == 0 {
		return nil
	}

	start := time.Now()
	rawResults, _ := s.speedTest.TestTargets(ctx, xray.BuildOutbound(active.ToParsed()), toSpeedTargets(targets, false))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	persisted, passed, _ := evaluateWebsiteTargets(targets, rawResults, start.Unix())

	if err := s.cfg.UpdateWebsiteTargets(persisted); err != nil {
		s.speedLog.Error("保存网站测速结果到 DB 失败", map[string]any{"error": err.Error()})
		return fmt.Errorf("persist website speedtest results: %w", err)
	}

	s.speedLog.Info("网站测速完成", map[string]any{
		"node_id": s.cfg.ActiveNodeID(), "total": len(persisted),
		"success": passed, "failed": len(persisted) - passed,
		"duration_ms": time.Since(start).Milliseconds(),
	})
	return nil
}

// StartAutoWebsiteSpeedTest 在后台按延迟升序遍历全量可用节点，用独立临时 xray 实例测目标网站
// （不打断当前活动节点），找到首个达标节点后落库测速结果并切换活动节点。
func (s *NodeService) StartAutoWebsiteSpeedTest() (*ProgressBus, error) {
	bus, ok := s.websiteSlot.Run(s.parentCtx, progressTypeWebsiteAuto, "自动优选异常", s.speedLog, nil, func(ctx context.Context, bus *ProgressBus) {
		s.runAutoWebsiteSpeedTest(ctx, bus)
	})
	if !ok {
		return nil, ErrWebsiteSpeedTestRunning
	}
	return bus, nil
}

func (s *NodeService) CancelAutoWebsiteSpeedTest() bool {
	return s.websiteSlot.Cancel()
}

func (s *NodeService) runAutoWebsiteSpeedTest(ctx context.Context, bus *ProgressBus) {
	publish := func(p OperationProgress, terminal bool) {
		p.Type = progressTypeWebsiteAuto
		bus.Publish(p, terminal)
	}

	candidates, err := s.repo.FindTopNodes(0)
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
	speedTargets := toSpeedTargets(targets, true)
	threshold := max(1, len(targets)*3/4)
	total := len(candidates)

	publish(OperationProgress{Status: "running", Total: total, Message: "开始自动优选节点"}, false)

	for i, node := range candidates {
		if ctx.Err() != nil {
			publish(OperationProgress{Status: "cancelled", Total: total, Completed: i, Message: "已取消自动优选"}, true)
			return
		}
		publish(OperationProgress{Status: "running", Total: total, Completed: i + 1, NodeID: node.ID, Message: node.Name}, false)

		rawResults, requiredOK := s.speedTest.TestTargets(ctx, xray.BuildOutbound(node.ToParsed()), speedTargets)
		if ctx.Err() != nil {
			publish(OperationProgress{Status: "cancelled", Total: total, Completed: i + 1, Message: "已取消自动优选"}, true)
			return
		}
		if !requiredOK {
			continue
		}

		persisted, passed, pinnedOK := evaluateWebsiteTargets(targets, rawResults, time.Now().Unix())
		if passed < threshold || !pinnedOK {
			continue
		}

		_ = s.cfg.UpdateWebsiteTargets(persisted)
		if err := s.xraySvc.SetActiveNode(node.ID); err != nil {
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

// EgressInfo 描述当前活动节点的真实出口 IP 与归属地。
type EgressInfo struct {
	IP          string `json:"ip"`
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	City        string `json:"city"`
	Org         string `json:"org"`
}

// ProbeEgress 经独立临时 xray 实例探测当前活动节点的出口 IP 与地区（ipwho.is，失败回退 api.ip.sb）。
func (s *NodeService) ProbeEgress(ctx context.Context) (*EgressInfo, error) {
	active := s.xraySvc.GetActiveNode()
	if active == nil {
		return nil, ErrNoActiveNode
	}
	outbound := xray.BuildOutbound(active.ToParsed())
	const egressTimeout = 5 * time.Second

	if body, err := s.speedTest.FetchViaOutbound(ctx, outbound, "https://ipwho.is/", egressTimeout); err == nil {
		var r struct {
			Success     bool   `json:"success"`
			IP          string `json:"ip"`
			Country     string `json:"country"`
			CountryCode string `json:"country_code"`
			City        string `json:"city"`
			Connection  struct {
				Org string `json:"org"`
				ISP string `json:"isp"`
			} `json:"connection"`
		}
		if json.Unmarshal(body, &r) == nil && r.Success && r.IP != "" {
			return &EgressInfo{
				IP: r.IP, Country: r.Country, CountryCode: r.CountryCode, City: r.City,
				Org: cmp.Or(r.Connection.Org, r.Connection.ISP),
			}, nil
		}
	}

	body, err := s.speedTest.FetchViaOutbound(ctx, outbound, "https://api.ip.sb/geoip", egressTimeout)
	if err != nil {
		return nil, fmt.Errorf("probe egress ip: %w", err)
	}
	var r struct {
		IP           string `json:"ip"`
		Country      string `json:"country"`
		CountryCode  string `json:"country_code"`
		City         string `json:"city"`
		Organization string `json:"organization"`
		ISP          string `json:"isp"`
	}
	if err := json.Unmarshal(body, &r); err != nil || r.IP == "" {
		return nil, fmt.Errorf("parse egress response failed")
	}
	return &EgressInfo{
		IP: r.IP, Country: r.Country, CountryCode: r.CountryCode, City: r.City,
		Org: cmp.Or(r.Organization, r.ISP),
	}, nil
}
