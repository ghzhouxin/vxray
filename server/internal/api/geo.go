package api

import (
	"github.com/gin-gonic/gin"
	"v2ray-server/internal/constants"
	"v2ray-server/pkg/response"
)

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
