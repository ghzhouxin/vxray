package service

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"v2ray-server/internal/constants"
	"v2ray-server/internal/model"
	"v2ray-server/internal/repository"

	"gorm.io/gorm"
)

const (
	logQueueSize      = 512
	logBatchMax       = 64
	logFlushInterval  = 200 * time.Millisecond
	logRetention      = 7 * 24 * time.Hour
	logPruneInterval  = 6 * time.Hour
	logCloseDrainWait = 2 * time.Second
	accessBufferCap   = 300
)

// AccessLog 表示一条纯内存流量路由记录（绝不写 SQLite，专供实时排查流量是否走代理）。
type AccessLog struct {
	ID        uint64    `json:"id"`
	Inbound   string    `json:"inbound"`
	Target    string    `json:"target"`
	Outbound  string    `json:"outbound"`
	Rejected  bool      `json:"rejected,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type clearReq struct {
	reply chan clearRes
}

type clearRes struct {
	deleted int64
	err     error
}

// broadcaster 是线程安全的非阻塞泛型发布订阅广播器（日志批次与流量路由 SSE 通道共用）。
type broadcaster[T any] struct {
	mu     sync.Mutex
	closed bool
	subs   map[chan T]struct{}
}

func newBroadcaster[T any]() broadcaster[T] {
	return broadcaster[T]{subs: make(map[chan T]struct{})}
}

func (b *broadcaster[T]) subscribe(buf int) (<-chan T, func()) {
	ch := make(chan T, buf)
	b.mu.Lock()
	if b.closed {
		close(ch)
		b.mu.Unlock()
		return ch, func() {}
	}
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
}

func (b *broadcaster[T]) send(v T) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- v:
		default:
		}
	}
}

func (b *broadcaster[T]) closeAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for ch := range b.subs {
		close(ch)
	}
	clear(b.subs)
}

// LogService 统一承接全站业务事件与内核日志：
// 单一异步队列 → 200ms 批量折叠去重 → SQLite 持久化 → 实时推送给 SSE 订阅者。
type LogService struct {
	repo         *repository.LogRepository
	logFilePaths []string

	queue     chan model.Log
	clearCh   chan clearReq
	stopCh    chan struct{}
	doneCh    chan struct{}
	closed    atomic.Bool
	closeOnce sync.Once

	logBus    broadcaster[[]model.Log]
	accessBus broadcaster[AccessLog]

	accessMu   sync.Mutex
	accessSeq  uint64
	accessRing []AccessLog
}

func NewLogService(db *gorm.DB, logFilePaths ...string) *LogService {
	s := &LogService{
		repo:         repository.NewLogRepository(db),
		logFilePaths: logFilePaths,
		queue:        make(chan model.Log, logQueueSize),
		clearCh:      make(chan clearReq),
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
		logBus:       newBroadcaster[[]model.Log](),
		accessBus:    newBroadcaster[AccessLog](),
		accessRing:   make([]AccessLog, 0, accessBufferCap),
	}
	go s.worker()
	return s
}

func (s *LogService) worker() {
	defer func() {
		s.closeSubscribers()
		close(s.doneCh)
	}()
	s.pruneExpired()

	flushTicker := time.NewTicker(logFlushInterval)
	defer flushTicker.Stop()
	pruneTicker := time.NewTicker(logPruneInterval)
	defer pruneTicker.Stop()

	batch := make([]model.Log, 0, logBatchMax)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		collapsed := collapseBatch(batch)
		if err := s.repo.CreateBatch(collapsed); err != nil {
			log.Printf("log: batch insert failed: %v", err)
		} else {
			s.logBus.send(collapsed)
		}
		batch = batch[:0]
	}
	appendEntry := func(entry model.Log) {
		batch = append(batch, entry)
		if len(batch) >= logBatchMax {
			flush()
		}
	}

	for {
		select {
		case entry := <-s.queue:
			appendEntry(entry)
		case <-flushTicker.C:
			flush()
		case <-pruneTicker.C:
			flush()
			s.pruneExpired()
		case req := <-s.clearCh:
			// 串行排空未落库队列与本地批次，避免清空后旧 batch 回写
			batch = batch[:0]
			s.drainQueue()
			deleted, err := s.clearAll()
			req.reply <- clearRes{deleted: deleted, err: err}
		case <-s.stopCh:
			for {
				select {
				case entry := <-s.queue:
					appendEntry(entry)
				default:
					flush()
					return
				}
			}
		}
	}
}

func (s *LogService) drainQueue() {
	for {
		select {
		case <-s.queue:
		default:
			return
		}
	}
}

// collapseBatch 在同一落库窗口内合并完全相同的 (tag, level, message, detail)，
// 用 Count 记录重复次数，防止高频日志刷屏。
func collapseBatch(entries []model.Log) []model.Log {
	type key struct{ tag, level, msg, detail string }
	index := make(map[key]int, len(entries))
	out := make([]model.Log, 0, len(entries))

	for _, e := range entries {
		k := key{e.Tag, e.Level, e.Message, e.Detail}
		if idx, ok := index[k]; ok {
			out[idx].Count++
			continue
		}
		e.Count = 1
		index[k] = len(out)
		out = append(out, e)
	}
	return out
}

func (s *LogService) Subscribe() (<-chan []model.Log, func()) {
	return s.logBus.subscribe(16)
}

func (s *LogService) closeSubscribers() {
	s.logBus.closeAll()
	s.accessBus.closeAll()
}

// RecordAccess 记录一条流量路由命中到内存环形缓冲并实时推送给 SSE 订阅者，不落 SQLite。
func (s *LogService) RecordAccess(inbound, target, outbound string, rejected bool) {
	if s.closed.Load() {
		return
	}
	s.accessMu.Lock()
	s.accessSeq++
	entry := AccessLog{
		ID:        s.accessSeq,
		Inbound:   inbound,
		Target:    target,
		Outbound:  outbound,
		Rejected:  rejected,
		CreatedAt: time.Now(),
	}
	if len(s.accessRing) >= accessBufferCap {
		copy(s.accessRing, s.accessRing[1:])
		s.accessRing[len(s.accessRing)-1] = entry
	} else {
		s.accessRing = append(s.accessRing, entry)
	}
	s.accessMu.Unlock()
	s.accessBus.send(entry)
}

// ListAccess 返回内存中的最近流量路由记录（按最新倒序）。
func (s *LogService) ListAccess() []AccessLog {
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	n := len(s.accessRing)
	out := make([]AccessLog, n)
	for i := 0; i < n; i++ {
		out[i] = s.accessRing[n-1-i]
	}
	return out
}

func (s *LogService) ClearAccess() {
	s.accessMu.Lock()
	s.accessRing = s.accessRing[:0]
	s.accessMu.Unlock()
}

func (s *LogService) SubscribeAccess() (<-chan AccessLog, func()) {
	return s.accessBus.subscribe(64)
}

func (s *LogService) pruneExpired() {
	_, _ = s.repo.DeleteBefore(time.Now().Add(-logRetention))
}

func (s *LogService) Close() {
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		close(s.stopCh)
	})
	select {
	case <-s.doneCh:
	case <-time.After(logCloseDrainWait):
	}
}

func marshalDetail(detail any) string {
	if detail == nil {
		return ""
	}
	data, err := json.Marshal(detail)
	if err != nil {
		return fmt.Sprintf("%v", detail)
	}
	return string(data)
}

// Emit 统一非阻塞入队日志，避免调用方和子进程管道被单连接 SQLite 阻塞。
func (s *LogService) Emit(tag, level, message string, detail any) {
	if s.closed.Load() {
		return
	}
	entry := model.Log{
		Level:     level,
		Tag:       tag,
		Message:   message,
		Detail:    marshalDetail(detail),
		Count:     1,
		CreatedAt: time.Now(),
	}
	select {
	case s.queue <- entry:
	default:
	}
}

func (s *LogService) Info(tag, message string, detail any) {
	s.Emit(tag, constants.LevelInfo, message, detail)
}

func (s *LogService) Error(tag, message string, detail any) {
	s.Emit(tag, constants.LevelError, message, detail)
}

type TaggedLogger struct {
	logSvc *LogService
	tag    string
}

func (s *LogService) NewTaggedLogger(tag string) *TaggedLogger {
	return &TaggedLogger{logSvc: s, tag: tag}
}

func (l *TaggedLogger) Info(message string, detail any) {
	l.logSvc.Info(l.tag, message, detail)
}

func (l *TaggedLogger) Error(message string, detail any) {
	l.logSvc.Error(l.tag, message, detail)
}

func (s *LogService) List(filter model.LogFilter) ([]model.Log, uint, error) {
	return s.repo.FindByFilter(filter)
}

func (s *LogService) TruncateFiles() {
	for _, path := range s.logFilePaths {
		_ = os.Truncate(path, 0)
	}
}

func (s *LogService) clearAll() (int64, error) {
	s.TruncateFiles()
	return s.repo.DeleteAll()
}

func (s *LogService) Clear() (int64, error) {
	reply := make(chan clearRes, 1)
	select {
	case s.clearCh <- clearReq{reply: reply}:
		res := <-reply
		return res.deleted, res.err
	case <-s.stopCh:
		return s.clearAll()
	}
}
