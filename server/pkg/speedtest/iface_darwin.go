//go:build darwin

package speedtest

import (
	"net"
	"os/exec"
	"strings"
	"syscall"
)

const (
	// tunInterfaceName 与 pkg/xray/config.go 中 utun 设备名一致，
	// 仅在该设备存在（TUN 开启）时绑定物理网卡，用户态下零额外开销。
	tunInterfaceName = "utun111"

	// macOS <netinet/in.h> & <netinet6/in6.h>
	ipBoundIF   = 25
	ipv6BoundIF = 125
)

// bypassTunInterface 在 TUN 网卡（utun111）活跃时返回默认物理出口网卡名（如 en0），
// 使测速连接绕过 TUN 直连目标节点；TUN 未开启时返回空串。
func bypassTunInterface() string {
	if _, err := net.InterfaceByName(tunInterfaceName); err != nil {
		return ""
	}
	return defaultPhysicalInterface()
}

func defaultPhysicalInterface() string {
	out, err := exec.Command("netstat", "-rn", "-f", "inet").Output()
	if err != nil {
		return ""
	}
	return parseDefaultPhysicalInterface(string(out))
}

func parseDefaultPhysicalInterface(routeTable string) string {
	for line := range strings.Lines(routeTable) {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] != "default" {
			continue
		}
		name := fields[3]
		if strings.HasPrefix(name, "utun") || strings.HasPrefix(name, "lo") {
			continue
		}
		if ifi, err := net.InterfaceByName(name); err == nil && ifi.Flags&net.FlagUp != 0 {
			return name
		}
	}
	return ""
}

func newDialer(bindIface string) *net.Dialer {
	if bindIface == "" {
		return &net.Dialer{}
	}
	ifi, err := net.InterfaceByName(bindIface)
	if err != nil || ifi.Index <= 0 {
		return &net.Dialer{}
	}
	idx := ifi.Index
	return &net.Dialer{
		Control: func(network, _ string, c syscall.RawConn) error {
			var sockErr error
			if err := c.Control(func(fd uintptr) {
				if strings.HasSuffix(network, "6") {
					sockErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, ipv6BoundIF, idx)
				} else {
					sockErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, ipBoundIF, idx)
				}
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
}
