package subscription

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"v2ray-server/pkg/types"
	"v2ray-server/pkg/utils"
)

type ssConfig struct {
	Method, Password, Host, Name, PluginOpts string
	Port                                     int
	Transport                                types.Transport
}

func parseSS(nodeURL string) (*types.ParsedNode, error) {
	encoded := strings.TrimPrefix(nodeURL, types.PrefixSS)
	config, err := extractSSConfig(encoded)
	if err != nil {
		return nil, err
	}
	if config.Host == "" || config.Port == 0 {
		return nil, fmt.Errorf("ss parse failed: invalid format (host=%q port=%d)", config.Host, config.Port)
	}
	if config.Method == "" {
		return nil, fmt.Errorf("ss parse failed: empty method")
	}

	return newParsedNode(
		config.Name,
		types.ProtocolShadowsocks,
		config.Host,
		config.Port,
		types.Map{"method": config.Method, "password": config.Password},
		config.Transport,
	), nil
}

func extractSSConfig(encoded string) (*ssConfig, error) {
	config := &ssConfig{}

	if before, frag, ok := strings.Cut(encoded, "#"); ok {
		if name, err := url.PathUnescape(frag); err == nil {
			config.Name = name
		} else {
			config.Name = frag
		}
		encoded = before
	}
	if before, query, ok := strings.Cut(encoded, "?"); ok {
		config.PluginOpts = query
		encoded = before
	}

	if err := parseSSServerInfo(encoded, config); err != nil {
		return nil, err
	}

	if config.PluginOpts != "" {
		applySSPluginSettings(config)
	}
	return config, nil
}

func parseSSServerInfo(encoded string, config *ssConfig) error {
	if strings.Contains(encoded, "@") {
		return parseSSUserServerFormat(encoded, config)
	}
	decoded, err := utils.DecodeBase64(encoded)
	if err != nil {
		return fmt.Errorf("ss: cannot decode %q: %w", truncate(encoded, 50), err)
	}
	if !utf8.Valid(decoded) {
		return fmt.Errorf("ss: content is not valid base64-encoded text: %q", truncate(encoded, 50))
	}
	decodedStr := string(decoded)
	if strings.Contains(decodedStr, "@") {
		return parseSSUserServerFormat(decodedStr, config)
	}
	return fmt.Errorf("ss: invalid format: %q", truncate(decodedStr, 50))
}

func setMethodPassword(config *ssConfig, s string) bool {
	method, pass, ok := strings.Cut(s, ":")
	if !ok {
		return false
	}
	config.Method, config.Password = method, pass
	return true
}

func parseSSUserServerFormat(encoded string, config *ssConfig) error {
	atIdx := strings.LastIndex(encoded, "@")
	if atIdx <= 0 || atIdx == len(encoded)-1 {
		return fmt.Errorf("ss: invalid user@server format: %q", truncate(encoded, 50))
	}
	userPart, serverPart := encoded[:atIdx], encoded[atIdx+1:]

	if err := parseSSUserInfo(userPart, config); err != nil {
		return err
	}

	if host, portStr, err := net.SplitHostPort(serverPart); err == nil {
		config.Host = host
		config.Port = parseLeadingDigits(portStr)
		return nil
	}

	// 兼容尾部带杂质的端口（如 "example.com:443freenettirUnited"）；
	// IPv6 [::1]:443text 的最后一个 : 是端口分隔符（方括号保护地址）
	lastColon := strings.LastIndex(serverPart, ":")
	if lastColon == -1 {
		return fmt.Errorf("ss: missing port in %q", truncate(serverPart, 50))
	}
	config.Host = strings.Trim(serverPart[:lastColon], "[]")
	config.Port = parseLeadingDigits(serverPart[lastColon+1:])
	return nil
}

// parseLeadingDigits 处理端口串尾部杂质（如 "443freenettirUnited" → 443）
func parseLeadingDigits(s string) int {
	if i := strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }); i != -1 {
		s = s[:i]
	}
	port, _ := strconv.Atoi(s)
	return port
}

func parseSSUserInfo(userInfo string, config *ssConfig) error {
	if setMethodPassword(config, userInfo) {
		return nil
	}

	decoded, err := utils.DecodeBase64(userInfo)
	if err != nil {
		// 部分订阅源在 userinfo 中使用 URL 编码（如 %2B 表示 +）
		if unescaped, e := url.PathUnescape(userInfo); e == nil && unescaped != userInfo {
			decoded, err = utils.DecodeBase64(unescaped)
		}
		if err != nil {
			return fmt.Errorf("ss: cannot decode userinfo %q: %w", truncate(userInfo, 50), err)
		}
	}

	// base64 解码可能将非 base64 文本（如 "aes-128-gcm"）解码为二进制乱码。
	// SS method:password 始终是文本，非 UTF-8 说明输入不是 base64 编码的文本。
	if !utf8.Valid(decoded) {
		return fmt.Errorf("ss: userinfo is not valid base64-encoded text: %q", truncate(userInfo, 50))
	}

	userStr := string(decoded)
	if setMethodPassword(config, userStr) {
		return nil
	}
	return fmt.Errorf("ss: cannot determine method from %q", truncate(userStr, 50))
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// parseSIP003PluginOpts 解析 SIP003 plugin 参数（; 分隔的 key=value 对，首段为插件名跳过）
// v2ray-plugin 映射：mode=websocket→type=ws、mode=http→type=tcp+headerType=http、tls→security=tls
func parseSIP003PluginOpts(opts string) url.Values {
	if q, err := url.ParseQuery(opts); err == nil {
		if plugin := q.Get("plugin"); plugin != "" {
			opts = plugin
		}
	}
	// 部分订阅源将 ; 编码为 %3B、= 编码为 %3D，先解码再分割
	if decoded, err := url.PathUnescape(opts); err == nil {
		opts = decoded
	}
	params := url.Values{}
	for i, part := range strings.Split(opts, ";") {
		if i == 0 || part == "" {
			continue // 跳过插件名和空段
		}
		key, value, hasEq := strings.Cut(part, "=")
		if !hasEq {
			if part == "tls" {
				params.Set("security", types.SecurityTLS)
			}
			continue
		}
		switch key {
		case "mode":
			switch value {
			case "websocket":
				params.Set("type", types.NetworkWS)
			case "http":
				params.Set("type", types.NetworkTCP)
				params.Set("headerType", "http")
			}
		case "host", "path", "sni":
			params.Set(key, value)
		}
	}
	return params
}

func applySSPluginSettings(config *ssConfig) {
	config.Transport = buildTransport(parseSIP003PluginOpts(config.PluginOpts), "")
}
