package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func identityFor(t *testing.T, allowHeaders bool) (string, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/notifications", nil)
	c.Request.Header.Set("X-Tenant-ID", "victim-tenant")
	c.Request.Header.Set("X-User-ID", "victim-user")
	h := &bffHandler{deps: Dependencies{AllowHeaderIdentity: allowHeaders}}
	return h.resolvePushIdentity(c)
}

func TestResolvePushIdentity_IgnoresHeadersByDefault(t *testing.T) {
	tenant, user := identityFor(t, false)
	if tenant != defaultPushTenantID || user != defaultPushUserID {
		t.Fatalf("got %s/%s from headers without AllowHeaderIdentity, want the demo identity", tenant, user)
	}
}

func TestResolvePushIdentity_HonoursHeadersWhenAllowed(t *testing.T) {
	tenant, user := identityFor(t, true)
	if tenant != "victim-tenant" || user != "victim-user" {
		t.Fatalf("got %s/%s, want the header identity", tenant, user)
	}
}
