# Multi-Platform Push Notifications — Staging & Physical Device QA Runbook

This runbook documents production/staging environment configuration for `abeta-dev/sdui-bff` (`v0.7.2`+) backed by PostgreSQL (`pgx/v5`), `go-libs/fieldcrypto` at-rest encryption, `go-app-kit/notifications` (`v0.27.0`: W3C Web Push RFC 8291/8292 VAPID, FCM HTTP v1, direct APNs HTTP/2 `.p8`), and the physical-device pre-GA verification checklist.

---

## 1. Environment Variables (Staging & Production)

```bash
# Durable PostgreSQL persistence + fieldcrypto AES-256-GCM at-rest encryption
export DATABASE_URL="postgres://sdui_bff:<password>@<host>:5432/sdui_bff?sslmode=require"
export PUSH_ENCRYPTION_KEY="<32+ byte random master key from KMS/Secret Manager>"
export PUSH_AUTO_MIGRATE="true" # applies embedded internal/infra/pushstore/migrations/001_push_notifications.sql

# W3C Web Push (RFC 8291 / RFC 8292 VAPID — zero third-party lock-in)
export PUSH_VAPID_SUBJECT="mailto:alerts@your-domain.com"
export PUSH_VAPID_PUBLIC_KEY="<base64url 65-byte P-256 public key>"
export PUSH_VAPID_PRIVATE_KEY="<base64url 32-byte P-256 private scalar>"

# Firebase Cloud Messaging HTTP v1 (Android + optional Web/iOS bridge)
export FCM_PROJECT_ID="<firebase-project-id>"
export FCM_CLIENT_EMAIL="<service-account>@<project>.iam.gserviceaccount.com"
export FCM_PRIVATE_KEY_PEM="$(cat /run/secrets/fcm-sa.pem)"

# Direct Apple Push Notification service (APNs HTTP/2 .p8 — iOS/iPadOS/macOS/watchOS)
export APNS_TEAM_ID="<10-char Apple Team ID>"
export APNS_KEY_ID="<10-char APNs Auth Key ID>"
export APNS_BUNDLE_ID="dev.abeta.app"
export APNS_PRIVATE_KEY_PEM="$(cat /run/secrets/AuthKey.p8)"
export APNS_SANDBOX="true" # set "false" for TestFlight / App Store production
```

> When `DATABASE_URL` is unset, `sdui-bff` uses its thread-safe in-memory store with ephemeral VAPID keys so local development requires zero external services.
>
> When `DATABASE_URL` is set, startup pings Postgres and **fails** if it can't be reached, `PUSH_ENCRYPTION_KEY` is shorter than 32 bytes, or the store or `PUSH_AUTO_MIGRATE` fails. Set `PUSH_ALLOW_MEMORY_FALLBACK=true` only if losing push data on restart is acceptable. While running, `GET /readyz` reports `database_connected` and returns `503` when Postgres is unreachable.
>
> Push and inbox calls take the tenant and user from the JWT only (`sub`, else `user_id`; `tenant_id`, else `abeta-default`). A token without `sub` or `user_id` gets `401`. Set `JWT_SECRET` (32+ bytes) in staging; `POST /api/v1/push/test` returns `403` without it.

---

## 2. Automated Verification (CI & Local Mock-Relay Suite)

Run the automated end-to-end test suite covering RFC 8291/8292 Web Push encryption, FCM HTTP v1 OAuth2, direct APNs `.p8` ES256 JWT, `410 Gone` dead-token pruning, live SSE `/api/v1/notifications/stream`, PostgreSQL `fieldcrypto` AAD tamper protection, DPDP/GDPR consent receipts, and `outbox` relay dispatch:

```bash
go test -count=1 -race -v ./internal/infra/pushstore ./internal/handler -run 'TestPGStore|TestPush'
```

---

## 3. Staging Smoke Commands (`curl`)

```bash
BASE="https://staging-bff.example.com"
# Identity comes from the token's sub / user_id and tenant_id claims; X-Tenant-ID and X-User-ID are ignored.
HDR=(-H "Authorization: Bearer $JWT")

# 1. Verify enabled transports & VAPID public key
curl -fsS "${HDR[@]}" "$BASE/api/v1/push/config" | jq .

# 2. Stream live inbox events (SSE)
curl -N "${HDR[@]}" "$BASE/api/v1/notifications/stream"

# 3. Trigger a live push + inbox + SSE fan-out test
curl -fsS -X POST "${HDR[@]}" -H "Content-Type: application/json" \
  -d '{"category":"orders","priority":"HIGH","title":"Staging Smoke","body":"Tap to verify deep link","click_path":"/orders/smoke-1"}' \
  "$BASE/api/v1/push/test" | jq .
```

---

## 4. Physical Device Pre-GA Sign-Off Matrix

| Platform | Required Verification Steps | Expected Result |
| :--- | :--- | :--- |
| **iOS 16.4+ Safari (PWA)** | Open web app in Safari tab -> observe `PushPermissionBanner` "Add to Home Screen" guide -> install PWA -> launch standalone -> click Enable -> lock phone -> trigger `/api/v1/push/test` | Background push banner + app icon badge appears; tapping opens `/orders/smoke-1` inside standalone PWA |
| **Android 13+ (Chrome PWA + Native KMP)** | Open Chrome PWA & KMP Android app -> verify soft-ask -> grant `POST_NOTIFICATIONS` -> verify OS Notification Channels (`orders`, `payments`, `security`, `messages`, `promotions`) -> send push | OS notification lands in matching channel; foreground renders in-app toast without duplicate OS banner |
| **macOS Safari 16+ / Chrome / Firefox** | Click Enable (explicit click gesture) -> verify `PUT /api/v1/push/devices` -> close tab -> trigger test push -> click notification -> sign out | Background notification focuses/opens origin-verified path; logout calls `DELETE /api/v1/push/devices/{deviceId}` |
| **Shared-Device Security Check** | User A enables push -> User A signs out -> User B signs in on same browser -> send push to User A | User B receives zero notifications for User A; `(tenant_id, device_id)` cleanly rebinds on User B opt-in |
