package model

import (
	"time"

	"v2ray-server/pkg/types"
)

type Node struct {
	ID             uint            `json:"id" gorm:"primaryKey"`
	SubscriptionID uint            `json:"subscription_id" gorm:"index"`
	Name           string          `json:"name" gorm:"not null;index"`
	Protocol       string          `json:"protocol" gorm:"not null;index"`
	Address        string          `json:"address" gorm:"not null"`
	Port           int             `json:"port" gorm:"not null"`
	RawURL         string          `json:"raw_url" gorm:"type:text"`
	RawConfig      types.Map       `json:"-" gorm:"type:text"`
	Transport      types.Transport `json:"transport" gorm:"type:text"`
	Latency        int64           `json:"latency" gorm:"index"`
	LatencyRank    int             `json:"-" gorm:"index"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

func (n *Node) IdentityKey() string {
	return types.IdentityKey(n.Address, n.Port, n.Protocol)
}

func (n *Node) ToParsed() *types.ParsedNode {
	return &types.ParsedNode{
		Name:      n.Name,
		Protocol:  n.Protocol,
		Address:   n.Address,
		Port:      n.Port,
		RawURL:    n.RawURL,
		RawConfig: n.RawConfig,
		Transport: n.Transport,
	}
}

type NodeFilter struct {
	SubscriptionID  uint
	Protocol        string
	Keyword         string
	LatencyStatuses []string
	Cursor          string
	Limit           int
	ExcludeID       uint
}
