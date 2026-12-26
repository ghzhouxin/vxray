package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"v2ray-server/internal/config"
	"v2ray-server/internal/constants"
	"v2ray-server/pkg/clash"
	"v2ray-server/pkg/response"
	"v2ray-server/pkg/types"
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
	response.Success(c, ConsoleSnapshot{
		NodeSummary:   *nodeSummary,
		Runtime:       buildRuntimeStatus(h.services),
		Subscriptions: subscriptions,
		Protocols:     h.services.Node.GetProtocols(),
	})
}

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

func (h *handler) getGeoStatus(c *gin.Context) {
	response.Success(c, h.services.Geo.GetFileInfo())
}

func (h *handler) downloadAllGeo(c *gin.Context) {
	h.services.Log.Info(constants.TagGeo, "开始更新 Geo 文件", nil)
	if h.handleError(c, h.services.Geo.DownloadAll(c.Request.Context())) {
		h.services.Log.Error(constants.TagGeo, "更新 Geo 文件失败", nil)
		return
	}
	h.services.Log.Info(constants.TagGeo, "Geo 文件已更新", nil)
	response.SuccessMessage(c, "all geo files downloaded successfully")
}

func (h *handler) getSettings(c *gin.Context) {
	response.Success(c, configResponse{
		Settings: h.services.Config.UserSettings(),
		System:   h.services.Config.SystemMeta(),
	})
}

func (h *handler) getDefaultSettings(c *gin.Context) {
	response.Success(c, config.DefaultUserSettings())
}

func (h *handler) updateSettings(c *gin.Context) {
	var settings config.UserSettings
	if !bindJSON(c, &settings) {
		return
	}
	if h.handleError(c, h.services.Config.UpdateAndSaveSettings(settings)) {
		return
	}
	response.SuccessMessage(c, "config updated")
}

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
