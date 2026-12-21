package constants

import (
	"time"

	"v2ray-server/pkg/types"
)

const (
	LatencyTimeout  = -1
	LatencyUntested = 0
	LatencyMinValid = 1
)

const (
	LatencyStatusPending   = "pending"
	LatencyStatusAvailable = "available"
	LatencyStatusTimeout   = "timeout"
)

func LatencyStatus(latency int64) string {
	switch {
	case latency >= LatencyMinValid:
		return LatencyStatusAvailable
	case latency == LatencyTimeout:
		return LatencyStatusTimeout
	default:
		return LatencyStatusPending
	}
}

const (
	DefaultLogPageSize = 50
	NodeBatchSize      = 50
)

const (
	SQLiteBusyTimeoutMs = 5000
)

const (
	ShutdownTimeout    = 2 * time.Second
	ClashTopNodesLimit = 32
	ProxyHTTPPort      = 18889
	ProxySOCKSPort     = 18888
	XrayAPIPort        = 18890
)

const (
	TagApp          = "app"
	TagSpeedtest    = "speed"
	TagSubscription = "subs"
	TagXray         = "xray"
	TagGeo          = "geo"
	TagTun          = "tun"
)

const (
	LevelInfo  = "info"
	LevelWarn  = "warn"
	LevelError = "error"
)

var NodeProtocols = []string{
	types.ProtocolVLESS,
	types.ProtocolVMess,
	types.ProtocolTrojan,
	types.ProtocolShadowsocks,
}
