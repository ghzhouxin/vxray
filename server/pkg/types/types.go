package types

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

type Map map[string]any

func (m Map) Value() (driver.Value, error) {
	if m == nil {
		return nil, nil
	}
	return json.Marshal(m)
}

func (m *Map) Scan(value any) error {
	if value == nil {
		*m = nil
		return nil
	}
	data, ok := value.([]byte)
	if !ok {
		return errors.New("type assertion to []byte failed")
	}
	return json.Unmarshal(data, m)
}

type ParsedNode struct {
	Name      string
	Protocol  string
	Address   string
	Port      int
	RawURL    string
	RawConfig Map
	Transport Transport
}

// IdentityKey 按服务端点去重：address:port:protocol。不含凭据（uuid/password），
// 否则同一服务器多账号会被误判为不同节点。
func IdentityKey(address string, port int, protocol string) string {
	return address + ":" + strconv.Itoa(port) + ":" + protocol
}

func (n *ParsedNode) IdentityKey() string {
	return IdentityKey(n.Address, n.Port, n.Protocol)
}

const (
	ProtocolVMess       = "vmess"
	ProtocolVLESS       = "vless"
	ProtocolTrojan      = "trojan"
	ProtocolShadowsocks = "shadowsocks"
)

// Network / Security 传输层常量，作为 subscription/clash/xray 三方的单一真源。
const (
	NetworkTCP         = "tcp"
	NetworkWS          = "ws"
	NetworkGRPC        = "grpc"
	NetworkHTTPUpgrade = "httpupgrade"
	NetworkXHTTP       = "xhttp"
	NetworkRaw         = "raw" // xray-core v25+ 中 tcp 的别名
	SecurityTLS        = "tls"
	SecurityReality    = "reality"
)

func ProtocolLabel(protocol string) string {
	if protocol == ProtocolShadowsocks {
		return "SS"
	}
	return strings.ToUpper(protocol)
}

const (
	PrefixVMess  = "vmess://"
	PrefixVLESS  = "vless://"
	PrefixTrojan = "trojan://"
	PrefixSS     = "ss://"
	PrefixSSR    = "ssr://"
)

var ProtocolPrefixes = []string{
	PrefixVMess,
	PrefixVLESS,
	PrefixTrojan,
	PrefixSS,
	PrefixSSR,
}
