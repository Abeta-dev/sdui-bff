package usecase_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/infra/pushstore"
	"github.com/abeta-dev/sdui-bff/internal/usecase"
)

func genWebPushKeys(t *testing.T) (string, string) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("gen key: %v", err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(auth)
}

func TestPushServiceValidationAndLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	store := pushstore.NewStore(0)
	broadcaster := pushstore.NewSSEBroadcaster()
	defer broadcaster.Hub().CloseAll()
	engine, err := pushstore.NewDeliveryEngine(store.DeviceStore(), pushstore.EngineConfig{})
	if err != nil {
		t.Fatalf("NewDeliveryEngine: %v", err)
	}
	svc := usecase.NewPushService(store, engine, broadcaster)

	cfg := svc.Config()
	if !cfg.WebPushEnabled || cfg.VAPIDPublicKey == "" || cfg.InboxSSEURL != "/api/v1/notifications/stream" {
		t.Fatalf("unexpected push config: %+v", cfg)
	}

	// Reject invalid inputs
	invalidDevices := []domain.RegisterPushDeviceRequest{
		{DeviceID: "", Platform: domain.PushPlatformWebDesktop, Transport: domain.PushTransportWebVAPID},
		{DeviceID: "d1", Platform: "unknown", Transport: domain.PushTransportWebVAPID},
		{DeviceID: "d1", Platform: domain.PushPlatformWebDesktop, Transport: "carrier_pigeon"},
		{DeviceID: "d1", Platform: domain.PushPlatformWebDesktop, Transport: domain.PushTransportWebVAPID, Timezone: "Mars/Olympus"},
		{DeviceID: "d1", Platform: domain.PushPlatformWebDesktop, Transport: domain.PushTransportWebVAPID}, // missing subscription
		{DeviceID: "d1", Platform: domain.PushPlatformWebDesktop, Transport: domain.PushTransportWebVAPID, Subscription: &domain.WebPushSubscription{
			Endpoint: "http://127.0.0.1:8080/push",
			Keys:     domain.WebPushKeys{P256DH: "a", Auth: "b"},
		}},
		{DeviceID: "d1", Platform: domain.PushPlatformWebDesktop, Transport: domain.PushTransportWebVAPID, Subscription: &domain.WebPushSubscription{
			Endpoint: "https://fcm.googleapis.com/fcm/send/abc",
			Keys:     domain.WebPushKeys{P256DH: "", Auth: ""},
		}},
		{DeviceID: "d1", Platform: domain.PushPlatformAndroid, Transport: domain.PushTransportFCMAndroid, Token: ""},
	}
	for i, req := range invalidDevices {
		if _, err := svc.RegisterDevice(ctx, "t1", "u1", req); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("case %d: expected ErrInvalidInput, got %v", i, err)
		}
	}

	// Register valid FCM Android device and WebPush device
	p256, auth := genWebPushKeys(t)
	if _, err := svc.RegisterDevice(ctx, "t1", "u1", domain.RegisterPushDeviceRequest{
		DeviceID:  "web-1",
		Platform:  domain.PushPlatformWebDesktop,
		Transport: domain.PushTransportWebVAPID,
		Subscription: &domain.WebPushSubscription{
			Endpoint: "https://fcm.googleapis.com/fcm/send/sub-ok",
			Keys:     domain.WebPushKeys{P256DH: p256, Auth: auth},
		},
		Timezone: "Asia/Kolkata",
	}); err != nil {
		t.Fatalf("register web device: %v", err)
	}
	if _, err := svc.RegisterDevice(ctx, "t1", "u1", domain.RegisterPushDeviceRequest{
		DeviceID:  "and-1",
		Platform:  domain.PushPlatformAndroid,
		Transport: domain.PushTransportFCMAndroid,
		Token:     "fcm-tok-123",
	}); err != nil {
		t.Fatalf("register android device: %v", err)
	}
	devs, err := svc.ListDevices(ctx, "t1", "u1")
	if err != nil || len(devs) != 2 {
		t.Fatalf("ListDevices: len=%d err=%v", len(devs), err)
	}

	// Preference validation errors
	badStart := 25
	if _, err := svc.UpdatePreferences(ctx, "t1", "u1", domain.UpdatePushPreferencesRequest{QuietHoursStart: &badStart}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid start error, got %v", err)
	}
	badEnd := -1
	if _, err := svc.UpdatePreferences(ctx, "t1", "u1", domain.UpdatePushPreferencesRequest{QuietHoursEnd: &badEnd}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid end error, got %v", err)
	}
	badTZ := "Invalid/Zone"
	if _, err := svc.UpdatePreferences(ctx, "t1", "u1", domain.UpdatePushPreferencesRequest{Timezone: &badTZ}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid timezone error, got %v", err)
	}

	// Opt-out promotions: inbox item still persists, push suppressed
	if _, err := svc.UpdatePreferences(ctx, "t1", "u1", domain.UpdatePushPreferencesRequest{
		Categories: map[string]bool{"promotions": false},
	}); err != nil {
		t.Fatalf("UpdatePreferences: %v", err)
	}

	// Validation on SendNotification
	if _, err := svc.SendNotification(ctx, "t1", "u1", domain.SendNotificationRequest{Body: "no title"}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected missing title error, got %v", err)
	}
	if _, err := svc.SendNotification(ctx, "t1", "u1", domain.SendNotificationRequest{Title: "t", Body: "b", ClickPath: "//evil.com"}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid click_path error, got %v", err)
	}
	if _, err := svc.SendNotification(ctx, "t1", "u1", domain.SendNotificationRequest{
		Title: "t", Body: "b",
		Actions: []domain.NotificationAction{{Action: "a", Title: "A", ClickPath: "https://evil.com"}},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid action click_path error, got %v", err)
	}

	// Send opted-out promotion -> inbox saved, push skipped
	promoSummary, err := svc.SendNotification(ctx, "t1", "u1", domain.SendNotificationRequest{
		Category:  "promotions",
		Priority:  "LOW",
		Title:     "Weekend Sale",
		Body:      "10% off fresh produce",
		ClickPath: "/fresh",
	})
	if err != nil || promoSummary.UnreadCount != 1 || promoSummary.Delivery.Sent != 0 {
		t.Fatalf("unexpected promo summary: %+v err=%v", promoSummary, err)
	}

	// MarkRead validation & execution
	if _, err := svc.MarkRead(ctx, "t1", "u1", domain.MarkNotificationsReadRequest{}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected empty mark-read error, got %v", err)
	}
	markRes, err := svc.MarkRead(ctx, "t1", "u1", domain.MarkNotificationsReadRequest{MarkAll: true})
	if err != nil || markRes.Updated != 1 || markRes.UnreadCount != 0 {
		t.Fatalf("MarkRead: %+v err=%v", markRes, err)
	}

	// Receipts validation & recording
	if _, err := svc.RecordReceipt(ctx, "t1", "u1", domain.PushReceiptRequest{EventID: "e1", DeviceID: "d1", Status: "bogus"}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid receipt status error, got %v", err)
	}
	if _, err := svc.RecordReceipt(ctx, "t1", "u1", domain.PushReceiptRequest{EventID: "e1", DeviceID: "web-1", Status: "delivered"}); err != nil {
		t.Fatalf("RecordReceipt: %v", err)
	}

	// Revoke validation & execution
	if err := svc.RevokeDevice(ctx, "t1", "u1", ""); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid device_id error, got %v", err)
	}
	if err := svc.RevokeDevice(ctx, "t1", "u1", "web-1"); err != nil {
		t.Fatalf("RevokeDevice: %v", err)
	}
}
