package api

import (
	"github.com/gin-gonic/gin"
	"v2ray-server/pkg/response"
)

func (h *handler) toggleProxy(c *gin.Context) {
	var req proxyToggleRequest
	if !bindJSON(c, &req) {
		return
	}
	msg, err := h.services.Proxy.Toggle(req.Enabled)
	if h.handleError(c, err) {
		return
	}
	response.SuccessMessage(c, msg)
}
