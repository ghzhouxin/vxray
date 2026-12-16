package api

import (
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
)

// CORS 仅放行本机回环来源（127.0.0.1 / localhost / ::1）并拦截跨站请求，
// 防止浏览器中外部网页跨域调用写配置、启停 root TUN 等高权限本地接口。
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			if c.GetHeader("Sec-Fetch-Site") == "cross-site" && isMutating(c.Request.Method) {
				abortForbidden(c, "cross-site request forbidden")
				return
			}
			c.Next()
			return
		}
		if !isLocalOrigin(origin) {
			abortForbidden(c, "cross-origin request forbidden")
			return
		}
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Vary", "Origin")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func abortForbidden(c *gin.Context, message string) {
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
		"code":    http.StatusForbidden,
		"message": message,
	})
}

func isMutating(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func isLocalOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}
