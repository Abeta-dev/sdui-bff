package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abeta-dev/go-app-kit/notifications"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/google/uuid"
)

var _ domain.PushService = (*PushService)(nil)

// PushService validates and orchestrates multi-platform push registration, user preferences,
// durable inbox persistence, real-time SSE broadcasting, and Web Push / FCM dispatch.
type PushService struct {
	store          domain.PushInboxStore
	delivery       domain.PushDeliveryEngine
	broadcaster    domain.NotificationBroadcaster
	allowedWebHost []string
}

// NewPushService constructs a PushService wired to store, delivery engine, and optional SSE broadcaster.
func NewPushService(
	store domain.PushInboxStore,
	delivery domain.PushDeliveryEngine,
	broadcaster domain.NotificationBroadcaster,
	allowedWebHosts ...string,
) *PushService {
	return &PushService{
		store:          store,
		delivery:       delivery,
		broadcaster:    broadcaster,
		allowedWebHost: allowedWebHosts,
	}
}

// Config returns public push capabilities and the active VAPID public key.
func (s *PushService) Config() domain.PushConfigResponse {
	var pubKey string
	var webEnabled, fcmEnabled, apnsEnabled bool
	if s.delivery != nil {
		pubKey = s.delivery.PublicVAPIDKey()
		webEnabled = s.delivery.WebPushEnabled()
		fcmEnabled = s.delivery.FCMEnabled()
		apnsEnabled = s.delivery.APNSEnabled()
	}

	transports := make([]string, 0, 5)
	if webEnabled {
		transports = append(transports, domain.PushTransportWebVAPID)
	}
	if fcmEnabled {
		transports = append(transports,
			domain.PushTransportFCMWeb,
			domain.PushTransportFCMAndroid,
			domain.PushTransportFCMIOS,
		)
	}
	if apnsEnabled {
		transports = append(transports, domain.PushTransportAPNSIOS)
	}

	return domain.PushConfigResponse{
		VAPIDPublicKey:      pubKey,
		WebPushEnabled:      webEnabled,
		FCMEnabled:          fcmEnabled,
		APNSEnabled:         apnsEnabled,
		InboxSSEURL:         "/api/v1/notifications/stream",
		SupportedTransports: transports,
		Categories:          slices.Clone(domain.DefaultPushCategories),
	}
}

// RegisterDevice validates a push device subscription/token and upserts it cleanly.
func (s *PushService) RegisterDevice(ctx context.Context, tenantID, userID string, req domain.RegisterPushDeviceRequest) (domain.PushDeviceRecord, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushDeviceRecord{}, err
	}
	if s.store == nil {
		return domain.PushDeviceRecord{}, errors.New("push store is not configured")
	}

	req.DeviceID = strings.TrimSpace(req.DeviceID)
	req.Platform = strings.ToLower(strings.TrimSpace(req.Platform))
	req.Transport = strings.ToLower(strings.TrimSpace(req.Transport))
	req.Token = strings.TrimSpace(req.Token)
	req.Locale = strings.TrimSpace(req.Locale)
	req.Timezone = strings.TrimSpace(req.Timezone)
	req.AppVersion = strings.TrimSpace(req.AppVersion)
	req.ConsentVersion = strings.TrimSpace(req.ConsentVersion)

	if req.DeviceID == "" || len(req.DeviceID) > 128 || hasControlChars(req.DeviceID) {
		return domain.PushDeviceRecord{}, fmt.Errorf("%w: device_id must be 1..128 printable characters", domain.ErrInvalidInput)
	}
	if !isValidPushPlatform(req.Platform) {
		return domain.PushDeviceRecord{}, fmt.Errorf("%w: unsupported platform %q", domain.ErrInvalidInput, req.Platform)
	}
	if !isValidPushTransport(req.Transport) {
		return domain.PushDeviceRecord{}, fmt.Errorf("%w: unsupported transport %q", domain.ErrInvalidInput, req.Transport)
	}
	if req.Timezone != "" {
		if _, err := time.LoadLocation(req.Timezone); err != nil {
			return domain.PushDeviceRecord{}, fmt.Errorf("%w: invalid timezone %q", domain.ErrInvalidInput, req.Timezone)
		}
	}

	if req.Transport == domain.PushTransportWebVAPID {
		if req.Subscription == nil {
			return domain.PushDeviceRecord{}, fmt.Errorf("%w: subscription is required for web_vapid transport", domain.ErrInvalidInput)
		}
		req.Subscription.Endpoint = strings.TrimSpace(req.Subscription.Endpoint)
		req.Subscription.Keys.P256DH = strings.TrimSpace(req.Subscription.Keys.P256DH)
		req.Subscription.Keys.Auth = strings.TrimSpace(req.Subscription.Keys.Auth)
		if _, err := notifications.ValidateWebPushEndpoint(req.Subscription.Endpoint, s.allowedWebHost); err != nil {
			return domain.PushDeviceRecord{}, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
		}
		if req.Subscription.Keys.P256DH == "" || req.Subscription.Keys.Auth == "" {
			return domain.PushDeviceRecord{}, fmt.Errorf("%w: subscription keys p256dh and auth are required", domain.ErrInvalidInput)
		}
	} else {
		if req.Token == "" || len(req.Token) > 4096 || hasControlChars(req.Token) {
			return domain.PushDeviceRecord{}, fmt.Errorf("%w: valid push token is required for %s transport", domain.ErrInvalidInput, req.Transport)
		}
	}

	return s.store.UpsertDevice(ctx, tenantID, userID, req)
}

// RevokeDevice deactivates a registered device for (tenantID, userID).
func (s *PushService) RevokeDevice(ctx context.Context, tenantID, userID, deviceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.store == nil {
		return errors.New("push store is not configured")
	}
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" || len(deviceID) > 128 {
		return fmt.Errorf("%w: device_id is required", domain.ErrInvalidInput)
	}
	return s.store.RevokeDevice(ctx, tenantID, userID, deviceID)
}

// ListDevices returns all active registered devices for (tenantID, userID) with keys redacted.
func (s *PushService) ListDevices(ctx context.Context, tenantID, userID string) ([]domain.PushDeviceRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.store == nil {
		return nil, errors.New("push store is not configured")
	}
	return s.store.ListActiveDevices(ctx, tenantID, userID)
}

// GetPreferences returns notification category toggles and quiet-hours settings for (tenantID, userID).
func (s *PushService) GetPreferences(ctx context.Context, tenantID, userID string) (domain.PushPreferences, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushPreferences{}, err
	}
	if s.store == nil {
		return domain.PushPreferences{}, errors.New("push store is not configured")
	}
	return s.store.GetPreferences(ctx, tenantID, userID)
}

// UpdatePreferences validates and persists a partial notification preferences update.
func (s *PushService) UpdatePreferences(ctx context.Context, tenantID, userID string, req domain.UpdatePushPreferencesRequest) (domain.PushPreferences, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushPreferences{}, err
	}
	if s.store == nil {
		return domain.PushPreferences{}, errors.New("push store is not configured")
	}
	if req.Timezone != nil {
		tz := strings.TrimSpace(*req.Timezone)
		if tz == "" {
			return domain.PushPreferences{}, fmt.Errorf("%w: timezone cannot be empty", domain.ErrInvalidInput)
		}
		if _, err := time.LoadLocation(tz); err != nil {
			return domain.PushPreferences{}, fmt.Errorf("%w: invalid timezone %q", domain.ErrInvalidInput, tz)
		}
	}
	if req.QuietHoursStart != nil && (*req.QuietHoursStart < 0 || *req.QuietHoursStart > 23) {
		return domain.PushPreferences{}, fmt.Errorf("%w: quiet_hours_start must be between 0 and 23", domain.ErrInvalidInput)
	}
	if req.QuietHoursEnd != nil && (*req.QuietHoursEnd < 0 || *req.QuietHoursEnd > 23) {
		return domain.PushPreferences{}, fmt.Errorf("%w: quiet_hours_end must be between 0 and 23", domain.ErrInvalidInput)
	}
	return s.store.UpdatePreferences(ctx, tenantID, userID, req)
}

// ListInbox retrieves durable notifications for (tenantID, userID).
func (s *PushService) ListInbox(ctx context.Context, tenantID, userID string, unreadOnly bool, limit int) (domain.NotificationInboxList, error) {
	if err := ctx.Err(); err != nil {
		return domain.NotificationInboxList{}, err
	}
	if s.store == nil {
		return domain.NotificationInboxList{}, errors.New("push store is not configured")
	}
	return s.store.ListInbox(ctx, tenantID, userID, unreadOnly, limit)
}

// ListInboxSince returns missed notifications after lastEventID for SSE reconnection catch-up.
func (s *PushService) ListInboxSince(ctx context.Context, tenantID, userID, lastEventID string) ([]domain.NotificationInboxItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.store == nil {
		return nil, errors.New("push store is not configured")
	}
	return s.store.ListInboxAfterEventID(ctx, tenantID, userID, lastEventID)
}

// MarkRead marks one or more (or all) inbox notifications read and broadcasts a read-sync SSE frame.
func (s *PushService) MarkRead(ctx context.Context, tenantID, userID string, req domain.MarkNotificationsReadRequest) (domain.MarkNotificationsReadResponse, error) {
	if err := ctx.Err(); err != nil {
		return domain.MarkNotificationsReadResponse{}, err
	}
	if s.store == nil {
		return domain.MarkNotificationsReadResponse{}, errors.New("push store is not configured")
	}
	if !req.MarkAll && len(req.IDs) == 0 {
		return domain.MarkNotificationsReadResponse{}, fmt.Errorf("%w: provide ids or set mark_all=true", domain.ErrInvalidInput)
	}

	res, err := s.store.MarkRead(ctx, tenantID, userID, req.IDs, req.MarkAll)
	if err != nil {
		return domain.MarkNotificationsReadResponse{}, err
	}
	if s.broadcaster != nil && res.Updated > 0 {
		s.broadcaster.PublishReadSync(tenantID, userID, req.IDs, req.MarkAll, res.UnreadCount)
	}
	return res, nil
}

// RecordReceipt validates and stores a client delivered/clicked/dismissed engagement receipt.
func (s *PushService) RecordReceipt(ctx context.Context, tenantID, userID string, req domain.PushReceiptRequest) (domain.PushReceiptRecord, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushReceiptRecord{}, err
	}
	if s.store == nil {
		return domain.PushReceiptRecord{}, errors.New("push store is not configured")
	}
	req.EventID = strings.TrimSpace(req.EventID)
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	req.Status = strings.ToLower(strings.TrimSpace(req.Status))

	if req.EventID == "" || len(req.EventID) > 128 {
		return domain.PushReceiptRecord{}, fmt.Errorf("%w: event_id is required", domain.ErrInvalidInput)
	}
	if req.DeviceID == "" || len(req.DeviceID) > 128 {
		return domain.PushReceiptRecord{}, fmt.Errorf("%w: device_id is required", domain.ErrInvalidInput)
	}
	switch req.Status {
	case "delivered", "clicked", "dismissed":
	default:
		return domain.PushReceiptRecord{}, fmt.Errorf("%w: status must be delivered, clicked, or dismissed", domain.ErrInvalidInput)
	}

	return s.store.RecordReceipt(ctx, tenantID, userID, req)
}

// SendNotification persists a durable inbox item FIRST, fans out over live SSE,
// evaluates user category/enabled preferences (always delivering security alerts),
// and dispatches Web Push / FCM notifications to all active devices.
func (s *PushService) SendNotification(ctx context.Context, tenantID, userID string, req domain.SendNotificationRequest) (domain.PushDispatchSummary, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushDispatchSummary{}, err
	}
	if s.store == nil {
		return domain.PushDispatchSummary{}, errors.New("push store is not configured")
	}

	title := strings.TrimSpace(req.Title)
	body := strings.TrimSpace(req.Body)
	if title == "" {
		return domain.PushDispatchSummary{}, fmt.Errorf("%w: title is required", domain.ErrInvalidInput)
	}
	if body == "" {
		return domain.PushDispatchSummary{}, fmt.Errorf("%w: body is required", domain.ErrInvalidInput)
	}

	clickPath := strings.TrimSpace(req.ClickPath)
	if clickPath != "" {
		if err := notifications.ValidateClickPath(clickPath); err != nil {
			return domain.PushDispatchSummary{}, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
		}
	}
	for _, act := range req.Actions {
		if cp := strings.TrimSpace(act.ClickPath); cp != "" {
			if err := notifications.ValidateClickPath(cp); err != nil {
				return domain.PushDispatchSummary{}, fmt.Errorf("%w: invalid action click_path: %v", domain.ErrInvalidInput, err)
			}
		}
	}

	category := strings.ToLower(strings.TrimSpace(req.Category))
	if category == "" {
		category = "orders"
	}
	priority := normalizePriority(req.Priority)

	eventID := strings.TrimSpace(req.EventID)
	if eventID == "" {
		eventID = "evt_" + uuid.NewString()
	}

	item := domain.NotificationInboxItem{
		ID:        "ntf_" + uuid.NewString(),
		EventID:   eventID,
		TenantID:  tenantID,
		UserID:    userID,
		Category:  category,
		Priority:  priority,
		Title:     title,
		Body:      body,
		ClickPath: clickPath,
		Icon:      strings.TrimSpace(req.Icon),
		Badge:     strings.TrimSpace(req.Badge),
		Tag:       strings.TrimSpace(req.Tag),
		Data:      req.Data,
		Actions:   req.Actions,
		Read:      false,
		CreatedAt: time.Now().UTC(),
	}

	// 1. Always persist durable inbox item first so offline/denied users never lose notifications.
	saved, unreadCount, err := s.store.AppendInboxItem(ctx, item)
	if err != nil {
		return domain.PushDispatchSummary{}, err
	}

	// 2. Broadcast real-time SSE frame to open web/desktop sessions.
	streamCount := 0
	if s.broadcaster != nil {
		streamCount = s.broadcaster.PublishNotification(tenantID, userID, saved, unreadCount)
	}

	// 3. Respect user push preferences (security category always bypasses opt-out).
	prefs, err := s.store.GetPreferences(ctx, tenantID, userID)
	if err != nil {
		return domain.PushDispatchSummary{}, err
	}

	outcome := domain.PushDispatchOutcome{}
	shouldPush := category == "security" || (prefs.Enabled && categoryAllowed(prefs, category))
	if shouldPush && s.delivery != nil {
		outcome, err = s.delivery.DispatchToUser(ctx, tenantID, userID, prefs, saved)
		if err != nil {
			return domain.PushDispatchSummary{}, err
		}
	}

	return domain.PushDispatchSummary{
		InboxItem:         saved,
		UnreadCount:       unreadCount,
		StreamSubscribers: streamCount,
		Delivery:          outcome,
	}, nil
}

func categoryAllowed(prefs domain.PushPreferences, category string) bool {
	if prefs.Categories == nil {
		return true
	}
	allowed, exists := prefs.Categories[category]
	if !exists {
		return true
	}
	return allowed
}

func normalizePriority(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "LOW":
		return "LOW"
	case "HIGH":
		return "HIGH"
	case "CRITICAL":
		return "CRITICAL"
	default:
		return "NORMAL"
	}
}

func isValidPushPlatform(p string) bool {
	switch p {
	case domain.PushPlatformWebDesktop,
		domain.PushPlatformWebAndroid,
		domain.PushPlatformWebIOSPWA,
		domain.PushPlatformAndroid,
		domain.PushPlatformIOS,
		domain.PushPlatformDesktop:
		return true
	default:
		return false
	}
}

func isValidPushTransport(t string) bool {
	switch t {
	case domain.PushTransportWebVAPID,
		domain.PushTransportFCMWeb,
		domain.PushTransportFCMAndroid,
		domain.PushTransportFCMIOS,
		domain.PushTransportAPNSIOS:
		return true
	default:
		return false
	}
}

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}
