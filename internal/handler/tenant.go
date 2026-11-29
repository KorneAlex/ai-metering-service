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

// actorHeader carries the authenticated caller's identity, forwarded by the
// proxy (Praxis) — the same trust rule as the CloudEvent tenant binding:
// the header is trusted because the caller is authenticated upstream.
// Recorded as created_by/updated_by on every mutation.
const actorHeader = "X-Forwarded-User"

// getActor returns the forwarded caller identity; empty when no proxy
// identity is present (recorded as an empty actor rather than guessing).
func getActor(c *gin.Context) string {
	return strings.TrimSpace(c.GetHeader(actorHeader))
}
