package controller

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"regexp"

	"github.com/gin-gonic/gin"
	"github.com/soxft/busuanzi/core"
	"github.com/soxft/busuanzi/library/tool"
)

const (
	maxRefererLength = 8192
	maxPathLength    = 4096
)

var jsonpCallbackPattern = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(?:\.[A-Za-z_$][A-Za-z0-9_$]*)*$`)

var defaultData = gin.H{
	"project": "https://github.com/soxft/busuanzi",
	"usage":   "https://github.com/soxft/busuanzi/wiki/usage",
}

func parseReferer(raw string) (string, string, bool) {
	if raw == "" || len(raw) > maxRefererLength {
		return "", "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || len(u.Path) > maxPathLength {
		return "", "", false
	}
	return u.Host, u.Path, true
}

func ApiHandler(c *gin.Context) {
	host, path, ok := parseReferer(c.Request.Header.Get("x-bsz-referer"))
	if !ok {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "invalid referer",
			"data":    defaultData,
		})
		return
	}

	counts, err := core.Count(c.Request.Context(), host, path, c.GetString("user_identity"))
	if err != nil {
		log.Printf("[ERROR] count request failed: %v", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "counter service unavailable",
			"data":    defaultData,
		})
		return
	}

	// json
	c.JSON(200, gin.H{
		"success": true,
		"message": "ok",
		"data": gin.H{
			"site_pv": counts.SitePv,
			"site_uv": counts.SiteUv,
			"page_pv": counts.PagePv,
			"page_uv": counts.PageUv,
		},
	})
}

// PutHandler 仅提交数据, 不做返回
func PutHandler(c *gin.Context) {
	host, path, ok := parseReferer(c.Request.Header.Get("x-bsz-referer"))
	if !ok {
		c.Status(http.StatusBadRequest)
		return
	}

	// Keep the request context and response lifecycle aligned. The previous
	// background goroutine could access a recycled gin.Context after return.
	if err := core.Put(c.Request.Context(), host, path, c.GetString("user_identity")); err != nil {
		log.Printf("[ERROR] put request failed: %v", err)
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.Status(http.StatusNoContent)
}

// GetHandler 仅获取数据, 不增加
func GetHandler(c *gin.Context) {
	host, path, ok := parseReferer(c.Request.Header.Get("x-bsz-referer"))
	if !ok {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "invalid referer",
			"data":    defaultData,
		})
		return
	}

	counts, err := core.Get(c.Request.Context(), host, path)
	if err != nil {
		log.Printf("[ERROR] get request failed: %v", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "counter service unavailable",
			"data":    defaultData,
		})
		return
	}

	// json
	c.JSON(200, gin.H{
		"success": true,
		"message": "ok",
		"data": gin.H{
			"site_pv": counts.SitePv,
			"site_uv": counts.SiteUv,
			"page_pv": counts.PagePv,
			"page_uv": counts.PageUv,
		},
	})
}

func JsonpHandler(c *gin.Context) {
	c.Header("Content-Type", "application/javascript; charset=utf-8")

	callback := c.Query("callback")
	if callback == "" {
		c.String(http.StatusOK, "try{console.error('%s')}catch{}", "missing callback parameter")
		return
	}
	if len(callback) > 128 || !jsonpCallbackPattern.MatchString(callback) {
		c.String(http.StatusBadRequest, "try{console.error('%s')}catch{}", "invalid callback parameter")
		return
	}

	host, path, ok := parseReferer(c.GetHeader("Referer"))
	if !ok {
		c.String(http.StatusOK, "try{console.error('%s')}catch{}", "invalid referer")
		return
	}

	counts, err := core.Count(c.Request.Context(), host, path, tool.Md5(c.ClientIP()+c.Request.UserAgent()))
	if err != nil {
		log.Printf("[ERROR] jsonp request failed: %v", err)
		c.String(http.StatusServiceUnavailable, "try{console.error('%s')}catch{}", "counter service unavailable")
		return
	}

	data := gin.H{
		"site_pv": counts.SitePv,
		"site_uv": counts.SiteUv,
		"page_pv": counts.PagePv,
		"page_uv": counts.PageUv,
	}
	jsonData, err := json.Marshal(data)
	if err != nil {
		c.String(200, "try{console.error('%s')}catch{}", "gen json failed")
		return
	}

	c.String(200, "try{%s(%s);}catch(e){}", callback, string(jsonData))
}
