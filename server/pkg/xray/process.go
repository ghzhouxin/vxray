package xray

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"
)

type lineCallback func(line string)

type processOptions struct {
	Binary  string
	Args    []string
	Env     []string
	LogFile string
	OnLine  lineCallback
}

// tailLines 保留最近若干行输出：启动失败时把 xray 的真实报错（如 EADDRINUSE）带回给调用方，
// 否则只能得到一句 "exited during startup"，无从排查。
const (
	tailLines       = 20
	maxLogFileBytes = 5 * 1024 * 1024 // 原始日志文件 5MB 上限，超限自动截断避免长期运行爆盘
	// drainGrace 子进程退出后给 drain 读完管道残留输出的宽限。root 模式下真实 xray 是 sudo 的子进程，
	// 继承了写端，sudo 前端退出后管道可能永远收不到 EOF，因此必须有界。
	drainGrace = 500 * time.Millisecond
)

type childProcess struct {
	opts   processOptions
	cmd    *exec.Cmd
	exited chan struct{}
	mu     sync.Mutex

	tailMu sync.Mutex
	tail   []string
}

func newChildProcess(opts processOptions) *childProcess {
	return &childProcess{opts: opts}
}

func (p *childProcess) Start() error {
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
	pw.Close()

	p.cmd = cmd
	p.exited = make(chan struct{})
	p.tailMu.Lock()
	p.tail = nil
	p.tailMu.Unlock()
	drained := make(chan struct{})

	go func() { defer close(drained); p.drain(pr) }()
	go p.wait(cmd, pr, p.exited, drained)

	return nil
}

func (p *childProcess) drain(pr *os.File) {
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

func (p *childProcess) pushTail(line string) {
	p.tailMu.Lock()
	defer p.tailMu.Unlock()
	if len(p.tail) >= tailLines {
		p.tail = p.tail[1:]
	}
	p.tail = append(p.tail, line)
}

func (p *childProcess) Tail() []string {
	p.tailMu.Lock()
	defer p.tailMu.Unlock()
	return slices.Clone(p.tail)
}

func (p *childProcess) WaitExited(timeout time.Duration) bool {
	select {
	case <-p.Exited():
		return true
	case <-time.After(timeout):
		return false
	}
}

func (p *childProcess) wait(cmd *exec.Cmd, pr *os.File, exited, drained chan struct{}) {
	_ = cmd.Wait()
	select {
	case <-drained:
	case <-time.After(drainGrace):
		pr.Close()
	}
	close(exited)
}

func (p *childProcess) Stop(timeout time.Duration) error {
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

	select {
	case <-exited:
		return nil
	case <-time.After(timeout):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-exited:
		case <-time.After(time.Second):
			return fmt.Errorf("process %d survived SIGKILL", cmd.Process.Pid)
		}
		if err := syscall.Kill(-cmd.Process.Pid, 0); err == nil || errors.Is(err, syscall.EPERM) {
			return fmt.Errorf("process group %d survived SIGKILL", cmd.Process.Pid)
		}
		return nil
	}
}

func (p *childProcess) Running() bool {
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

func (p *childProcess) PID() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd != nil && p.cmd.Process != nil {
		return p.cmd.Process.Pid
	}
	return -1
}

func (p *childProcess) Exited() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.exited == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return p.exited
}
