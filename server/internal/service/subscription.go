package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"v2ray-server/internal/constants"
	"v2ray-server/internal/model"
	"v2ray-server/internal/repository"
	"v2ray-server/pkg/subscription"
	"v2ray-server/pkg/types"
	"v2ray-server/pkg/utils"

	"gorm.io/gorm"
)

const (
	progressTypeSubscription = "subscription_update"
	maxRefreshConcurrency    = 4
	singleFetchTimeout       = 30 * time.Second
	mirrorFetchTimeout       = 15 * time.Second
)

var ErrSubscriptionRefreshRunning = errors.New("subscription_refresh_running")

type SubscriptionService struct {
	parentCtx   context.Context
	repo        *repository.SubscriptionRepository
	nodeRepo    *repository.NodeRepository
	logger      *TaggedLogger
	client      *http.Client
	refreshSlot TaskSlot
}

func NewSubscriptionService(parentCtx context.Context, db *gorm.DB, logSvc *LogService, nodeRepo *repository.NodeRepository) *SubscriptionService {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	return &SubscriptionService{
		parentCtx: parentCtx,
		repo:      repository.NewSubscriptionRepository(db),
		nodeRepo:  nodeRepo,
		logger:    logSvc.NewTaggedLogger(constants.TagSubscription),
		client:    utils.LongRunningHTTPClient(),
	}
}

// StartRefreshJob 在后台独占执行一次批量订阅更新，返回进度总线；已有任务运行时返回 ErrSubscriptionRefreshRunning。
func (s *SubscriptionService) StartRefreshJob(ids []uint) (*ProgressBus, error) {
	bus, ok := s.refreshSlot.Run(s.parentCtx, progressTypeSubscription, "订阅更新异常", s.logger, nil, func(ctx context.Context, bus *ProgressBus) {
		s.runRefreshJob(ctx, ids, bus)
	})
	if !ok {
		return nil, ErrSubscriptionRefreshRunning
	}
	return bus, nil
}

func (s *SubscriptionService) log(op string, id uint, name string, err error) {
	if err != nil {
		s.logger.Error(op+"失败", map[string]any{"id": id, "name": name, "error": err.Error()})
	} else {
		s.logger.Info(op+"成功", map[string]any{"id": id, "name": name})
	}
}

func (s *SubscriptionService) fail(id uint, stage string, err error, fetchMs int64, start time.Time) error {
	s.updateSyncStatus(id, "failed", nil)
	s.logger.Error(stage+"失败", map[string]any{
		"id":       id,
		"error":    err.Error(),
		"fetch_ms": fetchMs,
		"total_ms": time.Since(start).Milliseconds(),
	})
	return err
}

func (s *SubscriptionService) markSuccess(id uint, name, msg string, fetchMs int64, start time.Time) {
	now := time.Now()
	s.updateSyncStatus(id, "success", &now)
	s.logger.Info("订阅更新"+msg, map[string]any{
		"id":       id,
		"name":     name,
		"fetch_ms": fetchMs,
		"total_ms": time.Since(start).Milliseconds(),
	})
}

func (s *SubscriptionService) List() ([]model.Subscription, error) {
	return s.repo.FindAllWithNodeCount()
}

func (s *SubscriptionService) Get(id uint) (*model.Subscription, error) {
	return s.repo.FindByIDWithNodeCount(id)
}

func (s *SubscriptionService) Create(sub *model.Subscription) error {
	normalized, err := normalizeSubscriptionURL(sub.URL)
	if err != nil {
		return err
	}
	sub.URL = normalized
	err = s.repo.Create(sub)
	s.log("创建订阅", sub.ID, sub.Name, err)
	return err
}

func (s *SubscriptionService) Update(sub *model.Subscription) (*model.Subscription, error) {
	normalized, err := normalizeSubscriptionURL(sub.URL)
	if err != nil {
		return nil, err
	}
	sub.URL = normalized
	err = s.repo.Update(sub)
	s.log("更新订阅", sub.ID, sub.Name, err)
	if err != nil {
		return nil, err
	}
	return s.repo.FindByIDWithNodeCount(sub.ID)
}

func (s *SubscriptionService) Delete(id uint) error {
	sub, err := s.Get(id)
	if err != nil {
		return err
	}
	err = s.repo.DeleteWithNodes(id)
	s.log("删除订阅", id, sub.Name, err)
	return err
}

func (s *SubscriptionService) runRefreshJob(ctx context.Context, ids []uint, bus *ProgressBus) {
	targetIDs := ids
	if len(targetIDs) == 0 {
		subs, err := s.List()
		if err != nil {
			bus.Publish(OperationProgress{
				Type:    progressTypeSubscription,
				Status:  "failed",
				Error:   err.Error(),
				Message: "读取订阅列表失败",
			}, true)
			return
		}
		targetIDs = make([]uint, 0, len(subs))
		for _, sub := range subs {
			targetIDs = append(targetIDs, sub.ID)
		}
	}

	total := len(targetIDs)
	var (
		mu      sync.Mutex
		success int
		failed  int
	)

	progLocked := func(id uint, msg, errMsg string) {
		bus.Publish(OperationProgress{
			Type:      progressTypeSubscription,
			Status:    "running",
			Total:     total,
			Completed: success + failed,
			Success:   success,
			Failed:    failed,
			NodeID:    id,
			Message:   msg,
			Error:     errMsg,
		}, false)
	}

	progLocked(0, "开始更新订阅", "")

	sem := make(chan struct{}, max(1, min(total, maxRefreshConcurrency)))
	var wg sync.WaitGroup
loop:
	for _, id := range targetIDs {
		if ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
			break loop
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(subID uint) {
			defer func() { <-sem; wg.Done() }()
			err := s.updateNodes(ctx, subID)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed++
				progLocked(subID, "订阅更新失败", err.Error())
				return
			}
			success++
			progLocked(subID, "订阅更新成功", "")
		}(id)
	}
	wg.Wait()

	finalStatus := "success"
	if failed > 0 && success == 0 {
		finalStatus = "failed"
	}
	bus.Publish(OperationProgress{
		Type:      progressTypeSubscription,
		Status:    finalStatus,
		Total:     total,
		Completed: success + failed,
		Success:   success,
		Failed:    failed,
		Message:   "订阅批量更新完成",
	}, true)
}

func (s *SubscriptionService) updateNodes(ctx context.Context, id uint) error {
	start := time.Now()

	sub, err := s.Get(id)
	if err != nil {
		return s.fail(id, "获取订阅", err, 0, start)
	}

	ifNoneMatch := ""
	if sub.NodeCount > 0 {
		ifNoneMatch = sub.ETag
	}
	fetchStart := time.Now()
	body, etag, notModified, err := s.fetchWithFallback(ctx, id, parseSubscriptionURLs(sub.URL), ifNoneMatch)
	fetchMs := time.Since(fetchStart).Milliseconds()
	if err != nil {
		return s.fail(id, "拉取订阅", err, fetchMs, start)
	}
	if notModified {
		s.markSuccess(id, sub.Name, "内容未变更 (304)", fetchMs, start)
		return nil
	}

	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	if sub.ContentHash == hash && sub.NodeCount > 0 {
		if etag != "" && etag != sub.ETag {
			_ = s.repo.SaveNodesAndContentHash(nil, id, hash, etag)
		}
		s.markSuccess(id, sub.Name, "内容未变更", fetchMs, start)
		return nil
	}

	urls := subscription.CleanContent(string(body))
	parsed, failed := subscription.ParseNodesWithDedup(urls)
	if len(parsed) == 0 && len(urls) > 0 {
		return s.fail(id, "解析订阅", fmt.Errorf("%d 个 URL 全部解析失败", len(urls)), fetchMs, start)
	}

	nodes := make([]*model.Node, 0, len(parsed))
	for _, n := range parsed {
		nodes = append(nodes, convertParsedNodeToModel(n))
	}
	newNodes, err := s.filterNewNodes(nodes, id)
	if err != nil {
		return s.fail(id, "读取现有节点", err, fetchMs, start)
	}

	if err := s.repo.SaveNodesAndContentHash(newNodes, id, hash, etag); err != nil {
		return s.fail(id, "写入节点", err, fetchMs, start)
	}

	msg := fmt.Sprintf("完成: %d 解析, %d 新增", len(parsed), len(newNodes))
	if failed > 0 {
		msg += fmt.Sprintf(", %d 解析失败", failed)
	}
	s.markSuccess(id, sub.Name, msg, fetchMs, start)
	return nil
}

func parseSubscriptionURLs(raw string) []string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	seen := make(map[string]struct{}, len(lines))
	urls := make([]string, 0, len(lines))
	for _, line := range lines {
		u := strings.TrimSpace(line)
		if u == "" {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		urls = append(urls, u)
	}
	return urls
}

func normalizeSubscriptionURL(raw string) (string, error) {
	urls := parseSubscriptionURLs(raw)
	if len(urls) == 0 {
		return "", fmt.Errorf("订阅地址不能为空")
	}
	return strings.Join(urls, "\n"), nil
}

// fetchWithFallback 按顺序尝试多个镜像地址；仅首地址携带 If-None-Match，避免跨镜像 ETag 语义不一致。
func (s *SubscriptionService) fetchWithFallback(ctx context.Context, id uint, urls []string, ifNoneMatch string) ([]byte, string, bool, error) {
	if len(urls) == 0 {
		return nil, "", false, fmt.Errorf("订阅地址为空")
	}
	attemptTimeout := singleFetchTimeout
	if len(urls) > 1 {
		attemptTimeout = mirrorFetchTimeout
	}

	var lastErr error
	for i, u := range urls {
		if ctx.Err() != nil {
			return nil, "", false, ctx.Err()
		}
		etagHeader := ""
		if i == 0 {
			etagHeader = ifNoneMatch
		}
		attemptCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		body, etag, notModified, err := s.fetchContent(attemptCtx, u, etagHeader)
		cancel()
		if err == nil {
			if i > 0 {
				s.logger.Info("订阅已通过备用镜像拉取成功", map[string]any{"id": id, "mirror_index": i + 1, "url": u})
				etag = "" // 仅持久化首地址的 ETag，避免跨镜像 ETag 错配
			}
			return body, etag, notModified, nil
		}
		lastErr = err
		if i+1 < len(urls) {
			s.logger.Info("订阅镜像拉取失败，切换下一个镜像", map[string]any{"id": id, "mirror_index": i + 1, "url": u, "error": err.Error()})
		}
	}
	if len(urls) > 1 {
		return nil, "", false, fmt.Errorf("全部 %d 个镜像拉取失败: %w", len(urls), lastErr)
	}
	return nil, "", false, lastErr
}

func (s *SubscriptionService) fetchContent(ctx context.Context, url, ifNoneMatch string) (body []byte, etag string, notModified bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", false, err
	}
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, "", false, fmt.Errorf("fetch subscription: do request: %w", err)
	}
	defer resp.Body.Close()
	etag = resp.Header.Get("ETag")
	if resp.StatusCode == http.StatusNotModified {
		return nil, etag, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", false, fmt.Errorf("fetch subscription failed: HTTP %d", resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, "", false, fmt.Errorf("fetch subscription: read body: %w", err)
	}
	return body, etag, false, nil
}

func (s *SubscriptionService) updateSyncStatus(id uint, status string, syncedAt *time.Time) {
	if err := s.repo.UpdateSyncStatus(id, status, syncedAt); err != nil {
		s.logger.Error("更新订阅同步状态失败", map[string]any{"id": id, "status": status, "error": err.Error()})
	}
}

func (s *SubscriptionService) filterNewNodes(nodes []*model.Node, subscriptionID uint) ([]*model.Node, error) {
	existingKeys, err := s.nodeRepo.FindExistingIdentityKeys(nodes)
	if err != nil {
		return nil, err
	}
	var newNodes []*model.Node
	for _, node := range nodes {
		node.SubscriptionID = subscriptionID
		if _, exists := existingKeys[node.IdentityKey()]; exists {
			continue
		}
		newNodes = append(newNodes, node)
	}
	return newNodes, nil
}

func convertParsedNodeToModel(n *types.ParsedNode) *model.Node {
	return &model.Node{Name: n.Name, Protocol: n.Protocol, Address: n.Address, Port: n.Port, RawURL: n.RawURL, RawConfig: n.RawConfig, Transport: n.Transport}
}
