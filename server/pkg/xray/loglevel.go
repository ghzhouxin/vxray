package xray

import "strings"

var logMarkers = []struct {
	marker string
	level  string
}{
	{"[Error]", "error"},
	{"[Warning]", "warn"},
	{"[Info]", "info"},
	{"[Debug]", "debug"},
}

// AccessEntry 表示一条从 Xray Access Log 解析出的流量路由记录（纯内存排障，不落库）。
type AccessEntry struct {
	Inbound  string
	Target   string
	Outbound string
	Rejected bool
}

// parseLogLine 识别 xray 日志级别并剥离其自带的时间戳与级别前缀，保留干净正文。
// 无级别标记时返回 ("", line)；"Failed to start:" 归为 error；"core: Xray ... started" 降为 info。
func parseLogLine(line string) (level, cleaned string) {
	for _, m := range logMarkers {
		if idx := strings.Index(line, m.marker); idx >= 0 {
			body := strings.TrimSpace(line[idx+len(m.marker):])
			if body == "" {
				body = strings.TrimSpace(line)
			}
			lvl := m.level
			if lvl == "warn" && strings.HasPrefix(body, "core: Xray ") && strings.HasSuffix(body, " started") {
				lvl = "info"
			}
			return lvl, body
		}
	}
	if strings.Contains(line, "Failed to start:") {
		return "error", strings.TrimSpace(line)
	}
	return "", line
}

// ParseAccessLine 解析 Xray 原生 Access Log：
//
//	"2026/12/16 12:48:28.989 from tcp:127.0.0.1:57633 accepted tcp:aicode.googleapis.com:443 [socks-in -> proxy]"
//	"2026/12/16 12:49:17.323 from 127.0.0.1:57650 accepted //auth.openai.com:443 [http-in -> proxy]"
//	"2026/12/16 12:49:17.323 from 127.0.0.1:57650 rejected ..."
func ParseAccessLine(line string) (AccessEntry, bool) {
	if idx := strings.Index(line, " accepted "); idx >= 0 {
		rest := strings.TrimSpace(line[idx+len(" accepted "):])
		bracketStart := strings.LastIndexByte(rest, '[')
		bracketEnd := strings.LastIndexByte(rest, ']')
		if bracketStart < 0 || bracketEnd <= bracketStart {
			return AccessEntry{}, false
		}
		target := cleanAccessTarget(strings.TrimSpace(rest[:bracketStart]))
		route := rest[bracketStart+1 : bracketEnd]
		inbound, outbound := splitRoute(route)
		if target == "" || outbound == "" {
			return AccessEntry{}, false
		}
		return AccessEntry{
			Inbound:  inbound,
			Target:   target,
			Outbound: outbound,
		}, true
	}

	if idx := strings.Index(line, " rejected "); idx >= 0 {
		reason := strings.TrimSpace(line[idx+len(" rejected "):])
		if reason == "" {
			return AccessEntry{}, false
		}
		return AccessEntry{
			Target:   reason,
			Outbound: "block",
			Rejected: true,
		}, true
	}
	return AccessEntry{}, false
}

func cleanAccessTarget(s string) string {
	s = strings.TrimPrefix(s, "tcp:")
	s = strings.TrimPrefix(s, "udp:")
	s = strings.TrimPrefix(s, "//")
	return s
}

func splitRoute(route string) (inbound, outbound string) {
	for _, sep := range []string{" -> ", " >> "} {
		if parts := strings.SplitN(route, sep, 2); len(parts) == 2 {
			return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		}
	}
	return "", strings.TrimSpace(route)
}
