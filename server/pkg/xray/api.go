package xray

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/infra/conf"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"v2ray-server/pkg/types"
)

const proxyTag = "proxy"

// APIClient 管理到本机 xray gRPC API 的复用连接，替代包级全局单例，支持随服务关闭释放。
type APIClient struct {
	port int
	mu   sync.Mutex
	conn *grpc.ClientConn
}

func NewAPIClient(port int) *APIClient {
	return &APIClient{port: port}
}

// SetPort 切换目标 API 端口；端口变化时释放旧连接，下次调用自动重连。
func (c *APIClient) SetPort(port int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.port == port {
		return
	}
	c.port = port
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

func (c *APIClient) currentPort() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.port
}

func (c *APIClient) dial() (*grpc.ClientConn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		return c.conn, nil
	}
	conn, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", c.port),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial xray api: %w", err)
	}
	c.conn = conn
	return conn, nil
}

func (c *APIClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

// ApplyProxy 经 HandlerService 热替换 proxy 出站：先移除旧 handler（不存在则忽略），再重新 Add。
func (c *APIClient) ApplyProxy(outbound types.Map) error {
	port := c.currentPort()
	if !pollUntil(3*time.Second, 100*time.Millisecond, func() bool { return portDialable(port) }) {
		return fmt.Errorf("xray api not reachable on 127.0.0.1:%d", port)
	}

	raw, err := json.Marshal(outbound)
	if err != nil {
		return fmt.Errorf("marshal outbound: %w", err)
	}
	var oc conf.OutboundDetourConfig
	if err := json.Unmarshal(raw, &oc); err != nil {
		return fmt.Errorf("parse outbound: %w", err)
	}
	oc.Tag = proxyTag
	handler, err := oc.Build()
	if err != nil {
		return fmt.Errorf("build outbound: %w", err)
	}

	conn, err := c.dial()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client := command.NewHandlerServiceClient(conn)
	_, _ = client.RemoveOutbound(ctx, &command.RemoveOutboundRequest{Tag: proxyTag})
	if _, err := client.AddOutbound(ctx, &command.AddOutboundRequest{Outbound: handler}); err != nil {
		return fmt.Errorf("add outbound: %w", err)
	}
	return nil
}
