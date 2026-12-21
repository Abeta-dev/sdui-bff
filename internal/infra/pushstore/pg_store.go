package pushstore

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/abeta-dev/go-app-kit/consent"
	"github.com/abeta-dev/go-app-kit/notifications"
	"github.com/abeta-dev/go-app-kit/outbox"
	outboxpgstore "github.com/abeta-dev/go-app-kit/outbox/pgstore"
	"github.com/abeta-dev/go-libs/fieldcrypto"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed migrations/001_push_notifications.sql
var pushMigrationsSQL string

// OutboxEventTypePushDispatch is the canonical transactional outbox event type for push fan-out.
const OutboxEventTypePushDispatch = "push.dispatch.requested"

// PGDB aliases go-app-kit/outbox/pgstore.DBOperator (satisfied directly by *pgxpool.Pool and pgx.Tx).
type PGDB = outboxpgstore.DBOperator

// PGOutboxStore abstracts transactional PostgreSQL outbox event insertion plus relay polling.
type PGOutboxStore interface {
	outbox.RelayStore
	Insert(ctx context.Context, db PGDB, event outbox.Event) error
}

// PGStore is a PostgreSQL (pgx/v5) implementation of domain.PushInboxStore and
// notifications.PushDeviceStore with HKDF+AES-256-GCM at-rest encryption (go-libs/fieldcrypto),
// immutable DPDP/GDPR consent receipt recording (go-app-kit/consent), and transactional outbox
// dispatch support (go-app-kit/outbox & go-app-kit/outbox/pgstore).
type PGStore struct {
	db          PGDB
	keyring     *fieldcrypto.Keyring
	outboxStore PGOutboxStore
	nowFunc     func() time.Time
}

var (
	_ domain.PushInboxStore = (*PGStore)(nil)
	_ PGOutboxStore         = (*outboxpgstore.Store)(nil)
)

// PGStoreOption customizes optional PGStore behavior.
type PGStoreOption func(*PGStore)

// WithPGOutboxStore enables transactional outbox event insertion via PGOutboxStore.
func WithPGOutboxStore(store PGOutboxStore) PGStoreOption {
	return func(s *PGStore) {
		s.outboxStore = store
	}
}

// WithPGClock overrides wall-clock time for deterministic testing.
func WithPGClock(now func() time.Time) PGStoreOption {
	return func(s *PGStore) {
		if now != nil {
			s.nowFunc = now
		}
	}
}

// NewPGStore validates db and keyring and returns a production PostgreSQL PushInboxStore.
func NewPGStore(db PGDB, keyring *fieldcrypto.Keyring, opts ...PGStoreOption) (*PGStore, error) {
	if db == nil {
		return nil, errors.New("pushstore: postgres DB operator is required")
	}
	if keyring == nil {
		return nil, errors.New("pushstore: fieldcrypto keyring is required for at-rest token encryption")
	}
	s := &PGStore{
		db:      db,
		keyring: keyring,
		nowFunc: func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s, nil
}

// MigrationSQL returns the embedded idempotent PostgreSQL DDL schema for push & inbox tables.
func MigrationSQL() string {
	return pushMigrationsSQL
}

// ApplyMigrations executes the embedded idempotent PostgreSQL DDL schema against the database.
func (s *PGStore) ApplyMigrations(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, pushMigrationsSQL); err != nil {
		return fmt.Errorf("pushstore: apply migrations: %w", err)
	}
	return nil
}

// DeviceStore returns a notifications.PushDeviceStore adapter backed by this PostgreSQL store.
func (s *PGStore) DeviceStore() notifications.PushDeviceStore {
	return &pgDeviceStoreAdapter{store: s}
}

func deviceAAD(tenantID, deviceID string) []byte {
	return []byte("push_device:" + tenantID + ":" + deviceID)
}

func (s *PGStore) encryptField(plaintext string, aad []byte) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	return s.keyring.EncryptWithAAD(plaintext, aad)
}

func (s *PGStore) decryptField(ciphertext string, aad []byte) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	return s.keyring.DecryptWithAAD(ciphertext, aad)
}

func (s *PGStore) recordConsent(ctx context.Context, tenantID, userID, deviceID, remarks string, decision consent.Decision) error {
	receipt, err := consent.NewReceipt(
		tenantID,
		userID,
		userID,
		"push_device:"+deviceID,
		decision,
		consent.WithRemarks(remarks),
		consent.WithRecordedAt(s.nowFunc()),
	)
	if err != nil {
		return fmt.Errorf("pushstore: build consent receipt: %w", err)
	}
	const q = `
INSERT INTO push_consent_receipts (id, org_id, subject_id, actor_id, resource_id, decision, remarks, recorded_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	_, err = s.db.Exec(ctx, q,
		receipt.ID,
		receipt.TenantID,
		receipt.SubjectID,
		receipt.ActorID,
		receipt.ResourceID,
		string(receipt.Decision),
		receipt.Remarks,
		receipt.RecordedAt,
	)
	if err != nil {
		return fmt.Errorf("pushstore: insert consent receipt: %w", err)
	}
	return nil
}

// UpsertDevice encrypts sensitive push keys/tokens with AAD-bound AES-256-GCM, rebinds
// (tenant_id, device_id) ownership safely on shared devices, and records a DPDP/GDPR consent receipt.
func (s *PGStore) UpsertDevice(ctx context.Context, tenantID, userID string, req domain.RegisterPushDeviceRequest) (domain.PushDeviceRecord, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushDeviceRecord{}, err
	}

	now := s.nowFunc()
	aad := deviceAAD(tenantID, req.DeviceID)

	var (
		endpointHash string
		endpointEnc  string
		p256dhEnc    string
		authEnc      string
		tokenEnc     string
		err          error
	)
	if req.Subscription != nil {
		endpointHash = s.keyring.BlindIndex(req.Subscription.Endpoint)
		if endpointEnc, err = s.encryptField(req.Subscription.Endpoint, aad); err != nil {
			return domain.PushDeviceRecord{}, fmt.Errorf("pushstore: encrypt endpoint: %w", err)
		}
		if p256dhEnc, err = s.encryptField(req.Subscription.Keys.P256DH, aad); err != nil {
			return domain.PushDeviceRecord{}, fmt.Errorf("pushstore: encrypt p256dh: %w", err)
		}
		if authEnc, err = s.encryptField(req.Subscription.Keys.Auth, aad); err != nil {
			return domain.PushDeviceRecord{}, fmt.Errorf("pushstore: encrypt auth: %w", err)
		}
	}
	if req.Token != "" {
		if tokenEnc, err = s.encryptField(req.Token, aad); err != nil {
			return domain.PushDeviceRecord{}, fmt.Errorf("pushstore: encrypt token: %w", err)
		}
	}

	const q = `
INSERT INTO push_devices (
	id, tenant_id, user_id, device_id, transport, platform,
	endpoint_hash, endpoint_encrypted, p256dh_encrypted, auth_encrypted, token_encrypted,
	locale, timezone, app_version, consent_version, failure_count, last_seen_at, revoked_at, created_at, updated_at
) VALUES (
	$1, $2, $3, $4, $5, $6,
	$7, $8, $9, $10, $11,
	$12, $13, $14, $15, 0, $16, NULL, $16, $16
)
ON CONFLICT (tenant_id, device_id) DO UPDATE SET
	user_id = EXCLUDED.user_id,
	transport = EXCLUDED.transport,
	platform = EXCLUDED.platform,
	endpoint_hash = EXCLUDED.endpoint_hash,
	endpoint_encrypted = EXCLUDED.endpoint_encrypted,
	p256dh_encrypted = EXCLUDED.p256dh_encrypted,
	auth_encrypted = EXCLUDED.auth_encrypted,
	token_encrypted = EXCLUDED.token_encrypted,
	locale = EXCLUDED.locale,
	timezone = EXCLUDED.timezone,
	app_version = EXCLUDED.app_version,
	consent_version = EXCLUDED.consent_version,
	failure_count = 0,
	last_seen_at = EXCLUDED.last_seen_at,
	revoked_at = NULL,
	updated_at = EXCLUDED.updated_at
RETURNING created_at, updated_at, last_seen_at`

	var createdAt, updatedAt, lastSeenAt time.Time
	err = s.db.QueryRow(ctx, q,
		uuid.New(),
		tenantID,
		userID,
		req.DeviceID,
		req.Transport,
		req.Platform,
		endpointHash,
		endpointEnc,
		p256dhEnc,
		authEnc,
		tokenEnc,
		req.Locale,
		req.Timezone,
		req.AppVersion,
		req.ConsentVersion,
		now,
	).Scan(&createdAt, &updatedAt, &lastSeenAt)
	if err != nil {
		return domain.PushDeviceRecord{}, fmt.Errorf("pushstore: upsert device: %w", err)
	}

	remarks := "transport=" + req.Transport
	if req.ConsentVersion != "" {
		remarks += ";consent_version=" + req.ConsentVersion
	}
	if err := s.recordConsent(ctx, tenantID, userID, req.DeviceID, remarks, consent.DecisionConsented); err != nil {
		return domain.PushDeviceRecord{}, err
	}

	return domain.PushDeviceRecord{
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
		UpdatedAt:  updatedAt,
		LastSeenAt: lastSeenAt,
	}, nil
}

// RevokeDevice marks the device revoked if owned by (tenantID, userID) and records a revocation consent receipt.
func (s *PGStore) RevokeDevice(ctx context.Context, tenantID, userID, deviceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	now := s.nowFunc()
	const q = `
UPDATE push_devices
SET revoked_at = $4, updated_at = $4
WHERE tenant_id = $1 AND user_id = $2 AND device_id = $3 AND revoked_at IS NULL`
	tag, err := s.db.Exec(ctx, q, tenantID, userID, deviceID, now)
	if err != nil {
		return fmt.Errorf("pushstore: revoke device: %w", err)
	}
	if tag.RowsAffected() > 0 {
		if err := s.recordConsent(ctx, tenantID, userID, deviceID, "device_revoked", consent.DecisionDeclined); err != nil {
			return err
		}
	}
	return nil
}

// ListActiveDevices returns sanitized active device metadata for (tenantID, userID).
func (s *PGStore) ListActiveDevices(ctx context.Context, tenantID, userID string) ([]domain.PushDeviceRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const q = `
SELECT device_id, tenant_id, user_id, platform, transport, locale, timezone, app_version, created_at, updated_at, last_seen_at
FROM push_devices
WHERE tenant_id = $1 AND user_id = $2 AND revoked_at IS NULL
ORDER BY device_id ASC`
	rows, err := s.db.Query(ctx, q, tenantID, userID)
	if err != nil {
		return nil, fmt.Errorf("pushstore: list active devices: %w", err)
	}
	defer rows.Close()

	out := make([]domain.PushDeviceRecord, 0)
	for rows.Next() {
		var rec domain.PushDeviceRecord
		if err := rows.Scan(
			&rec.DeviceID, &rec.TenantID, &rec.UserID, &rec.Platform, &rec.Transport,
			&rec.Locale, &rec.Timezone, &rec.AppVersion, &rec.CreatedAt, &rec.UpdatedAt, &rec.LastSeenAt,
		); err != nil {
			return nil, fmt.Errorf("pushstore: scan device: %w", err)
		}
		rec.Active = true
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pushstore: iterate devices: %w", err)
	}
	return out, nil
}

func (s *PGStore) listActiveNotificationDevices(ctx context.Context, tenantID, userID string) ([]notifications.PushDevice, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const q = `
SELECT id::text, tenant_id, user_id, device_id, transport, platform,
       endpoint_encrypted, p256dh_encrypted, auth_encrypted, token_encrypted,
       locale, timezone, app_version, failure_count, last_seen_at, created_at, updated_at
FROM push_devices
WHERE tenant_id = $1 AND user_id = $2 AND revoked_at IS NULL
ORDER BY device_id ASC`
	rows, err := s.db.Query(ctx, q, tenantID, userID)
	if err != nil {
		return nil, fmt.Errorf("pushstore: list active notification devices: %w", err)
	}
	defer rows.Close()

	out := make([]notifications.PushDevice, 0)
	for rows.Next() {
		var (
			dev         notifications.PushDevice
			transport   string
			platform    string
			endpointEnc string
			p256dhEnc   string
			authEnc     string
			tokenEnc    string
		)
		if err := rows.Scan(
			&dev.ID, &dev.TenantID, &dev.UserID, &dev.DeviceID, &transport, &platform,
			&endpointEnc, &p256dhEnc, &authEnc, &tokenEnc,
			&dev.Locale, &dev.Timezone, &dev.AppVersion, &dev.FailureCount,
			&dev.LastSeenAt, &dev.CreatedAt, &dev.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("pushstore: scan notification device: %w", err)
		}
		dev.Transport = notifications.PushTransport(transport)
		dev.Platform = notifications.PushPlatform(platform)

		aad := deviceAAD(dev.TenantID, dev.DeviceID)
		if endpointEnc != "" {
			ep, err := s.decryptField(endpointEnc, aad)
			if err != nil {
				return nil, fmt.Errorf("pushstore: decrypt endpoint for %s: %w", dev.DeviceID, err)
			}
			p256dh, err := s.decryptField(p256dhEnc, aad)
			if err != nil {
				return nil, fmt.Errorf("pushstore: decrypt p256dh for %s: %w", dev.DeviceID, err)
			}
			auth, err := s.decryptField(authEnc, aad)
			if err != nil {
				return nil, fmt.Errorf("pushstore: decrypt auth for %s: %w", dev.DeviceID, err)
			}
			dev.WebPush = &notifications.WebPushSubscription{
				Endpoint: ep,
				Keys: notifications.WebPushKeys{
					P256DH: p256dh,
					Auth:   auth,
				},
			}
		}
		if tokenEnc != "" {
			tok, err := s.decryptField(tokenEnc, aad)
			if err != nil {
				return nil, fmt.Errorf("pushstore: decrypt token for %s: %w", dev.DeviceID, err)
			}
			dev.Token = tok
		}
		out = append(out, dev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pushstore: iterate notification devices: %w", err)
	}
	return out, nil
}

// GetPreferences fetches stored notification preferences or returns defaults when absent.
func (s *PGStore) GetPreferences(ctx context.Context, tenantID, userID string) (domain.PushPreferences, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushPreferences{}, err
	}
	const q = `
SELECT enabled, timezone, quiet_hours_enabled, quiet_hours_start, quiet_hours_end, categories, updated_at
FROM push_preferences
WHERE tenant_id = $1 AND user_id = $2`
	var (
		prefs   domain.PushPreferences
		catJSON []byte
	)
	err := s.db.QueryRow(ctx, q, tenantID, userID).Scan(
		&prefs.Enabled,
		&prefs.Timezone,
		&prefs.QuietHoursEnabled,
		&prefs.QuietHoursStart,
		&prefs.QuietHoursEnd,
		&catJSON,
		&prefs.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultPreferences(tenantID, userID, s.nowFunc()), nil
	}
	if err != nil {
		return domain.PushPreferences{}, fmt.Errorf("pushstore: get preferences: %w", err)
	}
	prefs.TenantID = tenantID
	prefs.UserID = userID
	prefs.Categories = make(map[string]bool)
	if len(catJSON) > 0 {
		if err := json.Unmarshal(catJSON, &prefs.Categories); err != nil {
			return domain.PushPreferences{}, fmt.Errorf("pushstore: decode categories: %w", err)
		}
	}
	return prefs, nil
}

// UpdatePreferences applies a partial preference update and persists it cleanly.
func (s *PGStore) UpdatePreferences(ctx context.Context, tenantID, userID string, req domain.UpdatePushPreferencesRequest) (domain.PushPreferences, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushPreferences{}, err
	}
	prefs, err := s.GetPreferences(ctx, tenantID, userID)
	if err != nil {
		return domain.PushPreferences{}, err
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
	if prefs.Categories == nil {
		prefs.Categories = make(map[string]bool)
	}
	for k, v := range req.Categories {
		if k == "security" {
			prefs.Categories[k] = true
			continue
		}
		prefs.Categories[k] = v
	}
	prefs.UpdatedAt = s.nowFunc()

	catJSON, err := json.Marshal(prefs.Categories)
	if err != nil {
		return domain.PushPreferences{}, fmt.Errorf("pushstore: encode categories: %w", err)
	}

	const q = `
INSERT INTO push_preferences (
	tenant_id, user_id, enabled, timezone, quiet_hours_enabled, quiet_hours_start, quiet_hours_end, categories, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (tenant_id, user_id) DO UPDATE SET
	enabled = EXCLUDED.enabled,
	timezone = EXCLUDED.timezone,
	quiet_hours_enabled = EXCLUDED.quiet_hours_enabled,
	quiet_hours_start = EXCLUDED.quiet_hours_start,
	quiet_hours_end = EXCLUDED.quiet_hours_end,
	categories = EXCLUDED.categories,
	updated_at = EXCLUDED.updated_at`
	if _, err := s.db.Exec(ctx, q,
		tenantID, userID, prefs.Enabled, prefs.Timezone,
		prefs.QuietHoursEnabled, prefs.QuietHoursStart, prefs.QuietHoursEnd,
		catJSON, prefs.UpdatedAt,
	); err != nil {
		return domain.PushPreferences{}, fmt.Errorf("pushstore: upsert preferences: %w", err)
	}
	return prefs, nil
}

// AppendInboxItem persists a durable notification inbox row idempotently by (tenant_id, user_id, event_id)
// and returns the saved item along with the user's current unread count.
func (s *PGStore) AppendInboxItem(ctx context.Context, item domain.NotificationInboxItem) (domain.NotificationInboxItem, int, error) {
	if err := ctx.Err(); err != nil {
		return domain.NotificationInboxItem{}, 0, err
	}
	saved := cloneInboxItem(item)
	if saved.ID == "" {
		saved.ID = "ntf_" + uuid.NewString()
	}
	if saved.EventID == "" {
		saved.EventID = saved.ID
	}
	if saved.CreatedAt.IsZero() {
		saved.CreatedAt = s.nowFunc()
	}

	dataJSON, err := json.Marshal(saved.Data)
	if err != nil {
		return domain.NotificationInboxItem{}, 0, fmt.Errorf("pushstore: encode inbox data: %w", err)
	}
	if saved.Data == nil {
		dataJSON = []byte("{}")
	}
	actionsJSON, err := json.Marshal(saved.Actions)
	if err != nil {
		return domain.NotificationInboxItem{}, 0, fmt.Errorf("pushstore: encode inbox actions: %w", err)
	}
	if saved.Actions == nil {
		actionsJSON = []byte("[]")
	}

	const qInsert = `
INSERT INTO notification_inbox (
	id, event_id, tenant_id, user_id, category, priority, title, body,
	click_path, icon, badge, tag, data, actions, read, read_at, created_at
) VALUES (
	$1, $2, $3, $4, $5, $6, $7, $8,
	$9, $10, $11, $12, $13, $14, $15, $16, $17
)
ON CONFLICT (tenant_id, user_id, event_id) DO NOTHING`
	if _, err := s.db.Exec(ctx, qInsert,
		saved.ID, saved.EventID, saved.TenantID, saved.UserID, saved.Category, saved.Priority,
		saved.Title, saved.Body, saved.ClickPath, saved.Icon, saved.Badge, saved.Tag,
		dataJSON, actionsJSON, saved.Read, saved.ReadAt, saved.CreatedAt,
	); err != nil {
		return domain.NotificationInboxItem{}, 0, fmt.Errorf("pushstore: insert inbox item: %w", err)
	}

	var unreadCount int
	if err := s.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM notification_inbox WHERE tenant_id = $1 AND user_id = $2 AND read = FALSE`,
		saved.TenantID, saved.UserID,
	).Scan(&unreadCount); err != nil {
		return domain.NotificationInboxItem{}, 0, fmt.Errorf("pushstore: count unread: %w", err)
	}
	return saved, unreadCount, nil
}

// ListInbox returns newest-first durable notification inbox items plus unread/total counters.
func (s *PGStore) ListInbox(ctx context.Context, tenantID, userID string, unreadOnly bool, limit int) (domain.NotificationInboxList, error) {
	if err := ctx.Err(); err != nil {
		return domain.NotificationInboxList{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > DefaultMaxInboxPerUser {
		limit = DefaultMaxInboxPerUser
	}

	var unreadCount, totalCount int
	if err := s.db.QueryRow(ctx,
		`SELECT COUNT(*) FILTER (WHERE read = FALSE), COUNT(*) FROM notification_inbox WHERE tenant_id = $1 AND user_id = $2`,
		tenantID, userID,
	).Scan(&unreadCount, &totalCount); err != nil {
		return domain.NotificationInboxList{}, fmt.Errorf("pushstore: inbox counts: %w", err)
	}

	q := `
SELECT id, event_id, tenant_id, user_id, category, priority, title, body,
       click_path, icon, badge, tag, data, actions, read, read_at, created_at
FROM notification_inbox
WHERE tenant_id = $1 AND user_id = $2`
	if unreadOnly {
		q += ` AND read = FALSE`
	}
	q += ` ORDER BY created_at DESC LIMIT $3`

	rows, err := s.db.Query(ctx, q, tenantID, userID, limit)
	if err != nil {
		return domain.NotificationInboxList{}, fmt.Errorf("pushstore: list inbox: %w", err)
	}
	defer rows.Close()

	items, err := scanInboxRows(rows)
	if err != nil {
		return domain.NotificationInboxList{}, err
	}
	return domain.NotificationInboxList{
		Items:       items,
		UnreadCount: unreadCount,
		Total:       totalCount,
	}, nil
}

// ListInboxAfterEventID returns chronological catch-up items created after lastEventID for SSE replay.
func (s *PGStore) ListInboxAfterEventID(ctx context.Context, tenantID, userID, lastEventID string) ([]domain.NotificationInboxItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(lastEventID) == "" {
		return nil, nil
	}
	const q = `
SELECT id, event_id, tenant_id, user_id, category, priority, title, body,
       click_path, icon, badge, tag, data, actions, read, read_at, created_at
FROM notification_inbox
WHERE tenant_id = $1 AND user_id = $2
  AND created_at > (
      SELECT created_at FROM notification_inbox
      WHERE tenant_id = $1 AND user_id = $2 AND (event_id = $3 OR id = $3)
      LIMIT 1
  )
ORDER BY created_at ASC
LIMIT $4`
	rows, err := s.db.Query(ctx, q, tenantID, userID, lastEventID, DefaultMaxInboxPerUser)
	if err != nil {
		return nil, fmt.Errorf("pushstore: replay inbox: %w", err)
	}
	defer rows.Close()
	return scanInboxRows(rows)
}

func scanInboxRows(rows pgx.Rows) ([]domain.NotificationInboxItem, error) {
	items := make([]domain.NotificationInboxItem, 0)
	for rows.Next() {
		var (
			it          domain.NotificationInboxItem
			dataJSON    []byte
			actionsJSON []byte
		)
		if err := rows.Scan(
			&it.ID, &it.EventID, &it.TenantID, &it.UserID, &it.Category, &it.Priority,
			&it.Title, &it.Body, &it.ClickPath, &it.Icon, &it.Badge, &it.Tag,
			&dataJSON, &actionsJSON, &it.Read, &it.ReadAt, &it.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("pushstore: scan inbox item: %w", err)
		}
		if len(dataJSON) > 0 && string(dataJSON) != "{}" {
			_ = json.Unmarshal(dataJSON, &it.Data)
		}
		if len(actionsJSON) > 0 && string(actionsJSON) != "[]" {
			_ = json.Unmarshal(actionsJSON, &it.Actions)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pushstore: iterate inbox: %w", err)
	}
	return items, nil
}

// MarkRead marks specific notification IDs or all unread items as read and returns the updated unread count.
func (s *PGStore) MarkRead(ctx context.Context, tenantID, userID string, ids []string, markAll bool) (domain.MarkNotificationsReadResponse, error) {
	if err := ctx.Err(); err != nil {
		return domain.MarkNotificationsReadResponse{}, err
	}
	now := s.nowFunc()
	var updated int
	if markAll {
		tag, err := s.db.Exec(ctx,
			`UPDATE notification_inbox SET read = TRUE, read_at = $3 WHERE tenant_id = $1 AND user_id = $2 AND read = FALSE`,
			tenantID, userID, now,
		)
		if err != nil {
			return domain.MarkNotificationsReadResponse{}, fmt.Errorf("pushstore: mark all read: %w", err)
		}
		updated = int(tag.RowsAffected())
	} else if len(ids) > 0 {
		tag, err := s.db.Exec(ctx,
			`UPDATE notification_inbox SET read = TRUE, read_at = $4 WHERE tenant_id = $1 AND user_id = $2 AND read = FALSE AND (id = ANY($3) OR event_id = ANY($3))`,
			tenantID, userID, ids, now,
		)
		if err != nil {
			return domain.MarkNotificationsReadResponse{}, fmt.Errorf("pushstore: mark ids read: %w", err)
		}
		updated = int(tag.RowsAffected())
	}

	var unreadCount int
	if err := s.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM notification_inbox WHERE tenant_id = $1 AND user_id = $2 AND read = FALSE`,
		tenantID, userID,
	).Scan(&unreadCount); err != nil {
		return domain.MarkNotificationsReadResponse{}, fmt.Errorf("pushstore: count unread after read: %w", err)
	}
	return domain.MarkNotificationsReadResponse{
		Updated:     updated,
		UnreadCount: unreadCount,
	}, nil
}

// RecordReceipt persists a delivery/click/dismissal engagement receipt.
func (s *PGStore) RecordReceipt(ctx context.Context, tenantID, userID string, req domain.PushReceiptRequest) (domain.PushReceiptRecord, error) {
	if err := ctx.Err(); err != nil {
		return domain.PushReceiptRecord{}, err
	}
	rec := domain.PushReceiptRecord{
		ReceiptID:  "rcpt_" + uuid.NewString(),
		EventID:    req.EventID,
		TenantID:   tenantID,
		UserID:     userID,
		DeviceID:   req.DeviceID,
		Status:     req.Status,
		RecordedAt: s.nowFunc(),
	}
	const q = `
INSERT INTO push_receipts (receipt_id, event_id, tenant_id, user_id, device_id, status, recorded_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`
	if _, err := s.db.Exec(ctx, q,
		rec.ReceiptID, rec.EventID, rec.TenantID, rec.UserID, rec.DeviceID, rec.Status, rec.RecordedAt,
	); err != nil {
		return domain.PushReceiptRecord{}, fmt.Errorf("pushstore: insert receipt: %w", err)
	}
	return rec, nil
}

// OutboxDispatchPayload is the JSON envelope persisted to outbox_events for async multi-replica push dispatch.
type OutboxDispatchPayload struct {
	TenantID string                       `json:"tenant_id"`
	UserID   string                       `json:"user_id"`
	Item     domain.NotificationInboxItem `json:"item"`
}

// EnqueueOutboxDispatch inserts a transactional outbox event into outbox_events via go-app-kit/outbox.
func (s *PGStore) EnqueueOutboxDispatch(ctx context.Context, tx PGDB, tenantID, userID string, item domain.NotificationInboxItem) error {
	if s.outboxStore == nil {
		return errors.New("pushstore: outbox store is not configured")
	}
	op := tx
	if op == nil {
		op = s.db
	}
	evt, err := outbox.NewEvent("push_notification", item.ID, OutboxEventTypePushDispatch, OutboxDispatchPayload{
		TenantID: tenantID,
		UserID:   userID,
		Item:     item,
	})
	if err != nil {
		return fmt.Errorf("pushstore: build outbox event: %w", err)
	}
	return s.outboxStore.Insert(ctx, op, *evt)
}

// NewPGOutboxRelay wires a go-app-kit/outbox.Relay worker that drains OutboxEventTypePushDispatch
// events and dispatches them via DeliveryEngine respecting each user's live PushPreferences.
func NewPGOutboxRelay(
	outboxStore outbox.RelayStore,
	inboxStore domain.PushInboxStore,
	engine domain.PushDeliveryEngine,
	cfg outbox.RelayConfig,
) (*outbox.Relay, error) {
	if inboxStore == nil || engine == nil {
		return nil, errors.New("pushstore: inbox store and delivery engine are required for outbox relay")
	}
	publisher := outbox.PublisherFunc(func(ctx context.Context, evt outbox.Event) error {
		if evt.EventType != OutboxEventTypePushDispatch {
			return nil
		}
		var envelope OutboxDispatchPayload
		if err := evt.UnmarshalPayload(&envelope); err != nil {
			return outbox.MarkNonRetryable(fmt.Errorf("invalid push outbox payload: %w", err))
		}
		prefs, err := inboxStore.GetPreferences(ctx, envelope.TenantID, envelope.UserID)
		if err != nil {
			return err
		}
		_, err = engine.DispatchToUser(ctx, envelope.TenantID, envelope.UserID, prefs, envelope.Item)
		return err
	})
	cfg.RelayStore = outboxStore
	cfg.Publisher = publisher
	return outbox.NewRelay(cfg)
}

type pgDeviceStoreAdapter struct {
	store *PGStore
}

func (a *pgDeviceStoreAdapter) UpsertDevice(ctx context.Context, device notifications.PushDevice) (notifications.PushDevice, error) {
	req := domain.RegisterPushDeviceRequest{
		DeviceID:   device.DeviceID,
		Platform:   string(device.Platform),
		Transport:  string(device.Transport),
		Token:      device.Token,
		Locale:     device.Locale,
		Timezone:   device.Timezone,
		AppVersion: device.AppVersion,
	}
	if device.WebPush != nil {
		req.Subscription = &domain.WebPushSubscription{
			Endpoint:       device.WebPush.Endpoint,
			ExpirationTime: device.WebPush.ExpirationTime,
			Keys: domain.WebPushKeys{
				P256DH: device.WebPush.Keys.P256DH,
				Auth:   device.WebPush.Keys.Auth,
			},
		}
	}
	rec, err := a.store.UpsertDevice(ctx, device.TenantID, device.UserID, req)
	if err != nil {
		return notifications.PushDevice{}, err
	}
	device.CreatedAt = rec.CreatedAt
	device.UpdatedAt = rec.UpdatedAt
	device.LastSeenAt = rec.LastSeenAt
	return device, nil
}

func (a *pgDeviceStoreAdapter) RevokeDevice(ctx context.Context, tenantID, userID, deviceID string) error {
	return a.store.RevokeDevice(ctx, tenantID, userID, deviceID)
}

func (a *pgDeviceStoreAdapter) ListActiveDevices(ctx context.Context, tenantID, userID string) ([]notifications.PushDevice, error) {
	return a.store.listActiveNotificationDevices(ctx, tenantID, userID)
}
