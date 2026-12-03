package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/opendatahub-io/ai-metering-service/internal/api"
)

const tenantHeader = "X-Tenant"

func RequireTenant() gin.HandlerFunc {
	return func(c *gin.Context) {
		tenant := c.GetHeader(tenantHeader)
		if tenant == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, api.NewError(api.ErrMissingTenant, "missing X-Tenant header"))
			return
		}
		c.Set("tenant_id", tenant)
		c.Next()
	}
}

func getTenantID(c *gin.Context) string {
	return c.GetString("tenant_id")
}

// ForwardedIdentity injects the authenticated caller's identity, read from
// the configured header, into the request context as "user". The header is
// trusted because the caller is authenticated upstream — the same rule the
// CloudEvent tenant binding applies. The name is configurable because it is
// a contract with the proxy deployment (config userHeader; the standard
// X-MaaS-Username by default). Empty when the proxy forwarded no identity.
func ForwardedIdentity(header string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if user := strings.TrimSpace(c.GetHeader(header)); user != "" {
			c.Set("user", user)
		}
		c.Next()
	}
}

// getActor returns the forwarded caller identity from the context — the
// same value the /my endpoints scope by. Empty when no proxy identity was present
// (recorded as an empty actor rather than guessing).
func getActor(c *gin.Context) string {
	return c.GetString("user")
}
