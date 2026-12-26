package xray

import (
	"context"
	"fmt"
	"maps"
	"net"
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
	APIPort      int       // > 0 时覆写顶层 api 块，确保 gRPC HandlerService 可用
	InitialProxy types.Map // 初始 proxy 出站；nil 时使用阻断出站兜底
}

// TunPreflight 描述本机开启 TUN 模式的前置环境检测结果。
type TunPreflight struct {
	Ready       bool     `json:"ready"`
	XrayVersion string   `json:"xray_version"`
	SudoOK      bool     `json:"sudo_ok"`
	Issues      []string `json:"issues"`
	SetupHint   string   `json:"setup_hint,omitempty"`
}

// PrepareRuntimeConfig 读取用户配置 srcConfigPath，按运行选项生成实际运行配置写到 dstConfigPath，
// 始终不修改用户原始 config.json。
// EnableTun 为 true 时，会把带端口的 inbound 改写到临时空闲端口，并返回需要由用户态 vxray 转发的映射，
// 确保 root xray 不占用用户态端口，彻底消除 root → user 交接时的 macOS 30s TIME_WAIT。
func PrepareRuntimeConfig(srcConfigPath, dstConfigPath string, opts RuntimeOptions) ([]PortForward, error) {
	var cfg map[string]any
	if err := utils.ReadJSON(srcConfigPath, &cfg); err != nil {
		return nil, fmt.Errorf("read source config: %w", err)
	}

	if opts.APIPort > 0 {
		cfg["api"] = map[string]any{
			"tag":      "api",
			"listen":   fmt.Sprintf("127.0.0.1:%d", opts.APIPort),
			"services": []string{"HandlerService"},
		}
	}
	var forwards []PortForward
	if opts.EnableTun {
		var err error
		cfg["inbounds"], forwards, err = isolateTunInbounds(cfg["inbounds"])
		if err != nil {
			return nil, err
		}
		cfg["inbounds"] = injectTunInboundList(cfg["inbounds"])
	}

	// 运行时统一设为 warning：静默每条连接冗长 [Info] 调试日志，
	// 同时保留 Xray 原生 Access Log（accepted [inbound -> outbound]）供实时流量路由排障。
	logCfg, _ := cfg["log"].(map[string]any)
	if logCfg == nil {
		logCfg = map[string]any{}
	}
	logCfg["loglevel"] = "warning"
	cfg["log"] = logCfg

	proxyOut := BlockOutbound()
	if opts.InitialProxy != nil {
		proxyOut = maps.Clone(opts.InitialProxy)
	}
	proxyOut["tag"] = proxyTag
	cfg["outbounds"] = append([]any{proxyOut}, dropStaticProxy(cfg["outbounds"])...)
	cfg["routing"] = applyRoutingMode(cfg["routing"], opts.RoutingMode)

	if err := utils.WriteJSON(dstConfigPath, cfg); err != nil {
		return nil, fmt.Errorf("write runtime config: %w", err)
	}
	return forwards, nil
}

// isolateTunInbounds 把用户配置中带端口的 inbound 迁移至 127.0.0.1 上的空闲端口，
// 并返回「原对外地址 → 内部空闲端口」转发清单。
func isolateTunInbounds(v any) ([]any, []PortForward, error) {
	inbounds, _ := v.([]any)
	out := make([]any, 0, len(inbounds))
	var forwards []PortForward
	for _, ib := range inbounds {
		ibMap, ok := ib.(map[string]any)
		if !ok {
			out = append(out, ib)
			continue
		}
		port := utils.PortOf(ibMap["port"])
		if port <= 0 {
			out = append(out, ibMap)
			continue
		}
		cloned := maps.Clone(ibMap)
		host, _ := cloned["listen"].(string)
		host = strings.TrimSpace(host)
		if host == "" {
			host = "127.0.0.1"
		}
		internalPort, err := FreeTCPPort()
		if err != nil {
			return nil, nil, err
		}
		cloned["listen"] = "127.0.0.1"
		cloned["port"] = internalPort
		forwards = append(forwards, PortForward{
			Listen: net.JoinHostPort(host, strconv.Itoa(port)),
			Target: net.JoinHostPort("127.0.0.1", strconv.Itoa(internalPort)),
		})
		out = append(out, cloned)
	}
	return out, forwards, nil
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

// ListenAddr 是 xray 配置中需要独占的本地监听地址。
type ListenAddr struct {
	Host string
	Port int
}

func (a ListenAddr) String() string { return net.JoinHostPort(a.Host, strconv.Itoa(a.Port)) }

// InboundEntry 是 xray 配置中单个带端口 inbound 的精简视图。
type InboundEntry struct {
	Protocol string
	Host     string
	Port     int
}

// ParseConfigEndpoints 统一解析 xray 配置文件中的全部带端口 inbound 与 gRPC api 监听地址。
func ParseConfigEndpoints(configPath string) (inbounds []InboundEntry, apiListen string) {
	var cfg struct {
		API *struct {
			Listen string `json:"listen"`
		} `json:"api"`
		Inbounds []struct {
			Protocol string `json:"protocol"`
			Listen   string `json:"listen"`
			Port     any    `json:"port"`
		} `json:"inbounds"`
	}
	if err := utils.ReadJSON(configPath, &cfg); err != nil {
		return nil, ""
	}
	for _, in := range cfg.Inbounds {
		port := utils.PortOf(in.Port)
		if port <= 0 {
			continue
		}
		host := strings.TrimSpace(in.Listen)
		if host == "" {
			host = "0.0.0.0" // xray 默认监听全部地址
		}
		inbounds = append(inbounds, InboundEntry{Protocol: in.Protocol, Host: host, Port: port})
	}
	if cfg.API != nil {
		apiListen = strings.TrimSpace(cfg.API.Listen)
	}
	return inbounds, apiListen
}

// ExtractProxyPorts 从配置文件中提取 HTTP / SOCKS 本地入站端口。
func ExtractProxyPorts(configPath string) (httpPort, socksPort int) {
	inbounds, _ := ParseConfigEndpoints(configPath)
	for _, in := range inbounds {
		switch in.Protocol {
		case "http":
			httpPort = in.Port
		case "socks":
			socksPort = in.Port
		}
	}
	return httpPort, socksPort
}

// ListenAddrsOf 提取配置中全部需要独占的监听地址：所有带端口的 inbound 以及 gRPC api。
// 用于在 root/user 两个 xray 实例交接时确认「上一个实例的端口已全部交还」。
func ListenAddrsOf(configPath string) []ListenAddr {
	inbounds, apiListen := ParseConfigEndpoints(configPath)
	addrs := make([]ListenAddr, 0, len(inbounds)+1)
	for _, in := range inbounds {
		addrs = append(addrs, ListenAddr{Host: in.Host, Port: in.Port})
	}
	if apiListen != "" {
		if host, p, err := net.SplitHostPort(apiListen); err == nil {
			if port, err := strconv.Atoi(p); err == nil && port > 0 {
				addrs = append(addrs, ListenAddr{Host: host, Port: port})
			}
		}
	}
	return addrs
}

// WaitPortsFree 等待配置文件声明的全部监听地址（inbound + api）可绑定，返回超时时仍被占用的地址。
func WaitPortsFree(configPath string, timeout time.Duration) []ListenAddr {
	addrs := ListenAddrsOf(configPath)
	if len(addrs) == 0 {
		return nil
	}
	return WaitAddrsFree(addrs, timeout)
}

// WaitAddrsFree 轮询直到所有地址都可被重新绑定或超时，返回超时时仍被占用的地址。
// 判据必须是「实际试绑」而非「能否 connect」，避免停止 accept 但未释放 socket 时的假阴性。
func WaitAddrsFree(addrs []ListenAddr, timeout time.Duration) []ListenAddr {
	var busy []ListenAddr
	pollUntil(timeout, 100*time.Millisecond, func() bool {
		busy = busy[:0]
		for _, a := range addrs {
			if !addrBindable(a) {
				busy = append(busy, a)
			}
		}
		return len(busy) == 0
	})
	return busy
}

// socksPortOf 提取配置中首个可用的 socks inbound 端口，用于启动就绪探测；无则返回 0。
func socksPortOf(configPath string) int {
	_, socksPort := ExtractProxyPorts(configPath)
	return socksPort
}

func portDialable(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// addrBindable 试绑地址后立即释放，判断其是否已真正可用（无任何 socket 占用）。
func addrBindable(a ListenAddr) bool {
	ln, err := net.Listen("tcp", a.String())
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}
