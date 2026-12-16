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

// Manager 管理单个 xray 进程实例。
// opMu 串行化 Start/Stop/Restart 等耗时生命周期操作；mu 仅保护内存字段，保证 Running 轮询不阻塞。
type Manager struct {
	opts       Options
	opMu       sync.Mutex
	mu         sync.Mutex
	proc       *process.Process
	configPath string // 启动时记录的 config 路径，停止时按此 rediscover 真实 xray
	onCrash    func()
	stopping   bool // true = 主动停止中，不算崩溃（与 proc 同受 mu 保护）
}

func NewManager(opts Options) *Manager {
	return &Manager{opts: opts}
}

// SetCrashCallback 注入崩溃回调，须在 Start 前调用（service 层依赖 manager，构造顺序相反）。
func (m *Manager) SetCrashCallback(cb func()) {
	m.mu.Lock()
	m.onCrash = cb
	m.mu.Unlock()
}

func (m *Manager) Start(configPath string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.startLocked(configPath)
}

func (m *Manager) startLocked(configPath string) error {
	if m.Running() {
		return fmt.Errorf("xray already running (pid %d)", m.currentProc().PID())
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
			level, cleaned := parseLogLine(line)
			cb(level, cleaned)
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
	m.mu.Lock()
	m.proc = proc
	m.configPath = configPath
	m.stopping = false
	m.mu.Unlock()

	if err := m.awaitStartup(proc, configPath); err != nil {
		if m.opts.AsRoot {
			// sudo 前端已退出不代表真实 xray 没起来，按 config rediscover 一并清理
			_ = m.stopRoot(proc, configPath)
		} else {
			_ = proc.Stop(stopTimeout)
		}
		m.clearProc(proc)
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

func (m *Manager) currentProc() *process.Process {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.proc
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
	if tail := lastLines(proc.Tail(), 3); tail != "" {
		return fmt.Errorf("xray exited during startup: %s", tail)
	}
	return fmt.Errorf("xray exited during startup")
}

func lastLines(lines []string, n int) string {
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, " | "))
}

// monitor 监听真实进程退出：root 模式轮询本轮捕获的真实 xray pid（sudo 前端退出不等于
// 真实 xray 停止，未捕获到 pid 时退化为等 sudo 前端退出），user 模式直接等直系子进程
// 退出；随后收尾并触发 onCrash。
func (m *Manager) monitor(proc *process.Process, rootPID int) {
	if m.opts.AsRoot && rootPID > 0 {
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
	cb := m.onCrash
	crash := m.proc == proc && !m.stopping && cb != nil
	m.mu.Unlock()
	if crash {
		go cb()
	}
}

func (m *Manager) Stop() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.stopLocked()
}

func (m *Manager) clearProc(proc *process.Process) {
	m.mu.Lock()
	if m.proc == proc {
		m.proc = nil
		m.configPath = ""
	}
	m.mu.Unlock()
}

func (m *Manager) setStopping(v bool) {
	m.mu.Lock()
	m.stopping = v
	m.mu.Unlock()
}

func (m *Manager) stopLocked() error {
	m.mu.Lock()
	proc, configPath := m.proc, m.configPath
	m.mu.Unlock()

	if m.opts.AsRoot {
		if proc == nil && configPath == "" {
			return nil // 从未启动过：不能拿空路径去宽泛匹配，误杀其他实例
		}
		m.setStopping(true)
		if err := m.stopRoot(proc, configPath); err != nil {
			return err
		}
		m.clearProc(proc)
		return nil
	}
	if proc == nil {
		return nil
	}
	m.setStopping(true)
	var err error
	if proc.Running() {
		err = proc.Stop(stopTimeout)
	}
	if err == nil {
		m.clearProc(proc)
	}
	return err
}

func (m *Manager) Restart(configPath string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	if err := m.stopLocked(); err != nil {
		return fmt.Errorf("stop before restart: %w", err)
	}
	return m.startLocked(configPath)
}

// Running 只做非阻塞的状态读取，不参与 opMu，可在任意时刻安全轮询。
func (m *Manager) Running() bool {
	proc := m.currentProc()
	return proc != nil && proc.Running()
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
			_ = waitForExit(pid, staleWait)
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

// ListenAddr 是 xray 配置中需要独占的本地监听地址。
type ListenAddr struct {
	Host string
	Port int
}

func (a ListenAddr) String() string { return net.JoinHostPort(a.Host, strconv.Itoa(a.Port)) }

// ListenAddrsOf 提取配置中全部需要独占的监听地址：所有带端口的 inbound 以及 gRPC api。
// 用于在 root/user 两个 xray 实例交接时确认「上一个实例的端口已全部交还」——
// 只等 socks 端口会让 http/api 端口仍被垂死进程持有，新实例启动即 EADDRINUSE 退出。
func ListenAddrsOf(configPath string) []ListenAddr {
	var cfg struct {
		API *struct {
			Listen string `json:"listen"`
		} `json:"api"`
		Inbounds []struct {
			Listen string `json:"listen"`
			Port   any    `json:"port"`
		} `json:"inbounds"`
	}
	if err := utils.ReadJSON(configPath, &cfg); err != nil {
		return nil
	}
	var addrs []ListenAddr
	for _, in := range cfg.Inbounds {
		port := utils.PortOf(in.Port)
		if port <= 0 {
			continue
		}
		host := strings.TrimSpace(in.Listen)
		if host == "" {
			host = "0.0.0.0" // xray 默认监听全部地址
		}
		addrs = append(addrs, ListenAddr{Host: host, Port: port})
	}
	if cfg.API != nil && cfg.API.Listen != "" {
		if host, p, err := net.SplitHostPort(cfg.API.Listen); err == nil {
			if port, err := strconv.Atoi(p); err == nil && port > 0 {
				addrs = append(addrs, ListenAddr{Host: host, Port: port})
			}
		}
	}
	return addrs
}

// WaitPortsFree 等待配置文件声明的全部监听地址（inbound + api）可绑定，返回超时时仍被占用的地址。
func WaitPortsFree(configPath string, timeout time.Duration) []ListenAddr {
	addrs := ListenAddrsOf(configPath)
	if len(addrs) == 0 {
		return nil
	}
	return WaitAddrsFree(addrs, timeout)
}

// WaitAddrsFree 轮询直到所有地址都可被重新绑定或超时，返回超时时仍被占用的地址。
//
// 判据必须是「实际试绑」而非「能否 connect」：root xray 收到 SIGTERM 后先停止 accept，
// 此时 connect 会被拒（探测误判为已释放），但 socket 仍处于 bound 状态，随后 bind 依旧
// EADDRINUSE。net.Listen 试绑与 xray 自身的绑定路径一致，不会出现这种假阴性。
func WaitAddrsFree(addrs []ListenAddr, timeout time.Duration) []ListenAddr {
	var busy []ListenAddr
	pollUntil(timeout, 100*time.Millisecond, func() bool {
		busy = busy[:0]
		for _, a := range addrs {
			if !addrBindable(a) {
				busy = append(busy, a)
			}
		}
		return len(busy) == 0
	})
	return busy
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

// addrBindable 试绑地址后立即释放，判断其是否已真正可用（无任何 socket 占用）。
// 与 portDialable 语义不同：bind 只要求无占用，connect 还要求对端正在 accept。
func addrBindable(a ListenAddr) bool {
	ln, err := net.Listen("tcp", a.String())
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}
