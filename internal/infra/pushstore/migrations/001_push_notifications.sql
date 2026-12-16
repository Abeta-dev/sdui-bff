-- SPDX-License-Identifier: MIT
-- Production PostgreSQL DDL for Abeta SDUI BFF Multi-Platform Push Notifications,
-- Durable Notification Inbox, DPDP/GDPR Consent Receipts & Transactional Outbox.

CREATE TABLE IF NOT EXISTS push_devices (
    id                 UUID PRIMARY KEY,
    tenant_id          TEXT NOT NULL,
    user_id            TEXT NOT NULL,
    device_id          TEXT NOT NULL,
    transport          TEXT NOT NULL,
    platform           TEXT NOT NULL,
    endpoint_hash      TEXT NOT NULL DEFAULT '',
    endpoint_encrypted TEXT NOT NULL DEFAULT '',
    p256dh_encrypted   TEXT NOT NULL DEFAULT '',
    auth_encrypted     TEXT NOT NULL DEFAULT '',
    token_encrypted    TEXT NOT NULL DEFAULT '',
    locale             TEXT NOT NULL DEFAULT '',
    timezone           TEXT NOT NULL DEFAULT '',
    app_version        TEXT NOT NULL DEFAULT '',
    consent_version    TEXT NOT NULL DEFAULT '',
    failure_count      INTEGER NOT NULL DEFAULT 0,
    last_seen_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at         TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_push_devices_tenant_device UNIQUE (tenant_id, device_id)
);

CREATE INDEX IF NOT EXISTS idx_push_devices_active_user
    ON push_devices (tenant_id, user_id)
    WHERE revoked_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_push_devices_endpoint_hash
    ON push_devices (endpoint_hash)
    WHERE endpoint_hash <> '';

CREATE TABLE IF NOT EXISTS push_preferences (
    tenant_id           TEXT NOT NULL,
    user_id             TEXT NOT NULL,
    enabled             BOOLEAN NOT NULL DEFAULT TRUE,
    timezone            TEXT NOT NULL DEFAULT 'UTC',
    quiet_hours_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    quiet_hours_start   INTEGER NOT NULL DEFAULT 22,
    quiet_hours_end     INTEGER NOT NULL DEFAULT 8,
    categories          JSONB NOT NULL DEFAULT '{"orders":true,"payments":true,"security":true,"messages":true,"promotions":false}'::jsonb,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, user_id)
);

CREATE TABLE IF NOT EXISTS notification_inbox (
    id         TEXT PRIMARY KEY,
    event_id   TEXT NOT NULL,
    tenant_id  TEXT NOT NULL,
    user_id    TEXT NOT NULL,
    category   TEXT NOT NULL,
    priority   TEXT NOT NULL DEFAULT 'NORMAL',
    title      TEXT NOT NULL,
    body       TEXT NOT NULL,
    click_path TEXT NOT NULL DEFAULT '/',
    icon       TEXT NOT NULL DEFAULT '',
    badge      TEXT NOT NULL DEFAULT '',
    tag        TEXT NOT NULL DEFAULT '',
    data       JSONB NOT NULL DEFAULT '{}'::jsonb,
    actions    JSONB NOT NULL DEFAULT '[]'::jsonb,
    read       BOOLEAN NOT NULL DEFAULT FALSE,
    read_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_notification_inbox_tenant_user_event UNIQUE (tenant_id, user_id, event_id)
);

CREATE INDEX IF NOT EXISTS idx_notification_inbox_user_created
    ON notification_inbox (tenant_id, user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_notification_inbox_unread
    ON notification_inbox (tenant_id, user_id)
    WHERE read = FALSE;

CREATE TABLE IF NOT EXISTS push_receipts (
    receipt_id  TEXT PRIMARY KEY,
    event_id    TEXT NOT NULL,
    tenant_id   TEXT NOT NULL,
    user_id     TEXT NOT NULL,
    device_id   TEXT NOT NULL,
    status      TEXT NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_push_receipts_event
    ON push_receipts (tenant_id, event_id);

CREATE TABLE IF NOT EXISTS push_consent_receipts (
    id          TEXT PRIMARY KEY,
    org_id      TEXT NOT NULL,
    subject_id  TEXT NOT NULL,
    actor_id    TEXT NOT NULL,
    resource_id TEXT NOT NULL,
    decision    TEXT NOT NULL,
    remarks     TEXT NOT NULL DEFAULT '',
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_push_consent_receipts_subject
    ON push_consent_receipts (org_id, subject_id, recorded_at DESC);

-- Exact schema parity with github.com/abeta-dev/go-app-kit/outbox/ddl/001_outbox_events.sql.
CREATE TABLE IF NOT EXISTS outbox_events (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    aggregate_type VARCHAR(64) NOT NULL,
    aggregate_id   VARCHAR(128) NOT NULL,
    event_type     VARCHAR(128) NOT NULL,
    payload        JSONB NOT NULL,
    status         VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    retry_count    INT NOT NULL DEFAULT 0,
    max_retries    INT NOT NULL DEFAULT 5,
    last_error     TEXT,
    scheduled_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    next_retry_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    locked_until   TIMESTAMPTZ,
    lease_token    UUID,
    published_at   TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_outbox_poll
    ON outbox_events (status, next_retry_at, created_at);

CREATE INDEX IF NOT EXISTS idx_outbox_aggregate
    ON outbox_events (aggregate_type, aggregate_id, created_at DESC);
