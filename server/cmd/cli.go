package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"v2ray-server/internal/config"
	"v2ray-server/internal/service"
)

func runCLI(args []string) error {
	baseURL := cliBaseURL()
	cmd, rest := args[0], args[1:]

	switch cmd {
	case "-h", "--help", "help":
		printCLIUsage()
		return nil
	case "status":
		return cliStatus(baseURL)
	case "start":
		return cliAction(http.MethodPost, baseURL+"/api/xray/runtime/start", nil, "Xray 已启动")
	case "stop":
		return cliAction(http.MethodPost, baseURL+"/api/xray/runtime/stop", nil, "Xray 已停止")
	case "tun":
		on, err := parseOnOff(rest, "vxray tun <on|off>")
		if err != nil {
			return err
		}
		if on {
			return cliAction(http.MethodPost, baseURL+"/api/tun/enable", nil, "TUN 模式已开启")
		}
		return cliAction(http.MethodPost, baseURL+"/api/tun/disable", nil, "TUN 模式已关闭")
	case "proxy":
		on, err := parseOnOff(rest, "vxray proxy <on|off>")
		if err != nil {
			return err
		}
		msg := "系统代理已关闭"
		if on {
			msg = "系统代理已开启"
		}
		return cliAction(http.MethodPost, baseURL+"/api/proxy/toggle", map[string]any{"enabled": on}, msg)
	case "mode":
		if len(rest) != 1 || !config.IsValidRoutingMode(rest[0]) {
			return fmt.Errorf("usage: vxray mode <rule|global|direct>")
		}
		return cliAction(http.MethodPut, baseURL+"/api/xray/routing-mode", map[string]any{"mode": rest[0]}, "已切换路由模式: "+rest[0])
	case "auto":
		return cliAutoSelect(baseURL)
	case "egress":
		return cliEgress(baseURL)
	default:
		printCLIUsage()
		return fmt.Errorf("unknown command: %s", cmd)
	}
}

func parseOnOff(args []string, usage string) (bool, error) {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return false, fmt.Errorf("usage: %s", usage)
	}
	return args[0] == "on", nil
}

func cliBaseURL() string {
	meta := config.LoadSystemMeta()
	return fmt.Sprintf("http://%s:%d", meta.Server.Host, meta.Server.Port)
}

func printCLIUsage() {
	fmt.Println(`Usage: vxray [command]

Without arguments, starts the vxray server.

Commands:
  status                    查看运行状态、当前节点与统计
  start | stop              启停 Xray 核心
  tun <on|off>              开关 TUN 模式
  proxy <on|off>            开关系统代理
  mode <rule|global|direct> 切换路由模式
  auto                      自动优选节点
  egress                    探测当前节点出口 IP 与地区`)
}

type apiEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func cliRequest(method, url string, body any, accept string, timeout time.Duration) (*http.Response, error) {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 vxray 服务失败（请确认服务已启动）: %w", err)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		var env apiEnvelope
		if json.NewDecoder(resp.Body).Decode(&env) == nil && env.Message != "" {
			return nil, fmt.Errorf("%s", env.Message)
		}
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func cliDoJSON(method, url string, body any, timeout time.Duration) (json.RawMessage, error) {
	resp, err := cliRequest(method, url, body, "", timeout)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var env apiEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, err
	}
	if env.Code != 0 {
		if env.Message != "" {
			return nil, fmt.Errorf("%s", env.Message)
		}
		return nil, fmt.Errorf("API error code %d", env.Code)
	}
	return env.Data, nil
}

func cliAction(method, url string, body any, okMsg string) error {
	if _, err := cliDoJSON(method, url, body, 60*time.Second); err != nil {
		return err
	}
	fmt.Println(okMsg)
	return nil
}

func cliStatus(baseURL string) error {
	data, err := cliDoJSON(http.MethodGet, baseURL+"/api/console", nil, 5*time.Second)
	if err != nil {
		return err
	}
	var snap struct {
		NodeSummary service.NodeSummary `json:"node_summary"`
		Runtime     struct {
			Running     bool   `json:"running"`
			TunEnabled  bool   `json:"tun_enabled"`
			RoutingMode string `json:"routing_mode"`
			XrayVersion string `json:"xray_version"`
			Proxy       struct {
				Enabled   bool `json:"enabled"`
				HTTPPort  int  `json:"http_port"`
				SOCKSPort int  `json:"socks_port"`
			} `json:"proxy"`
			CurrentNode *service.NodeInfo `json:"current_node"`
		} `json:"runtime"`
	}
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}
	r := snap.Runtime
	state := "已停止"
	if r.Running {
		takeover := "本地端口"
		if r.TunEnabled {
			takeover = "TUN"
		} else if r.Proxy.Enabled {
			takeover = "系统代理"
		}
		state = fmt.Sprintf("运行中 (%s / %s)", takeover, r.RoutingMode)
	}
	nodeStr := "无"
	if r.CurrentNode != nil {
		latencyStr := "未测速"
		if r.CurrentNode.Latency != 0 {
			latencyStr = fmt.Sprintf("%dms", r.CurrentNode.Latency)
		}
		nodeStr = fmt.Sprintf("%s [%s, %s]", r.CurrentNode.Name, r.CurrentNode.Protocol, latencyStr)
	}
	fmt.Printf("状态:   %s\n", state)
	fmt.Printf("版本:   Xray %s\n", r.XrayVersion)
	fmt.Printf("节点:   %s\n", nodeStr)
	fmt.Printf("端口:   HTTP %d / SOCKS %d\n", r.Proxy.HTTPPort, r.Proxy.SOCKSPort)
	fmt.Printf("统计:   全部 %d / 可用 %d / 待测 %d / 超时 %d\n",
		snap.NodeSummary.All, snap.NodeSummary.Available, snap.NodeSummary.Pending, snap.NodeSummary.Timeout)
	return nil
}

func cliEgress(baseURL string) error {
	data, err := cliDoJSON(http.MethodGet, baseURL+"/api/xray/egress", nil, 15*time.Second)
	if err != nil {
		return err
	}
	var info service.EgressInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return err
	}
	loc := strings.TrimSpace(strings.Join([]string{info.CountryCode, info.City}, " "))
	fmt.Printf("IP:     %s\n", info.IP)
	if loc != "" {
		fmt.Printf("地区:   %s\n", loc)
	}
	if info.Org != "" {
		fmt.Printf("组织:   %s\n", info.Org)
	}
	return nil
}

func cliAutoSelect(baseURL string) error {
	resp, err := cliRequest(http.MethodPost, baseURL+"/api/xray/speedtest/websites/auto", map[string]any{}, "text/event-stream", 0)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var p service.OperationProgress
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &p) != nil {
			continue
		}
		if p.Status == "running" {
			fmt.Printf("\r[%d/%d] %s\033[K", p.Completed, p.Total, p.Message)
		} else {
			fmt.Printf("\r%s\033[K\n", p.Message)
		}
	}
	return scanner.Err()
}
