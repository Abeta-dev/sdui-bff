package pushstore

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/abeta-dev/sdui-bff/internal/domain"
)

type mockClient struct {
	fn func(req *http.Request) (*http.Response, error)
}

func (m *mockClient) Do(req *http.Request) (*http.Response, error) {
	return m.fn(req)
}

func testSubKeys(t *testing.T) (string, string) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("gen P-256: %v", err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(auth)
}

func TestStoreDeviceInboxPreferencesAndReceipts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := NewStore(3)

	p256, auth := testSubKeys(t)
	rec, err := s.UpsertDevice(ctx, "t1", "u1", domain.RegisterPushDeviceRequest{
		DeviceID:  "dev-1",
		Platform:  domain.PushPlatformWebDesktop,
		Transport: domain.PushTransportWebVAPID,
		Subscription: &domain.WebPushSubscription{
			Endpoint: "https://fcm.googleapis.com/fcm/send/token-1",
			Keys:     domain.WebPushKeys{P256DH: p256, Auth: auth},
		},
		Timezone:       "Asia/Kolkata",
		ConsentVersion: "v1",
	})
	if err != nil || !rec.Active || rec.DeviceID != "dev-1" {
		t.Fatalf("UpsertDevice: rec=%+v err=%v", rec, err)
	}

	// Shared device ownership rebinding to u2
	_, err = s.UpsertDevice(ctx, "t1", "u2", domain.RegisterPushDeviceRequest{
		DeviceID:  "dev-1",
		Platform:  domain.PushPlatformWebDesktop,
		Transport: domain.PushTransportWebVAPID,
		Subscription: &domain.WebPushSubscription{
			Endpoint: "https://fcm.googleapis.com/fcm/send/token-2",
			Keys:     domain.WebPushKeys{P256DH: p256, Auth: auth},
		},
	})
	if err != nil {
		t.Fatalf("rebind device: %v", err)
	}
	u1Devs, _ := s.ListActiveDevices(ctx, "t1", "u1")
	u2Devs, _ := s.ListActiveDevices(ctx, "t1", "u2")
	if len(u1Devs) != 0 || len(u2Devs) != 1 {
		t.Fatalf("shared device rebinding failed: u1=%d u2=%d", len(u1Devs), len(u2Devs))
	}

	// Preferences default + patch (security cannot be disabled)
	prefs, err := s.GetPreferences(ctx, "t1", "u2")
	if err != nil || !prefs.Enabled || prefs.Categories["promotions"] {
		t.Fatalf("default prefs unexpected: %+v err=%v", prefs, err)
	}
	enabled := true
	qhEnabled := true
	start, end := 22, 8
	tz := "Asia/Kolkata"
	updatedPrefs, err := s.UpdatePreferences(ctx, "t1", "u2", domain.UpdatePushPreferencesRequest{
		Enabled:           &enabled,
		Timezone:          &tz,
		QuietHoursEnabled: &qhEnabled,
		QuietHoursStart:   &start,
		QuietHoursEnd:     &end,
		Categories:        map[string]bool{"promotions": true, "security": false},
	})
	if err != nil || !updatedPrefs.Categories["security"] || !updatedPrefs.Categories["promotions"] {
		t.Fatalf("updated prefs unexpected: %+v err=%v", updatedPrefs, err)
	}

	// Bounded inbox (max 3), newest-first, replay, and mark-read
	for _, id := range []string{"e1", "e2", "e3", "e4"} {
		_, _, err = s.AppendInboxItem(ctx, domain.NotificationInboxItem{
			TenantID: "t1",
			UserID:   "u2",
			EventID:  id,
			Title:    "Title " + id,
			Body:     "Body " + id,
		})
		if err != nil {
			t.Fatalf("AppendInboxItem %s: %v", id, err)
		}
	}
	list, err := s.ListInbox(ctx, "t1", "u2", false, 10)
	if err != nil || list.Total != 3 || list.UnreadCount != 3 || list.Items[0].EventID != "e4" {
		t.Fatalf("bounded inbox unexpected: %+v err=%v", list, err)
	}

	missed, err := s.ListInboxAfterEventID(ctx, "t1", "u2", "e2")
	if err != nil || len(missed) != 2 || missed[0].EventID != "e3" || missed[1].EventID != "e4" {
		t.Fatalf("ListInboxAfterEventID unexpected: %+v err=%v", missed, err)
	}

	markOne, err := s.MarkRead(ctx, "t1", "u2", []string{"e4"}, false)
	if err != nil || markOne.Updated != 1 || markOne.UnreadCount != 2 {
		t.Fatalf("MarkRead single unexpected: %+v err=%v", markOne, err)
	}
	markAll, err := s.MarkRead(ctx, "t1", "u2", nil, true)
	if err != nil || markAll.Updated != 2 || markAll.UnreadCount != 0 {
		t.Fatalf("MarkRead all unexpected: %+v err=%v", markAll, err)
	}

	// Receipt recording
	rcpt, err := s.RecordReceipt(ctx, "t1", "u2", domain.PushReceiptRequest{
		EventID:  "e4",
		DeviceID: "dev-1",
		Status:   "clicked",
	})
	if err != nil || rcpt.Status != "clicked" {
		t.Fatalf("RecordReceipt: %+v err=%v", rcpt, err)
	}

	// Revoke device
	if err := s.RevokeDevice(ctx, "t1", "u2", "dev-1"); err != nil {
		t.Fatalf("RevokeDevice: %v", err)
	}
	if err := s.RevokeDevice(ctx, "t1", "u2", "dev-1"); err != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound on second revoke, got %v", err)
	}
}

func TestDeliveryEngineWebPushFCMQuietHoursAndBroadcaster(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := NewStore(10)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("gen rsa: %v", err)
	}
	keyPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(rsaKey),
	}))

	wpClient := &mockClient{fn: func(req *http.Request) (*http.Response, error) {
		_, _ = io.Copy(io.Discard, req.Body)
		return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: req}, nil
	}}
	fcmClient := &mockClient{fn: func(req *http.Request) (*http.Response, error) {
		_, _ = io.Copy(io.Discard, req.Body)
		if strings.Contains(req.URL.Host, "oauth2") {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"access_token":"tok-1","expires_in":3600}`)),
				Header:     make(http.Header),
				Request:    req,
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"name":"projects/p1/messages/1"}`)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	}}

	engine, err := NewDeliveryEngine(s.DeviceStore(), EngineConfig{
		FCMProjectID:      "p1",
		FCMClientEmail:    "push@p1.iam.gserviceaccount.com",
		FCMPrivateKeyPEM:  keyPEM,
		WebPushHTTPClient: wpClient,
		FCMHTTPClient:     fcmClient,
	})
	if err != nil {
		t.Fatalf("NewDeliveryEngine: %v", err)
	}
	if !engine.WebPushEnabled() || !engine.FCMEnabled() || engine.PublicVAPIDKey() == "" {
		t.Fatal("expected both WebPush and FCM enabled")
	}

	p256, auth := testSubKeys(t)
	_, _ = s.UpsertDevice(ctx, "t1", "u1", domain.RegisterPushDeviceRequest{
		DeviceID:  "web-1",
		Platform:  domain.PushPlatformWebDesktop,
		Transport: domain.PushTransportWebVAPID,
		Subscription: &domain.WebPushSubscription{
			Endpoint: "https://fcm.googleapis.com/fcm/send/sub-1",
			Keys:     domain.WebPushKeys{P256DH: p256, Auth: auth},
		},
		Timezone: "UTC",
	})
	_, _ = s.UpsertDevice(ctx, "t1", "u1", domain.RegisterPushDeviceRequest{
		DeviceID:  "and-1",
		Platform:  domain.PushPlatformAndroid,
		Transport: domain.PushTransportFCMAndroid,
		Token:     "fcm-token-android-1",
		Timezone:  "UTC",
	})

	// Quiet hours deferral at 23:00 UTC for normal priority
	engine.nowFunc = func() time.Time { return time.Date(2026, 12, 16, 23, 0, 0, 0, time.UTC) }
	prefs := domain.PushPreferences{
		TenantID:          "t1",
		UserID:            "u1",
		Enabled:           true,
		Timezone:          "UTC",
		QuietHoursEnabled: true,
		QuietHoursStart:   22,
		QuietHoursEnd:     8,
	}
	item := domain.NotificationInboxItem{
		ID:        "ntf-1",
		EventID:   "evt-1",
		TenantID:  "t1",
		UserID:    "u1",
		Category:  "orders",
		Priority:  "NORMAL",
		Title:     "Order Update",
		Body:      "Packed",
		ClickPath: "/orders/1",
		Actions:   []domain.NotificationAction{{Action: "open", Title: "View", ClickPath: "/orders/1"}},
		CreatedAt: engine.nowFunc(),
	}
	deferredOut, err := engine.DispatchToUser(ctx, "t1", "u1", prefs, item)
	if err != nil || !deferredOut.Deferred || deferredOut.DeferredUntil == nil {
		t.Fatalf("expected quiet-hours deferral, got %+v err=%v", deferredOut, err)
	}

	// Daytime dispatch hits both WebPush and FCM devices
	engine.nowFunc = func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) }
	sentOut, err := engine.DispatchToUser(ctx, "t1", "u1", prefs, item)
	if err != nil || sentOut.Sent != 2 || sentOut.Failed != 0 {
		t.Fatalf("expected Sent=2, got %+v err=%v", sentOut, err)
	}

	// SSEBroadcaster publishes both notification and inbox_read frames
	broadcaster := NewSSEBroadcaster()
	defer broadcaster.Hub().CloseAll()
	sub, err := broadcaster.Hub().Subscribe(StreamKey("t1", "u1"))
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer broadcaster.Hub().Unsubscribe(sub)

	if n := broadcaster.PublishNotification("t1", "u1", item, 1); n != 1 {
		t.Fatalf("PublishNotification delivered=%d, want 1", n)
	}
	if n := broadcaster.PublishReadSync("t1", "u1", []string{"ntf-1"}, false, 0); n != 1 {
		t.Fatalf("PublishReadSync delivered=%d, want 1", n)
	}
}
