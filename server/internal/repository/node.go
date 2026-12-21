package repository

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"v2ray-server/internal/constants"
	"v2ray-server/internal/model"

	"gorm.io/gorm"
)

type NodeRepository struct {
	db *gorm.DB
}

func NewNodeRepository(db *gorm.DB) *NodeRepository { return &NodeRepository{db: db} }

type nodeCursor struct {
	ID          uint  `json:"id"`
	Latency     int64 `json:"latency,omitempty"`
	LatencyRank int   `json:"latency_rank,omitempty"`
}

func (r *NodeRepository) FindByID(id uint) (*model.Node, error) {
	var node model.Node
	if err := r.db.First(&node, id).Error; err != nil {
		return nil, err
	}
	return &node, nil
}

func (r *NodeRepository) FindByFilter(filter model.NodeFilter) ([]*model.Node, string, error) {
	var nodes []*model.Node
	query := r.buildFilteredQuery(filter)
	query = r.applyNodeCursor(query, filter.Cursor)
	query = r.applyNodeSort(query)
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit + 1)
	}
	if err := query.Find(&nodes).Error; err != nil {
		return nil, "", err
	}

	var nextCursor string
	if filter.Limit > 0 && len(nodes) > filter.Limit {
		last := nodes[filter.Limit-1]
		cursor, err := encodeNodeCursor(last)
		if err != nil {
			return nil, "", err
		}
		nextCursor = cursor
		nodes = nodes[:filter.Limit]
	}
	return nodes, nextCursor, nil
}

// FindByFilterAll 按筛选条件返回全部节点（无分页、无置顶），测速用。
func (r *NodeRepository) FindByFilterAll(filter model.NodeFilter) ([]*model.Node, error) {
	var nodes []*model.Node
	return nodes, r.buildFilteredQuery(filter).Find(&nodes).Error
}

func (r *NodeRepository) FindByIDs(ids []uint) ([]*model.Node, error) {
	var nodes []*model.Node
	return nodes, r.db.Where("id IN ?", ids).Find(&nodes).Error
}

func (r *NodeRepository) FindTopNodes(limit int) ([]*model.Node, error) {
	var nodes []*model.Node
	query := r.db.Where("latency >= ?", constants.LatencyMinValid).Order("latency ASC").Order("id ASC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	return nodes, query.Find(&nodes).Error
}

func (r *NodeRepository) FindExistingIdentityKeys(nodes []*model.Node) (map[string]struct{}, error) {
	keys := make(map[string]struct{})
	endpoints := collectNodeEndpoints(nodes)
	if len(endpoints) == 0 {
		return keys, nil
	}

	for start := 0; start < len(endpoints); start += constants.NodeBatchSize {
		end := min(start+constants.NodeBatchSize, len(endpoints))
		batch := endpoints[start:end]

		placeholders := make([]string, len(batch))
		args := make([]any, 0, len(batch)*2)
		for i, ep := range batch {
			placeholders[i] = "(?,?)"
			args = append(args, ep.Address, ep.Port)
		}
		query := r.db.Model(&model.Node{}).
			Select("address, port, protocol").
			Where("(address, port) IN ("+strings.Join(placeholders, ",")+")", args...)

		var existing []model.Node
		if err := query.Find(&existing).Error; err != nil {
			return nil, err
		}
		for _, node := range existing {
			keys[node.IdentityKey()] = struct{}{}
		}
	}

	return keys, nil
}

type NodeSummaryCounts struct {
	All       int64 `gorm:"column:total_count"`
	Available int64
	Pending   int64
	Timeout   int64
}

func (r *NodeRepository) CountByLatencyStatus() (*NodeSummaryCounts, error) {
	var counts NodeSummaryCounts
	err := r.db.Model(&model.Node{}).Select(`
		COUNT(*) AS total_count,
		SUM(CASE WHEN latency >= ? THEN 1 ELSE 0 END) AS available,
		SUM(CASE WHEN latency = ? OR latency IS NULL THEN 1 ELSE 0 END) AS pending,
		SUM(CASE WHEN latency = ? THEN 1 ELSE 0 END) AS timeout
	`, constants.LatencyMinValid, constants.LatencyUntested, constants.LatencyTimeout).Scan(&counts).Error
	return &counts, err
}

type LatencyUpdate struct {
	ID      uint
	Latency int64
}

const latencyUpdateBatchSize = 200

// BatchUpdateLatency 用单条 CASE WHEN 分批更新，避免 N 条单行 UPDATE，
// 同时控制每批规模防止超出 SQLite 参数/表达式深度上限。
func (r *NodeRepository) BatchUpdateLatency(updates []LatencyUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	if len(updates) <= latencyUpdateBatchSize {
		return batchUpdateLatencyChunk(r.db, updates)
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		for start := 0; start < len(updates); start += latencyUpdateBatchSize {
			end := min(start+latencyUpdateBatchSize, len(updates))
			if err := batchUpdateLatencyChunk(tx, updates[start:end]); err != nil {
				return err
			}
		}
		return nil
	})
}

func batchUpdateLatencyChunk(db *gorm.DB, updates []LatencyUpdate) error {
	latencyCases := strings.Builder{}
	rankCases := strings.Builder{}
	ids := make([]uint, 0, len(updates))
	for _, u := range updates {
		latencyCases.WriteString(fmt.Sprintf("WHEN %d THEN %d ", u.ID, u.Latency))
		rankCases.WriteString(fmt.Sprintf("WHEN %d THEN %d ", u.ID, latencyRank(u.Latency)))
		ids = append(ids, u.ID)
	}

	sql := fmt.Sprintf(
		"UPDATE nodes SET latency = CASE id %sEND, latency_rank = CASE id %sEND WHERE id IN ?",
		latencyCases.String(), rankCases.String(),
	)
	return db.Exec(sql, ids).Error
}

func (r *NodeRepository) Delete(id uint) error { return r.db.Delete(&model.Node{}, id).Error }
func (r *NodeRepository) DeleteByFilterAndLatency(filter model.NodeFilter, latency int64) (int64, error) {
	query := r.db.Model(&model.Node{}).Where("latency = ?", latency)
	query = r.applySubscriptionFilter(query, filter)
	result := query.Delete(&model.Node{})
	return result.RowsAffected, result.Error
}

func (r *NodeRepository) FindMatchingByID(id uint, filter model.NodeFilter) (*model.Node, error) {
	var node model.Node
	if err := r.buildFilteredQuery(filter).Where("id = ?", id).First(&node).Error; err != nil {
		return nil, err
	}
	return &node, nil
}

func (r *NodeRepository) buildFilteredQuery(filter model.NodeFilter) *gorm.DB {
	query := r.db.Model(&model.Node{})
	query = r.applySubscriptionFilter(query, filter)
	return r.applyLatencyStatusesFilter(query, filter.LatencyStatuses)
}

func (r *NodeRepository) applySubscriptionFilter(query *gorm.DB, filter model.NodeFilter) *gorm.DB {
	if filter.ExcludeID > 0 {
		query = query.Where("id <> ?", filter.ExcludeID)
	}
	if filter.SubscriptionID > 0 {
		query = query.Where("subscription_id = ?", filter.SubscriptionID)
	}
	if filter.Protocol != "" {
		query = query.Where("protocol = ?", filter.Protocol)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := "%" + kw + "%"
		conditions := []string{
			"name LIKE ?",
			"address LIKE ?",
			"protocol LIKE ?",
			"raw_url LIKE ?",
		}
		args := []any{like, like, like, like}
		if portValue, err := strconv.Atoi(kw); err == nil {
			conditions = append(conditions, "port = ?")
			args = append(args, portValue)
		}
		query = query.Where("("+strings.Join(conditions, " OR ")+")", args...)
	}
	return query
}

func (r *NodeRepository) applyLatencyStatusesFilter(query *gorm.DB, statuses []string) *gorm.DB {
	if len(statuses) == 0 {
		return query
	}
	var conditions []string
	var args []any
	for _, status := range statuses {
		switch status {
		case constants.LatencyStatusPending:
			conditions = append(conditions, "(latency = ? OR latency IS NULL)")
			args = append(args, constants.LatencyUntested)
		case constants.LatencyStatusAvailable:
			conditions = append(conditions, "latency >= ?")
			args = append(args, constants.LatencyMinValid)
		case constants.LatencyStatusTimeout:
			conditions = append(conditions, "latency = ?")
			args = append(args, constants.LatencyTimeout)
		}
	}
	if len(conditions) == 0 {
		return query
	}
	return query.Where("("+strings.Join(conditions, " OR ")+")", args...)
}

func (r *NodeRepository) applyNodeSort(query *gorm.DB) *gorm.DB {
	return query.Order("latency_rank ASC").Order("latency ASC").Order("id ASC")
}

func (r *NodeRepository) applyNodeCursor(query *gorm.DB, cursorValue string) *gorm.DB {
	cursor, ok := decodeNodeCursor(cursorValue)
	if !ok {
		return query
	}

	return query.Where("latency_rank > ? OR (latency_rank = ? AND latency > ?) OR (latency_rank = ? AND latency = ? AND id > ?)", cursor.LatencyRank, cursor.LatencyRank, cursor.Latency, cursor.LatencyRank, cursor.Latency, cursor.ID)
}

func encodeNodeCursor(node *model.Node) (string, error) {
	data, err := json.Marshal(nodeCursor{
		ID:          node.ID,
		Latency:     node.Latency,
		LatencyRank: node.LatencyRank,
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func decodeNodeCursor(value string) (nodeCursor, bool) {
	if value == "" {
		return nodeCursor{}, false
	}
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nodeCursor{}, false
	}
	var cursor nodeCursor
	if err := json.Unmarshal(data, &cursor); err != nil {
		return nodeCursor{}, false
	}
	return cursor, true
}

func latencyRank(latency int64) int {
	switch constants.LatencyStatus(latency) {
	case constants.LatencyStatusAvailable:
		return 0
	case constants.LatencyStatusTimeout:
		return 2
	default:
		return 1
	}
}

type nodeEndpoint struct {
	Address string
	Port    int
}

func collectNodeEndpoints(nodes []*model.Node) []nodeEndpoint {
	seen := make(map[nodeEndpoint]struct{}, len(nodes))
	endpoints := make([]nodeEndpoint, 0, len(nodes))
	for _, node := range nodes {
		if node == nil {
			continue
		}
		ep := nodeEndpoint{Address: node.Address, Port: node.Port}
		if _, exists := seen[ep]; exists {
			continue
		}
		seen[ep] = struct{}{}
		endpoints = append(endpoints, ep)
	}
	return endpoints
}
