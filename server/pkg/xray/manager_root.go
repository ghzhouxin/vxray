package xray

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"v2ray-server/pkg/process"
)

const (
	// rootTermWait 给真实 xray 优雅退出的时间。TUN 模式下 xray 需要卸载 utun 设备并撤销
	// autoSystemRoutingTable 写入的系统路由；过早 KILL 会让路由残留、整机断网。
	rootTermWait = 10 * time.Second
	rootKillWait = 5 * time.Second
	reapWait     = 2 * time.Second
)

// —— root 模式进程管理 ——
//
// `sudo -n xray run -c <config>` 会 fork 出两个进程：
//   - sudo 前端：vxray 直系子进程，euid=0（setuid）但 ruid 是普通用户；
//   - 真实 xray：sudo 子进程，ruid=0，跑 TUN 配置、占用端口。
//
// 向 sudo 前端发信号只会让 sudo 退出、孤儿化真实 xray（端口仍被占）。因此停止与
// 监控只针对真实 xray pid（启动时按 ruid 捕获一次），孤儿清理按 config 路径 rediscover。

// captureRootPID 捕获真实 root xray pid；短暂轮询吸收 sudo fork 时间差，未捕获到返回 -1。
func captureRootPID(configPath string) int {
	pid := -1
	pollUntil(time.Second, 50*time.Millisecond, func() bool {
		if pids := rootPids(configPath); len(pids) == 1 {
			pid = pids[0]
			return true
		}
		return false
	})
	return pid
}

// rootPids 返回匹配 config 的真实 root xray pid。
// 用 pgrep -U（ruid 匹配）而非 -u（euid 匹配）：sudo 前端 euid=0（setuid）会被
// -u 误中，-U 只命中 ruid=0 的真实 xray。configPath 为空时返回 nil，避免宽泛匹配。
func rootPids(configPath string) []int {
	if strings.TrimSpace(configPath) == "" {
		return nil
	}
	out, err := exec.Command("pgrep", "-U", "0", "-f", "xray run -c "+configPath).Output()
	if err != nil {
		return nil // pgrep 无匹配时 exit 1，非错误
	}
	var pids []int
	for _, s := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(s); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// rootAlive 探测 root 进程存活。普通用户 kill(pid, 0) 对 uid 0 进程返回 EPERM——
// EPERM 恰说明进程存在（仅无发信号权限），ESRCH 才是消失；故 nil/EPERM 均视为存活。
func rootAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// killRoot 以 root 身份对 pid 发信号，失败时附带 sudo 输出便于定位权限配置问题。
func killRoot(pid int, sig string) error {
	out, err := exec.Command("sudo", "-n", "/bin/kill", sig, strconv.Itoa(pid)).CombinedOutput()
	if err != nil {
		if !rootAlive(pid) {
			return nil // 发信号前进程已退出（kill: No such process），视为成功
		}
		return fmt.Errorf("sudo kill %s %d: %w: %s", sig, pid, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// stopRoot 停止 root xray。成功标准是「真实 root xray 全部消亡」，而非 sudo 前端退出：
//  1. 按 config 路径 rediscover 真实 pid 并 TERM，给足时间卸载 TUN 与系统路由；
//  2. 超时则 KILL 并等待真实消亡（否则端口仍被占，紧接着拉起 user xray 必然 EADDRINUSE）；
//  3. sudo 前端仅 best-effort 回收——真实 xray 已死时 sudo 会自行退出，即使回收超时也
//     不能据此判定「停止失败」把 TUN 状态回滚成已开启。
func (m *Manager) stopRoot(proc *process.Process, configPath string) error {
	var errs []error
	for _, pid := range rootPids(configPath) {
		if err := terminateRoot(pid, rootTermWait); err != nil {
			errs = append(errs, err)
		}
	}

	reapFrontend(proc, reapWait)

	// 二次确认：期间可能有残留实例（如快速重启遗留），仍存活即上报
	if alive := rootPids(configPath); len(alive) > 0 {
		errs = append(errs, fmt.Errorf("root xray still alive: %v", alive))
		return errors.Join(errs...)
	}
	return nil
}

// terminateRoot TERM → 等待 → KILL → 等待，返回进程最终仍存活时的错误。
func terminateRoot(pid int, termWait time.Duration) error {
	termErr := killRoot(pid, "-TERM")
	if termErr == nil && waitRootGone(pid, termWait) {
		return nil
	}
	killErr := killRoot(pid, "-KILL")
	if waitRootGone(pid, rootKillWait) {
		return nil
	}
	return fmt.Errorf("root xray %d survived TERM/KILL: %w", pid, errors.Join(termErr, killErr))
}

// reapFrontend 收尾 sudo 前端（proc 为 nil 或已退出时为无害空操作）。
// 真实 xray 退出后 sudo 会随之退出，先等自然退出；超时再主动 Stop，错误忽略。
func reapFrontend(proc *process.Process, timeout time.Duration) {
	if proc == nil {
		return
	}
	if proc.WaitExited(timeout) {
		return
	}
	_ = proc.Stop(time.Second)
}

// waitRootGone 轮询直到 root pid 消失，返回是否在超时内消失。
func waitRootGone(pid int, timeout time.Duration) bool {
	return pollUntil(timeout, 200*time.Millisecond, func() bool { return !rootAlive(pid) })
}

// cleanupStaleRoot 清理上次会话残留的 root xray：按 config 路径 rediscover 真实 pid，
// TERM → 等待 → KILL 兜底（并等待真实消亡，否则紧随其后的 user xray 启动会抢不到端口），
// 再收尾残留 sudo 前端。不依赖 pidFile——孤儿场景下 pidFile 可能已被上一会话 monitor 删除。
func (m *Manager) cleanupStaleRoot(configPath string) {
	for _, pid := range rootPids(configPath) {
		_ = terminateRoot(pid, staleWait)
	}
	m.reapStaleFrontend()
}

// reapStaleFrontend 收尾残留 sudo 前端（pidFile 记录其 pid），不补 KILL。
func (m *Manager) reapStaleFrontend() { m.killStaleFromPidFile(false) }
