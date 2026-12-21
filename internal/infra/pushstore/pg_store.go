package pushstore

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/abeta-dev/go-app-kit/consent"
	"github.com/abeta-dev/go-app-kit/notifications"
	"github.com/abeta-dev/go-app-kit/outbox"
	outboxpgstore "github.com/abeta-dev/go-app-kit/outbox/pgstore"
	"github.com/abeta-dev/go-libs/fieldcrypto"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/google/uuid"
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

type encryptedDeviceCredentials struct {
	endpointHash string
	endpointEnc  string
	p256dhEnc    string
	authEnc      string
	tokenEnc     string
}

func (s *PGStore) encryptDeviceCredentials(aad []byte, req domain.RegisterPushDeviceRequest) (encryptedDeviceCredentials, error) {
	var (
		creds encryptedDeviceCredentials
		err   error
	)
	if req.Subscription != nil {
		creds.endpointHash = s.keyring.BlindIndex(req.Subscription.Endpoint)
		if creds.endpointEnc, err = s.encryptField(req.Subscription.Endpoint, aad); err != nil {
			return encryptedDeviceCredentials{}, fmt.Errorf("pushstore: encrypt endpoint: %w", err)
		}
		if creds.p256dhEnc, err = s.encryptField(req.Subscription.Keys.P256DH, aad); err != nil {
			return encryptedDeviceCredentials{}, fmt.Errorf("pushstore: encrypt p256dh: %w", err)
		}
		if creds.authEnc, err = s.encryptField(req.Subscription.Keys.Auth, aad); err != nil {
			return encryptedDeviceCredentials{}, fmt.Errorf("pushstore: encrypt auth: %w", err)
		}
	}
	if req.Token != "" {
		if creds.tokenEnc, err = s.encryptField(req.Token, aad); err != nil {
			return encryptedDeviceCredentials{}, fmt.Errorf("pushstore: encrypt token: %w", err)
		}
	}
	return creds, nil
}

func (s *PGStore) decryptDeviceCredentials(dev *notifications.PushDevice, endpointEnc, p256dhEnc, authEnc, tokenEnc string) error {
	aad := deviceAAD(dev.TenantID, dev.DeviceID)
	if endpointEnc != "" {
		ep, err := s.decryptField(endpointEnc, aad)
		if err != nil {
			return fmt.Errorf("pushstore: decrypt endpoint for %s: %w", dev.DeviceID, err)
		}
		p256dh, err := s.decryptField(p256dhEnc, aad)
		if err != nil {
			return fmt.Errorf("pushstore: decrypt p256dh for %s: %w", dev.DeviceID, err)
		}
		auth, err := s.decryptField(authEnc, aad)
		if err != nil {
			return fmt.Errorf("pushstore: decrypt auth for %s: %w", dev.DeviceID, err)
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
			return fmt.Errorf("pushstore: decrypt token for %s: %w", dev.DeviceID, err)
		}
		dev.Token = tok
	}
	return nil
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
	creds, err := s.encryptDeviceCredentials(deviceAAD(tenantID, req.DeviceID), req)
	if err != nil {
		return domain.PushDeviceRecord{}, err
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
		uuid.New(), tenantID, userID, req.DeviceID, req.Transport, req.Platform,
		creds.endpointHash, creds.endpointEnc, creds.p256dhEnc, creds.authEnc, creds.tokenEnc,
		req.Locale, req.Timezone, req.AppVersion, req.ConsentVersion, now,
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
		DeviceID: req.DeviceID, TenantID: tenantID, UserID: userID,
		Platform: req.Platform, Transport: req.Transport, Locale: req.Locale,
		Timezone: req.Timezone, AppVersion: req.AppVersion, Active: true,
		CreatedAt: createdAt, UpdatedAt: updatedAt, LastSeenAt: lastSeenAt,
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
			dev                                       notifications.PushDevice
			transport, platform                       string
			endpointEnc, p256dhEnc, authEnc, tokenEnc string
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
		if err := s.decryptDeviceCredentials(&dev, endpointEnc, p256dhEnc, authEnc, tokenEnc); err != nil {
			return nil, err
		}
		out = append(out, dev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pushstore: iterate notification devices: %w", err)
	}
	return out, nil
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
