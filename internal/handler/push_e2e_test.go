package handler_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abeta-dev/go-app-kit/notifications"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/handler"
	"github.com/abeta-dev/sdui-bff/internal/infra/analyticsstore"
	"github.com/abeta-dev/sdui-bff/internal/infra/layoutclient"
	"github.com/abeta-dev/sdui-bff/internal/infra/pushstore"
	"github.com/abeta-dev/sdui-bff/internal/usecase"
	"github.com/abeta-dev/sdui-bff/internal/verticals/fresh"
	"github.com/gin-gonic/gin"
)

// TestPushE2E_WebPushVAPID_FCM_APNS_SSE_AutoPruneAndLogout exercises the complete
// multi-platform push lifecycle end-to-end against deterministic mock push relays:
//  1. GET /api/v1/push/config advertises web_vapid, fcm_*, and apns_ios
//  2. PUT /api/v1/push/devices registers 4 devices (Web Push VAPID, FCM Android, live APNs iOS, stale 410 APNs iOS)
//  3. Live SSE client subscribes to GET /api/v1/notifications/stream
//  4. POST /api/v1/push/test fans out RFC 8291 encrypted Web Push + FCM HTTP v1 + direct APNs .p8 + live SSE frame
//  5. Stale 410 device is auto-pruned from GET /api/v1/push/devices
//  6. POST /api/v1/notifications/read syncs unread count to 0
//  7. DELETE /api/v1/push/devices/{deviceId} revokes cleanly on logout
func TestPushE2E_WebPushVAPID_FCM_APNS_SSE_AutoPruneAndLogout(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. Generate ephemeral test crypto keys (VAPID P-256, browser ECDH P-256, FCM RSA, APNs .p8 P-256).
	vapidPub, vapidPriv, err := notifications.GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("GenerateVAPIDKeys: %v", err)
	}
	browserKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate browser ECDH key: %v", err)
	}
	browserAuth := make([]byte, 16)
	_, _ = rand.Read(browserAuth)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	rsaDER, _ := x509.MarshalPKCS8PrivateKey(rsaKey)
	fcmPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: rsaDER}))

	apnsKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate APNs P-256 key: %v", err)
	}
	apnsDER, _ := x509.MarshalPKCS8PrivateKey(apnsKey)
	apnsPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: apnsDER}))

	// 2. Spin up deterministic mock relays for Web Push, FCM OAuth2+v1, and APNs HTTP/2.
	var webPushHits, fcmHits, apnsOKHits, apnsGoneHits atomic.Int32

	webPushRelay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") ||
			r.Header.Get("Content-Encoding") != "aes128gcm" ||
			bytes.Contains(body, []byte("Order Approved")) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		webPushHits.Add(1)
		w.WriteHeader(http.StatusCreated)
	}))
	defer webPushRelay.Close()

	fcmRelay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"test-bearer-1","expires_in":3600}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-bearer-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fcmHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"name":"projects/abeta-test/messages/1"}`))
	}))
	defer fcmRelay.Close()

	tokAPNSLive := strings.Repeat("aa", 32)
	tokAPNSGone := strings.Repeat("bb", 32)
	apnsRelay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "bearer ") ||
			r.Header.Get("apns-topic") != "dev.abeta.kmp" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if strings.HasSuffix(r.URL.Path, tokAPNSGone) {
			apnsGoneHits.Add(1)
			w.WriteHeader(http.StatusGone)
			_, _ = w.Write([]byte(`{"reason":"Unregistered"}`))
			return
		}
		apnsOKHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer apnsRelay.Close()

	// 3. Wire full sdui-bff server with Web Push + FCM + APNs + SSE Hub.
	// Use a real https://fcm.googleapis.com endpoint so production urlguard SSRF validation
	// runs end-to-end, while redirecting outbound test transport to webPushRelay.
	webPushClient := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			cloned := req.Clone(req.Context())
			cloned.URL.Scheme = "http"
			cloned.URL.Host = webPushRelay.Listener.Addr().String()
			cloned.Host = cloned.URL.Host
			return webPushRelay.Client().Transport.RoundTrip(cloned)
		}),
	}

	store := pushstore.NewStore(0)
	sseBroadcaster := pushstore.NewSSEBroadcaster()
	engine, err := pushstore.NewDeliveryEngine(store.DeviceStore(), pushstore.EngineConfig{
		VAPIDSubject:      "mailto:alerts@abeta.dev",
		VAPIDPublicKey:    vapidPub,
		VAPIDPrivateKey:   vapidPriv,
		WebPushHTTPClient: webPushClient,
		FCMProjectID:      "abeta-test",
		FCMClientEmail:    "push@abeta-test.iam.gserviceaccount.com",
		FCMPrivateKeyPEM:  fcmPEM,
		FCMBaseURL:        fcmRelay.URL,
		FCMTokenURL:       fcmRelay.URL + "/token",
		FCMHTTPClient:     fcmRelay.Client(),
		APNSTeamID:        "TEAM123456",
		APNSKeyID:         "KEY1234567",
		APNSBundleID:      "dev.abeta.kmp",
		APNSPrivateKeyPEM: apnsPEM,
		APNSBaseURL:       apnsRelay.URL,
		APNSHTTPClient:    apnsRelay.Client(),
	})
	if err != nil {
		t.Fatalf("NewDeliveryEngine: %v", err)
	}
	pushSvc := usecase.NewPushService(store, engine, sseBroadcaster)

	freshMod := fresh.New()
	router := handler.NewRouter(handler.Dependencies{
		Composer:        usecase.NewScreenComposer(layoutclient.NewClient("", nil), freshMod),
		Actions:         usecase.NewActionExecutor(),
		Analytics:       usecase.NewAnalyticsService(analyticsstore.NewInMemoryStore(0)),
		Push:            pushSvc,
		NotificationHub: sseBroadcaster.Hub(),
		Fresh:           freshMod,
		// These tests pick users with X-Tenant-ID / X-User-ID and no JWT.
		AllowHeaderIdentity: true,
	})
	bff := httptest.NewServer(router)
	defer func() {
		sseBroadcaster.Hub().CloseAll()
		bff.Close()
	}()

	doReq := func(method, path string, body any) *http.Response {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rdr = bytes.NewReader(raw)
		}
		req, _ := http.NewRequestWithContext(context.Background(), method, bff.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Tenant-ID", "tenant-e2e")
		req.Header.Set("X-User-ID", "user-e2e")
		resp, reqErr := bff.Client().Do(req)
		if reqErr != nil {
			t.Fatalf("%s %s failed: %v", method, path, reqErr)
		}
		return resp
	}

	// Step A: Verify GET /api/v1/push/config advertises all 3 transport families.
	cfgResp := doReq(http.MethodGet, "/api/v1/push/config", nil)
	defer func() { _ = cfgResp.Body.Close() }()
	var cfgEnv struct {
		Data domain.PushConfigResponse `json:"data"`
	}
	_ = json.NewDecoder(cfgResp.Body).Decode(&cfgEnv)
	if !cfgEnv.Data.WebPushEnabled || !cfgEnv.Data.FCMEnabled || !cfgEnv.Data.APNSEnabled {
		t.Fatalf("expected all 3 transports enabled, got %+v", cfgEnv.Data)
	}

	// Step B: Register all 4 devices via real PUT /api/v1/push/devices (including production urlguard SSRF validation).
	for _, reg := range []domain.RegisterPushDeviceRequest{
		{
			DeviceID:  "web-chrome-1",
			Platform:  domain.PushPlatformWebDesktop,
			Transport: domain.PushTransportWebVAPID,
			Subscription: &domain.WebPushSubscription{
				Endpoint: "https://fcm.googleapis.com/fcm/send/e2e-sub-1",
				Keys: domain.WebPushKeys{
					P256DH: base64.RawURLEncoding.EncodeToString(browserKey.PublicKey().Bytes()),
					Auth:   base64.RawURLEncoding.EncodeToString(browserAuth),
				},
			},
		},
		{DeviceID: "android-fcm-1", Platform: domain.PushPlatformAndroid, Transport: domain.PushTransportFCMAndroid, Token: "fcm-reg-token-1"},
		{DeviceID: "ios-apns-live", Platform: domain.PushPlatformIOS, Transport: domain.PushTransportAPNSIOS, Token: tokAPNSLive},
		{DeviceID: "ios-apns-gone", Platform: domain.PushPlatformIOS, Transport: domain.PushTransportAPNSIOS, Token: tokAPNSGone},
	} {
		r := doReq(http.MethodPut, "/api/v1/push/devices", reg)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("register %s returned %d", reg.DeviceID, r.StatusCode)
		}
	}

	// Step C: Open a live SSE stream to /api/v1/notifications/stream.
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, bff.URL+"/api/v1/notifications/stream", nil)
	sseReq.Header.Set("X-Tenant-ID", "tenant-e2e")
	sseReq.Header.Set("X-User-ID", "user-e2e")
	sseResp, err := bff.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("open SSE stream: %v", err)
	}
	defer func() { _ = sseResp.Body.Close() }()

	sseLines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			sseLines <- sc.Text()
		}
	}()
	// Wait briefly for subscription registration before dispatching.
	time.Sleep(80 * time.Millisecond)

	// Step D: Dispatch a real notification via POST /api/v1/push/test.
	testResp := doReq(http.MethodPost, "/api/v1/push/test", domain.SendNotificationRequest{
		EventID:   "evt-e2e-1",
		Category:  "orders",
		Priority:  "HIGH",
		Title:     "Order Approved",
		Body:      "PO-4821 has been approved.",
		ClickPath: "/orders/PO-4821",
	})
	defer func() { _ = testResp.Body.Close() }()
	var dispatchEnv struct {
		Data domain.PushDispatchSummary `json:"data"`
	}
	_ = json.NewDecoder(testResp.Body).Decode(&dispatchEnv)
	if testResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/push/test returned %d", testResp.StatusCode)
	}
	// Expect: 3 sent (WebPush + FCM + live APNs), 1 pruned (410 APNs), 0 failed, >= 1 SSE subscriber!
	if dispatchEnv.Data.Delivery.Sent != 3 || dispatchEnv.Data.Delivery.Pruned != 1 || dispatchEnv.Data.Delivery.Failed != 0 {
		t.Fatalf("unexpected delivery outcome: %+v", dispatchEnv.Data.Delivery)
	}
	if webPushHits.Load() != 1 || fcmHits.Load() != 1 || apnsOKHits.Load() != 1 || apnsGoneHits.Load() != 1 {
		t.Fatalf("relay hit counts mismatch: web=%d fcm=%d apnsOK=%d apnsGone=%d",
			webPushHits.Load(), fcmHits.Load(), apnsOKHits.Load(), apnsGoneHits.Load())
	}

	// Verify SSE received the live notification frame.
	gotNotificationFrame := false
	deadline := time.After(2 * time.Second)
	for !gotNotificationFrame {
		select {
		case line := <-sseLines:
			if strings.Contains(line, "Order Approved") {
				gotNotificationFrame = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for live SSE notification frame")
		}
	}

	// Step E: Verify stale 410 APNs device was automatically pruned (only 3 active devices remain).
	devResp := doReq(http.MethodGet, "/api/v1/push/devices", nil)
	defer func() { _ = devResp.Body.Close() }()
	var devEnv struct {
		Data struct {
			Devices []domain.PushDeviceRecord `json:"devices"`
		} `json:"data"`
	}
	_ = json.NewDecoder(devResp.Body).Decode(&devEnv)
	if len(devEnv.Data.Devices) != 3 {
		t.Fatalf("expected 3 active devices after 410 pruning, got %d", len(devEnv.Data.Devices))
	}

	// Step F: Mark inbox read -> unread count drops to 0.
	readResp := doReq(http.MethodPost, "/api/v1/notifications/read", domain.MarkNotificationsReadRequest{MarkAll: true})
	defer func() { _ = readResp.Body.Close() }()
	var readEnv struct {
		Data domain.MarkNotificationsReadResponse `json:"data"`
	}
	_ = json.NewDecoder(readResp.Body).Decode(&readEnv)
	if readEnv.Data.UnreadCount != 0 {
		t.Fatalf("expected unread_count=0 after MarkAll, got %+v", readEnv.Data)
	}

	// Step G: Revoke device on logout -> active count drops to 2.
	delResp := doReq(http.MethodDelete, "/api/v1/push/devices/ios-apns-live", nil)
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE device returned %d", delResp.StatusCode)
	}
	devResp2 := doReq(http.MethodGet, "/api/v1/push/devices", nil)
	defer func() { _ = devResp2.Body.Close() }()
	var devEnv2 struct {
		Data struct {
			Devices []domain.PushDeviceRecord `json:"devices"`
		} `json:"data"`
	}
	_ = json.NewDecoder(devResp2.Body).Decode(&devEnv2)
	if len(devEnv2.Data.Devices) != 2 {
		t.Fatalf("expected 2 active devices after logout revoke, got %d", len(devEnv2.Data.Devices))
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
