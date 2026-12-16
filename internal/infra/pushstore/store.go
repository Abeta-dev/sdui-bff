// Package pushstore provides thread-safe in-memory storage for registered push devices,
// user notification preferences, durable notification inbox items, delivery receipts,
// an SSE broadcaster powered by go-libs/sse.Hub, and a push delivery engine powered by
// go-app-kit/notifications (pure-stdlib RFC 8291/8292 Web Push + FCM HTTP v1).
package pushstore

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/abeta-dev/go-app-kit/consent"
	"github.com/abeta-dev/go-app-kit/notifications"
	"github.com/abeta-dev/go-libs/sse"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/google/uuid"
)

const (
	// DefaultMaxInboxPerUser caps the number of persisted inbox items retained per tenant/user.
	DefaultMaxInboxPerUser = 200
	// DefaultMaxReceipts caps the number of client delivery receipts retained in memory.
	DefaultMaxReceipts = 500
	// DefaultStreamMaxPerUser caps concurrent SSE notification streams per tenant/user.
	DefaultStreamMaxPerUser = 8
)

var (
	_ domain.PushInboxStore          = (*Store)(nil)
	_ domain.PushDeliveryEngine      = (*DeliveryEngine)(nil)
	_ domain.NotificationBroadcaster = (*SSEBroadcaster)(nil)
)

// Store is a concurrency-safe in-memory implementation of domain.PushInboxStore
// backed by go-app-kit/notifications.MemoryPushDeviceStore for shared-device ownership rebinding.
type Store struct {
	mu              sync.RWMutex
	devices         *notifications.MemoryPushDeviceStore
	deviceMeta      map[string]domain.PushDeviceRecord // key: tenantID + "\x00" + deviceID
	preferences     map[string]domain.PushPreferences  // key: userKey(tenantID, userID)
	inbox           map[string][]domain.NotificationInboxItem
	receipts        []domain.PushReceiptRecord
	consentReceipts []consent.Receipt
	maxInboxPerUser int
	maxReceipts     int
	nowFunc         func() time.Time
}

// NewStore creates a thread-safe in-memory PushInboxStore with bounded per-user inbox
// and receipt capacities.
func NewStore(maxInboxPerUser int) *Store {
	if maxInboxPerUser <= 0 {
		maxInboxPerUser = DefaultMaxInboxPerUser
	}
	return &Store{
		devices:         notifications.NewMemoryPushDeviceStore(),
		deviceMeta:      make(map[string]domain.PushDeviceRecord),
		preferences:     make(map[string]domain.PushPreferences),
		inbox:           make(map[string][]domain.NotificationInboxItem),
		maxInboxPerUser: maxInboxPerUser,
		maxReceipts:     DefaultMaxReceipts,
		nowFunc:         func() time.Time { return time.Now().UTC() },
	}
}

// DeviceStore exposes the underlying go-app-kit/notifications.PushDeviceStore
// so DeliveryEngine dispatches directly against the same device registry.
func (s *Store) DeviceStore() notifications.PushDeviceStore {
	return s.devices
}

// UpsertDevice registers or updates a device subscription/token and rebinds ownership
// on shared devices via go-app-kit/notifications.MemoryPushDeviceStore.
func (s *Store) UpsertDevice(ctx context.Context, tenantID, userID string, req domain.RegisterPushDeviceRequest) (domain.PushDeviceRecord, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushDeviceRecord{}, err
	}

	now := s.nowFunc()
	dev := notifications.PushDevice{
		DeviceID:   req.DeviceID,
		TenantID:   tenantID,
		UserID:     userID,
		Platform:   notifications.PushPlatform(req.Platform),
		Transport:  notifications.PushTransport(req.Transport),
		Token:      req.Token,
		Locale:     req.Locale,
		Timezone:   req.Timezone,
		AppVersion: req.AppVersion,
		UpdatedAt:  now,
		LastSeenAt: now,
	}
	if req.Subscription != nil {
		dev.WebPush = &notifications.WebPushSubscription{
			Endpoint:       req.Subscription.Endpoint,
			ExpirationTime: req.Subscription.ExpirationTime,
			Keys: notifications.WebPushKeys{
				P256DH: req.Subscription.Keys.P256DH,
				Auth:   req.Subscription.Keys.Auth,
			},
		}
	}

	if _, err := s.devices.UpsertDevice(ctx, dev); err != nil {
		return domain.PushDeviceRecord{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := deviceKey(tenantID, req.DeviceID)
	createdAt := now
	if existing, ok := s.deviceMeta[key]; ok && !existing.CreatedAt.IsZero() {
		createdAt = existing.CreatedAt
	}

	record := domain.PushDeviceRecord{
		DeviceID:   req.DeviceID,
		TenantID:   tenantID,
		UserID:     userID,
		Platform:   req.Platform,
		Transport:  req.Transport,
		Locale:     req.Locale,
		Timezone:   req.Timezone,
		AppVersion: req.AppVersion,
		Active:     true,
		CreatedAt:  createdAt,
		UpdatedAt:  now,
		LastSeenAt: now,
	}
	s.deviceMeta[key] = record

	if cv := strings.TrimSpace(req.ConsentVersion); cv != "" {
		if receipt, err := consent.NewReceipt(
			tenantID,
			userID,
			userID,
			"push_notifications:"+cv,
			consent.DecisionConsented,
			consent.WithRemarks("device="+req.DeviceID+" platform="+req.Platform),
			consent.WithRecordedAt(now),
		); err == nil {
			if len(s.consentReceipts) >= s.maxReceipts {
				s.consentReceipts = s.consentReceipts[1:]
			}
			s.consentReceipts = append(s.consentReceipts, receipt)
		}
	}

	return record, nil
}

// RevokeDevice deactivates a device for the caller's tenant and user.
func (s *Store) RevokeDevice(ctx context.Context, tenantID, userID, deviceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	key := deviceKey(tenantID, deviceID)
	rec, exists := s.deviceMeta[key]
	if !exists || rec.UserID != userID || !rec.Active {
		s.mu.Unlock()
		return domain.ErrNotFound
	}
	rec.Active = false
	rec.UpdatedAt = s.nowFunc()
	s.deviceMeta[key] = rec
	s.mu.Unlock()

	return s.devices.RevokeDevice(ctx, tenantID, userID, deviceID)
}

// ListActiveDevices returns sanitized active device records (excluding secret keys and tokens).
func (s *Store) ListActiveDevices(ctx context.Context, tenantID, userID string) ([]domain.PushDeviceRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	activeDevices, err := s.devices.ListActiveDevices(ctx, tenantID, userID)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]domain.PushDeviceRecord, 0, len(activeDevices))
	for _, dev := range activeDevices {
		if meta, ok := s.deviceMeta[deviceKey(tenantID, dev.DeviceID)]; ok && meta.UserID == userID {
			meta.Active = true
			out = append(out, meta)
			continue
		}
		out = append(out, domain.PushDeviceRecord{
			DeviceID:   dev.DeviceID,
			TenantID:   dev.TenantID,
			UserID:     dev.UserID,
			Platform:   string(dev.Platform),
			Transport:  string(dev.Transport),
			Locale:     dev.Locale,
			Timezone:   dev.Timezone,
			AppVersion: dev.AppVersion,
			Active:     dev.RevokedAt == nil,
			CreatedAt:  dev.CreatedAt,
			UpdatedAt:  dev.UpdatedAt,
			LastSeenAt: dev.LastSeenAt,
		})
	}
	return out, nil
}

// GetPreferences returns stored user notification preferences or safe defaults.
func (s *Store) GetPreferences(ctx context.Context, tenantID, userID string) (domain.PushPreferences, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushPreferences{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if existing, ok := s.preferences[userKey(tenantID, userID)]; ok {
		return clonePreferences(existing), nil
	}
	return defaultPreferences(tenantID, userID, s.nowFunc()), nil
}

// UpdatePreferences applies a partial preference patch and returns the updated record.
func (s *Store) UpdatePreferences(ctx context.Context, tenantID, userID string, req domain.UpdatePushPreferencesRequest) (domain.PushPreferences, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushPreferences{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := userKey(tenantID, userID)
	prefs, ok := s.preferences[key]
	if !ok {
		prefs = defaultPreferences(tenantID, userID, s.nowFunc())
	} else {
		prefs = clonePreferences(prefs)
	}

	if req.Enabled != nil {
		prefs.Enabled = *req.Enabled
	}
	if req.Timezone != nil && strings.TrimSpace(*req.Timezone) != "" {
		prefs.Timezone = strings.TrimSpace(*req.Timezone)
	}
	if req.QuietHoursEnabled != nil {
		prefs.QuietHoursEnabled = *req.QuietHoursEnabled
	}
	if req.QuietHoursStart != nil {
		prefs.QuietHoursStart = *req.QuietHoursStart
	}
	if req.QuietHoursEnd != nil {
		prefs.QuietHoursEnd = *req.QuietHoursEnd
	}
	if len(req.Categories) > 0 {
		for k, v := range req.Categories {
			cat := strings.ToLower(strings.TrimSpace(k))
			if cat == "" {
				continue
			}
			// Security notifications cannot be opted out.
			if cat == "security" {
				prefs.Categories[cat] = true
				continue
			}
			prefs.Categories[cat] = v
		}
	}
	prefs.UpdatedAt = s.nowFunc()
	s.preferences[key] = clonePreferences(prefs)
	return prefs, nil
}

// AppendInboxItem stores a durable notification item newest-first and returns the saved item
// alongside the user's current unread count.
func (s *Store) AppendInboxItem(ctx context.Context, item domain.NotificationInboxItem) (domain.NotificationInboxItem, int, error) {
	if err := ctx.Err(); err != nil {
		return domain.NotificationInboxItem{}, 0, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowFunc()
	cloned := cloneInboxItem(item)
	if cloned.ID == "" {
		cloned.ID = "ntf_" + uuid.NewString()
	}
	if cloned.EventID == "" {
		cloned.EventID = "evt_" + uuid.NewString()
	}
	if cloned.CreatedAt.IsZero() {
		cloned.CreatedAt = now
	}

	key := userKey(cloned.TenantID, cloned.UserID)
	list := s.inbox[key]
	// Prepend newest item; cap at maxInboxPerUser.
	updated := make([]domain.NotificationInboxItem, 0, min(len(list)+1, s.maxInboxPerUser))
	updated = append(updated, cloned)
	limit := s.maxInboxPerUser - 1
	if len(list) < limit {
		limit = len(list)
	}
	updated = append(updated, list[:limit]...)
	s.inbox[key] = updated

	unread := countUnread(updated)
	return cloneInboxItem(cloned), unread, nil
}

// ListInbox returns durable inbox items (newest-first) and the total unread count.
func (s *Store) ListInbox(ctx context.Context, tenantID, userID string, unreadOnly bool, limit int) (domain.NotificationInboxList, error) {
	if err := ctx.Err(); err != nil {
		return domain.NotificationInboxList{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	all := s.inbox[userKey(tenantID, userID)]
	unreadCount := countUnread(all)

	if limit <= 0 {
		limit = 50
	}
	if limit > DefaultMaxInboxPerUser {
		limit = DefaultMaxInboxPerUser
	}
	if limit > s.maxInboxPerUser {
		limit = s.maxInboxPerUser
	}

	capHint := len(all)
	if capHint > limit {
		capHint = limit
	}
	if capHint > DefaultMaxInboxPerUser {
		capHint = DefaultMaxInboxPerUser
	}
	items := make([]domain.NotificationInboxItem, 0, capHint)
	for _, it := range all {
		if unreadOnly && it.Read {
			continue
		}
		items = append(items, cloneInboxItem(it))
		if len(items) >= limit {
			break
		}
	}

	return domain.NotificationInboxList{
		Items:       items,
		UnreadCount: unreadCount,
		Total:       len(all),
	}, nil
}

// ListInboxAfterEventID returns inbox items newer than lastEventID in chronological order
// (oldest-to-newest) for SSE Last-Event-ID catch-up replay.
func (s *Store) ListInboxAfterEventID(ctx context.Context, tenantID, userID, lastEventID string) ([]domain.NotificationInboxItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lastEventID = strings.TrimSpace(lastEventID)
	if lastEventID == "" {
		return nil, nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	all := s.inbox[userKey(tenantID, userID)]
	idx := -1
	for i, it := range all {
		if it.EventID == lastEventID || it.ID == lastEventID {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return nil, nil
	}

	// Items [0..idx-1] are newer than lastEventID (stored newest-first); replay chronologically.
	missed := make([]domain.NotificationInboxItem, 0, idx)
	for i := idx - 1; i >= 0; i-- {
		missed = append(missed, cloneInboxItem(all[i]))
	}
	return missed, nil
}

// MarkRead marks specific notification IDs (or all items when markAll is true) as read.
func (s *Store) MarkRead(ctx context.Context, tenantID, userID string, ids []string, markAll bool) (domain.MarkNotificationsReadResponse, error) {
	if err := ctx.Err(); err != nil {
		return domain.MarkNotificationsReadResponse{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := userKey(tenantID, userID)
	all := s.inbox[key]
	if len(all) == 0 {
		return domain.MarkNotificationsReadResponse{Updated: 0, UnreadCount: 0}, nil
	}

	idSet := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			idSet[trimmed] = struct{}{}
		}
	}

	now := s.nowFunc()
	updated := 0
	for i := range all {
		if all[i].Read {
			continue
		}
		_, matchedID := idSet[all[i].ID]
		_, matchedEvent := idSet[all[i].EventID]
		if markAll || matchedID || matchedEvent {
			ts := now
			all[i].Read = true
			all[i].ReadAt = &ts
			updated++
		}
	}
	s.inbox[key] = all

	return domain.MarkNotificationsReadResponse{
		Updated:     updated,
		UnreadCount: countUnread(all),
	}, nil
}

// RecordReceipt stores a client delivery/click/dismiss receipt in the bounded ring buffer.
func (s *Store) RecordReceipt(ctx context.Context, tenantID, userID string, req domain.PushReceiptRequest) (domain.PushReceiptRecord, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushReceiptRecord{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rec := domain.PushReceiptRecord{
		ReceiptID:  "rcpt_" + uuid.NewString(),
		EventID:    req.EventID,
		TenantID:   tenantID,
		UserID:     userID,
		DeviceID:   req.DeviceID,
		Status:     req.Status,
		RecordedAt: s.nowFunc(),
	}
	if len(s.receipts) >= s.maxReceipts {
		s.receipts = s.receipts[1:]
	}
	s.receipts = append(s.receipts, rec)
	return rec, nil
}

// EngineConfig configures the go-app-kit/notifications Web Push, FCM HTTP v1, and APNs HTTP/2 (.p8) senders.
type EngineConfig struct {
	VAPIDSubject        string
	VAPIDPublicKey      string
	VAPIDPrivateKey     string
	FCMProjectID        string
	FCMClientEmail      string
	FCMPrivateKeyPEM    string
	FCMBaseURL          string
	FCMTokenURL         string
	APNSTeamID          string
	APNSKeyID           string
	APNSBundleID        string
	APNSPrivateKeyPEM   string
	APNSSandbox         bool
	APNSBaseURL         string
	WebPushHTTPClient   notifications.HTTPClient
	FCMHTTPClient       notifications.HTTPClient
	APNSHTTPClient      notifications.HTTPClient
	AllowedWebPushHosts []string
}

// DeliveryEngine wraps go-app-kit/notifications WebPushSender, optional FCMSender,
// optional APNSSender, and PushDispatcher to dispatch encrypted push payloads across registered devices.
type DeliveryEngine struct {
	store          notifications.PushDeviceStore
	webPush        *notifications.WebPushSender
	fcm            *notifications.FCMSender
	apns           *notifications.APNSSender
	vapidPublicKey string
	nowFunc        func() time.Time
}

// NewDeliveryEngine builds a PushDeliveryEngine backed by go-app-kit/notifications.
// If VAPID keys are omitted, ephemeral dev P-256 keys are generated automatically so
// standalone `go run ./cmd/sdui-bff` operates out-of-the-box with zero external setup.
func NewDeliveryEngine(store notifications.PushDeviceStore, cfg EngineConfig) (*DeliveryEngine, error) {
	subject := strings.TrimSpace(cfg.VAPIDSubject)
	if subject == "" {
		subject = "mailto:notifications@abeta.dev"
	}

	pubKey := strings.TrimSpace(cfg.VAPIDPublicKey)
	privKey := strings.TrimSpace(cfg.VAPIDPrivateKey)
	if pubKey == "" || privKey == "" {
		genPub, genPriv, err := notifications.GenerateVAPIDKeys()
		if err != nil {
			return nil, fmt.Errorf("generate ephemeral VAPID keys: %w", err)
		}
		pubKey = genPub
		privKey = genPriv
	}

	webPush, err := notifications.NewWebPushSender(notifications.WebPushConfig{
		Subject:      subject,
		PublicKey:    pubKey,
		PrivateKey:   privKey,
		AllowedHosts: cfg.AllowedWebPushHosts,
		HTTPClient:   cfg.WebPushHTTPClient,
	})
	if err != nil {
		return nil, fmt.Errorf("init web push sender: %w", err)
	}

	var fcmSender *notifications.FCMSender
	if projectID := strings.TrimSpace(cfg.FCMProjectID); projectID != "" &&
		strings.TrimSpace(cfg.FCMClientEmail) != "" &&
		strings.TrimSpace(cfg.FCMPrivateKeyPEM) != "" {
		tokenProvider, tpErr := notifications.NewServiceAccountTokenProvider(notifications.ServiceAccountTokenConfig{
			ClientEmail:   cfg.FCMClientEmail,
			PrivateKeyPEM: cfg.FCMPrivateKeyPEM,
			TokenURL:      cfg.FCMTokenURL,
			HTTPClient:    cfg.FCMHTTPClient,
		})
		if tpErr != nil {
			return nil, fmt.Errorf("init fcm service account token provider: %w", tpErr)
		}
		fcmSender, err = notifications.NewFCMSender(notifications.FCMConfig{
			ProjectID:     projectID,
			BaseURL:       cfg.FCMBaseURL,
			TokenProvider: tokenProvider,
			HTTPClient:    cfg.FCMHTTPClient,
		})
		if err != nil {
			return nil, fmt.Errorf("init fcm sender: %w", err)
		}
	}

	var apnsSender *notifications.APNSSender
	if strings.TrimSpace(cfg.APNSTeamID) != "" &&
		strings.TrimSpace(cfg.APNSKeyID) != "" &&
		strings.TrimSpace(cfg.APNSBundleID) != "" &&
		strings.TrimSpace(cfg.APNSPrivateKeyPEM) != "" {
		apnsSender, err = notifications.NewAPNSSender(notifications.APNSConfig{
			TeamID:        cfg.APNSTeamID,
			KeyID:         cfg.APNSKeyID,
			BundleID:      cfg.APNSBundleID,
			PrivateKeyPEM: cfg.APNSPrivateKeyPEM,
			Sandbox:       cfg.APNSSandbox,
			BaseURL:       cfg.APNSBaseURL,
			HTTPClient:    cfg.APNSHTTPClient,
		})
		if err != nil {
			return nil, fmt.Errorf("init apns sender: %w", err)
		}
	}

	return &DeliveryEngine{
		store:          store,
		webPush:        webPush,
		fcm:            fcmSender,
		apns:           apnsSender,
		vapidPublicKey: pubKey,
		nowFunc:        func() time.Time { return time.Now().UTC() },
	}, nil
}

// PublicVAPIDKey returns the URL-safe base64 VAPID public key for browser PushManager.subscribe().
func (e *DeliveryEngine) PublicVAPIDKey() string {
	return e.vapidPublicKey
}

// WebPushEnabled reports whether the RFC 8291/8292 Web Push sender is active.
func (e *DeliveryEngine) WebPushEnabled() bool {
	return e.webPush != nil
}

// FCMEnabled reports whether FCM HTTP v1 delivery is configured.
func (e *DeliveryEngine) FCMEnabled() bool {
	return e.fcm != nil
}

// APNSEnabled reports whether direct APNs HTTP/2 (.p8) delivery is configured.
func (e *DeliveryEngine) APNSEnabled() bool {
	return e.apns != nil
}

// DispatchToUser routes a persisted notification item through go-app-kit/notifications.PushDispatcher,
// applying recipient quiet hours and automatically revoking unregistered devices.
func (e *DeliveryEngine) DispatchToUser(
	ctx context.Context,
	tenantID, userID string,
	prefs domain.PushPreferences,
	item domain.NotificationInboxItem,
) (domain.PushDispatchOutcome, error) {
	if e.store == nil {
		return domain.PushDispatchOutcome{}, nil
	}

	var opts []notifications.PushDispatcherOption
	if e.apns != nil {
		opts = append(opts, notifications.WithPushAPNS(e.apns))
	}
	if e.nowFunc != nil {
		opts = append(opts, notifications.WithPushClock(e.nowFunc))
	}
	if prefs.QuietHoursEnabled && prefs.QuietHoursStart != prefs.QuietHoursEnd {
		tz := prefs.Timezone
		if strings.TrimSpace(tz) == "" {
			tz = "UTC"
		}
		if qh, err := notifications.NewQuietHours(prefs.QuietHoursStart, prefs.QuietHoursEnd, tz); err == nil {
			opts = append(opts, notifications.WithPushQuietHours(qh))
		}
	}

	dispatcher := notifications.NewPushDispatcher(e.store, e.webPush, e.fcm, opts...)

	actions := make([]notifications.PushAction, 0, len(item.Actions))
	for _, a := range item.Actions {
		actions = append(actions, notifications.PushAction{
			Action:    a.Action,
			Title:     a.Title,
			ClickPath: a.ClickPath,
		})
	}

	clickPath := item.ClickPath
	if clickPath == "" {
		clickPath = "/"
	}

	payload := notifications.PushPayload{
		Version:        1,
		NotificationID: item.ID,
		Category:       item.Category,
		Priority:       notifications.Priority(strings.ToUpper(item.Priority)),
		Title:          item.Title,
		Body:           item.Body,
		ClickPath:      clickPath,
		IconURL:        item.Icon,
		Tag:            item.Tag,
		Actions:        actions,
		SentAt:         item.CreatedAt.UTC().Format(time.RFC3339),
	}

	res, err := dispatcher.Dispatch(ctx, tenantID, userID, payload)
	if err != nil {
		return domain.PushDispatchOutcome{}, err
	}

	var deferredUntil *time.Time
	if !res.DeferredUntil.IsZero() {
		ts := res.DeferredUntil
		deferredUntil = &ts
	}

	return domain.PushDispatchOutcome{
		Sent:          res.Sent,
		Pruned:        res.Pruned,
		Failed:        res.Failed,
		Deferred:      res.Deferred,
		DeferredUntil: deferredUntil,
	}, nil
}

// SSEBroadcaster publishes real-time notification and inbox read-sync events over go-libs/sse.Hub.
type SSEBroadcaster struct {
	hub *sse.Hub
}

// NewSSEBroadcaster creates a sharded SSE broadcaster for live in-app notification streams.
func NewSSEBroadcaster() *SSEBroadcaster {
	return &SSEBroadcaster{
		hub: sse.NewHub(
			sse.WithShardCount(16),
			sse.WithMaxPerKey(DefaultStreamMaxPerUser),
			sse.WithBufferSize(64),
		),
	}
}

// Hub returns the underlying go-libs/sse.Hub for HTTP SSE stream subscriptions and graceful shutdown.
func (b *SSEBroadcaster) Hub() *sse.Hub {
	return b.hub
}

// StreamKey returns the canonical per-(tenant, user) SSE hub subscription key.
func StreamKey(tenantID, userID string) string {
	return tenantID + ":" + userID
}

// PublishNotification broadcasts a newly persisted notification item to all open SSE tabs/devices
// for (tenantID, userID) with an event ID suitable for Last-Event-ID resumption.
func (b *SSEBroadcaster) PublishNotification(tenantID, userID string, item domain.NotificationInboxItem, unreadCount int) int {
	if b == nil || b.hub == nil {
		return 0
	}
	envelope := struct {
		Item        domain.NotificationInboxItem `json:"item"`
		UnreadCount int                          `json:"unread_count"`
	}{
		Item:        item,
		UnreadCount: unreadCount,
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return 0
	}
	return b.hub.Publish(StreamKey(tenantID, userID), sse.Event{
		ID:    item.EventID,
		Event: "notification",
		Data:  string(raw),
	})
}

// PublishReadSync broadcasts read-state changes across all open SSE tabs/devices for badge synchronization.
func (b *SSEBroadcaster) PublishReadSync(tenantID, userID string, ids []string, markAll bool, unreadCount int) int {
	if b == nil || b.hub == nil {
		return 0
	}
	payload := struct {
		IDs         []string `json:"ids,omitempty"`
		MarkAll     bool     `json:"mark_all"`
		UnreadCount int      `json:"unread_count"`
	}{
		IDs:         ids,
		MarkAll:     markAll,
		UnreadCount: unreadCount,
	}
	n, err := b.hub.PublishJSON(StreamKey(tenantID, userID), "inbox_read", payload)
	if err != nil {
		return 0
	}
	return n
}

func deviceKey(tenantID, deviceID string) string {
	return tenantID + "\x00" + deviceID
}

func userKey(tenantID, userID string) string {
	return tenantID + "\x00" + userID
}

func defaultPreferences(tenantID, userID string, now time.Time) domain.PushPreferences {
	return domain.PushPreferences{
		TenantID:          tenantID,
		UserID:            userID,
		Enabled:           true,
		Timezone:          "UTC",
		QuietHoursEnabled: false,
		QuietHoursStart:   22,
		QuietHoursEnd:     8,
		Categories: map[string]bool{
			"orders":     true,
			"payments":   true,
			"security":   true,
			"messages":   true,
			"promotions": false,
		},
		UpdatedAt: now,
	}
}

func clonePreferences(in domain.PushPreferences) domain.PushPreferences {
	out := in
	if in.Categories != nil {
		out.Categories = make(map[string]bool, len(in.Categories))
		maps.Copy(out.Categories, in.Categories)
	}
	return out
}

func cloneInboxItem(in domain.NotificationInboxItem) domain.NotificationInboxItem {
	out := in
	if in.Data != nil {
		out.Data = make(map[string]string, len(in.Data))
		maps.Copy(out.Data, in.Data)
	}
	if len(in.Actions) > 0 {
		out.Actions = slices.Clone(in.Actions)
	}
	if in.ReadAt != nil {
		ts := *in.ReadAt
		out.ReadAt = &ts
	}
	return out
}

func countUnread(items []domain.NotificationInboxItem) int {
	unread := 0
	for _, it := range items {
		if !it.Read {
			unread++
		}
	}
	return unread
}
