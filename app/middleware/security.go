package middleware

import "github.com/gin-gonic/gin"

// Security sets safe defaults for dynamic responses. Static routes replace
// Cache-Control with their own explicit caching policy.
func Security() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "no-store")
		c.Next()
	}
}
