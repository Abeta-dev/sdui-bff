package handler_test

import (
	"context"

	"github.com/abeta-dev/go-libs/ginmw"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abeta-dev/kmp/bff/pkg/sdui/snippets"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/handler"
	"github.com/abeta-dev/sdui-bff/internal/infra/pushstore"
	"github.com/abeta-dev/sdui-bff/internal/usecase"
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
