package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/abeta-dev/go-libs/ginmw"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type identityResult struct {
	tenant, user string
	ok           bool
	status       int
}

// identityFor resolves the push identity of a request that sets spoofed
// X-Tenant-ID / X-User-ID headers, optionally carrying JWT claims.
func identityFor(t *testing.T, allowHeaders bool, claims *ginmw.Claims) identityResult {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/notifications", nil)
	c.Request.Header.Set("X-Tenant-ID", "victim-tenant")
	c.Request.Header.Set("X-User-ID", "victim-user")
	if claims != nil {
		c.Set("claims", claims)
	}
	h := &bffHandler{deps: Dependencies{AllowHeaderIdentity: allowHeaders}}
	tenant, user, ok := h.resolvePushIdentity(c)
	return identityResult{tenant: tenant, user: user, ok: ok, status: w.Code}
}

func TestResolvePushIdentity_IgnoresHeadersByDefault(t *testing.T) {
	got := identityFor(t, false, nil)
	if !got.ok || got.tenant != defaultPushTenantID || got.user != defaultPushUserID {
		t.Fatalf("got %+v from headers without AllowHeaderIdentity, want the demo identity", got)
	}
}

func TestResolvePushIdentity_HonoursHeadersWhenAllowed(t *testing.T) {
	got := identityFor(t, true, nil)
	if !got.ok || got.tenant != "victim-tenant" || got.user != "victim-user" {
		t.Fatalf("got %+v, want the header identity", got)
	}
}

func TestResolvePushIdentity_ClaimsIgnoreHeadersEvenWhenAllowed(t *testing.T) {
	tenantID, userID := uuid.New(), uuid.New()
	for _, allow := range []bool{false, true} {
		got := identityFor(t, allow, &ginmw.Claims{TenantID: tenantID, UserID: userID})
		if !got.ok || got.tenant != tenantID.String() || got.user != userID.String() {
			t.Errorf("allow=%v: got %+v, want the claim identity", allow, got)
		}
	}
}

func TestResolvePushIdentity_ClaimsWithoutTenantUseDefaultTenantNotHeader(t *testing.T) {
	claims := &ginmw.Claims{}
	claims.Subject = "user-42"
	got := identityFor(t, true, claims)
	if !got.ok || got.tenant != defaultPushTenantID || got.user != "user-42" {
		t.Fatalf("got %+v, want default tenant and the subject", got)
	}
}

func TestResolvePushIdentity_ClaimsWithoutUserAreRejected(t *testing.T) {
	for _, allow := range []bool{false, true} {
		got := identityFor(t, allow, &ginmw.Claims{TenantID: uuid.New()})
		if got.ok || got.status != http.StatusUnauthorized {
			t.Errorf("allow=%v: got %+v, want 401 instead of a header or demo identity", allow, got)
		}
	}
}
