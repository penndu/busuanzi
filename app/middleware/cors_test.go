package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func corsTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Cors())
	r.GET("/api", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.OPTIONS("/api", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	return r
}

func TestCorsWildcardAndPUTPreflight(t *testing.T) {
	viper.Set("web.cors", "*")
	r := corsTestRouter()
	req := httptest.NewRequest(http.MethodOptions, "/api", nil)
	req.Header.Set("Origin", "https://blog.example.com")
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)

	if resp.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d", resp.Code)
	}
	if got := resp.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("Allow-Origin = %q", got)
	}
	if got := resp.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, PUT, HEAD, OPTIONS" {
		t.Fatalf("Allow-Methods = %q", got)
	}
}

func TestCorsAllowlistDoesNotReflectRejectedOrigin(t *testing.T) {
	viper.Set("web.cors", "https://allowed.example.com")
	r := corsTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/api", nil)
	req.Header.Set("Origin", "https://rejected.example.com")
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)

	if got := resp.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("rejected origin reflected: %q", got)
	}
}
