package speedtest

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"v2ray-server/pkg/types"

	xraynet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/core"
	_ "github.com/xtls/xray-core/main/distro/all"
)

const defaultTargetURL = "https://www.google.com/generate_204"

type Result struct {
	NodeID  uint
	Latency int64
	Error   string
}

// failResult 统一构造失败结果。
func failResult(nodeID uint, msg string) *Result {
	return &Result{NodeID: nodeID, Latency: -1, Error: msg}
}

type Progress struct {
	Total     int
	Completed int
	Success   int
	Failed    int
	NodeID    uint
	Latency   int64
	ErrMsg    string
}

// Node 携带测速 outbound 与 TCP 预筛所需的结构化字段，
// 免去从 outbound map 反向解析 addr/port/SNI。
type Node struct {
	ID       uint
	Outbound types.Map
	Addr     string // 预筛直连地址；空则跳过预筛
	Port     int
	TLSHost  string // security==tls 时为 SNI，否则空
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

// TestOutbound 经临时 xray 实例测单节点延迟。
func (st *SpeedTest) TestOutbound(ctx context.Context, outbound types.Map, nodeID uint) *Result {
	if outbound == nil {
		return failResult(nodeID, "outbound config is nil")
	}
	return safeMeasure(nodeID, func() (int64, error) {
		instance, err := st.createInstance(outbound)
		if err != nil {
			return -1, err
		}
		defer closeInstance(instance)
		return st.measureDelay(ctx, instance)
	})
}

// TestTargetViaProxy 经由运行中 xray 的 socks 端口测单目标延迟（网站测速用）。
func (st *SpeedTest) TestTargetViaProxy(socksPort int, targetURL string) *Result {
	return safeMeasure(0, func() (int64, error) {
		return st.measureDelayViaProxy(context.Background(), socksPort, targetURL)
	})
}

// safeMeasure 执行一次测量并转 Result；xray core 的调用路径可能 panic，统一兜底。
func safeMeasure(nodeID uint, measure func() (int64, error)) (result *Result) {
	defer func() {
		if r := recover(); r != nil {
			result = failResult(nodeID, fmt.Sprintf("speedtest panic: %v", r))
		}
	}()
	latency, err := measure()
	if err != nil {
		return failResult(nodeID, err.Error())
	}
	return &Result{NodeID: nodeID, Latency: latency}
}

// closeInstance 关闭临时 xray 实例；关闭路径可能 panic，需兜底。
func closeInstance(instance *core.Instance) {
	defer func() { _ = recover() }()
	_ = instance.Close()
}

// testRun 汇总一次批量测速的共享状态：每个节点完成后通过 onResult 交付结果
// （保证不丢失），进度经 progressChan 有损推送（仅供 UI 展示），
// done/succ/fail 维护汇总计数。
type testRun struct {
	progress chan<- Progress
	onResult func(Result)
	total    int
	done     atomic.Int64
	succ     atomic.Int64
	fail     atomic.Int64
}

// record 交付单节点测速结果并推送进度事件。
func (r *testRun) record(result Result) {
	if r.onResult != nil {
		r.onResult(result)
	}

	p := Progress{
		Total:     r.total,
		Completed: int(r.done.Add(1)),
		NodeID:    result.NodeID,
		Latency:   result.Latency,
		ErrMsg:    result.Error,
	}
	if result.Error == "" {
		p.Success = int(r.succ.Add(1))
		p.Failed = int(r.fail.Load())
	} else {
		p.Success = int(r.succ.Load())
		p.Failed = int(r.fail.Add(1))
	}

	if r.progress != nil {
		select {
		case r.progress <- p:
		default:
		}
	}
}

// TestNodes 并发测速所有节点：TCP 预筛快速排除死节点，通过者立即流入
// xray 实例测速。支持通过 ctx 中途取消，已完成的节点结果正常交付。
func (st *SpeedTest) TestNodes(ctx context.Context, nodes []Node, progressChan chan<- Progress, onResult func(Result)) {
	defer func() {
		if progressChan != nil {
			close(progressChan)
		}
	}()

	if len(nodes) == 0 || ctx.Err() != nil {
		return
	}
	run := &testRun{progress: progressChan, onResult: onResult, total: len(nodes)}

	passedChan := make(chan Node, st.cfg.Concurrency())
	go func() {
		st.tcpPrescreen(ctx, nodes, run, passedChan)
		close(passedChan)
	}()
	st.testOutbounds(ctx, run, passedChan)
}

// tcpPrescreen 对节点做 TCP+TLS 连通性预筛，通过的送入 passedChan，失败的记入 run。
func (st *SpeedTest) tcpPrescreen(ctx context.Context, nodes []Node, run *testRun, passedChan chan<- Node) {
	const (
		prescreenFactor = 2
		maxPrescreen    = 256
	)
	concurrency := min(st.cfg.Concurrency()*prescreenFactor, maxPrescreen)
	budget := st.cfg.Timeout() * 3 / 4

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
			if err := prescreenNode(ctx, n, budget); err != nil {
				if ctx.Err() != nil {
					return
				}
				run.record(Result{NodeID: n.ID, Latency: -1, Error: err.Error()})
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

// prescreenNode 做 TCP+TLS 连通性预筛，通过返回 nil。
func prescreenNode(parent context.Context, n Node, budget time.Duration) error {
	if n.Addr == "" || n.Port == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()

	// defer conn.Close() 统一覆盖 TLS 与非 TLS 路径，避免 fd 泄漏。
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(n.Addr, strconv.Itoa(n.Port)))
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

// testOutbounds 从 channel 读取通过预筛的节点，做完整 xray 测速，结果记入 run。
func (st *SpeedTest) testOutbounds(ctx context.Context, run *testRun, passedChan <-chan Node) {
	sem := make(chan struct{}, st.cfg.Concurrency())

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
			res := st.TestOutbound(ctx, n.Outbound, n.ID)
			if ctx.Err() != nil && res.Error != "" {
				return
			}
			run.record(*res)
		}()
	}
	wg.Wait()
}

func (st *SpeedTest) getTargetURL() string {
	if u := st.cfg.TargetURL(); u != "" {
		return u
	}
	return defaultTargetURL
}

func (st *SpeedTest) createInstance(outbound types.Map) (*core.Instance, error) {
	cfg := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"outbounds": []any{
			outbound,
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

// TestTargetsViaOutbound 经临时 xray 实例并发测多个目标网站延迟（不切换全局活动节点）。
func (st *SpeedTest) TestTargetsViaOutbound(ctx context.Context, outbound types.Map, targetURLs []string) []Result {
	results := make([]Result, len(targetURLs))
	if outbound == nil || len(targetURLs) == 0 {
		return results
	}

	instance, err := st.createInstance(outbound)
	if err != nil {
		for i := range results {
			results[i] = *failResult(0, err.Error())
		}
		return results
	}
	defer closeInstance(instance)

	sem := make(chan struct{}, min(len(targetURLs), 4))
	var wg sync.WaitGroup
	for i, u := range targetURLs {
		if ctx.Err() != nil {
			results[i] = *failResult(0, ctx.Err().Error())
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(idx int, targetURL string) {
			defer func() { <-sem; wg.Done() }()
			results[idx] = *safeMeasure(0, func() (int64, error) {
				return st.measureTargetViaInstance(ctx, instance, targetURL)
			})
		}(i, u)
	}
	wg.Wait()
	return results
}

func (st *SpeedTest) measureTargetViaInstance(ctx context.Context, instance *core.Instance, targetURL string) (int64, error) {
	tr := &http.Transport{
		DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			dest, err := xraynet.ParseDestination(fmt.Sprintf("%s:%s", network, addr))
			if err != nil {
				return nil, err
			}
			return core.Dial(dialCtx, instance, dest)
		},
	}
	defer tr.CloseIdleConnections()
	if targetURL == "" {
		targetURL = st.getTargetURL()
	}
	return st.measureWithClient(ctx, tr, st.cfg.Timeout(), targetURL)
}

// measureDelay 通过临时 xray 实例测速。
// core.Dial 走完整代理链路（本地→节点→目标），单次尝试共享 timeout 预算。
func (st *SpeedTest) measureDelay(ctx context.Context, instance *core.Instance) (int64, error) {
	return st.measureTargetViaInstance(ctx, instance, st.getTargetURL())
}

// measureDelayViaProxy 通过主 xray 的 socks 端口测速（网站测速用）。
func (st *SpeedTest) measureDelayViaProxy(ctx context.Context, socksPort int, targetURL string) (int64, error) {
	tr := &http.Transport{Proxy: http.ProxyURL(&url.URL{
		Scheme: "socks5",
		Host:   net.JoinHostPort("127.0.0.1", strconv.Itoa(socksPort)),
	})}
	defer tr.CloseIdleConnections()
	if targetURL == "" {
		targetURL = st.getTargetURL()
	}
	return st.measureWithClient(ctx, tr, st.cfg.Timeout(), targetURL)
}

// measureWithClient 对目标做两次请求取较小延迟（best-of-2，对齐 v2rayNG）：
// 第一次冷连接吸收握手抖动，第二次复用 keep-alive 连接 ≈ 纯 RTT，结果稳定。
// timeout 是单次尝试的预算；两次全失败才判失败。
func (st *SpeedTest) measureWithClient(ctx context.Context, tr *http.Transport, timeout time.Duration, targetURL string) (int64, error) {
	client := &http.Client{Transport: tr, Timeout: timeout}

	const attempts = 2
	best := int64(-1)
	var lastErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return -1, ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return -1, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		elapsed := time.Since(start)
		// 排空 body 后再关：不排空会丢弃 keep-alive 连接，第二次仍是冷连接。
		// 计时已结束，body 大小不污染延迟值。
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()

		if resp.StatusCode < 200 || resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("bad status: %d", resp.StatusCode)
			continue
		}
		if ms := elapsed.Milliseconds(); best < 0 || ms < best {
			best = ms
		}
	}
	if best < 0 {
		return -1, lastErr
	}
	return best, nil
}
