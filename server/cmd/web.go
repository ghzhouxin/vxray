package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"v2ray-server/pkg/response"

	"github.com/gin-gonic/gin"
)

//go:embed all:webdist
var embeddedWeb embed.FS

func registerStaticWebRoutes(r *gin.Engine) {
	webFS, err := fs.Sub(embeddedWeb, "webdist")
	if err != nil {
		log.Printf("Embedded web fs error: %v", err)
		return
	}

	indexBytes, err := fs.ReadFile(webFS, "index.html")
	if err != nil {
		log.Println("Embedded web dist not built; serving API only")
		return
	}

	if assetsFS, err := fs.Sub(webFS, "assets"); err == nil {
		r.StaticFS("/assets", http.FS(assetsFS))
	}

	for _, file := range []string{"favicon.svg", "favicon.ico"} {
		if data, err := fs.ReadFile(webFS, file); err == nil {
			contentType := "image/x-icon"
			if strings.HasSuffix(file, ".svg") {
				contentType = "image/svg+xml"
			}
			r.GET("/"+file, func(c *gin.Context) {
				c.Data(http.StatusOK, contentType, data)
			})
		}
	}

	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			response.NotFound(c, "API route not found")
			return
		}
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.Status(http.StatusNotFound)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexBytes)
	})
}
