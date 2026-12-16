package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCORSLocalOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORS())
	r.GET("/api/status", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/api/tun/enable", func(c *gin.Context) { c.Status(http.StatusOK) })

	cases := []struct {
		name   string
		method string
		path   string
		origin string
		site   string
		want   int
	}{
		{"same-origin get without origin", http.MethodGet, "/api/status", "", "", http.StatusOK},
		{"localhost post allowed", http.MethodPost, "/api/tun/enable", "http://127.0.0.1:11888", "same-origin", http.StatusOK},
		{"vite dev origin allowed", http.MethodPost, "/api/tun/enable", "http://localhost:11889", "same-site", http.StatusOK},
		{"ipv6 loopback allowed", http.MethodOptions, "/api/tun/enable", "http://[::1]:11888", "", http.StatusNoContent},
		{"external origin post blocked", http.MethodPost, "/api/tun/enable", "https://evil.example", "cross-site", http.StatusForbidden},
		{"null origin blocked", http.MethodPost, "/api/tun/enable", "null", "cross-site", http.StatusForbidden},
		{"cross-site without origin blocked", http.MethodPost, "/api/tun/enable", "", "cross-site", http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.site != "" {
				req.Header.Set("Sec-Fetch-Site", tc.site)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got status %d, want %d", w.Code, tc.want)
			}
		})
	}
}
