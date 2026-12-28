package handler_test

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abeta-dev/go-libs/ginmw"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/handler"
	"github.com/abeta-dev/sdui-bff/internal/infra/pushstore"
	"github.com/abeta-dev/sdui-bff/internal/usecase"
	"github.com/google/uuid"
)

type stubPushHTTPClient struct {
	statusCode int
	calls      atomic.Int64
}

func (c *stubPushHTTPClient) Do(req *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	if req.Body != nil {
		_, _ = io.Copy(io.Discard, req.Body)
		_ = req.Body.Close()
	}
	code := c.statusCode
	if code == 0 {
		code = http.StatusCreated
	}
	return &http.Response{
		StatusCode: code,
		Body:       io.NopCloser(strings.NewReader("")),
		Header:     make(http.Header),
		Request:    req,
	}, nil
}

func makeTestWebPushKeys(t *testing.T) (p256dh, auth string) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate P-256 key: %v", err)
	}
	authBytes := make([]byte, 16)
	if _, err := rand.Read(authBytes); err != nil {
		t.Fatalf("generate auth secret: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(authBytes)
}

func TestPushLifecycleAndInboxEndpoints(t *testing.T) {
	t.Parallel()

	pStore := pushstore.NewStore(0)
	broadcaster := pushstore.NewSSEBroadcaster()
	mockClient := &stubPushHTTPClient{statusCode: http.StatusCreated}
	engine, err := pushstore.NewDeliveryEngine(pStore.DeviceStore(), pushstore.EngineConfig{
		WebPushHTTPClient: mockClient,
	})
	if err != nil {
		t.Fatalf("NewDeliveryEngine: %v", err)
	}
	pushSvc := usecase.NewPushService(pStore, engine, broadcaster)

	router := handler.NewRouter(handler.Dependencies{
		Push:            pushSvc,
		NotificationHub: broadcaster.Hub(),
		Logger:          slog.New(slog.NewJSONHandler(io.Discard, nil)),
		// These tests pick users with X-Tenant-ID / X-User-ID and no JWT.
		AllowHeaderIdentity: true,
	})

	headers := map[string]string{
		"X-Tenant-ID": "abeta-fresh",
		"X-User-ID":   "user-42",
	}

	// 1. GET /api/v1/push/config exposes VAPID public key & transports
	wCfg := doJSONRequest(router, http.MethodGet, "/api/v1/push/config", "", headers)
	if wCfg.Code != http.StatusOK {
		t.Fatalf("config status = %d, want 200: %s", wCfg.Code, wCfg.Body.String())
	}
	var cfgEnv struct {
		Success bool                      `json:"success"`
		Data    domain.PushConfigResponse `json:"data"`
	}
	if err := json.Unmarshal(wCfg.Body.Bytes(), &cfgEnv); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if !cfgEnv.Success || !cfgEnv.Data.WebPushEnabled || cfgEnv.Data.VAPIDPublicKey == "" {
		t.Fatalf("unexpected push config: %+v", cfgEnv)
	}

	// 2. Reject SSRF internal push endpoint
	wBad := doJSONRequest(router, http.MethodPut, "/api/v1/push/devices", `{
		"device_id":"dev-ssrf",
		"platform":"web_desktop",
		"transport":"web_vapid",
		"subscription":{"endpoint":"https://169.254.169.254/latest/meta-data","keys":{"p256dh":"abc","auth":"def"}}
	}`, headers)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for SSRF endpoint, got %d: %s", wBad.Code, wBad.Body.String())
	}

	// 3. Register valid Web Push device
	p256dh, auth := makeTestWebPushKeys(t)
	regBody, _ := json.Marshal(domain.RegisterPushDeviceRequest{
		DeviceID:  "dev-chrome-1",
		Platform:  domain.PushPlatformWebDesktop,
		Transport: domain.PushTransportWebVAPID,
		Subscription: &domain.WebPushSubscription{
			Endpoint: "https://fcm.googleapis.com/fcm/send/example-token-1",
			Keys:     domain.WebPushKeys{P256DH: p256dh, Auth: auth},
		},
		Timezone:       "Asia/Kolkata",
		ConsentVersion: "v1.0",
	})
	wReg := doJSONRequest(router, http.MethodPut, "/api/v1/push/devices", string(regBody), headers)
	if wReg.Code != http.StatusOK {
		t.Fatalf("register device status = %d, want 200: %s", wReg.Code, wReg.Body.String())
	}
	if strings.Contains(wReg.Body.String(), p256dh) || strings.Contains(wReg.Body.String(), auth) {
		t.Fatal("device response must redact raw p256dh and auth secrets")
	}

	// 4. List devices returns sanitized record
	wList := doJSONRequest(router, http.MethodGet, "/api/v1/push/devices", "", headers)
	if wList.Code != http.StatusOK || !strings.Contains(wList.Body.String(), "dev-chrome-1") {
		t.Fatalf("list devices unexpected: %d %s", wList.Code, wList.Body.String())
	}

	// 5. Preferences GET & PATCH
	wPrefGet := doJSONRequest(router, http.MethodGet, "/api/v1/push/preferences", "", headers)
	if wPrefGet.Code != http.StatusOK || !strings.Contains(wPrefGet.Body.String(), `"promotions":false`) {
		t.Fatalf("get preferences unexpected: %d %s", wPrefGet.Code, wPrefGet.Body.String())
	}
	wPrefPatch := doJSONRequest(router, http.MethodPatch, "/api/v1/push/preferences",
		`{"timezone":"Asia/Kolkata","categories":{"promotions":true,"security":false}}`, headers)
	if wPrefPatch.Code != http.StatusOK {
		t.Fatalf("patch preferences status = %d: %s", wPrefPatch.Code, wPrefPatch.Body.String())
	}
	// Security category cannot be opted out.
	if !strings.Contains(wPrefPatch.Body.String(), `"security":true`) || !strings.Contains(wPrefPatch.Body.String(), `"promotions":true`) {
		t.Fatalf("expected security=true & promotions=true, got %s", wPrefPatch.Body.String())
	}

	// 6. Send test push -> persists durable inbox item + dispatches encrypted Web Push
	wPush := doJSONRequest(router, http.MethodPost, "/api/v1/push/test", `{
		"category":"orders",
		"priority":"HIGH",
		"title":"Order #42 Out for Delivery",
		"body":"Arriving in 6 minutes",
		"click_path":"/orders/42"
	}`, headers)
	if wPush.Code != http.StatusOK {
		t.Fatalf("test push status = %d: %s", wPush.Code, wPush.Body.String())
	}
	var pushEnv struct {
		Success bool                       `json:"success"`
		Data    domain.PushDispatchSummary `json:"data"`
	}
	if err := json.Unmarshal(wPush.Body.Bytes(), &pushEnv); err != nil {
		t.Fatalf("decode push summary: %v", err)
	}
	if pushEnv.Data.Delivery.Sent != 1 || pushEnv.Data.UnreadCount != 1 || mockClient.calls.Load() != 1 {
		t.Fatalf("unexpected delivery summary: %+v calls=%d", pushEnv.Data, mockClient.calls.Load())
	}

	// 7. Reject open-redirect click_path
	wOpenRedir := doJSONRequest(router, http.MethodPost, "/api/v1/push/test", `{
		"title":"Phish",
		"body":"Bad",
		"click_path":"https://evil.example/steal"
	}`, headers)
	if wOpenRedir.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for external click_path, got %d", wOpenRedir.Code)
	}

	// 8. List durable inbox & mark read
	wInbox := doJSONRequest(router, http.MethodGet, "/api/v1/notifications?unread_only=true", "", headers)
	if wInbox.Code != http.StatusOK || !strings.Contains(wInbox.Body.String(), `"unread_count":1`) {
		t.Fatalf("list inbox unexpected: %d %s", wInbox.Code, wInbox.Body.String())
	}
	wRead := doJSONRequest(router, http.MethodPost, "/api/v1/notifications/read",
		`{"ids":["`+pushEnv.Data.InboxItem.ID+`"]}`, headers)
	if wRead.Code != http.StatusOK || !strings.Contains(wRead.Body.String(), `"unread_count":0`) {
		t.Fatalf("mark read unexpected: %d %s", wRead.Code, wRead.Body.String())
	}

	// 9. Record engagement receipt
	wRcpt := doJSONRequest(router, http.MethodPost, "/api/v1/push/receipts", `{
		"event_id":"`+pushEnv.Data.InboxItem.EventID+`",
		"device_id":"dev-chrome-1",
		"status":"clicked"
	}`, headers)
	if wRcpt.Code != http.StatusOK || !strings.Contains(wRcpt.Body.String(), `"status":"clicked"`) {
		t.Fatalf("receipt unexpected: %d %s", wRcpt.Code, wRcpt.Body.String())
	}

	// 10. Automatic dead-token pruning on HTTP 410 Gone
	mockClient.statusCode = http.StatusGone
	wGone := doJSONRequest(router, http.MethodPost, "/api/v1/push/test", `{"title":"Second","body":"Prune test"}`, headers)
	if wGone.Code != http.StatusOK || !strings.Contains(wGone.Body.String(), `"pruned":1`) {
		t.Fatalf("expected pruned=1 on 410 Gone, got %d %s", wGone.Code, wGone.Body.String())
	}
	wAfterPrune := doJSONRequest(router, http.MethodGet, "/api/v1/push/devices", "", headers)
	if strings.Contains(wAfterPrune.Body.String(), "dev-chrome-1") {
		t.Fatalf("expected pruned device to be removed from active list: %s", wAfterPrune.Body.String())
	}

	// 11. Explicit device revocation on logout (re-register then delete)
	wReg2 := doJSONRequest(router, http.MethodPut, "/api/v1/push/devices", string(regBody), headers)
	if wReg2.Code != http.StatusOK {
		t.Fatalf("re-register status = %d", wReg2.Code)
	}
	wDel := doJSONRequest(router, http.MethodDelete, "/api/v1/push/devices/dev-chrome-1", "", headers)
	if wDel.Code != http.StatusOK {
		t.Fatalf("delete device status = %d: %s", wDel.Code, wDel.Body.String())
	}
	wDelAgain := doJSONRequest(router, http.MethodDelete, "/api/v1/push/devices/dev-chrome-1", "", headers)
	if wDelAgain.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting already-revoked device, got %d", wDelAgain.Code)
	}
}

func TestNotificationSSEStreamAndLastEventIDReplay(t *testing.T) {
	t.Parallel()

	pStore := pushstore.NewStore(0)
	broadcaster := pushstore.NewSSEBroadcaster()
	engine, err := pushstore.NewDeliveryEngine(pStore.DeviceStore(), pushstore.EngineConfig{})
	if err != nil {
		t.Fatalf("NewDeliveryEngine: %v", err)
	}
	pushSvc := usecase.NewPushService(pStore, engine, broadcaster)

	router := handler.NewRouter(handler.Dependencies{
		Push:            pushSvc,
		NotificationHub: broadcaster.Hub(),
		Logger:          slog.New(slog.NewJSONHandler(io.Discard, nil)),
		// These tests pick users with X-Tenant-ID / X-User-ID and no JWT.
		AllowHeaderIdentity: true,
	})
	ts := httptest.NewServer(router)
	t.Cleanup(func() {
		broadcaster.Hub().CloseAll()
		ts.Close()
	})

	// Seed two notifications before connecting so we can test Last-Event-ID replay.
	first, err := pushSvc.SendNotification(context.Background(), "abeta-pay", "sse-user", domain.SendNotificationRequest{
		EventID: "evt-1",
		Title:   "First",
		Body:    "Initial event",
	})
	if err != nil {
		t.Fatalf("seed first: %v", err)
	}
	_, err = pushSvc.SendNotification(context.Background(), "abeta-pay", "sse-user", domain.SendNotificationRequest{
		EventID: "evt-2",
		Title:   "Second",
		Body:    "Missed while offline",
	})
	if err != nil {
		t.Fatalf("seed second: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/notifications/stream", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("X-Tenant-ID", "abeta-pay")
	req.Header.Set("X-User-ID", "sse-user")
	req.Header.Set("Last-Event-ID", first.InboxItem.EventID)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE connect: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected SSE headers: status=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	scanner := bufio.NewScanner(resp.Body)
	linesCh := make(chan string, 32)
	go func() {
		for scanner.Scan() {
			linesCh <- scanner.Text()
		}
		close(linesCh)
	}()

	var captured strings.Builder
	sawReplayed := false
	sawConnected := false
	sawLive := false
	sentLive := false

	for !sawLive {
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for SSE frames; captured:\n%s", captured.String())
		case line, ok := <-linesCh:
			if !ok {
				t.Fatalf("SSE stream closed early; captured:\n%s", captured.String())
			}
			captured.WriteString(line)
			captured.WriteByte('\n')
			if strings.Contains(line, `"Missed while offline"`) {
				sawReplayed = true
			}
			if strings.Contains(line, `event: connected`) {
				sawConnected = true
			}
			if sawReplayed && sawConnected && !sentLive {
				sentLive = true
				_, _ = pushSvc.SendNotification(context.Background(), "abeta-pay", "sse-user", domain.SendNotificationRequest{
					EventID: "evt-3",
					Title:   "Live Event",
					Body:    "Arrived over SSE",
				})
			}
			if strings.Contains(line, `"Arrived over SSE"`) {
				sawLive = true
			}
		}
	}
}

func TestPushIdentityBoundToJWTClaimsPreventingIDOR(t *testing.T) {
	const secret = "push-jwt-idor-test-secret-32-bytes!"
	router, _ := newTestRouter("", secret, 0)
	t.Cleanup(func() { _ = ginmw.SetJWTSecret("") })

	tenantUUID := uuid.New()
	userUUID := uuid.New()
	token, err := ginmw.GenerateTokenWithSecret(&ginmw.Claims{
		TenantID: tenantUUID,
		UserID:   userUUID,
	}, 15, []byte(secret))
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

	// Attacker tries to spoof X-User-ID header to access another user's preferences.
	w := doJSONRequest(router, http.MethodGet, "/api/v1/push/preferences", "", map[string]string{
		"Authorization": "Bearer " + token,
		"X-Tenant-ID":   "spoofed-tenant",
		"X-User-ID":     "victim-user",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), userUUID.String()) || !strings.Contains(w.Body.String(), tenantUUID.String()) {
		t.Fatalf("expected JWT claims identity (%s / %s), got %s", tenantUUID, userUUID, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "victim-user") || strings.Contains(w.Body.String(), "spoofed-tenant") {
		t.Fatalf("IDOR vulnerability: spoofed headers leaked into preference identity: %s", w.Body.String())
	}
}
