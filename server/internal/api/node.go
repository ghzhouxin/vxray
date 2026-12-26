package api

import (
	"github.com/gin-gonic/gin"
	"v2ray-server/internal/model"
	"v2ray-server/internal/service"
	"v2ray-server/pkg/response"
)

func (h *handler) listNodes(c *gin.Context) {
	filter := buildNodeFilter(c)
	nodes, nextCursor, err := h.services.Node.List(filter)
	if h.handleError(c, err) {
		return
	}
	response.Success(c, nodeListResponse{Items: service.ToNodeInfos(nodes), NextCursor: nextCursor})
}

func (h *handler) activateNode(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if h.handleError(c, h.services.Node.SetActive(id)) {
		return
	}
	response.SuccessMessage(c, "node activated")
}

func (h *handler) deleteNode(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if h.handleError(c, h.services.Node.Delete(id)) {
		return
	}
	response.SuccessMessage(c, "node deleted")
}

func (h *handler) deleteFailedNodes(c *gin.Context) {
	var filter model.NodeFilter
	if !bindJSON(c, &filter) {
		return
	}

	count, err := h.services.Node.DeleteFailedNodesByFilter(filter)
	if h.handleError(c, err) {
		return
	}
	response.Success(c, gin.H{"count": count})
}

func (h *handler) speedTestNodes(c *gin.Context) {
	var req nodeSpeedTestRequest
	if !bindJSON(c, &req) {
		return
	}

	selection := service.NodeSpeedTestSelection{
		IDs:    req.IDs,
		Filter: req.Filter,
	}

	bus, err := h.services.Node.StartSpeedTestJob(selection)
	if h.handleError(c, err) {
		return
	}
	streamProgressSSE(c, bus)
}

func (h *handler) cancelNodeSpeedTest(c *gin.Context) {
	response.Success(c, gin.H{"cancelled": h.services.Node.CancelSpeedTest()})
}
