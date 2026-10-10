package xray

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"v2ray-server/pkg/process"
	"v2ray-server/pkg/utils"
)

const (
	stopTimeout = 3 * time.Second
	startupWait = 3 * time.Second
	staleWait   = 2 * time.Second
)

type LogCallback func(level, line string)

// Options 固定 Manager 实例身份：user 与 root 是同一 Manager 的两个配置实例。
// root 模式经 sudo fork 起真实 xray，停止与孤儿清理按真实 pid 处理（见 manager_root.go）。
type Options struct {
	Binary   string
	AssetDir string
	AsRoot   bool
	LogFile  string      // 实例独立日志文件
	PidFile  string      // 非空时记录直系子进程 pid（孤儿清理）
	OnLog    LogCallback // 每行日志回调（已分级）
}

type Manager struct {
	opts       Options
	proc       *process.Process
	configPath string // 启动时记录的 config 路径，停止时按此 rediscover 真实 xray
	mu         sync.Mutex
	onCrash    func()
	stopping   atomic.Bool // true = 主动停止或启动失败，不算崩溃
}

func NewManager(opts Options) *Manager {
	return &Manager{opts: opts}
}

// SetCrashCallback 注入崩溃回调，须在 Start 前调用（service 层依赖 manager，构造顺序相反）。
func (m *Manager) SetCrashCallback(cb func()) { m.onCrash = cb }

func (m *Manager) Start(configPath string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.proc != nil && m.proc.Running() {
		return fmt.Errorf("xray already running (pid %d)", m.proc.PID())
	}

	bin, args, err := m.command(configPath)
	if err != nil {
		return err
	}

	var env []string
	if m.opts.AssetDir != "" {
		env = append(env, "XRAY_LOCATION_ASSET="+m.opts.AssetDir)
	}

	var onLine process.LogCallback
	if m.opts.OnLog != nil {
		cb := m.opts.OnLog
		onLine = func(line string) {
			cb(classifyLogLevel(line), line)
		}
	}

	proc := process.New(process.Options{
		Binary:  bin,
		Args:    args,
		Env:     env,
		LogFile: m.opts.LogFile,
		OnLine:  onLine,
	})

	if err := proc.Start(); err != nil {
		return err
	}
	m.proc = proc
	m.configPath = configPath
	m.stopping.Store(false)

	if err := m.awaitStartup(proc, configPath); err != nil {
		m.stopping.Store(true) // 启动失败不算崩溃
		_ = proc.Stop(stopTimeout)
		return err
	}
	// root 模式的真实 xray pid 只在本轮启动内有效，用局部变量传给 monitor：
	// 若存成字段，快速 Restart 时新 Start 会与旧 monitor 的读取构成数据竞争。
	rootPID := 0
	if m.opts.AsRoot {
		rootPID = captureRootPID(configPath) // 真实 xray 就绪后按 ruid 捕获一次
	}

	if m.opts.PidFile != "" {
		_ = os.MkdirAll(filepath.Dir(m.opts.PidFile), 0755)
		_ = os.WriteFile(m.opts.PidFile, []byte(strconv.Itoa(proc.PID())), 0644)
	}

	go m.monitor(proc, rootPID)
	return nil
}

func (m *Manager) command(configPath string) (string, []string, error) {
	if !m.opts.AsRoot {
		return m.opts.Binary, []string{"run", "-c", configPath}, nil
	}
	xrayPath, err := exec.LookPath(m.opts.Binary)
	if err != nil {
		return "", nil, fmt.Errorf("resolve xray binary: %w", err)
	}
	return "sudo", []string{"-n", xrayPath, "run", "-c", configPath}, nil
}

// awaitStartup 启动稳定期：进程提前退出视为失败，socks 端口可连视为就绪，超时放宽。
func (m *Manager) awaitStartup(proc *process.Process, configPath string) error {
	port := socksPortOf(configPath)
	// 两个终止条件合并进一次轮询：进程已退出或端口已就绪都立即结束等待；超时后按进程
	// 是否存活判定（存活即视为就绪——部分配置没有 socks inbound 可探测）。
	pollUntil(startupWait, 100*time.Millisecond, func() bool {
		return !proc.Running() || (port > 0 && portDialable(port))
	})
	if proc.Running() {
		return nil
	}
	return fmt.Errorf("xray exited during startup")
}

// monitor 监听真实进程退出。root 模式轮询本轮捕获的真实 xray pid（sudo 前端退出
// 不等于真实 xray 停止），user 模式直接等直系子进程退出；随后收尾并触发 onCrash。
func (m *Manager) monitor(proc *process.Process, rootPID int) {
	if m.opts.AsRoot {
		m.monitorRoot(proc, rootPID)
		return
	}
	<-proc.Exited()
	m.finish(proc)
}

// monitorRoot root 模式：轮询真实 xray pid 存活。未捕获到 pid（rootPID<=0）时退化为
// 等 sudo 前端退出。
func (m *Manager) monitorRoot(proc *process.Process, rootPID int) {
	if rootPID > 0 {
		for rootAlive(rootPID) {
			time.Sleep(500 * time.Millisecond)
		}
	} else {
		<-proc.Exited()
	}
	m.finish(proc)
}

// finish 进程退出收尾：清理 pidFile，意外退出（非主动停止）时触发 onCrash。
// 代际校验（m.proc == proc）防止 Restart 后旧 monitor 把新进程误判为崩溃。
func (m *Manager) finish(proc *process.Process) {
	m.removePidFileIf(proc.PID())
	m.mu.Lock()
	crash := m.proc == proc && !m.stopping.Load() && m.onCrash != nil
	m.mu.Unlock()
	if crash {
		go m.onCrash()
	}
}

func (m *Manager) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.opts.AsRoot {
		m.stopping.Store(true)
		return m.stopRoot(m.proc)
	}
	if m.proc == nil || !m.proc.Running() {
		return nil
	}
	m.stopping.Store(true)
	return m.proc.Stop(stopTimeout)
}

func (m *Manager) Restart(configPath string) error {
	if err := m.Stop(); err != nil {
		return fmt.Errorf("stop before restart: %w", err)
	}
	return m.Start(configPath)
}

func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.proc != nil && m.proc.Running()
}

// CleanupStale 清理上次会话残留的孤儿进程（vxray 异常退出时子进程无人回收）。
// root 模式按 configPath 精确匹配真实 xray pid（见 manager_root.go）；user 模式
// 按 pidFile + 进程组收尾。
func (m *Manager) CleanupStale(configPath string) {
	if m.opts.AsRoot {
		m.cleanupStaleRoot(configPath)
		return
	}
	m.cleanupStaleUser()
}

// cleanupStaleUser 收尾残留的 user xray（TERM → 等待 → 进程组补 KILL）。
func (m *Manager) cleanupStaleUser() { m.killStaleFromPidFile(true) }

// killStaleFromPidFile 按 pidFile 收尾残留子进程：TERM 后等退出，groupKill 时对进程组补
// KILL（user 模式 xray 会派生同组子进程）。pidFile 未配置时为空操作。
func (m *Manager) killStaleFromPidFile(groupKill bool) {
	pid := m.readPidFile()
	if pid > 0 && pidAlive(pid) && isXrayProcess(pid) {
		_ = syscall.Kill(pid, syscall.SIGTERM)
		if !waitForExit(pid, staleWait) && groupKill {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	}
	if m.opts.PidFile != "" {
		_ = os.Remove(m.opts.PidFile)
	}
}

// readPidFile 读取 pidFile 记录的 pid；文件缺失或内容非法时返回 0（非法则删文件）。
func (m *Manager) readPidFile() int {
	if m.opts.PidFile == "" {
		return 0
	}
	data, err := os.ReadFile(m.opts.PidFile)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		_ = os.Remove(m.opts.PidFile)
		return 0
	}
	return pid
}

// removePidFileIf 仅当 pidFile 记录的 pid 与 pid 一致时删除，避免删掉新一轮启动写入的 pid。
// 内容非法时 readPidFile 会顺手清掉该文件并返回 0，此处不必再判。
func (m *Manager) removePidFileIf(pid int) {
	if m.readPidFile() == pid {
		_ = os.Remove(m.opts.PidFile)
	}
}

func pidAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// isXrayProcess 按 argv 判断：user 模式 "xray run -c ..."，root 模式 sudo 前端的
// "sudo -n <path>/xray run -c ..."，两者均含 "xray run"。
func isXrayProcess(pid int) bool {
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "args=").Output()
	return err == nil && strings.Contains(string(out), "xray run")
}

// pollUntil 按 interval 轮询 cond 直到为真或超时，返回 cond 的最终取值。
// 先判条件再判超时，保证超时返回的是「最后一刻的真实状态」而非过期结论。
func pollUntil(timeout, interval time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for !cond() && time.Now().Before(deadline) {
		time.Sleep(interval)
	}
	return cond()
}

func waitForExit(pid int, timeout time.Duration) bool {
	return pollUntil(timeout, 100*time.Millisecond, func() bool { return !pidAlive(pid) })
}

// WaitPortClosed 轮询直到端口可被重新绑定或超时，用于 Disable 后等 root xray 交出端口。
//
// 判据必须是「实际试绑」而非「能否 connect」：root xray 收到 SIGTERM 后先停止 accept，
// 此时 connect 会被拒（探测误判为已释放），但 socket 仍处于 bound 状态，随后 bind 依旧
// EADDRINUSE。net.Listen 试绑与 xray 自身的绑定路径一致，不会出现这种假阴性。
func WaitPortClosed(port int, timeout time.Duration) bool {
	return pollUntil(timeout, 100*time.Millisecond, func() bool { return portBindable(port) })
}

// socksPortOf 提取配置中首个可用的 socks inbound 端口，用于启动就绪探测；无则返回 0。
func socksPortOf(configPath string) int {
	var cfg struct {
		Inbounds []struct {
			Protocol string `json:"protocol"`
			Port     any    `json:"port"`
		} `json:"inbounds"`
	}
	if err := utils.ReadJSON(configPath, &cfg); err != nil {
		return 0
	}
	for _, in := range cfg.Inbounds {
		if in.Protocol == "socks" {
			if port := utils.PortOf(in.Port); port > 0 {
				return port
			}
		}
	}
	return 0
}

func portDialable(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// portBindable 试绑端口后立即释放，判断端口是否已真正可用（无任何 socket 占用）。
// 与 portDialable 语义不同：bind 只要求无占用，connect 还要求对端正在 accept。
func portBindable(port int) bool {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}
