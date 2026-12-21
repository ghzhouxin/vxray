package api

import (
	"v2ray-server/pkg/response"

	"github.com/gin-gonic/gin"
)

func (h *handler) getConsole(c *gin.Context) {
	nodeSummary, err := h.services.Node.Summary()
	if h.handleError(c, err) {
		return
	}

	subscriptions, err := h.services.Subscription.List()
	if h.handleError(c, err) {
		return
	}

	response.Success(c, consoleSnapshot{
		NodeSummary:   *nodeSummary,
		Runtime:       buildRuntimeStatus(h.services),
		Subscriptions: subscriptions,
		Protocols:     h.services.Node.GetProtocols(),
	})
}
