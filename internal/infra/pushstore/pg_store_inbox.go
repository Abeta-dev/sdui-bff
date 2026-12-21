package pushstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/abeta-dev/go-app-kit/outbox"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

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
