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

// parseLogLine 识别 xray 日志级别并剥离其自带的时间戳与级别前缀，保留干净正文。
// 无级别标记时返回 ("", line)；"Failed to start:" 是 xray 启动失败的固定输出，归为 error。
func parseLogLine(line string) (level, cleaned string) {
	for _, m := range logMarkers {
		if idx := strings.Index(line, m.marker); idx >= 0 {
			body := strings.TrimSpace(line[idx+len(m.marker):])
			if body == "" {
				body = strings.TrimSpace(line)
			}
			return m.level, body
		}
	}
	if strings.Contains(line, "Failed to start:") {
		return "error", strings.TrimSpace(line)
	}
	return "", line
}
