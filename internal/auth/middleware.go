// Package auth provides Gin middleware for API key authentication.
//
// SINGLE RESPONSIBILITY: This package only validates API keys and injects
// auth context. It doesn't know about rate limiting, caching, or routing.
//
// DESIGN PATTERN — Middleware:
// Gin middleware is a function that returns gin.HandlerFunc.
// It runs BEFORE the route handler, acting as a gatekeeper.
// If auth fails → abort the chain (c.AbortWithStatusJSON).
// If auth passes → set context values and call c.Next().

package auth

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/praiseson/llm-gateway/internal/infrastructure"
)

// ------------------------------------------------------------------
// Gin Context Keys
// ------------------------------------------------------------------
// Constants for keys stored in gin.Context. Using constants (not raw
// strings) prevents typos and makes refactoring easy — if you rename
// a key, the compiler catches all usages.

const (
	ContextKeyAPIKey    = "apiKey"
	ContextKeyTier      = "tier"
	ContextKeyRateLimit = "rateLimit"
)

// ------------------------------------------------------------------
// Middleware creates a Gin middleware that validates API keys
// ------------------------------------------------------------------
// FLOW:
//   1. Extract "Authorization: Bearer <key>" from header
//   2. Look up key in the valid keys map
//   3. If invalid → c.AbortWithStatusJSON(401) — stops the middleware chain
//   4. If valid → c.Set() the key info, c.Next() continues the chain
//
// c.AbortWithStatusJSON is Gin's way of stopping the request pipeline.
// Unlike plain http.Error + return, Abort prevents ANY subsequent
// middleware or handler from executing.

func Middleware(validKeys map[string]infrastructure.APIKeyConfig) gin.HandlerFunc {
	return func(c *gin.Context) {
		// --- Extract and validate the Authorization header ---
		authHeader := c.GetHeader("Authorization")

		if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "missing or invalid Authorization header",
			})
			return
		}

		// Extract the API key (everything after "Bearer ")
		apiKey := authHeader[7:]

		// Look up the key in our valid keys map
		keyConfig, exists := validKeys[apiKey]
		if !exists {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "invalid API key",
			})
			return
		}

		// --- Inject auth info into Gin context ---
		// c.Set stores key-value pairs in the request context.
		// Downstream handlers retrieve them with c.GetString(), c.GetInt().
		c.Set(ContextKeyAPIKey, apiKey)
		c.Set(ContextKeyTier, keyConfig.Tier)
		c.Set(ContextKeyRateLimit, keyConfig.RequestsPerMinute)

		// Continue to the next middleware/handler
		c.Next()
	}
}

// ------------------------------------------------------------------
// Helper functions to extract auth info from Gin context
// ------------------------------------------------------------------
// These hide the raw c.Get() calls behind typed functions.
// Other packages call these instead of knowing about context keys.

// GetAPIKey extracts the API key from the Gin context.
func GetAPIKey(c *gin.Context) string {
	if v, exists := c.Get(ContextKeyAPIKey); exists {
		return v.(string)
	}
	return ""
}

// GetTier extracts the tier from the Gin context.
func GetTier(c *gin.Context) string {
	if v, exists := c.Get(ContextKeyTier); exists {
		return v.(string)
	}
	return ""
}

// GetRateLimit extracts the rate limit from the Gin context.
func GetRateLimit(c *gin.Context) int {
	if v, exists := c.Get(ContextKeyRateLimit); exists {
		return v.(int)
	}
	return 0
}
