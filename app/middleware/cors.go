package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func Cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		cors := strings.TrimSpace(viper.GetString("Web.Cors"))
		origin := strings.TrimSpace(c.Request.Header.Get("Origin"))
		corsPass := false

		c.Header("Vary", "Origin")
		c.Header("Server", "busuanzi")

		if cors == "*" {
			corsPass = true
			if origin != "" {
				c.Header("Access-Control-Allow-Origin", "*")
			}
		} else if origin != "" {
			for _, item := range strings.Split(cors, ",") {
				allow := strings.TrimSpace(item)
				if allow != "" && strings.EqualFold(origin, allow) {
					corsPass = true
					c.Header("Access-Control-Allow-Origin", origin)
					break
				}
			}
		}

		if c.Request.Method == http.MethodOptions {
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, HEAD, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "x-bsz-referer, Authorization")
			c.Header("Access-Control-Max-Age", "86400")
			if corsPass {
				c.AbortWithStatus(http.StatusNoContent)
			} else {
				c.AbortWithStatus(http.StatusForbidden)
			}
			return
		}
		c.Next()
	}
}
