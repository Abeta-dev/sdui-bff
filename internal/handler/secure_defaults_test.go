package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/abeta-dev/go-libs/ginmw"
	"github.com/abeta-dev/kmp/bff/pkg/sdui/snippets"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/handler"
	"github.com/abeta-dev/sdui-bff/internal/infra/pushstore"
	"github.com/abeta-dev/sdui-bff/internal/usecase"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func quietLogger() *slog.Logger { return slog.New(slog.NewJSONHandler(io.Discard, nil)) }

func TestTestPushNeedsJWTUnlessHeaderIdentityAllowed(t *testing.T) {
	t.Parallel()
	pStore := pushstore.NewStore(0)
	broadcaster := pushstore.NewSSEBroadcaster()
	engine, err := pushstore.NewDeliveryEngine(pStore.DeviceStore(), pushstore.EngineConfig{})
	if err != nil {
		t.Fatalf("NewDeliveryEngine: %v", err)
	}
	pushSvc := usecase.NewPushService(pStore, engine, broadcaster)

	locked := handler.NewRouter(handler.Dependencies{Push: pushSvc, NotificationHub: broadcaster.Hub(), Logger: quietLogger()})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/push/test", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-ID", "someone-else")
	locked.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated test push = %d, want 403: %s", w.Code, w.Body.String())
	}

	demo := handler.NewRouter(handler.Dependencies{Push: pushSvc, NotificationHub: broadcaster.Hub(), Logger: quietLogger(), AllowHeaderIdentity: true})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/push/test", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	demo.ServeHTTP(w, req)
	if w.Code == http.StatusForbidden {
		t.Fatalf("test push with AllowHeaderIdentity was refused: %s", w.Body.String())
	}
}

type stubLayout struct {
	enabled, healthy bool
	err              error
}

func (s stubLayout) Enabled() bool                    { return s.enabled }
func (s stubLayout) HealthCheck(context.Context) bool { return s.healthy }
func (s stubLayout) FetchScreen(context.Context, string, string, domain.ScreenRequest) (snippets.PageResponse, bool, error) {
	return snippets.PageResponse{}, false, s.err
}

func TestReadyzReportsUnreachableLayoutEngine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		client stubLayout
		want   int
	}{
		{"standalone", stubLayout{}, http.StatusOK},
		{"connected", stubLayout{enabled: true, healthy: true}, http.StatusOK},
		{"unreachable", stubLayout{enabled: true}, http.StatusServiceUnavailable},
	} {
		router := handler.NewRouter(handler.Dependencies{LayoutClient: tc.client, Logger: quietLogger()})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if w.Code != tc.want {
			t.Errorf("%s: /readyz = %d, want %d: %s", tc.name, w.Code, tc.want, w.Body.String())
		}
	}
}

func TestScreenUpstreamFailureIs502AndScreensVaryOnTargeting(t *testing.T) {
	t.Parallel()
	failing := stubLayout{enabled: true, healthy: true, err: io.ErrUnexpectedEOF}
	router := handler.NewRouter(handler.Dependencies{
		Composer:     usecase.NewScreenComposer(failing),
		LayoutClient: failing,
		Logger:       quietLogger(),
	})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/screens/unknown-proxy-screen", nil))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("layout-engine failure = %d, want 502: %s", w.Code, w.Body.String())
	}
	vary := strings.Join(w.Header().Values("Vary"), ", ")
	for _, h := range []string{"X-City", "X-Platform", "X-User-Segment", "X-Window-Class", "X-Tenant-ID"} {
		if !strings.Contains(vary, h) {
			t.Errorf("Vary %q is missing %s", vary, h)
		}
	}
}

func TestJWTIssuerAndAudienceAreEnforcedWhenSet(t *testing.T) {
	t.Parallel()
	const secret = "issuer-audience-test-secret-32-bytes!!"
	router := handler.NewRouter(handler.Dependencies{
		JWTSecret:   secret,
		JWTIssuer:   "https://auth.abeta.dev",
		JWTAudience: "sdui-bff",
		Logger:      quietLogger(),
	})
	token := func(iss, aud string) string {
		c := &ginmw.Claims{UserID: uuid.New(), TenantID: uuid.New()}
		c.Issuer = iss
		if aud != "" {
			c.Audience = jwt.ClaimStrings{aud}
		}
		tok, err := ginmw.GenerateTokenWithSecret(c, 15, []byte(secret))
		if err != nil {
			t.Fatalf("GenerateTokenWithSecret: %v", err)
		}
		return tok
	}
	call := func(tok string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		router.ServeHTTP(w, req)
		return w.Code
	}
	if code := call(token("https://auth.abeta.dev", "sdui-bff")); code == http.StatusUnauthorized {
		t.Fatal("token with the right issuer and audience was rejected")
	}
	if code := call(token("https://evil.example", "sdui-bff")); code != http.StatusUnauthorized {
		t.Fatalf("wrong issuer = %d, want 401", code)
	}
	if code := call(token("https://auth.abeta.dev", "other-service")); code != http.StatusUnauthorized {
		t.Fatalf("wrong audience = %d, want 401", code)
	}
}

func TestReadyzReportsUnreachableDatabase(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		check  func(context.Context) error
		want   int
		wantDB string
	}{
		{"no database", nil, http.StatusOK, ""},
		{"reachable", func(context.Context) error { return nil }, http.StatusOK, `"database_connected":true`},
		{"unreachable", func(context.Context) error { return errors.New("connection refused") }, http.StatusServiceUnavailable, `"database_connected":false`},
	} {
		router := handler.NewRouter(handler.Dependencies{DBHealthCheck: tc.check, Logger: quietLogger()})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if w.Code != tc.want {
			t.Errorf("%s: /readyz = %d, want %d: %s", tc.name, w.Code, tc.want, w.Body.String())
		}
		body := w.Body.String()
		if tc.wantDB == "" && strings.Contains(body, "database_connected") {
			t.Errorf("%s: database_connected reported without a check: %s", tc.name, body)
		} else if !strings.Contains(body, tc.wantDB) {
			t.Errorf("%s: body %s is missing %s", tc.name, body, tc.wantDB)
		}
	}
}

// recordingComposer records the last screen request it was asked to render.
type recordingComposer struct {
	mu   sync.Mutex
	last domain.ScreenRequest
}

func (r *recordingComposer) ListApps() []domain.AppDescriptor    { return nil }
func (r *recordingComposer) ListScreens() []domain.ScreenSummary { return nil }
func (r *recordingComposer) GetScreen(_ context.Context, req domain.ScreenRequest) (snippets.PageResponse, string, error) {
	r.mu.Lock()
	r.last = req
	r.mu.Unlock()
	return snippets.PageResponse{PageID: req.ScreenID}, "standalone", nil
}

func (r *recordingComposer) tenant() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last.TenantID
}

const routerTestSecret = "router-test-secret-at-least-32-bytes!!"

func bearer(t *testing.T, claims *ginmw.Claims) string {
	t.Helper()
	tok, err := ginmw.GenerateTokenWithSecret(claims, 15, []byte(routerTestSecret))
	if err != nil {
		t.Fatalf("GenerateTokenWithSecret: %v", err)
	}
	return "Bearer " + tok
}

func TestGetScreenUsesClaimTenantOverHeader(t *testing.T) {
	t.Parallel()
	composer := &recordingComposer{}
	router := handler.NewRouter(handler.Dependencies{Composer: composer, JWTSecret: routerTestSecret, Logger: quietLogger()})

	tenantID := uuid.New()
	call := func(claims *ginmw.Claims) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/screens/fresh-home", nil)
		req.Header.Set("Authorization", bearer(t, claims))
		req.Header.Set("X-Tenant-ID", "other-tenant")
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET screen = %d: %s", w.Code, w.Body.String())
		}
	}

	call(&ginmw.Claims{UserID: uuid.New(), TenantID: tenantID})
	if got := composer.tenant(); got != tenantID.String() {
		t.Fatalf("tenant = %q, want the claim tenant %q", got, tenantID)
	}
	// A token without a tenant claim never falls back to the header: the
	// composer gets "" and applies the default tenant.
	call(&ginmw.Claims{UserID: uuid.New()})
	if got := composer.tenant(); got != "" {
		t.Fatalf("tenant = %q, want \"\" (default tenant) when the token has no tenant_id", got)
	}
}

func TestPushCallsRejectTokenWithoutUser(t *testing.T) {
	t.Parallel()
	pStore := pushstore.NewStore(0)
	broadcaster := pushstore.NewSSEBroadcaster()
	router := handler.NewRouter(handler.Dependencies{
		Push:                usecase.NewPushService(pStore, nil, broadcaster),
		NotificationHub:     broadcaster.Hub(),
		JWTSecret:           routerTestSecret,
		AllowHeaderIdentity: true,
		Logger:              quietLogger(),
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/notifications", nil)
	req.Header.Set("Authorization", bearer(t, &ginmw.Claims{TenantID: uuid.New()}))
	req.Header.Set("X-User-ID", "victim-user")
	router.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("token without a user = %d, want 401: %s", w.Code, w.Body.String())
	}
}

func TestScreenVaryIsOneMergedHeader(t *testing.T) {
	t.Parallel()
	composer := &recordingComposer{}
	open := handler.NewRouter(handler.Dependencies{Composer: composer, Logger: quietLogger()})

	get := func(router http.Handler, etag, auth string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/screens/fresh-home", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		router.ServeHTTP(w, req)
		return w
	}
	checkVary := func(name string, w *httptest.ResponseRecorder, want ...string) {
		t.Helper()
		lines := w.Header().Values("Vary")
		if len(lines) != 1 {
			t.Fatalf("%s: got %d Vary lines %q, want one", name, len(lines), lines)
		}
		for _, h := range want {
			if !strings.Contains(lines[0], h) {
				t.Errorf("%s: Vary %q is missing %s", name, lines[0], h)
			}
		}
	}

	first := get(open, "", "")
	if first.Code != http.StatusOK {
		t.Fatalf("first GET = %d", first.Code)
	}
	checkVary("200", first, "Accept-Encoding", "X-City", "X-Tenant-ID")

	notModified := get(open, first.Header().Get("ETag"), "")
	if notModified.Code != http.StatusNotModified {
		t.Fatalf("conditional GET = %d, want 304", notModified.Code)
	}
	checkVary("304", notModified, "Accept-Encoding", "X-City", "X-Tenant-ID")

	authed := handler.NewRouter(handler.Dependencies{Composer: composer, JWTSecret: routerTestSecret, Logger: quietLogger()})
	w := get(authed, "", bearer(t, &ginmw.Claims{UserID: uuid.New()}))
	if w.Code != http.StatusOK {
		t.Fatalf("authed GET = %d: %s", w.Code, w.Body.String())
	}
	checkVary("auth", w, "Accept-Encoding", "X-City", "Authorization")
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "private") {
		t.Errorf("authed Cache-Control = %q, want private", cc)
	}
}
