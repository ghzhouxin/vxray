package api

import (
	"v2ray-server/internal/service"

	"github.com/gin-gonic/gin"
)

type handler struct{ services *service.Container }

func SetupRoutes(r *gin.Engine, services *service.Container) {
	r.Use(CORS())

	h := &handler{services: services}

	api := r.Group("/api")
	{
		api.GET("/console", h.getConsole)
		api.GET("/events", h.streamEvents)

		subs := api.Group("/subscriptions")
		{
			subs.POST("", h.createSubscription)
			subs.PUT("/:id", h.updateSubscription)
			subs.DELETE("/:id", h.deleteSubscription)
			subs.POST("/refresh", h.refreshSubscriptions)
		}

		nodes := api.Group("/nodes")
		{
			nodes.GET("", h.listNodes)
			nodes.POST("/speedtest", h.speedTestNodes)
			nodes.POST("/speedtest/cancel", h.cancelNodeSpeedTest)
			nodes.POST("/:id/activate", h.activateNode)
			nodes.DELETE("/:id", h.deleteNode)
			nodes.POST("/delete-failed", h.deleteFailedNodes)
		}

		xray := api.Group("/xray")
		{
			xray.POST("/runtime/start", h.startXray)
			xray.POST("/runtime/stop", h.stopXray)
			xray.GET("/config", h.getXrayConfig)
			xray.GET("/config/default", h.getDefaultXrayConfig)
			xray.GET("/config/runtime", h.getRuntimeXrayConfig)
			xray.PUT("/config", h.saveXrayConfig)
			xray.PUT("/routing-mode", h.setRoutingMode)
			xray.POST("/speedtest/websites", h.speedTestWebsites)
			xray.POST("/speedtest/websites/auto", h.autoWebsiteSpeedTest)
			xray.POST("/speedtest/websites/auto/cancel", h.cancelAutoWebsiteSpeedTest)
			xray.GET("/egress", h.probeEgress)
		}

		tun := api.Group("/tun")
		{
			tun.GET("/preflight", h.tunPreflight)
			tun.POST("/enable", h.enableTun)
			tun.POST("/disable", h.disableTun)
		}

		proxy := api.Group("/proxy")
		{
			proxy.POST("/toggle", h.toggleProxy)
		}

		geo := api.Group("/geo")
		{
			geo.GET("/status", h.getGeoStatus)
			geo.POST("/download/all", h.downloadAllGeo)
		}

		settings := api.Group("/settings")
		{
			settings.GET("", h.getSettings)
			settings.PUT("", h.updateSettings)
			settings.GET("/default", h.getDefaultSettings)
		}

		logs := api.Group("/logs")
		{
			logs.GET("", h.listLogs)
			logs.DELETE("", h.clearLogs)
			logs.GET("/access", h.listAccessLogs)
			logs.DELETE("/access", h.clearAccessLogs)
		}

		api.GET("/clash", h.clashSubscription)
	}
}
