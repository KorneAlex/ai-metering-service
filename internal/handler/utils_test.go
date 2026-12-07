package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequireTenant_Present(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/test", RequireTenant(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"tenant": getTenantID(c)})
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("X-Tenant", "acme-corp")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body map[string]string
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body["tenant"] != "acme-corp" {
		t.Errorf("tenant = %q, want %q", body["tenant"], "acme-corp")
	}
}

func TestRequireTenant_Missing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/test", RequireTenant(), func(c *gin.Context) {
		c.JSON(http.StatusOK, nil)
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestForwardedIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/test",
		ForwardedIdentity("X-User", "X-Groups", "X-Org"),
		func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"user":   getActor(c),
				"groups": getGroups(c),
				"org":    getOrganization(c),
			})
		})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("X-User", "alice")
	req.Header.Set("X-Groups", "team-a, team-b")
	req.Header.Set("X-Org", "acme")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body map[string]any
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body["user"] != "alice" {
		t.Errorf("user = %v, want alice", body["user"])
	}
	if body["org"] != "acme" {
		t.Errorf("org = %v, want acme", body["org"])
	}
	groups, ok := body["groups"].([]any)
	if !ok || len(groups) != 2 || groups[0] != "team-a" || groups[1] != "team-b" {
		t.Errorf("groups = %v, want [team-a, team-b]", body["groups"])
	}
}

func TestForwardedIdentity_Empty(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/test",
		ForwardedIdentity("X-User", "X-Groups", "X-Org"),
		func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"user":   getActor(c),
				"groups": getGroups(c),
				"org":    getOrganization(c),
			})
		})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	var body map[string]any
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body["user"] != "" {
		t.Errorf("user = %v, want empty", body["user"])
	}
	if body["groups"] != nil {
		t.Errorf("groups = %v, want nil", body["groups"])
	}
	if body["org"] != "" {
		t.Errorf("org = %v, want empty", body["org"])
	}
}
