package api

import (
	"github.com/gin-gonic/gin"
	"v2ray-server/internal/model"
	"v2ray-server/pkg/response"
)

func (h *handler) createSubscription(c *gin.Context) {
	var req subscriptionRequest
	if !bindJSON(c, &req) {
		return
	}
	sub := &model.Subscription{Name: req.Name, URL: req.URL}
	if h.handleError(c, h.services.Subscription.Create(sub)) {
		return
	}
	response.Created(c, sub)
}

func (h *handler) updateSubscription(c *gin.Context) {
	var req subscriptionRequest
	if !bindJSON(c, &req) {
		return
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	sub := &model.Subscription{ID: id, Name: req.Name, URL: req.URL}
	updated, err := h.services.Subscription.Update(sub)
	if h.handleError(c, err) {
		return
	}
	response.Success(c, updated)
}

func (h *handler) deleteSubscription(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if h.handleError(c, h.services.Subscription.Delete(id)) {
		return
	}
	h.services.Xray.InvalidateActiveNodeCache()
	response.SuccessMessage(c, "deleted")
}

func (h *handler) refreshSubscriptions(c *gin.Context) {
	var req subscriptionBatchRequest
	if !bindJSON(c, &req) {
		return
	}
	bus, err := h.services.Subscription.StartRefreshJob(req.IDs)
	if h.handleError(c, err) {
		return
	}
	streamProgressSSE(c, bus)
}
