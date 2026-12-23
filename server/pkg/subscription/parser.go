package subscription

import (
	"cmp"
	"fmt"
	"html"
	"log"
	"net/url"
	"strings"

	"v2ray-server/pkg/types"
	"v2ray-server/pkg/utils"
)

const (
	DefaultPort               = 443
	DefaultSecurity           = "auto"
	DefaultRealityFingerprint = "chrome" // REALITY 协议必须提供 fingerprint
	FlowXTLSRprxVision        = "xtls-rprx-vision"
)

// ParseNodesWithDedup 解析节点 URL 列表并按 IdentityKey 去重，返回 (节点列表, 解析失败数)。
func ParseNodesWithDedup(urls []string) ([]*types.ParsedNode, int) {
	failed := 0
	seen := make(map[string]struct{}, len(urls))
	nodes := make([]*types.ParsedNode, 0, len(urls))
	for _, raw := range urls {
		node, err := Parse(raw)
		if err != nil {
			log.Printf("subscription: parse failed for %s: %v", protocolPrefix(raw), err)
			failed++
			continue
		}
		key := node.IdentityKey()
		if _, exists := seen[key]; !exists {
			seen[key] = struct{}{}
			nodes = append(nodes, node)
		}
	}
	return nodes, failed
}

// protocolPrefix 提取协议前缀用于日志，避免暴露 trojan://password@host 等凭证。
func protocolPrefix(raw string) string {
	for _, p := range types.ProtocolPrefixes {
		if strings.HasPrefix(raw, p) {
			return p
		}
	}
	return "unknown://"
}

func Parse(nodeURL string) (*types.ParsedNode, error) {
	nodeURL = cleanNodeURL(nodeURL)
	nodeURL = strings.ReplaceAll(nodeURL, "&amp%3B", "&")
	nodeURL = html.UnescapeString(nodeURL)
	nodeURL = strings.ReplaceAll(nodeURL, "&;", "&") // 修复订阅源 ?security=reality&;encryption=none 格式
	nodeURL = fixStrayPercent(nodeURL)
	nodeURL = encodeHashInQueryValues(nodeURL)
	nodeURL = fixIllegalUserinfoChars(nodeURL)

	var node *types.ParsedNode
	var err error
	switch {
	case strings.HasPrefix(nodeURL, types.PrefixVMess):
		node, err = parseVMess(nodeURL)
	case strings.HasPrefix(nodeURL, types.PrefixVLESS):
		node, err = parseVLESS(nodeURL)
	case strings.HasPrefix(nodeURL, types.PrefixTrojan):
		node, err = parseTrojan(nodeURL)
	case strings.HasPrefix(nodeURL, types.PrefixSS):
		node, err = parseSS(nodeURL)
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", nodeURL)
	}
	if err != nil {
		return nil, err
	}
	node.RawURL = nodeURL
	return node, nil
}

type standardURL struct {
	cred  string
	host  string
	port  int
	name  string
	query url.Values
}

// parseStandardURL 统一解析 vmess(AEAD) / vless / trojan 标准 URI，保留含 ":" 的完整凭证。
func parseStandardURL(nodeURL, proto, credLabel string) (*standardURL, error) {
	u, err := url.Parse(nodeURL)
	if err != nil {
		return nil, fmt.Errorf("%s url parse failed: %w", proto, err)
	}
	cred := ""
	if u.User != nil {
		cred = u.User.Username()
		if pass, hasPass := u.User.Password(); hasPass {
			cred += ":" + pass
		}
	}
	if cred == "" {
		return nil, fmt.Errorf("%s: empty %s", proto, credLabel)
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("%s: empty host", proto)
	}
	return &standardURL{
		cred:  cred,
		host:  host,
		port:  cmp.Or(utils.PortOf(u.Port()), DefaultPort),
		name:  u.Fragment,
		query: u.Query(),
	}, nil
}

func newParsedNode(name, protocol, address string, port int, rawConfig types.Map, transport types.Transport) *types.ParsedNode {
	return &types.ParsedNode{
		Name:      cmp.Or(name, address),
		Protocol:  protocol,
		Address:   address,
		Port:      port,
		RawConfig: rawConfig,
		Transport: transport,
	}
}

func normalizeNetwork(network string) string {
	if network == "" || network == "none" || network == types.NetworkRaw {
		return types.NetworkTCP // 空值、"none" 或 xray-core v25+ raw 别名归一化为 tcp
	}
	return network
}
