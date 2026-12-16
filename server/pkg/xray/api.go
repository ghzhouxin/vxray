package xray

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/xtls/xray-core/app/proxyman/command"
	statscommand "github.com/xtls/xray-core/app/stats/command"
	"github.com/xtls/xray-core/infra/conf"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"v2ray-server/pkg/types"
	"v2ray-server/pkg/utils"
)

const proxyTag = "proxy"

// TrafficStats 表示一次 StatsService 查询返回的字节数统计。
type TrafficStats struct {
	Uplink   int64
	Downlink int64
}

// APIClient 管理到本机 xray gRPC API 的复用连接，替代包级全局单例，支持随服务关闭释放。
type APIClient struct {
	port int
	mu   sync.Mutex
	conn *grpc.ClientConn
}

func NewAPIClient(port int) *APIClient {
	return &APIClient{port: port}
}

func (c *APIClient) dial() (*grpc.ClientConn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		return c.conn, nil
	}
	conn, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", c.port),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial xray api: %w", err)
	}
	c.conn = conn
	return conn, nil
}

func (c *APIClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

// InjectAPIConfig 让 xray config 具备 gRPC API（HandlerService + StatsService）与动态 proxy 出站模型（幂等）：
//  1. 覆写顶层 "api"、"stats" 与 outbound 流量统计策略；
//  2. 剔除静态 "proxy" 出站（由运行时生成或动态 AddOutbound 管理，避免 tag 冲突）；
//  3. 追加/保留兜底 routing 规则，让未命中规则的流量走 "proxy"。
func InjectAPIConfig(path string, port int) error {
	var cfg map[string]any
	if err := utils.ReadJSON(path, &cfg); err != nil {
		return fmt.Errorf("read config: %w", err)
	}

	cfg["api"] = map[string]any{
		"tag":      "api",
		"listen":   fmt.Sprintf("127.0.0.1:%d", port),
		"services": []string{"HandlerService", "StatsService"},
	}
	if _, ok := cfg["stats"]; !ok {
		cfg["stats"] = map[string]any{}
	}
	cfg["policy"] = ensureOutboundStatsPolicy(cfg["policy"])
	cfg["outbounds"] = dropStaticProxy(cfg["outbounds"])
	cfg["routing"] = ensureProxyFallback(cfg["routing"])

	if err := utils.WriteJSON(path, cfg); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func ensureOutboundStatsPolicy(v any) map[string]any {
	policy, _ := v.(map[string]any)
	if policy == nil {
		policy = map[string]any{}
	}
	system, _ := policy["system"].(map[string]any)
	if system == nil {
		system = map[string]any{}
	}
	system["statsOutboundUplink"] = true
	system["statsOutboundDownlink"] = true
	policy["system"] = system
	return policy
}

func filterOut(items []any, drop func(map[string]any) bool) []any {
	result := make([]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok && drop(m) {
			continue
		}
		result = append(result, item)
	}
	return result
}

func dropStaticProxy(v any) []any {
	outbounds, _ := v.([]any)
	return filterOut(outbounds, func(m map[string]any) bool {
		tag, _ := m["tag"].(string)
		return tag == proxyTag
	})
}

func ensureProxyFallback(v any) map[string]any {
	routing, _ := v.(map[string]any)
	if routing == nil {
		routing = map[string]any{}
	}
	rules, _ := routing["rules"].([]any)
	routing["rules"] = append(filterOut(rules, isProxyFallback),
		map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": proxyTag})
	return routing
}

func isProxyFallback(rule map[string]any) bool {
	t, _ := rule["type"].(string)
	tag, _ := rule["outboundTag"].(string)
	if t != "field" || tag != proxyTag {
		return false
	}
	switch len(rule) {
	case 2:
		return true
	case 3:
		network, _ := rule["network"].(string)
		return network == "tcp,udp"
	default:
		return false
	}
}

// ApplyProxy 经 HandlerService 热替换 proxy 出站：先移除旧 handler（不存在则忽略），再重新 Add。
func (c *APIClient) ApplyProxy(outbound types.Map) error {
	if !pollUntil(3*time.Second, 100*time.Millisecond, func() bool { return portDialable(c.port) }) {
		return fmt.Errorf("xray api not reachable on 127.0.0.1:%d", c.port)
	}

	raw, err := json.Marshal(outbound)
	if err != nil {
		return fmt.Errorf("marshal outbound: %w", err)
	}
	var oc conf.OutboundDetourConfig
	if err := json.Unmarshal(raw, &oc); err != nil {
		return fmt.Errorf("parse outbound: %w", err)
	}
	oc.Tag = proxyTag
	handler, err := oc.Build()
	if err != nil {
		return fmt.Errorf("build outbound: %w", err)
	}

	conn, err := c.dial()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client := command.NewHandlerServiceClient(conn)
	_, _ = client.RemoveOutbound(ctx, &command.RemoveOutboundRequest{Tag: proxyTag})
	if _, err := client.AddOutbound(ctx, &command.AddOutboundRequest{Outbound: handler}); err != nil {
		return fmt.Errorf("add outbound: %w", err)
	}
	return nil
}

// QueryTraffic 经 StatsService 查询全部出站流量；reset=true 时查询并清零计数器用于计算实时速率。
func (c *APIClient) QueryTraffic(reset bool) (TrafficStats, error) {
	conn, err := c.dial()
	if err != nil {
		return TrafficStats{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	client := statscommand.NewStatsServiceClient(conn)
	resp, err := client.QueryStats(ctx, &statscommand.QueryStatsRequest{
		Pattern: "outbound>>>",
		Reset_:  reset,
	})
	if err != nil {
		return TrafficStats{}, err
	}

	var stats TrafficStats
	for _, s := range resp.GetStat() {
		name := s.GetName()
		if strings.HasSuffix(name, ">>>traffic>>>uplink") {
			stats.Uplink += s.GetValue()
		} else if strings.HasSuffix(name, ">>>traffic>>>downlink") {
			stats.Downlink += s.GetValue()
		}
	}
	return stats, nil
}
