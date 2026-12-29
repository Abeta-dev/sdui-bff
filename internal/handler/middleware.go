// Package handler implements the Gin HTTP transport layer for the Abeta SDUI Domain BFF,
// providing pooled LGWin=18 Brotli/gzip compression, SHA-256 ETag caching, OpenAPI 3.1 docs,
// and vertical endpoints.
package handler

import (
	sduiserver "github.com/abeta-dev/kmp/bff/pkg/sdui/server"
	"github.com/gin-gonic/gin"
)

const defaultCacheControl = "public, max-age=30"

// CompressionMiddleware negotiates pooled Brotli ("br", LGWin=18, quality 4) or gzip ("gzip")
// response compression based on Accept-Encoding and appends Vary: Accept-Encoding.
func CompressionMiddleware() gin.HandlerFunc {
	return sduiserver.CompressionMiddleware()
}

// ETagMiddleware computes a SHA-256 ETag over successful GET/HEAD responses,
// sets Cache-Control: public, max-age=30 for unauthenticated responses (downgrading
// authenticated requests to private, no-cache + Vary: Authorization), and honors
// If-None-Match with 304 Not Modified. requireAuth (set when JWT auth guards the
// route) makes every response private with Vary: Authorization, including
// requests that reach the middleware without an Authorization header.
func ETagMiddleware(requireAuth bool) gin.HandlerFunc {
	return sduiserver.ETagMiddleware(sduiserver.ETagConfig{
		CacheControl: defaultCacheControl,
		RequireAuth:  requireAuth,
	})
}
