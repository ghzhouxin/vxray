package speedtest

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"v2ray-server/pkg/types"

	xraynet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/core"
	_ "github.com/xtls/xray-core/main/distro/all"
)

const (
	defaultTargetURL = "https://www.google.com/generate_204"
	probeUserAgent   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"
)

type Result struct {
	NodeID  uint
	Latency int64
	Error   string
}

// Target 描述一次多目标测速中的单个 URL；Required=true 时先测且任一失败即早停。
type Target struct {
	URL      string
	Required bool
}

func failResult(nodeID uint, msg string) Result {
	return Result{NodeID: nodeID, Latency: -1, Error: msg}
}

// Node 携带延迟构建的 outbound 与 TCP 预筛所需的结构化字段，
// 免去在预筛前为大量失效节点分配 outbound map。
type Node struct {
	ID            uint
	BuildOutbound func() types.Map
	Addr          string // 预筛直连地址；空则跳过预筛
	Port          int
	TLSHost       string // security==tls 时为 SNI，否则空
}

type Config interface {
	TargetURL() string
	Timeout() time.Duration
	Concurrency() int
}

type SpeedTest struct {
	cfg Config
}

func New(cfg Config) *SpeedTest {
	return &SpeedTest{cfg: cfg}
}

// TestTargets 是唯一测速原语：仅创建一次临时 core.Instance，按 Required 优先早停策略测目标列表。
// 返回值 requiredOK 在全部 Required 目标均通过（或无 Required 目标）时为 true。
func (st *SpeedTest) TestTargets(ctx context.Context, outbound types.Map, targets []Target) ([]Result, bool) {
	return st.testTargets(ctx, outbound, targets, bypassTunInterface())
}

func (st *SpeedTest) testTargets(ctx context.Context, outbound types.Map, targets []Target, bindIface string) ([]Result, bool) {
	results := make([]Result, len(targets))
	if len(targets) == 0 {
		return results, true
	}
	if outbound == nil {
		for i := range results {
			results[i] = failResult(0, "outbound config is nil")
		}
		return results, false
	}

	instance, err := st.createInstance(outbound, bindIface)
	if err != nil {
		for i := range results {
			results[i] = failResult(0, err.Error())
		}
		return results, false
	}
	defer closeInstance(instance)

	var reqIdx, optIdx []int
	for i, t := range targets {
		if t.Required {
			reqIdx = append(reqIdx, i)
		} else {
			optIdx = append(optIdx, i)
		}
	}

	if len(reqIdx) > 0 {
		st.measureBatch(ctx, instance, targets, reqIdx, results)
		for _, idx := range reqIdx {
			if results[idx].Error != "" || results[idx].Latency <= 0 {
				return results, false
			}
		}
	}
	if len(optIdx) > 0 {
		st.measureBatch(ctx, instance, targets, optIdx, results)
	}
	return results, true
}

func (st *SpeedTest) measureBatch(ctx context.Context, instance *core.Instance, targets []Target, indices []int, results []Result) {
	if len(indices) == 1 {
		idx := indices[0]
		results[idx] = safeMeasure(0, func() (int64, error) {
			return st.measureTargetViaInstance(ctx, instance, targets[idx].URL)
		})
		return
	}

	sem := make(chan struct{}, min(len(indices), 4))
	var wg sync.WaitGroup
	for _, idx := range indices {
		if ctx.Err() != nil {
			results[idx] = failResult(0, ctx.Err().Error())
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			results[idx] = failResult(0, ctx.Err().Error())
			continue
		}
		i := idx
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			results[i] = safeMeasure(0, func() (int64, error) {
				return st.measureTargetViaInstance(ctx, instance, targets[i].URL)
			})
		}()
	}
	wg.Wait()
}

// safeMeasure 执行一次测量并转 Result；xray core 的调用路径可能 panic，统一兜底。
func safeMeasure(nodeID uint, measure func() (int64, error)) (result Result) {
	defer func() {
		if r := recover(); r != nil {
			result = failResult(nodeID, fmt.Sprintf("speedtest panic: %v", r))
		}
	}()
	latency, err := measure()
	if err != nil {
		return failResult(nodeID, err.Error())
	}
	return Result{NodeID: nodeID, Latency: latency}
}

func closeInstance(instance *core.Instance) {
	defer func() { _ = recover() }()
	_ = instance.Close()
}

// TestNodes 并发测速节点：TCP+TLS 预筛快速淘汰死节点，通过者进入单实例延迟测量，
// 每个节点完成后通过 onResult 同步交付结果。支持 ctx 取消。
func (st *SpeedTest) TestNodes(ctx context.Context, nodes []Node, onResult func(Result)) {
	if len(nodes) == 0 || ctx.Err() != nil {
		return
	}
	bindIface := bypassTunInterface()
	passedChan := make(chan Node, st.cfg.Concurrency())
	go func() {
		st.tcpPrescreen(ctx, nodes, bindIface, passedChan, onResult)
		close(passedChan)
	}()
	st.testOutbounds(ctx, passedChan, bindIface, onResult)
}

func (st *SpeedTest) tcpPrescreen(ctx context.Context, nodes []Node, bindIface string, passedChan chan<- Node, onResult func(Result)) {
	const (
		prescreenFactor = 2
		maxPrescreen    = 256
		maxPrescreenTTL = 2 * time.Second
	)
	concurrency := min(st.cfg.Concurrency()*prescreenFactor, maxPrescreen)
	budget := min(st.cfg.Timeout()/2, maxPrescreenTTL)
	if budget <= 0 {
		budget = time.Second
	}
	dialer := newDialer(bindIface)

	var wg sync.WaitGroup
	sem := make(chan struct{}, concurrency)
	for _, node := range nodes {
		if ctx.Err() != nil {
			break
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		wg.Add(1)
		go func(n Node) {
			defer func() { <-sem; wg.Done() }()
			if err := prescreenNode(ctx, dialer, n, budget); err != nil {
				if ctx.Err() != nil {
					return
				}
				if onResult != nil {
					onResult(failResult(n.ID, err.Error()))
				}
				return
			}
			select {
			case passedChan <- n:
			case <-ctx.Done():
			}
		}(node)
	}
	wg.Wait()
}

func prescreenNode(parent context.Context, dialer *net.Dialer, n Node, budget time.Duration) error {
	if n.Addr == "" || n.Port == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()

	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(n.Addr, strconv.Itoa(n.Port)))
	if err != nil {
		return fmt.Errorf("tcp prescreen: %w", err)
	}
	defer conn.Close()

	if n.TLSHost != "" {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: n.TLSHost, InsecureSkipVerify: true})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("tls prescreen: %w", err)
		}
	}
	return nil
}

func (st *SpeedTest) testOutbounds(ctx context.Context, passedChan <-chan Node, bindIface string, onResult func(Result)) {
	sem := make(chan struct{}, st.cfg.Concurrency())
	targets := []Target{{URL: st.getTargetURL()}}

	var wg sync.WaitGroup
	for node := range passedChan {
		if ctx.Err() != nil {
			break
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		n := node
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			var outbound types.Map
			if n.BuildOutbound != nil {
				outbound = n.BuildOutbound()
			}
			res, _ := st.testTargets(ctx, outbound, targets, bindIface)
			r := res[0]
			r.NodeID = n.ID
			if ctx.Err() != nil && r.Error != "" {
				return
			}
			if onResult != nil {
				onResult(r)
			}
		}()
	}
	wg.Wait()
}

func (st *SpeedTest) getTargetURL() string {
	return cmp.Or(st.cfg.TargetURL(), defaultTargetURL)
}

func (st *SpeedTest) createInstance(outbound types.Map, bindIface string) (*core.Instance, error) {
	cfg := map[string]any{
		"log": map[string]any{"loglevel": "none"},
		"outbounds": []any{
			withBoundInterface(outbound, bindIface),
			map[string]any{"protocol": "freedom", "tag": "direct"},
		},
	}

	jsonCfg, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("marshal config: %w", err)
	}

	instance, err := core.StartInstance("json", jsonCfg)
	if err != nil {
		return nil, fmt.Errorf("start instance: %w", err)
	}
	return instance, nil
}

func cloneMapField(m types.Map, key string) types.Map {
	switch v := m[key].(type) {
	case types.Map:
		return maps.Clone(v)
	case map[string]any:
		return maps.Clone(types.Map(v))
	default:
		return types.Map{}
	}
}

func withBoundInterface(outbound types.Map, iface string) types.Map {
	if iface == "" || outbound == nil {
		return outbound
	}
	cloned := maps.Clone(outbound)
	ss := cloneMapField(cloned, "streamSettings")
	sockopt := cloneMapField(ss, "sockopt")
	sockopt["interface"] = iface
	ss["sockopt"] = sockopt
	cloned["streamSettings"] = ss
	return cloned
}

// FetchViaOutbound 经独立临时 core.Instance 发起单次 HTTP GET（用于出口 IP 探测等轻量请求）。
func (st *SpeedTest) FetchViaOutbound(ctx context.Context, outbound types.Map, targetURL string, timeout time.Duration) ([]byte, error) {
	if outbound == nil {
		return nil, fmt.Errorf("outbound config is nil")
	}
	instance, err := st.createInstance(outbound, bypassTunInterface())
	if err != nil {
		return nil, err
	}
	defer closeInstance(instance)

	tr := newInstanceTransport(instance)
	defer tr.CloseIdleConnections()

	client := &http.Client{Transport: tr, Timeout: timeout}
	req, err := newProbeRequest(ctx, targetURL)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("bad status: %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func newInstanceTransport(instance *core.Instance) *http.Transport {
	return &http.Transport{
		DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			dest, err := xraynet.ParseDestination(fmt.Sprintf("%s:%s", network, addr))
			if err != nil {
				return nil, err
			}
			return core.Dial(dialCtx, instance, dest)
		},
	}
}

func newProbeRequest(ctx context.Context, targetURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", probeUserAgent)
	return req, nil
}

func (st *SpeedTest) measureTargetViaInstance(ctx context.Context, instance *core.Instance, targetURL string) (int64, error) {
	tr := newInstanceTransport(instance)
	defer tr.CloseIdleConnections()
	return st.measureWithClient(ctx, tr, st.cfg.Timeout(), cmp.Or(targetURL, st.getTargetURL()))
}

// measureWithClient 采用 Fail-Fast best-of-2（对齐 v2rayNG）：
// 第 1 次失败/超时立即返回，不再对失效节点空等第 2 轮超时；
// 仅当第 1 次成功时，复用 keep-alive 连接补测第 2 次并取较小 RTT。
func (st *SpeedTest) measureWithClient(ctx context.Context, tr *http.Transport, timeout time.Duration, targetURL string) (int64, error) {
	client := &http.Client{Transport: tr, Timeout: timeout}

	probe := func() (int64, error) {
		if ctx.Err() != nil {
			return -1, ctx.Err()
		}
		req, err := newProbeRequest(ctx, targetURL)
		if err != nil {
			return -1, err
		}

		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			return -1, err
		}
		elapsed := time.Since(start)
		// 排空 body 后再关：不排空会丢弃 keep-alive 连接，第二次仍是冷连接。
		// 计时已结束，body 大小不污染延迟值。
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()

		if resp.StatusCode < 200 || resp.StatusCode >= 400 {
			return -1, fmt.Errorf("bad status: %d", resp.StatusCode)
		}
		return elapsed.Milliseconds(), nil
	}

	first, err := probe()
	if err != nil {
		return -1, err
	}
	if second, err := probe(); err == nil && second < first {
		return second, nil
	}
	return first, nil
}
