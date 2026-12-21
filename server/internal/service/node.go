package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"v2ray-server/internal/config"
	"v2ray-server/internal/constants"
	"v2ray-server/internal/model"
	"v2ray-server/internal/repository"
	"v2ray-server/pkg/speedtest"
	"v2ray-server/pkg/types"
	"v2ray-server/pkg/xray"
)

// NodeInfo 是 model.Node 的服务层投影，补充 ProtocolLabel 等派生字段。
type NodeInfo struct {
	ID             uint            `json:"id"`
	SubscriptionID uint            `json:"subscription_id"`
	Name           string          `json:"name"`
	Protocol       string          `json:"protocol"`
	ProtocolLabel  string          `json:"protocol_label"`
	Address        string          `json:"address"`
	Port           int             `json:"port"`
	RawURL         string          `json:"raw_url"`
	Transport      types.Transport `json:"transport"`
	Latency        int64           `json:"latency"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

// NodeSummary 按延迟状态统计节点数量。
type NodeSummary struct {
	All       int64 `json:"all"`
	Available int64 `json:"available"`
	Pending   int64 `json:"pending"`
	Timeout   int64 `json:"timeout"`
}

// ProtocolOption 是协议筛选的下拉选项。
type ProtocolOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type NodeService struct {
	parentCtx   context.Context
	repo        *repository.NodeRepository
	speedTest   *speedtest.SpeedTest
	xraySvc     *XrayService
	cfg         *config.State
	speedLog    *TaggedLogger
	speedSlot   TaskSlot
	websiteSlot TaskSlot
}

// speedResultFlushInterval 测速结果增量落库间隔。
const speedResultFlushInterval = 3 * time.Second

// progressTypeNode 是节点测速进度事件的类型标识。
const progressTypeNode = "node_speedtest"

type NodeSpeedTestSelection struct {
	IDs    []uint
	Filter model.NodeFilter
}

var ErrNodeSpeedTestRunning = errors.New("node_speedtest_running")

func NewNodeService(parentCtx context.Context, xraySvc *XrayService, repo *repository.NodeRepository, cfg *config.State, logger *LogService) *NodeService {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	return &NodeService{
		parentCtx: parentCtx,
		repo:      repo,
		speedTest: speedtest.New(cfg),
		xraySvc:   xraySvc,
		cfg:       cfg,
		speedLog:  logger.NewTaggedLogger(constants.TagSpeedtest),
	}
}

func (s *NodeService) List(filter model.NodeFilter) ([]*model.Node, string, error) {
	if filter.Cursor == "" {
		if nodes, nextCursor, ok, err := s.listWithPinnedActiveNode(filter); ok || err != nil {
			return nodes, nextCursor, err
		}
	}
	return s.repo.FindByFilter(filter)
}

func (s *NodeService) StartSpeedTestJob(selection NodeSpeedTestSelection) (*ProgressBus, error) {
	initial := &OperationProgress{Type: progressTypeNode, Status: "running", Message: "准备节点测速"}
	bus, ok := s.speedSlot.Run(s.parentCtx, progressTypeNode, "节点测速异常", s.speedLog, initial, func(ctx context.Context, bus *ProgressBus) {
		s.runSpeedTestJob(ctx, selection, bus)
	})
	if !ok {
		return nil, ErrNodeSpeedTestRunning
	}
	return bus, nil
}

// CancelSpeedTest 取消当前进行中的节点测速任务，返回是否确实有任务被取消。
func (s *NodeService) CancelSpeedTest() bool {
	return s.speedSlot.Cancel()
}

func (s *NodeService) ActiveSpeedTestProgress() *OperationProgress {
	return s.speedSlot.ActiveProgress()
}

func (s *NodeService) runSpeedTestJob(ctx context.Context, selection NodeSpeedTestSelection, bus *ProgressBus) {
	start := time.Now()

	by := "filter"
	if len(selection.IDs) > 0 {
		by = "ids"
	}
	logComplete := func(total, success, failed int) {
		s.speedLog.Info("节点测速完成", map[string]any{
			"total": total, "by": by, "success": success, "failed": failed,
			"duration_ms": time.Since(start).Milliseconds(),
		})
	}

	nodes, err := s.resolveSpeedTestNodes(selection)
	if err != nil {
		s.speedLog.Error("节点测速准备失败", map[string]any{"error": err.Error()})
		bus.Publish(OperationProgress{
			Type:    progressTypeNode,
			Status:  "failed",
			Error:   err.Error(),
			Message: "节点测速准备失败",
		}, true)
		return
	}

	if len(nodes) == 0 {
		bus.Publish(OperationProgress{
			Type:    progressTypeNode,
			Status:  "empty",
			Message: "当前筛选无可测速节点",
		}, true)
		logComplete(0, 0, 0)
		return
	}

	bus.Publish(OperationProgress{
		Type:    progressTypeNode,
		Status:  "running",
		Total:   len(nodes),
		Message: "开始节点测速",
	}, false)

	writer := newSpeedResultWriter(s.repo, s.speedLog)
	defer writer.stopAndWait() // 兜底 panic 路径：完成末次落库

	total := len(nodes)
	s.speedTest.TestNodes(ctx, toSpeedNodes(nodes), func(r speedtest.Result) {
		completed, success, failed := writer.add(r)
		bus.Publish(OperationProgress{
			Type:      progressTypeNode,
			Status:    "running",
			Total:     total,
			Completed: completed,
			Success:   success,
			Failed:    failed,
			NodeID:    r.NodeID,
			Latency:   r.Latency,
			Error:     r.Error,
			Message:   "节点测速中",
		}, false)
	})

	// 先完成 SQLite 末次落库再发终态关闭 SSE，避免前端刷新节点列表时漏掉最后一批结果。
	writer.stopAndWait()
	success, failed := writer.stats()
	if ctx.Err() != nil {
		bus.Publish(OperationProgress{
			Type:      progressTypeNode,
			Status:    "cancelled",
			Total:     total,
			Completed: success + failed,
			Success:   success,
			Failed:    failed,
			Message:   "节点测速已取消",
		}, true)
		s.speedLog.Info("节点测速已取消", map[string]any{
			"total": total, "by": by, "success": success, "failed": failed,
			"duration_ms": time.Since(start).Milliseconds(),
		})
		return
	}
	bus.Publish(OperationProgress{
		Type:      progressTypeNode,
		Status:    "success",
		Total:     total,
		Completed: success + failed,
		Success:   success,
		Failed:    failed,
		Message:   "节点测速完成",
	}, true)
	logComplete(total, success, failed)
}

// speedResultWriter 收集测速结果并按固定间隔批量落库：
// 测速进行中增量写库，保证刷新页面后节点列表排序与统计即时反映已完成结果。
type speedResultWriter struct {
	repo   *repository.NodeRepository
	logger *TaggedLogger

	mu      sync.Mutex
	pending []repository.LatencyUpdate
	success int
	failed  int

	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

func newSpeedResultWriter(repo *repository.NodeRepository, logger *TaggedLogger) *speedResultWriter {
	w := &speedResultWriter{
		repo:   repo,
		logger: logger,
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
	go w.loop()
	return w
}

func (w *speedResultWriter) add(r speedtest.Result) (completed, success, failed int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = append(w.pending, repository.LatencyUpdate{ID: r.NodeID, Latency: r.Latency})
	if r.Error == "" {
		w.success++
	} else {
		w.failed++
	}
	return w.success + w.failed, w.success, w.failed
}

func (w *speedResultWriter) loop() {
	defer close(w.done)
	ticker := time.NewTicker(speedResultFlushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-w.stop:
			w.flush()
			return
		case <-ticker.C:
			w.flush()
		}
	}
}

func (w *speedResultWriter) flush() {
	w.mu.Lock()
	updates := w.pending
	w.pending = nil
	w.mu.Unlock()
	if len(updates) == 0 {
		return
	}
	if err := w.repo.BatchUpdateLatency(updates); err != nil {
		w.logger.Error("批量更新节点延迟失败", map[string]any{"count": len(updates), "error": err.Error()})
	}
}

// stopAndWait 停止后台落库循环并等待末次落库完成（幂等）。
func (w *speedResultWriter) stopAndWait() {
	w.stopOnce.Do(func() { close(w.stop) })
	<-w.done
}

func (w *speedResultWriter) stats() (success, failed int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.success, w.failed
}

func (s *NodeService) resolveSpeedTestNodes(selection NodeSpeedTestSelection) ([]*model.Node, error) {
	if ids := uniqueUintIDs(selection.IDs); len(ids) > 0 {
		return s.repo.FindByIDs(ids)
	}
	return s.repo.FindByFilterAll(selection.Filter)
}

func uniqueUintIDs(ids []uint) []uint {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[uint]struct{}, len(ids))
	result := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func ToNodeInfo(node *model.Node) *NodeInfo {
	if node == nil {
		return nil
	}
	return &NodeInfo{
		ID:             node.ID,
		SubscriptionID: node.SubscriptionID,
		Name:           node.Name,
		Protocol:       node.Protocol,
		ProtocolLabel:  types.ProtocolLabel(node.Protocol),
		Address:        node.Address,
		Port:           node.Port,
		RawURL:         node.RawURL,
		Transport:      node.Transport,
		Latency:        node.Latency,
		CreatedAt:      node.CreatedAt,
		UpdatedAt:      node.UpdatedAt,
	}
}

func ToNodeInfos(nodes []*model.Node) []NodeInfo {
	infos := make([]NodeInfo, 0, len(nodes))
	for _, node := range nodes {
		if info := ToNodeInfo(node); info != nil {
			infos = append(infos, *info)
		}
	}
	return infos
}

func (s *NodeService) SetActive(id uint) error {
	return s.xraySvc.SetActiveNode(id)
}

func (s *NodeService) Delete(id uint) error {
	err := s.repo.Delete(id)
	if err == nil && s.cfg.ActiveNodeID() == id {
		s.xraySvc.InvalidateActiveNodeCache()
	}
	return err
}

func (s *NodeService) DeleteFailedNodesByFilter(filter model.NodeFilter) (int64, error) {
	count, err := s.repo.DeleteByFilterAndLatency(filter, constants.LatencyTimeout)
	if err == nil && count > 0 {
		s.xraySvc.InvalidateActiveNodeCache()
	}
	return count, err
}

func (s *NodeService) GetTopNodes(limit int) ([]*model.Node, error) {
	return s.repo.FindTopNodes(limit)
}

func (s *NodeService) Summary() (*NodeSummary, error) {
	counts, err := s.repo.CountByLatencyStatus()
	if err != nil {
		return nil, err
	}
	return &NodeSummary{
		All:       counts.All,
		Available: counts.Available,
		Pending:   counts.Pending,
		Timeout:   counts.Timeout,
	}, nil
}

func (s *NodeService) GetProtocols() []ProtocolOption {
	options := make([]ProtocolOption, len(constants.NodeProtocols))
	for i, p := range constants.NodeProtocols {
		options[i] = ProtocolOption{Value: p, Label: types.ProtocolLabel(p)}
	}
	return options
}

func toSpeedNodes(nodes []*model.Node) []speedtest.Node {
	speedNodes := make([]speedtest.Node, len(nodes))
	for i, n := range nodes {
		node := n
		var tlsHost string
		if tlsCfg := node.Transport.TLS; node.Transport.Security == types.SecurityTLS && tlsCfg != nil {
			tlsHost = tlsCfg.ServerName
		}
		speedNodes[i] = speedtest.Node{
			ID:            node.ID,
			BuildOutbound: func() types.Map { return xray.BuildOutbound(node.ToParsed()) },
			Addr:          node.Address,
			Port:          node.Port,
			TLSHost:       tlsHost,
		}
	}
	return speedNodes
}

func (s *NodeService) listWithPinnedActiveNode(filter model.NodeFilter) ([]*model.Node, string, bool, error) {
	activeID := s.cfg.ActiveNodeID()
	if activeID == 0 {
		return nil, "", false, nil
	}

	activeNode, err := s.repo.FindMatchingByID(activeID, filter)
	if err != nil || activeNode == nil {
		return nil, "", false, nil
	}

	pinnedFilter := filter
	pinnedFilter.ExcludeID = activeID
	if filter.Limit > 0 {
		if filter.Limit == 1 {
			pinnedFilter.Limit = 1
			_, nextCursor, err := s.repo.FindByFilter(pinnedFilter)
			if err != nil {
				return nil, "", true, err
			}
			return []*model.Node{activeNode}, nextCursor, true, nil
		}
		pinnedFilter.Limit = filter.Limit - 1
	}
	nodes, nextCursor, err := s.repo.FindByFilter(pinnedFilter)
	if err != nil {
		return nil, "", true, err
	}

	pinned := make([]*model.Node, 0, len(nodes)+1)
	pinned = append(pinned, activeNode)
	pinned = append(pinned, nodes...)
	return pinned, nextCursor, true, nil
}
