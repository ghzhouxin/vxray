package proxy

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

type ProxySettings struct {
	Host      string
	HTTPPort  int
	SOCKSPort int
}

type Options struct {
	HTTPPort     int
	SOCKSPort    int
	PortProvider func() (httpPort, socksPort int)
}

type Manager struct {
	mu           sync.Mutex
	enabled      atomic.Bool
	defaults     ProxySettings
	portProvider func() (int, int)
}

func NewManager(opts Options) *Manager {
	m := &Manager{
		defaults: ProxySettings{
			Host:      "127.0.0.1",
			HTTPPort:  opts.HTTPPort,
			SOCKSPort: opts.SOCKSPort,
		},
		portProvider: opts.PortProvider,
	}
	if runtime.GOOS == "darwin" {
		m.enabled.Store(m.detectMacOSProxy())
	}
	return m
}

func (m *Manager) currentSettings() ProxySettings {
	s := m.defaults
	if m.portProvider != nil {
		httpPort, socksPort := m.portProvider()
		if httpPort > 0 {
			s.HTTPPort = httpPort
		}
		if socksPort > 0 {
			s.SOCKSPort = socksPort
		}
	}
	return s
}

func (m *Manager) IsEnabled() bool {
	return m.enabled.Load()
}

func (m *Manager) Toggle(enable bool) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", fmt.Errorf("system proxy only supported on macOS")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	settings := m.currentSettings()
	if enable && settings.HTTPPort <= 0 && settings.SOCKSPort <= 0 {
		return "", fmt.Errorf("no http or socks inbound port configured in xray")
	}
	if err := m.setMacOSProxy(settings, enable); err != nil {
		return "", err
	}

	m.enabled.Store(enable)
	if enable {
		return "system proxy enabled", nil
	}
	return "system proxy disabled", nil
}

func (m *Manager) detectMacOSProxy() bool {
	services, err := m.getNetworkServices()
	if err != nil {
		return false
	}
	s := m.currentSettings()
	for _, svc := range services {
		if s.HTTPPort > 0 && isServiceProxyActive("getwebproxy", svc, s.Host, s.HTTPPort) {
			return true
		}
		if s.SOCKSPort > 0 && isServiceProxyActive("getsocksfirewallproxy", svc, s.Host, s.SOCKSPort) {
			return true
		}
	}
	return false
}

func isServiceProxyActive(subcmd, service, host string, port int) bool {
	out, err := exec.Command("networksetup", "-"+subcmd, service).Output()
	if err != nil {
		return false
	}
	var enabled, matchHost, matchPort bool
	portStr := strconv.Itoa(port)
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "Enabled":
			enabled = strings.EqualFold(v, "Yes")
		case "Server":
			matchHost = v == host
		case "Port":
			matchPort = v == portStr
		}
	}
	return enabled && matchHost && matchPort
}

func (m *Manager) setMacOSProxy(settings ProxySettings, enable bool) error {
	services, err := m.getNetworkServices()
	if err != nil {
		return err
	}

	enableHTTP := enable && settings.HTTPPort > 0
	enableSOCKS := enable && settings.SOCKSPort > 0
	var errs []error
	for _, s := range services {
		// -setwebproxy/-setsecurewebproxy/-setsocksfirewallproxy 会同时开启对应代理状态，
		// 仅在关闭时调用 -set*proxystate off，开启场景命令数减半。
		if enableHTTP {
			p := strconv.Itoa(settings.HTTPPort)
			runProxyCmd(&errs, "-setwebproxy", s, settings.Host, p)
			runProxyCmd(&errs, "-setsecurewebproxy", s, settings.Host, p)
		} else {
			runProxyCmd(&errs, "-setwebproxystate", s, "off")
			runProxyCmd(&errs, "-setsecurewebproxystate", s, "off")
		}
		if enableSOCKS {
			runProxyCmd(&errs, "-setsocksfirewallproxy", s, settings.Host, strconv.Itoa(settings.SOCKSPort))
		} else {
			runProxyCmd(&errs, "-setsocksfirewallproxystate", s, "off")
		}
	}
	return errors.Join(errs...)
}

func runProxyCmd(errs *[]error, args ...string) {
	if err := exec.Command("networksetup", args...).Run(); err != nil {
		*errs = append(*errs, fmt.Errorf("networksetup %s: %w", strings.Join(args, " "), err))
	}
}

func (m *Manager) getNetworkServices() ([]string, error) {
	output, err := exec.Command("networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return nil, err
	}

	var services []string
	for i, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if i > 0 && line != "" && !strings.HasPrefix(line, "*") {
			services = append(services, line)
		}
	}
	return services, nil
}
