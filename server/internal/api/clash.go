package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"v2ray-server/internal/constants"
	"v2ray-server/pkg/clash"
	"v2ray-server/pkg/types"
)

func (h *handler) clashSubscription(c *gin.Context) {
	nodes, err := h.services.Node.GetTopNodes(constants.ClashTopNodesLimit)
	if h.handleError(c, err) {
		return
	}

	parsed := make([]*types.ParsedNode, len(nodes))
	for i, n := range nodes {
		parsed[i] = n.ToParsed()
	}
	data, err := clash.GenerateConfig(parsed)
	if h.handleError(c, err) {
		return
	}

	c.Data(http.StatusOK, "text/yaml; charset=utf-8", data)
}
