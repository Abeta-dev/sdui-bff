package pushstore

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/abeta-dev/go-app-kit/notifications"
	"github.com/abeta-dev/go-app-kit/outbox"
	"github.com/abeta-dev/go-libs/fieldcrypto"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeRow struct {
	vals []any
	err  error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i := range dest {
		reflect.ValueOf(dest[i]).Elem().Set(reflect.ValueOf(r.vals[i]))
	}
	return nil
}

type fakeRows struct {
	pgx.Rows
	rows [][]any
	idx  int
	err  error
}

func (r *fakeRows) Close()                                       {}
func (r *fakeRows) Err() error                                   { return r.err }
func (r *fakeRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *fakeRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *fakeRows) Next() bool {
	if r.idx >= len(r.rows) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeRows) Scan(dest ...any) error {
	row := r.rows[r.idx-1]
	for i := range dest {
		reflect.ValueOf(dest[i]).Elem().Set(reflect.ValueOf(row[i]))
	}
	return nil
}
func (r *fakeRows) Values() ([]any, error) { return nil, nil }
func (r *fakeRows) RawValues() [][]byte    { return nil }
func (r *fakeRows) Conn() *pgx.Conn        { return nil }

type recordedCall struct {
	sql  string
	args []any
}

type mockPGDB struct {
	execCalls     []recordedCall
	queryCalls    []recordedCall
	queryRowCalls []recordedCall

	execFn     func(sql string, args ...any) (pgconn.CommandTag, error)
	queryFn    func(sql string, args ...any) (pgx.Rows, error)
	queryRowFn func(sql string, args ...any) pgx.Row
}

func (m *mockPGDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	m.execCalls = append(m.execCalls, recordedCall{sql: sql, args: args})
	if m.execFn != nil {
		return m.execFn(sql, args...)
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (m *mockPGDB) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	m.queryCalls = append(m.queryCalls, recordedCall{sql: sql, args: args})
	if m.queryFn != nil {
		return m.queryFn(sql, args...)
	}
	return &fakeRows{}, nil
}

func (m *mockPGDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	m.queryRowCalls = append(m.queryRowCalls, recordedCall{sql: sql, args: args})
	if m.queryRowFn != nil {
		return m.queryRowFn(sql, args...)
	}
	return fakeRow{err: pgx.ErrNoRows}
}

type mockOutboxStore struct {
	inserted  []outbox.Event
	pending   []outbox.Event
	published []uuid.UUID
}

func (s *mockOutboxStore) Insert(_ context.Context, _ outbox.DBOperator, event outbox.Event) error {
	s.inserted = append(s.inserted, event)
	return nil
}
func (s *mockOutboxStore) FetchPendingBatch(_ context.Context, _ int) ([]outbox.Event, error) {
	out := s.pending
	s.pending = nil
	return out, nil
}
func (s *mockOutboxStore) MarkPublished(_ context.Context, id uuid.UUID, _ ...uuid.UUID) error {
	s.published = append(s.published, id)
	return nil
}
func (s *mockOutboxStore) MarkFailed(_ context.Context, _ uuid.UUID, _ string, _ time.Time, _ bool, _ ...uuid.UUID) error {
	return nil
}

func TestPGStore_EncryptionConsentMigrationsAndCRUD(t *testing.T) {
	t.Parallel()

	keyring, err := fieldcrypto.NewKeyring(
		[]byte(strings.Repeat("k", 32)),
		fieldcrypto.WithInfo("sdui-bff:push"),
	)
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}

	if _, err := NewPGStore(nil, keyring); err == nil {
		t.Fatalf("expected error for nil DB")
	}
	if _, err := NewPGStore(&mockPGDB{}, nil); err == nil {
		t.Fatalf("expected error for nil keyring")
	}
	if !strings.Contains(MigrationSQL(), "CREATE TABLE IF NOT EXISTS push_devices") ||
		!strings.Contains(MigrationSQL(), "CREATE TABLE IF NOT EXISTS outbox_events") {
		t.Fatalf("MigrationSQL missing expected tables")
	}

	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	var (
		capturedEndpointEnc string
		capturedP256Enc     string
		capturedAuthEnc     string
		capturedTokenEnc    string
		capturedHash        string
		consentDecisions    []string
	)

	db := &mockPGDB{
		execFn: func(sql string, args ...any) (pgconn.CommandTag, error) {
			if strings.Contains(sql, "INSERT INTO push_consent_receipts") {
				consentDecisions = append(consentDecisions, args[5].(string))
			}
			return pgconn.NewCommandTag("UPDATE 1"), nil
		},
		queryRowFn: func(sql string, args ...any) pgx.Row {
			switch {
			case strings.Contains(sql, "INSERT INTO push_devices"):
				capturedHash = args[6].(string)
				capturedEndpointEnc = args[7].(string)
				capturedP256Enc = args[8].(string)
				capturedAuthEnc = args[9].(string)
				capturedTokenEnc = args[10].(string)
				return fakeRow{vals: []any{now, now, now}}
			case strings.Contains(sql, "FROM push_preferences"):
				return fakeRow{err: pgx.ErrNoRows}
			case strings.Contains(sql, "FILTER (WHERE read = FALSE)"):
				return fakeRow{vals: []any{1, 1}}
			case strings.Contains(sql, "SELECT COUNT(*) FROM notification_inbox"):
				return fakeRow{vals: []any{1}}
			default:
				return fakeRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(sql string, _ ...any) (pgx.Rows, error) {
			switch {
			case strings.Contains(sql, "endpoint_encrypted"):
				return &fakeRows{rows: [][]any{{
					uuid.NewString(), "t1", "u1", "dev-web-1",
					domain.PushTransportWebVAPID, domain.PushPlatformWebDesktop,
					capturedEndpointEnc, capturedP256Enc, capturedAuthEnc, capturedTokenEnc,
					"en-IN", "Asia/Kolkata", "0.7.0", 0, now, now, now,
				}}}, nil
			case strings.Contains(sql, "FROM push_devices"):
				return &fakeRows{rows: [][]any{{
					"dev-web-1", "t1", "u1", domain.PushPlatformWebDesktop, domain.PushTransportWebVAPID,
					"en-IN", "Asia/Kolkata", "0.7.0", now, now, now,
				}}}, nil
			case strings.Contains(sql, "FROM notification_inbox"):
				var nilTime *time.Time
				return &fakeRows{rows: [][]any{{
					"ntf_1", "evt_1", "t1", "u1", "orders", "HIGH", "Order Shipped", "Arriving today",
					"/orders/42", "", "", "ord-42", []byte(`{"orderId":"42"}`), []byte(`[]`), false, nilTime, now,
				}}}, nil
			default:
				return &fakeRows{}, nil
			}
		},
	}

	obStore := &mockOutboxStore{}
	store, err := NewPGStore(db, keyring, WithPGClock(func() time.Time { return now }), WithPGOutboxStore(obStore))
	if err != nil {
		t.Fatalf("NewPGStore: %v", err)
	}

	ctx := context.Background()
	if err := store.ApplyMigrations(ctx); err != nil {
		t.Fatalf("ApplyMigrations: %v", err)
	}

	const rawEndpoint = "https://fcm.googleapis.com/fcm/send/test-sub-one"
	const rawP256 = "test-p256-pub-one"
	const rawAuth = "test-auth-one"
	rec, err := store.UpsertDevice(ctx, "t1", "u1", domain.RegisterPushDeviceRequest{
		DeviceID:       "dev-web-1",
		Platform:       domain.PushPlatformWebDesktop,
		Transport:      domain.PushTransportWebVAPID,
		ConsentVersion: "v2026-12",
		Subscription: &domain.WebPushSubscription{
			Endpoint: rawEndpoint,
			Keys:     domain.WebPushKeys{P256DH: rawP256, Auth: rawAuth},
		},
	})
	if err != nil {
		t.Fatalf("UpsertDevice: %v", err)
	}
	if !rec.Active || rec.DeviceID != "dev-web-1" {
		t.Fatalf("unexpected device record: %+v", rec)
	}
	// Verify plaintext endpoint/keys NEVER hit SQL arguments unencrypted!
	if strings.Contains(capturedEndpointEnc, rawEndpoint) || !keyring.IsEncrypted(capturedEndpointEnc) {
		t.Fatalf("endpoint was not encrypted at rest: %q", capturedEndpointEnc)
	}
	if strings.Contains(capturedP256Enc, rawP256) || strings.Contains(capturedAuthEnc, rawAuth) {
		t.Fatalf("webpush keys were not encrypted at rest")
	}
	if !keyring.VerifyBlindIndex(rawEndpoint, capturedHash) {
		t.Fatalf("endpoint blind index mismatch")
	}
	// Cross-tenant AAD tamper defense: decrypting with wrong tenant/device AAD MUST fail!
	if _, err := keyring.DecryptWithAAD(capturedEndpointEnc, deviceAAD("other-tenant", "dev-web-1")); err == nil {
		t.Fatalf("expected AAD mismatch failure when decrypting under another tenant")
	}

	// DeviceStore adapter decrypts back transparently for notifications.PushDispatcher.
	notifDevices, err := store.DeviceStore().ListActiveDevices(ctx, "t1", "u1")
	if err != nil || len(notifDevices) != 1 || notifDevices[0].WebPush == nil ||
		notifDevices[0].WebPush.Endpoint != rawEndpoint || notifDevices[0].WebPush.Keys.P256DH != rawP256 {
		t.Fatalf("decrypted notification devices mismatch: err=%v devs=%+v", err, notifDevices)
	}

	sanitized, err := store.ListActiveDevices(ctx, "t1", "u1")
	if err != nil || len(sanitized) != 1 {
		t.Fatalf("ListActiveDevices: err=%v len=%d", err, len(sanitized))
	}

	// RevokeDevice records DPDP/GDPR DECLINED consent receipt.
	if err := store.RevokeDevice(ctx, "t1", "u1", "dev-web-1"); err != nil {
		t.Fatalf("RevokeDevice: %v", err)
	}
	if len(consentDecisions) != 2 || consentDecisions[0] != "CONSENTED" || consentDecisions[1] != "DECLINED" {
		t.Fatalf("expected CONSENTED + DECLINED receipts, got %v", consentDecisions)
	}

	// Preferences default + update (security stays forced true).
	enabled := true
	prefs, err := store.UpdatePreferences(ctx, "t1", "u1", domain.UpdatePushPreferencesRequest{
		Enabled:    &enabled,
		Categories: map[string]bool{"security": false, "promotions": true},
	})
	if err != nil || !prefs.Categories["security"] || !prefs.Categories["promotions"] {
		t.Fatalf("UpdatePreferences mismatch: err=%v prefs=%+v", err, prefs)
	}

	// Inbox append, list, replay, mark read & receipts.
	saved, unread, err := store.AppendInboxItem(ctx, domain.NotificationInboxItem{
		TenantID: "t1", UserID: "u1", Category: "orders", Priority: "HIGH", Title: "Shipped", Body: "Today",
	})
	if err != nil || unread != 1 || saved.ID == "" {
		t.Fatalf("AppendInboxItem: err=%v unread=%d saved=%+v", err, unread, saved)
	}
	list, err := store.ListInbox(ctx, "t1", "u1", true, 20)
	if err != nil || len(list.Items) != 1 || list.UnreadCount != 1 {
		t.Fatalf("ListInbox: err=%v list=%+v", err, list)
	}
	replayed, err := store.ListInboxAfterEventID(ctx, "t1", "u1", "evt_0")
	if err != nil || len(replayed) != 1 {
		t.Fatalf("ListInboxAfterEventID: err=%v len=%d", err, len(replayed))
	}
	readResp, err := store.MarkRead(ctx, "t1", "u1", []string{saved.ID}, false)
	if err != nil || readResp.Updated != 1 {
		t.Fatalf("MarkRead: err=%v resp=%+v", err, readResp)
	}
	rcpt, err := store.RecordReceipt(ctx, "t1", "u1", domain.PushReceiptRequest{
		EventID: saved.EventID, DeviceID: "dev-web-1", Status: "clicked",
	})
	if err != nil || rcpt.ReceiptID == "" {
		t.Fatalf("RecordReceipt: err=%v rcpt=%+v", err, rcpt)
	}

	// Outbox enqueue + Relay dispatch roundtrip!
	if err := store.EnqueueOutboxDispatch(ctx, nil, "t1", "u1", saved); err != nil {
		t.Fatalf("EnqueueOutboxDispatch: %v", err)
	}
	if len(obStore.inserted) != 1 || obStore.inserted[0].EventType != OutboxEventTypePushDispatch {
		t.Fatalf("expected 1 outbox event, got %+v", obStore.inserted)
	}
	obStore.pending = append([]outbox.Event(nil), obStore.inserted...)

	dispatched := 0
	mockEngine := &stubDeliveryEngine{
		dispatchFn: func(_ context.Context, tenantID, userID string, _ domain.PushPreferences, item domain.NotificationInboxItem) (domain.PushDispatchOutcome, error) {
			if tenantID != "t1" || userID != "u1" || item.ID != saved.ID {
				return domain.PushDispatchOutcome{}, errors.New("unexpected dispatch args")
			}
			dispatched++
			return domain.PushDispatchOutcome{Sent: 1}, nil
		},
	}
	relay, err := NewPGOutboxRelay(obStore, store, mockEngine, outbox.RelayConfig{BatchSize: 10})
	if err != nil {
		t.Fatalf("NewPGOutboxRelay: %v", err)
	}
	processed, err := relay.ProcessBatch(ctx)
	if err != nil || processed != 1 || dispatched != 1 || len(obStore.published) != 1 {
		t.Fatalf("outbox relay failed: processed=%d dispatched=%d published=%d err=%v", processed, dispatched, len(obStore.published), err)
	}
}

type stubDeliveryEngine struct {
	dispatchFn func(ctx context.Context, tenantID, userID string, prefs domain.PushPreferences, item domain.NotificationInboxItem) (domain.PushDispatchOutcome, error)
}

func (s *stubDeliveryEngine) PublicVAPIDKey() string { return "pub" }
func (s *stubDeliveryEngine) WebPushEnabled() bool   { return true }
func (s *stubDeliveryEngine) FCMEnabled() bool       { return false }
func (s *stubDeliveryEngine) APNSEnabled() bool      { return true }
func (s *stubDeliveryEngine) DispatchToUser(ctx context.Context, tenantID, userID string, prefs domain.PushPreferences, item domain.NotificationInboxItem) (domain.PushDispatchOutcome, error) {
	return s.dispatchFn(ctx, tenantID, userID, prefs, item)
}

var _ notifications.PushDeviceStore = (*pgDeviceStoreAdapter)(nil)
