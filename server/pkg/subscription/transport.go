package subscription

import (
	"cmp"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"v2ray-server/pkg/types"
)

// buildTransport 从 URL query 构造 Transport（VLESS/VMess AEAD/Trojan/SS 共用）。
// defaultSecurity 仅在 query 未指定 security 时生效；显式 security=none 保持明文。
func buildTransport(query url.Values, defaultSecurity string) types.Transport {
	transport := types.Transport{Network: normalizeNetwork(query.Get("type"))}

	switch cmp.Or(query.Get("security"), defaultSecurity) {
	case types.SecurityTLS:
		transport.Security = types.SecurityTLS
		transport.TLS = buildTLS(query)
	case types.SecurityReality:
		transport.Security = types.SecurityReality
		transport.Reality = buildReality(query)
	}

	applyNetworkSettings(&transport, query)
	return transport
}

func applyNetworkSettings(transport *types.Transport, query url.Values) {
	switch transport.Network {
	case types.NetworkWS:
		path := mergeEarlyData(cmp.Or(query.Get("path"), query.Get("wspath")), query.Get("ed"))
		transport.WebSocket = buildWebSocket(path, query.Get("host"))
	case types.NetworkGRPC:
		authority := cmp.Or(query.Get("authority"), query.Get("host"))
		multiMode := query.Get("mode") == "multi"
		transport.GRPC = buildGRPC(query.Get("serviceName"), authority, multiMode)
	case types.NetworkXHTTP:
		transport.XHTTP = buildXHTTP(query.Get("path"), query.Get("host"), query.Get("mode"), query.Get("extra"), query.Get("x_padding_bytes"), query.Get("xPaddingKey"))
	case types.NetworkHTTPUpgrade:
		path := mergeEarlyData(query.Get("path"), query.Get("ed"))
		transport.WebSocket = buildWebSocket(path, query.Get("host"))
	case types.NetworkTCP:
		transport.TCP = buildTCP(query.Get("headerType"), query.Get("path"), query.Get("host"))
	}
}

func buildTLS(query url.Values) *types.TLSConfig {
	sni := resolveSNI(query)
	fp := cmp.Or(query.Get("fingerprint"), query.Get("fp"))
	alpnList := normalizeALPN(query.Get("alpn"))
	ech := query.Get("ech")
	vcn := query.Get("vcn")
	pcs := query.Get("pcs")
	if sni == "" && fp == "" && len(alpnList) == 0 && ech == "" && vcn == "" && pcs == "" {
		return nil
	}
	return &types.TLSConfig{
		ServerName:           sni,
		Fingerprint:          fp,
		ALPN:                 alpnList,
		ECHConfigList:        ech,
		VerifyPeerCertByName: vcn,
		PinnedPeerCertSha256: pcs,
	}
}

func buildReality(query url.Values) *types.RealityConfig {
	cfg := &types.RealityConfig{}
	hasAny := false
	if sni := resolveSNI(query); sni != "" {
		cfg.ServerName = sni
		hasAny = true
	}
	if v := cmp.Or(query.Get("publicKey"), query.Get("pbk")); v != "" {
		cfg.PublicKey = v
		hasAny = true
	}
	if v := cmp.Or(query.Get("shortId"), query.Get("sid")); v != "" {
		cfg.ShortID = v
		hasAny = true
	}
	if v := query.Get("spx"); v != "" {
		cfg.SpiderX = v
		hasAny = true
	}
	if v := query.Get("pqv"); v != "" {
		cfg.Mldsa65Verify = v
		hasAny = true
	}
	if v := cmp.Or(query.Get("fingerprint"), query.Get("fp")); v != "" {
		cfg.Fingerprint = v
		hasAny = true
	} else {
		cfg.Fingerprint = DefaultRealityFingerprint
	}
	if !hasAny {
		return nil
	}
	return cfg
}

// resolveSNI: sni → peer → host
func resolveSNI(query url.Values) string {
	return cmp.Or(query.Get("sni"), query.Get("peer"), query.Get("host"))
}

// normalizeALPN 处理 query（string）或 VMess JSON（string/[]any）的 alpn
func normalizeALPN(v any) []string {
	var raw []string
	switch a := v.(type) {
	case string:
		if a == "" {
			return nil
		}
		for _, p := range strings.Split(a, ",") {
			raw = append(raw, strings.TrimSpace(p))
		}
	case []any:
		for _, item := range a {
			if s, ok := item.(string); ok {
				raw = append(raw, s)
			}
		}
	default:
		return nil
	}
	result := make([]string, 0, len(raw))
	for _, s := range raw {
		if s != "" {
			result = append(result, s)
		}
	}
	return result
}

func buildWebSocket(path, host string) *types.WebSocketConfig {
	return &types.WebSocketConfig{Path: cmp.Or(path, "/"), Host: host}
}

func buildGRPC(serviceName, authority string, multiMode bool) *types.GRPCConfig {
	if serviceName == "" && authority == "" && !multiMode {
		return nil
	}
	return &types.GRPCConfig{ServiceName: serviceName, Authority: authority, MultiMode: multiMode}
}

func buildXHTTP(path, host, mode, extra, xPaddingBytes, xPaddingKey string) *types.XHTTPConfig {
	cfg := &types.XHTTPConfig{Path: cmp.Or(path, "/"), Host: host, Mode: mode, XPaddingKey: xPaddingKey}
	if extra != "" {
		var extraMap types.Map
		if json.Unmarshal([]byte(extra), &extraMap) == nil {
			cfg.Extra = extraMap
		}
	}
	if pb := parseXPaddingBytes(xPaddingBytes); pb != nil {
		cfg.XPaddingBytes = pb
	}
	return cfg
}

func buildTCP(headerType, path, host string) *types.TCPConfig {
	if headerType != "http" {
		return nil
	}
	return &types.TCPConfig{HeaderType: headerType, Path: path, Host: host}
}

// mergeEarlyData 把顶层 query 的 ed 参数合并到 path 的 query 中（xray-core 从 path 解析 ed）。
func mergeEarlyData(path, ed string) string {
	if ed == "" {
		return path
	}
	if path == "" {
		path = "/"
	}
	if u, err := url.Parse(path); err == nil {
		q := u.Query()
		if q.Get("ed") != "" {
			return path
		}
		q.Set("ed", ed)
		u.RawQuery = q.Encode()
		return u.String()
	}
	if strings.Contains(path, "?") {
		return path + "&ed=" + ed
	}
	return path + "?ed=" + ed
}

// parseXPaddingBytes 解析 x_padding_bytes URL 参数为 xray-core Int32Range。
func parseXPaddingBytes(s string) types.Map {
	if s == "" {
		return nil
	}
	minStr, maxStr, hasRange := strings.Cut(s, "-")
	minVal, err := strconv.Atoi(minStr)
	if err != nil || minVal <= 0 {
		return nil
	}
	maxVal := minVal
	if hasRange {
		maxVal, err = strconv.Atoi(maxStr)
		if err != nil || maxVal <= 0 {
			return nil
		}
	}
	return types.Map{"min": minVal, "max": maxVal}
}
