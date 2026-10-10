package xray

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/infra/conf"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"v2ray-server/pkg/types"
	"v2ray-server/pkg/utils"
)

const proxyTag = "proxy"

// InjectAPIConfig 让 xray config 具备 gRPC API 与动态 proxy 出站模型（幂等）：
//  1. 覆写顶层 "api"（HandlerService 监听 127.0.0.1:port）；
//  2. 剔除静态 "proxy" 出站（改由运行时动态 AddOutbound 管理，避免 tag 冲突）；
//  3. 追加/保留兜底 routing 规则，让未命中规则的流量走 "proxy"。
//
// 用户可经 UI 改配置，这三个不变量随时会被写没，故任何写配置的路径都要调用本函数。
func InjectAPIConfig(path string, port int) error {
	var cfg map[string]any
	if err := utils.ReadJSON(path, &cfg); err != nil {
		return fmt.Errorf("read config: %w", err)
	}

	cfg["api"] = map[string]any{
		"tag":      "api",
		"listen":   fmt.Sprintf("127.0.0.1:%d", port),
		"services": []string{"HandlerService"},
	}
	cfg["outbounds"] = dropStaticProxy(cfg["outbounds"])
	cfg["routing"] = ensureProxyFallback(cfg["routing"])

	if err := utils.WriteJSON(path, cfg); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// filterOut 返回 items 中 drop 判定为 false 的元素，保持原顺序；非 map 元素一律保留。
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

// isProxyFallback 识别注入的兜底规则，两种形态都清：
//   - 旧版裸规则 {"type","outboundTag"}：无匹配字段，xray 26.x 直接拒绝启动；
//   - 新版 {"type","network","outboundTag"}：network=tcp,udp 的显式 catch-all。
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
// outbound 不会被修改——tag 打在 conf 结构上，避免污染调用方持有的 map。
func ApplyProxy(port int, outbound types.Map) error {
	if !pollUntil(3*time.Second, 100*time.Millisecond, func() bool { return portDialable(port) }) {
		return fmt.Errorf("xray api not reachable on 127.0.0.1:%d", port)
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

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", port),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("dial xray api: %w", err)
	}
	defer conn.Close()

	client := command.NewHandlerServiceClient(conn)
	_, _ = client.RemoveOutbound(ctx, &command.RemoveOutboundRequest{Tag: proxyTag})
	if _, err := client.AddOutbound(ctx, &command.AddOutboundRequest{Outbound: handler}); err != nil {
		return fmt.Errorf("add outbound: %w", err)
	}
	return nil
}
