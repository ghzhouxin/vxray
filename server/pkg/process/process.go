package process

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

type LogCallback func(line string)

type Options struct {
	Binary  string
	Args    []string
	Env     []string
	LogFile string
	OnLine  LogCallback
}

// tailLines 保留最近若干行输出：启动失败时把 xray 的真实报错（如 EADDRINUSE）带回给调用方，
// 否则只能得到一句 "exited during startup"，无从排查。
const (
	tailLines       = 20
	maxLogFileBytes = 5 * 1024 * 1024 // 原始日志文件 5MB 上限，超限自动截断避免长期运行爆盘
)

type Process struct {
	opts   Options
	cmd    *exec.Cmd
	exited chan struct{}
	mu     sync.Mutex

	tailMu sync.Mutex
	tail   []string
}

func New(opts Options) *Process {
	return &Process{opts: opts}
}

func (p *Process) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cmd != nil {
		select {
		case <-p.exited:
		default:
			return fmt.Errorf("process already running (pid %d)", p.cmd.Process.Pid)
		}
	}

	cmd := exec.Command(p.opts.Binary, p.opts.Args...)
	cmd.Env = append(os.Environ(), p.opts.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	// 自管 os.Pipe：避免 cmd.StdoutPipe 与 cmd.Wait 的关闭竞态。
	pr, pw, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("create pipe: %w", err)
	}
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return fmt.Errorf("start %s: %w", p.opts.Binary, err)
	}
	// 父进程立即关闭写端：子进程退出后 drain 读到 EOF。
	pw.Close()

	p.cmd = cmd
	p.exited = make(chan struct{})
	drained := make(chan struct{})

	go func() { defer close(drained); p.drain(pr) }()
	go p.wait(cmd, pr, p.exited, drained)

	return nil
}

func (p *Process) drain(pr *os.File) {
	defer pr.Close()

	var logFile *os.File
	var written int64
	if p.opts.LogFile != "" {
		if f, err := os.OpenFile(p.opts.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
			logFile = f
			if info, err := f.Stat(); err == nil {
				written = info.Size()
			}
			defer f.Close()
		}
	}

	scanner := bufio.NewScanner(pr)
	scanner.Buffer(make([]byte, 0, 64*1024), 256*1024)
	for scanner.Scan() {
		line := scanner.Text()
		p.pushTail(line)
		if logFile != nil {
			if written >= maxLogFileBytes {
				if err := logFile.Truncate(0); err == nil {
					_, _ = logFile.Seek(0, 0)
					written = 0
				}
			}
			if n, err := fmt.Fprintln(logFile, line); err == nil {
				written += int64(n)
			}
		}
		if p.opts.OnLine != nil {
			p.opts.OnLine(line)
		}
	}
}

func (p *Process) pushTail(line string) {
	p.tailMu.Lock()
	defer p.tailMu.Unlock()
	if len(p.tail) >= tailLines {
		p.tail = p.tail[1:]
	}
	p.tail = append(p.tail, line)
}

// Tail 返回最近的输出行（最多 tailLines 行）。
func (p *Process) Tail() []string {
	p.tailMu.Lock()
	defer p.tailMu.Unlock()
	return append([]string(nil), p.tail...)
}

// WaitExited 等待进程退出，返回是否在 timeout 内退出。
func (p *Process) WaitExited(timeout time.Duration) bool {
	select {
	case <-p.Exited():
		return true
	case <-time.After(timeout):
		return false
	}
}

// drainGrace 子进程退出后给 drain 读完管道残留输出的宽限。启动失败的关键报错往往是最后
// 几行，立即关闭读端会把它们丢掉；但不能无限等：root 模式下真实 xray 是 sudo 的子进程，
// 继承了写端，sudo 前端退出后管道可能永远收不到 EOF。
const drainGrace = 500 * time.Millisecond

func (p *Process) wait(cmd *exec.Cmd, pr *os.File, exited, drained chan struct{}) {
	_ = cmd.Wait()
	select {
	case <-drained:
	case <-time.After(drainGrace):
		// 关闭读端使 drain 退出（logFile 由 drain 关闭）。
		pr.Close()
	}
	close(exited)
}

func (p *Process) Stop(timeout time.Duration) error {
	p.mu.Lock()
	cmd := p.cmd
	exited := p.exited
	p.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return nil
	}

	select {
	case <-exited:
		return nil
	default:
	}

	_ = cmd.Process.Signal(syscall.SIGTERM)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	select {
	case <-exited:
		return nil
	case <-ctx.Done():
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		// SIGKILL 后等待回收有界：进程卡死（如 D 状态）时不再永久阻塞 shutdown。
		select {
		case <-exited:
		case <-time.After(time.Second):
			return fmt.Errorf("process %d survived SIGKILL", cmd.Process.Pid)
		}
		// 进程组仍存活（如 root 成员对用户态信号免疫）→ 上报，由调用方兜底
		if err := syscall.Kill(-cmd.Process.Pid, 0); err == nil || errors.Is(err, syscall.EPERM) {
			return fmt.Errorf("process group %d survived SIGKILL", cmd.Process.Pid)
		}
		return nil
	}
}

func (p *Process) Running() bool {
	p.mu.Lock()
	exited := p.exited
	p.mu.Unlock()
	if exited == nil {
		return false
	}
	select {
	case <-exited:
		return false
	default:
		return true
	}
}

func (p *Process) PID() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd != nil && p.cmd.Process != nil {
		return p.cmd.Process.Pid
	}
	return -1
}

func (p *Process) Exited() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.exited == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return p.exited
}
