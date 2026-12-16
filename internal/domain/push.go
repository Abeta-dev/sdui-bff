package domain

import (
	"context"
	"time"
)

// Canonical push notification transports matching go-app-kit/notifications, @abeta.dev/push, and kmp :push.
const (
	PushTransportWebVAPID   = "web_vapid"
	PushTransportFCMWeb     = "fcm_web"
	PushTransportFCMAndroid = "fcm_android"
	PushTransportFCMIOS     = "fcm_ios"
	PushTransportAPNSIOS    = "apns_ios"
)

// Canonical client platforms for push device registration.
const (
	PushPlatformWebDesktop = "web_desktop"
	PushPlatformWebAndroid = "web_android"
	PushPlatformWebIOSPWA  = "web_ios_pwa"
	PushPlatformAndroid    = "android"
	PushPlatformIOS        = "ios"
	PushPlatformDesktop    = "desktop"
)

// Canonical notification categories shared across backend, web, and native clients.
var DefaultPushCategories = []string{
	"orders",
	"payments",
	"security",
	"messages",
	"promotions",
}

// PushConfigResponse describes the public push & inbox capabilities advertised by GET /api/v1/push/config.
type PushConfigResponse struct {
	VAPIDPublicKey      string   `json:"vapid_public_key"`
	WebPushEnabled      bool     `json:"web_push_enabled"`
	FCMEnabled          bool     `json:"fcm_enabled"`
	APNSEnabled         bool     `json:"apns_enabled"`
	InboxSSEURL         string   `json:"inbox_sse_url"`
	SupportedTransports []string `json:"supported_transports"`
	Categories          []string `json:"categories"`
}

// WebPushKeys carries browser PushSubscription encryption keys (base64url unpadded).
type WebPushKeys struct {
	P256DH string `json:"p256dh"`
	Auth   string `json:"auth"`
}

// WebPushSubscription mirrors the W3C PushSubscription JSON payload.
type WebPushSubscription struct {
	Endpoint       string      `json:"endpoint"`
	ExpirationTime *int64      `json:"expirationTime,omitempty"`
	Keys           WebPushKeys `json:"keys"`
}

// RegisterPushDeviceRequest is accepted by PUT /api/v1/push/devices.
type RegisterPushDeviceRequest struct {
	DeviceID       string               `json:"device_id"`
	Platform       string               `json:"platform"`
	Transport      string               `json:"transport"`
	Subscription   *WebPushSubscription `json:"subscription,omitempty"`
	Token          string               `json:"token,omitempty"`
	Locale         string               `json:"locale,omitempty"`
	Timezone       string               `json:"timezone,omitempty"`
	AppVersion     string               `json:"app_version,omitempty"`
	ConsentVersion string               `json:"consent_version,omitempty"`
}

// PushDeviceRecord is the sanitized device metadata returned by device registration and listing endpoints.
// Raw cryptographic subscription keys and FCM/APNs tokens are intentionally omitted.
type PushDeviceRecord struct {
	DeviceID   string    `json:"device_id"`
	TenantID   string    `json:"tenant_id"`
	UserID     string    `json:"user_id"`
	Platform   string    `json:"platform"`
	Transport  string    `json:"transport"`
	Locale     string    `json:"locale,omitempty"`
	Timezone   string    `json:"timezone,omitempty"`
	AppVersion string    `json:"app_version,omitempty"`
	Active     bool      `json:"active"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

// PushPreferences defines a user's notification category toggles and recipient-local quiet hours.
type PushPreferences struct {
	TenantID          string          `json:"tenant_id"`
	UserID            string          `json:"user_id"`
	Enabled           bool            `json:"enabled"`
	Timezone          string          `json:"timezone"`
	QuietHoursEnabled bool            `json:"quiet_hours_enabled"`
	QuietHoursStart   int             `json:"quiet_hours_start"`
	QuietHoursEnd     int             `json:"quiet_hours_end"`
	Categories        map[string]bool `json:"categories"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

// UpdatePushPreferencesRequest is accepted by PATCH /api/v1/push/preferences.
type UpdatePushPreferencesRequest struct {
	Enabled           *bool           `json:"enabled,omitempty"`
	Timezone          *string         `json:"timezone,omitempty"`
	QuietHoursEnabled *bool           `json:"quiet_hours_enabled,omitempty"`
	QuietHoursStart   *int            `json:"quiet_hours_start,omitempty"`
	QuietHoursEnd     *int            `json:"quiet_hours_end,omitempty"`
	Categories        map[string]bool `json:"categories,omitempty"`
}

// NotificationAction describes an interactive quick action attached to a push or inbox notification.
type NotificationAction struct {
	Action    string `json:"action"`
	Title     string `json:"title"`
	ClickPath string `json:"click_path,omitempty"`
}

// NotificationInboxItem represents a durable, queryable notification stored in a user's inbox
// and optionally delivered over Web Push / FCM and live SSE.
type NotificationInboxItem struct {
	ID        string               `json:"id"`
	EventID   string               `json:"event_id"`
	TenantID  string               `json:"tenant_id"`
	UserID    string               `json:"user_id"`
	Category  string               `json:"category"`
	Priority  string               `json:"priority"`
	Title     string               `json:"title"`
	Body      string               `json:"body"`
	ClickPath string               `json:"click_path,omitempty"`
	Icon      string               `json:"icon,omitempty"`
	Badge     string               `json:"badge,omitempty"`
	Tag       string               `json:"tag,omitempty"`
	Data      map[string]string    `json:"data,omitempty"`
	Actions   []NotificationAction `json:"actions,omitempty"`
	Read      bool                 `json:"read"`
	ReadAt    *time.Time           `json:"read_at,omitempty"`
	CreatedAt time.Time            `json:"created_at"`
}

// NotificationInboxList is returned by GET /api/v1/notifications.
type NotificationInboxList struct {
	Items       []NotificationInboxItem `json:"items"`
	UnreadCount int                     `json:"unread_count"`
	Total       int                     `json:"total"`
}

// MarkNotificationsReadRequest is accepted by POST /api/v1/notifications/read.
type MarkNotificationsReadRequest struct {
	IDs     []string `json:"ids,omitempty"`
	MarkAll bool     `json:"mark_all,omitempty"`
}

// MarkNotificationsReadResponse is returned by POST /api/v1/notifications/read.
type MarkNotificationsReadResponse struct {
	Updated     int `json:"updated"`
	UnreadCount int `json:"unread_count"`
}

// PushReceiptRequest is accepted by POST /api/v1/push/receipts.
type PushReceiptRequest struct {
	EventID          string `json:"event_id"`
	DeviceID         string `json:"device_id"`
	Status           string `json:"status"` // delivered | clicked | dismissed
	TimestampEpochMs int64  `json:"timestamp_epoch_ms,omitempty"`
}

// PushReceiptRecord records a client delivery or engagement receipt.
type PushReceiptRecord struct {
	ReceiptID  string    `json:"receipt_id"`
	EventID    string    `json:"event_id"`
	TenantID   string    `json:"tenant_id"`
	UserID     string    `json:"user_id"`
	DeviceID   string    `json:"device_id"`
	Status     string    `json:"status"`
	RecordedAt time.Time `json:"recorded_at"`
}

// SendNotificationRequest is accepted by POST /api/v1/push/test and internal domain triggers.
type SendNotificationRequest struct {
	EventID   string               `json:"event_id,omitempty"`
	Category  string               `json:"category,omitempty"`
	Priority  string               `json:"priority,omitempty"`
	Title     string               `json:"title"`
	Body      string               `json:"body"`
	ClickPath string               `json:"click_path,omitempty"`
	Icon      string               `json:"icon,omitempty"`
	Badge     string               `json:"badge,omitempty"`
	Tag       string               `json:"tag,omitempty"`
	Data      map[string]string    `json:"data,omitempty"`
	Actions   []NotificationAction `json:"actions,omitempty"`
}

// PushDispatchOutcome summarizes delivery results from the push transport engine.
type PushDispatchOutcome struct {
	Sent          int        `json:"sent"`
	Pruned        int        `json:"pruned"`
	Failed        int        `json:"failed"`
	Deferred      bool       `json:"deferred"`
	DeferredUntil *time.Time `json:"deferred_until,omitempty"`
}

// PushDispatchSummary combines the persisted inbox item, SSE fan-out count, and push delivery outcome.
type PushDispatchSummary struct {
	InboxItem         NotificationInboxItem `json:"inbox_item"`
	UnreadCount       int                   `json:"unread_count"`
	StreamSubscribers int                   `json:"stream_subscribers"`
	Delivery          PushDispatchOutcome   `json:"delivery"`
}

// PushInboxStore persists registered push devices, notification preferences, durable inbox items,
// and client delivery receipts.
type PushInboxStore interface {
	UpsertDevice(ctx context.Context, tenantID, userID string, req RegisterPushDeviceRequest) (PushDeviceRecord, error)
	RevokeDevice(ctx context.Context, tenantID, userID, deviceID string) error
	ListActiveDevices(ctx context.Context, tenantID, userID string) ([]PushDeviceRecord, error)
	GetPreferences(ctx context.Context, tenantID, userID string) (PushPreferences, error)
	UpdatePreferences(ctx context.Context, tenantID, userID string, req UpdatePushPreferencesRequest) (PushPreferences, error)
	AppendInboxItem(ctx context.Context, item NotificationInboxItem) (NotificationInboxItem, int, error)
	ListInbox(ctx context.Context, tenantID, userID string, unreadOnly bool, limit int) (NotificationInboxList, error)
	ListInboxAfterEventID(ctx context.Context, tenantID, userID, lastEventID string) ([]NotificationInboxItem, error)
	MarkRead(ctx context.Context, tenantID, userID string, ids []string, markAll bool) (MarkNotificationsReadResponse, error)
	RecordReceipt(ctx context.Context, tenantID, userID string, req PushReceiptRequest) (PushReceiptRecord, error)
}

// PushDeliveryEngine wraps go-app-kit/notifications Web Push, FCM, and APNs senders and dispatcher.
type PushDeliveryEngine interface {
	PublicVAPIDKey() string
	WebPushEnabled() bool
	FCMEnabled() bool
	APNSEnabled() bool
	DispatchToUser(ctx context.Context, tenantID, userID string, prefs PushPreferences, item NotificationInboxItem) (PushDispatchOutcome, error)
}

// NotificationBroadcaster fans out real-time inbox notifications and read-sync frames to connected SSE clients.
type NotificationBroadcaster interface {
	PublishNotification(tenantID, userID string, item NotificationInboxItem, unreadCount int) int
	PublishReadSync(tenantID, userID string, ids []string, markAll bool, unreadCount int) int
}

// PushService orchestrates multi-platform push registration, preferences, durable inbox persistence,
// live SSE broadcasting, and Web Push / FCM dispatch.
type PushService interface {
	Config() PushConfigResponse
	RegisterDevice(ctx context.Context, tenantID, userID string, req RegisterPushDeviceRequest) (PushDeviceRecord, error)
	RevokeDevice(ctx context.Context, tenantID, userID, deviceID string) error
	ListDevices(ctx context.Context, tenantID, userID string) ([]PushDeviceRecord, error)
	GetPreferences(ctx context.Context, tenantID, userID string) (PushPreferences, error)
	UpdatePreferences(ctx context.Context, tenantID, userID string, req UpdatePushPreferencesRequest) (PushPreferences, error)
	ListInbox(ctx context.Context, tenantID, userID string, unreadOnly bool, limit int) (NotificationInboxList, error)
	ListInboxSince(ctx context.Context, tenantID, userID, lastEventID string) ([]NotificationInboxItem, error)
	MarkRead(ctx context.Context, tenantID, userID string, req MarkNotificationsReadRequest) (MarkNotificationsReadResponse, error)
	RecordReceipt(ctx context.Context, tenantID, userID string, req PushReceiptRequest) (PushReceiptRecord, error)
	SendNotification(ctx context.Context, tenantID, userID string, req SendNotificationRequest) (PushDispatchSummary, error)
}
