package xray

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"time"

	"v2ray-server/pkg/types"
	"v2ray-server/pkg/utils"
)

// RuntimeOptions 控制从用户配置（config.json）生成实际运行配置（runtime-config.json / tun-config.json）。
type RuntimeOptions struct {
	EnableTun    bool
	RoutingMode  string    // "rule" | "global" | "direct"
	InitialProxy types.Map // 初始 proxy 出站；nil 时使用 blackhole 兜底
}

// TunPreflight 描述本机开启 TUN 模式的前置环境检测结果。
type TunPreflight struct {
	Ready       bool     `json:"ready"`
	XrayVersion string   `json:"xray_version"`
	SudoOK      bool     `json:"sudo_ok"`
	Issues      []string `json:"issues"`
	SetupHint   string   `json:"setup_hint,omitempty"`
}

func defaultTunInbound() map[string]any {
	return map[string]any{
		"tag":      "tun-in",
		"protocol": "tun",
		"settings": map[string]any{
			"name":                   "utun111",
			"autoSystemRoutingTable": []string{"0.0.0.0/0", "::/0"},
		},
		"sniffing": map[string]any{
			"enabled":      true,
			"destOverride": []string{"http", "tls"},
		},
	}
}

// PrepareRuntimeConfig 读取用户配置 srcConfigPath，按运行选项生成实际运行配置写到 dstConfigPath，
// 不修改用户原始 config.json。
func PrepareRuntimeConfig(srcConfigPath, dstConfigPath string, opts RuntimeOptions) error {
	var cfg map[string]any
	if err := utils.ReadJSON(srcConfigPath, &cfg); err != nil {
		return fmt.Errorf("read source config: %w", err)
	}

	if opts.EnableTun {
		cfg["inbounds"] = injectTunInboundList(cfg["inbounds"])
	}
	// 运行时统一设为 warning：静默每条连接 5 行冗长 [Info] 调试日志，
	// 同时保留 Xray 原生 Access Log（accepted [inbound -> outbound]）供实时流量路由排障。
	logCfg, _ := cfg["log"].(map[string]any)
	if logCfg == nil {
		logCfg = map[string]any{}
	}
	logCfg["loglevel"] = "warning"
	cfg["log"] = logCfg

	proxyOut := types.Map{"protocol": "blackhole", "tag": proxyTag}
	if opts.InitialProxy != nil {
		proxyOut = maps.Clone(opts.InitialProxy)
		proxyOut["tag"] = proxyTag
	}
	cfg["outbounds"] = append([]any{proxyOut}, dropStaticProxy(cfg["outbounds"])...)
	cfg["routing"] = applyRoutingMode(cfg["routing"], opts.RoutingMode)

	if err := utils.WriteJSON(dstConfigPath, cfg); err != nil {
		return fmt.Errorf("write runtime config: %w", err)
	}
	return nil
}

func injectTunInboundList(v any) []any {
	inbounds, _ := v.([]any)
	tunInbound := defaultTunInbound()
	newInbounds := make([]any, 0, len(inbounds)+1)
	replaced := false
	for _, ib := range inbounds {
		if ibMap, ok := ib.(map[string]any); ok {
			if protocol, _ := ibMap["protocol"].(string); protocol == "tun" {
				if !replaced {
					newInbounds = append(newInbounds, tunInbound)
					replaced = true
				}
				continue
			}
		}
		newInbounds = append(newInbounds, ib)
	}
	if !replaced {
		newInbounds = append(newInbounds, tunInbound)
	}
	return newInbounds
}

func applyRoutingMode(v any, mode string) map[string]any {
	switch mode {
	case "global":
		return map[string]any{
			"domainStrategy": "AsIs",
			"rules": []any{
				map[string]any{"type": "field", "domain": []string{"geosite:private"}, "outboundTag": "direct"},
				map[string]any{"type": "field", "ip": []string{"127.0.0.0/8", "::1/128", "fc00::/7", "fe80::/10", "geoip:private"}, "outboundTag": "direct"},
				map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": proxyTag},
			},
		}
	case "direct":
		return map[string]any{
			"domainStrategy": "AsIs",
			"rules": []any{
				map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": "direct"},
			},
		}
	default:
		return ensureProxyFallback(v)
	}
}

// XrayVersion 返回 xray 二进制版本号（如 "26.7.28"），不可用或超时时返回空串。
func XrayVersion(binary string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "version").Output()
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(out))
	if len(fields) >= 2 && strings.EqualFold(fields[0], "Xray") {
		return fields[1]
	}
	if len(fields) > 0 {
		return fields[0]
	}
	return ""
}

// CheckTunPreflight 探测本机是否满足 TUN 模式前置条件（xray 可执行 + 免密 sudo xray & /bin/kill）。
func CheckTunPreflight(binary string) TunPreflight {
	res := TunPreflight{Issues: []string{}}
	xrayPath, err := exec.LookPath(binary)
	if err != nil {
		res.Issues = append(res.Issues, "未找到 xray 可执行文件")
		return res
	}
	res.XrayVersion = XrayVersion(xrayPath)

	xrayOK := exec.Command("sudo", "-n", xrayPath, "version").Run() == nil
	killOK := exec.Command("sudo", "-n", "/bin/kill", "-0", strconv.Itoa(os.Getpid())).Run() == nil
	res.SudoOK = xrayOK && killOK
	if !res.SudoOK {
		if !xrayOK {
			res.Issues = append(res.Issues, "未配置免密 sudo 运行 xray")
		}
		if !killOK {
			res.Issues = append(res.Issues, "未配置免密 sudo 运行 /bin/kill")
		}
		username := "your-user"
		if u, err := user.Current(); err == nil && u.Username != "" {
			username = u.Username
		}
		res.SetupHint = fmt.Sprintf(`echo "%s ALL=(root) NOPASSWD: %s, /bin/kill" | sudo tee /etc/sudoers.d/vxray && sudo chmod 0440 /etc/sudoers.d/vxray`, username, xrayPath)
	}
	res.Ready = len(res.Issues) == 0
	return res
}
