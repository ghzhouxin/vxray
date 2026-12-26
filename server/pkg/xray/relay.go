package xray

import (
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// PortForward 描述 TUN 模式下用户态 vxray 到 root xray 内部端口的 TCP 转发映射。
type PortForward struct {
	Listen string
	Target string
}

// PortRelay 在 TUN 模式下由用户态 vxray 持有对外代理端口并转发至 root xray 内部端口，
// 避免 root → user 跨 UID 端口交接触发 macOS 30s TIME_WAIT（EADDRINUSE）。
type PortRelay struct {
	mu        sync.Mutex
	stopped   bool
	listeners []net.Listener
	conns     map[net.Conn]struct{}
}

func NewPortRelay() *PortRelay {
	return &PortRelay{stopped: true, conns: make(map[net.Conn]struct{})}
}

// Start 启动全部转发监听；若之前已有监听会先关闭。任一端口绑定失败时回滚已绑定端口。
func (r *PortRelay) Start(forwards []PortForward) error {
	r.Stop()
	if len(forwards) == 0 {
		return nil
	}

	listeners := make([]net.Listener, 0, len(forwards))
	for _, fw := range forwards {
		ln, err := net.Listen("tcp", fw.Listen)
		if err != nil {
			for _, opened := range listeners {
				_ = opened.Close()
			}
			return fmt.Errorf("listen relay %s: %w", fw.Listen, err)
		}
		listeners = append(listeners, ln)
	}

	r.mu.Lock()
	r.stopped = false
	r.listeners = listeners
	r.mu.Unlock()

	for i, ln := range listeners {
		go r.serve(ln, forwards[i].Target)
	}
	return nil
}

// Stop 关闭全部监听与活跃转发连接（幂等）。
func (r *PortRelay) Stop() {
	r.mu.Lock()
	r.stopped = true
	listeners := r.listeners
	r.listeners = nil
	conns := make([]net.Conn, 0, len(r.conns))
	for c := range r.conns {
		conns = append(conns, c)
	}
	clear(r.conns)
	r.mu.Unlock()

	for _, ln := range listeners {
		_ = ln.Close()
	}
	for _, c := range conns {
		_ = c.Close()
	}
}

func (r *PortRelay) serve(ln net.Listener, target string) {
	for {
		src, err := ln.Accept()
		if err != nil {
			return
		}
		go r.pipe(src, target)
	}
}

func (r *PortRelay) pipe(src net.Conn, target string) {
	dst, err := net.DialTimeout("tcp", target, 2*time.Second)
	if err != nil {
		_ = src.Close()
		return
	}

	if !r.track(src, dst) {
		_ = src.Close()
		_ = dst.Close()
		return
	}
	defer func() {
		r.untrack(src, dst)
		_ = src.Close()
		_ = dst.Close()
	}()

	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(dst, src)
		closeWrite(dst)
		close(done)
	}()
	_, _ = io.Copy(src, dst)
	closeWrite(src)
	<-done
}

func (r *PortRelay) track(conns ...net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return false
	}
	for _, c := range conns {
		r.conns[c] = struct{}{}
	}
	return true
}

func (r *PortRelay) untrack(conns ...net.Conn) {
	r.mu.Lock()
	for _, c := range conns {
		delete(r.conns, c)
	}
	r.mu.Unlock()
}

func closeWrite(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
}

// FreeTCPPort 在 127.0.0.1 上向系统申请一个当前空闲的 TCP 端口。
func FreeTCPPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("allocate free tcp port: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}
