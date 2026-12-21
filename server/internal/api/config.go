package api

import (
	"github.com/gin-gonic/gin"
	"v2ray-server/internal/config"
	"v2ray-server/pkg/response"
)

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
