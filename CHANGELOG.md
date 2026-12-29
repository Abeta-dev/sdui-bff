# Changelog

All notable changes to **`abeta-dev/sdui-bff`** are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

## [Unreleased]

## [0.8.0] - 2026-12-29

### Security
- **Breaking:** push and inbox calls no longer take their tenant and user from `X-Tenant-ID` / `X-User-ID` unless `ALLOW_HEADER_IDENTITY=true`. Without `JWT_SECRET`, every caller now shares the demo identity, so nobody can read another user's inbox or manage their devices by setting a header, and `POST /api/v1/push/test` returns 403 because it reaches real devices.
- Abeta Pay rejects a non-finite or oversized `amount_usd` before converting it to cents; `1e20` used to overflow to a negative amount that skipped both limits and returned "settled".
- `GET /api/v1/screens/:screenId` now sends `Vary: X-City, X-Platform, X-User-Segment, X-Window-Class, X-Tenant-ID`, so a shared cache can't serve one tenant's or city's screen to another.
- **Breaking:** when `DATABASE_URL` is set, startup fails if the Postgres push store can't be used (short `PUSH_ENCRYPTION_KEY`, pool, outbox or store errors, or a failed `PUSH_AUTO_MIGRATE`) instead of silently falling back to in-memory storage. `PUSH_ALLOW_MEMORY_FALLBACK=true` keeps the old fallback.
- JWT auth keeps its secret in the router's middleware (`ginmw.WithJWTSecret`) instead of the deprecated global `ginmw.SetJWTSecret`, logs an error for a secret under 32 bytes, and checks `iss` / `aud` when `JWT_ISSUER` / `JWT_AUDIENCE` are set.
- The API docs page loads Scalar from a pinned version (`@scalar/api-reference@1.89.0`) with a Subresource Integrity hash.
- `docker-compose.yaml` publishes Postgres on `127.0.0.1` only and pins the layout-engine image to `0.5.4` instead of `latest`.
- **Breaking:** a request with JWT claims takes its push and inbox identity from the token only. A token with neither `sub` nor `user_id` now gets `401` instead of falling back to `X-User-ID` or the shared demo user, and a token without `tenant_id` uses the default tenant rather than `X-Tenant-ID`. `GET /api/v1/screens/:screenId` never reads `X-Tenant-ID` on an authenticated request: it uses the `tenant_id` claim, else the default tenant, so an authenticated caller can't read another tenant's CMS screens.
- **Breaking:** startup fails when `JWT_ISSUER` or `JWT_AUDIENCE` is set without `JWT_SECRET` (auth would have been off) or when `JWT_SECRET` is under 32 bytes (every request would have been rejected while `/readyz` said ready).
- **Breaking:** express orders (Fresh, Bites, Mart) reject a quantity above 999 per item, more than 9,999 items, and a `total_usd` or catalog total that is negative, NaN, infinite or above $100,000. Huge quantities used to overflow `int` into `$0` or negative orders. Totals are computed in `domain.ExpressOrderRequest.LineTotals` / `Summary`, which check every sum before adding.
- Abeta Pay rejects an `amount_usd` that rounds to 0 cents (it used to settle the $125 default), checks `amount_usd` against the $2,500 cap even when `amount_cents` is set, and rejects a NaN or infinite `spend_limit_usd` on card controls.

### Fixed
- A failing layout engine on proxied screens now returns `502 UPSTREAM_ERROR` instead of `404 NOT_FOUND`.
- `/readyz` returns 503 when a configured layout engine can't be reached.
- Each vertical keeps at most its 1,000 most recent orders, bookings, transfers, RFQs, Spark swipes or Spark matches in memory, so a stream of requests can't grow memory without limit. Past the cap, `recordcap` shifts records in place instead of allocating a new array per write, and Pulse, Trade and Pay keep counting bookings, RFQs and transfers past 1,000.
- With `DATABASE_URL` set, startup pings Postgres (`pgxpool.New` alone never connects), so an unreachable database fails startup instead of logging "postgres" and serving errors. `/readyz` now reports `database_connected` and returns 503 while the database is unreachable.
- Push no longer panics on `GET /api/v1/push/config` or a send when the delivery engine fails to start (inbox-only mode): a nil engine was stored in the interface as a non-nil value.
- Abeta Spark's deck counts only seeded profiles as remaining, instead of subtracting dynamic `spark_*` swipes and going negative.
- `GET /api/v1/screens/:screenId` sends a single merged `Vary` header instead of a second `Vary` line next to the compression middleware's, and with JWT auth on, ETag responses under `/api/v1` are always `private` with `Vary: Authorization`.
- `pagekit.NewDetailPage` enables the split pane only when a secondary snippet is set, instead of emitting `[""]`.

### Documentation
- README documents every environment variable; `render.yaml` now says 7 verticals, in-memory state and the optional `JWT_SECRET`.
- OpenAPI documents `/readyz` 503, the screen route's 502 and `Vary` header, and `/push/test` 401/403. `.env.example` adds `JWT_ISSUER`, `JWT_AUDIENCE`, `DATABASE_URL`, `PUSH_ENCRYPTION_KEY`, `PUSH_AUTO_MIGRATE` and `PUSH_ALLOW_MEMORY_FALLBACK`; `llms-full.txt`, `docs/architecture.md`, `docs/push-staging-and-device-qa.md`, `AGENTS.md`, `CLAUDE.md` and the `abeta-sdui-bff` skill describe the new identity, startup and order rules.

## [0.7.2] - 2026-12-28

### Changed & Security
- **Ecosystem Dependency Upgrade (`go-libs@v0.24.0`, `go-app-kit@v0.27.0`, `pgx/v5@v5.14.0`)**:
  - Upgraded `github.com/abeta-dev/go-libs` `v0.17.0` → **`v0.24.0`**, `github.com/abeta-dev/go-app-kit` `v0.18.0` → **`v0.27.0`**, and `github.com/jackc/pgx/v5` `v5.13.0` → **`v5.14.0`** (pulling `github.com/jackc/puddle/v2 v2.2.4`, `golang.org/x/crypto v0.62.0`, and `golang.org/x/net v0.65.0`), superseding Dependabot `#15`.
  - Updated JWT test secrets in `internal/handler/handler_test.go` and `internal/handler/push_handler_test.go` to 32+ bytes satisfying `go-libs@v0.24.0` `ginmw.MinJWTSecretBytes`.
- **GitHub Actions & AI-DLC Harness Upgrade (`v0.6.10`)**:
  - Upgraded SHA-pinned `Abeta-dev/abeta-aidlc` reusable workflows and `harness_ref` inputs in `.github/workflows/{aidlc-gates,ai-pr-review}.yml` from `v0.6.1` → **`v0.6.10`** (`e5275ff777f550369bcbf28e985b96800914688e`), `golangci/golangci-lint-action` `v9.3.0` → **`v10.0.0`**, and `softprops/action-gh-release` `v3.0.6` → **`v3.1.1`**, superseding Dependabot `#16`.
- Synchronized `v0.7.2`, `go-libs@v0.24.0`, and `go-app-kit@v0.27.0` across `README.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `llms.txt`, `llms-full.txt`, `docs/*.md`, `skills/abeta-sdui-bff/SKILL.md`, `agents/bff-engineer.md`, `.github/` references, `internal/handler/openapi.go`, `internal/handler/handler_test.go`, `llms_embed_test.go`, and `scripts/check_docs_and_llms_freshness.py`.

## [0.7.1] - 2026-12-21

### Changed & Security
- **Ecosystem Dependency Upgrade (`go-libs@v0.17.0`, `go-app-kit@v0.18.0`)**:
  - Upgraded `github.com/abeta-dev/go-libs` `v0.10.0` → **`v0.17.0`** and `github.com/abeta-dev/go-app-kit` `v0.12.0` → **`v0.18.0`** (superseding stale Dependabot `#10`).
  - Migrated PostgreSQL outbox store wiring in `cmd/sdui-bff/main.go` and `internal/infra/pushstore/pg_store.go` to `github.com/abeta-dev/go-app-kit/outbox/pgstore` (`outboxpgstore.NewStore`, `outboxpgstore.DBOperator`, `outbox.RelayStore`, `cfg.RelayStore`) cleanly adopting `go-app-kit v0.18.0`'s leaf-isolated adapter package.
- **GitHub Actions Security Maintenance (`#11`)**:
  - Updated SHA-pinned `github/codeql-action/{init,analyze,upload-sarif}` `v4.39.6` → **`v4.39.7`** (addressing `GHSA-r4rr-x8p7-qv2x`) and `softprops/action-gh-release` `v3.0.5` → **`v3.0.6`**.
- Synchronized `v0.7.1`, `github.com/abeta-dev/go-libs@v0.17.0`, and `github.com/abeta-dev/go-app-kit@v0.18.0` across `README.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `llms.txt`, `llms-full.txt`, `docs/*.md`, `skills/abeta-sdui-bff/SKILL.md`, `agents/bff-engineer.md`, `.github/` references, `internal/handler/openapi.go`, `internal/handler/handler_test.go`, `llms_embed_test.go`, and `scripts/check_docs_and_llms_freshness.py`.

## [0.7.0] - 2026-12-16

### Added
- **Production PostgreSQL (`pgx/v5`) Push/Inbox Store, `go-libs/fieldcrypto` At-Rest Encryption, DPDP/GDPR Consent Receipts & Transactional Outbox (`github.com/abeta-dev/go-app-kit@v0.12.0`)**:
  - Added embedded PostgreSQL DDL migration (`internal/infra/pushstore/migrations/001_push_notifications.sql`) provisioning `push_devices` (`UNIQUE(tenant_id, device_id)`), `push_preferences`, `notification_inbox`, `push_receipts`, `push_consent_receipts`, and `outbox_events` (exact schema parity with `go-app-kit/outbox`).
  - Added `pushstore.PGStore` (`internal/infra/pushstore/pg_store.go`) implementing `domain.PushInboxStore` and `notifications.PushDeviceStore` with AAD-bound AES-256-GCM field encryption (`go-libs/fieldcrypto.Keyring` bound to `push_device:<tenantID>:<deviceID>`) and HMAC-SHA256 `BlindIndex` on push endpoints, immutable DPDP/GDPR consent receipt recording (`go-app-kit/consent.NewReceipt`), and transactional `go-app-kit/outbox` event enqueueing + `NewPGOutboxRelay` worker wiring.
  - Added optional `DATABASE_URL`, `PUSH_ENCRYPTION_KEY`, and `PUSH_AUTO_MIGRATE` startup wiring in `cmd/sdui-bff/main.go` with automatic graceful fallback to the zero-config in-memory store when `DATABASE_URL` is unset.
- **Direct APNs HTTP/2 `.p8` Delivery & Multi-Platform E2E Staging Suite**:
  - Upgraded `github.com/abeta-dev/go-app-kit` `v0.11.0` → **`v0.12.0`** and wired direct Apple APNs HTTP/2 `.p8` delivery (`APNS_TEAM_ID`, `APNS_KEY_ID`, `APNS_BUNDLE_ID`, `APNS_PRIVATE_KEY_PEM`, `APNS_SANDBOX`, `PushConfigResponse.APNSEnabled`, and `apns_ios` transport support).
  - Added full-stack mock-relay E2E test suite (`internal/handler/push_e2e_test.go`) exercising RFC 8291/8292 encrypted Web Push, FCM HTTP v1, direct APNs `.p8`, `410 Gone` dead-token auto-pruning, live SSE `/api/v1/notifications/stream`, read-state sync, and logout revocation, paired with [docs/push-staging-and-device-qa.md](docs/push-staging-and-device-qa.md).

### Changed
- Synchronized `v0.7.0` and `github.com/abeta-dev/go-app-kit@v0.12.0` across `README.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `llms.txt`, `llms-full.txt`, `docs/architecture.md`, `docs/verticals-guide.md`, `skills/abeta-sdui-bff/SKILL.md`, `agents/bff-engineer.md`, `.github/copilot-instructions.md`, `.github/instructions/docs.instructions.md`, `.github/agents/docs-sync.agent.md`, `.github/ISSUE_TEMPLATE/bug_report.yml`, `.github/workflows/release.yml`, `scripts/extract_release_notes.py`, `internal/handler/openapi.go`, `internal/handler/handler_test.go`, and `llms_embed_test.go`.

## [0.6.0] - 2026-12-16

### Added
- **Multi-Platform Push Notifications, Durable Notification Inbox & Live SSE Stream (`github.com/abeta-dev/go-app-kit@v0.11.0`, `github.com/abeta-dev/go-libs@v0.10.0`)**:
  - Added pure Clean Architecture domain models & ports in `internal/domain/push.go` (`PushConfigResponse`, `RegisterPushDeviceRequest`, `PushDeviceRecord`, `PushPreferences`, `NotificationInboxItem`, `NotificationInboxList`, `PushReceiptRequest`, `SendNotificationRequest`, `PushInboxStore`, `PushDeliveryEngine`, `NotificationBroadcaster`, `PushService`) verified HTTP/Gin-free by `internal/domain/arch_test.go`.
  - Added thread-safe `internal/infra/pushstore` integrating `github.com/abeta-dev/go-app-kit@v0.11.0` (`notifications.WebPushSender`, `notifications.FCMSender`, `notifications.NewServiceAccountTokenProvider`, `notifications.MemoryPushDeviceStore`, `notifications.PushDispatcher`, `consent.NewReceipt`) with automatic ephemeral dev VAPID key generation for zero-config standalone mode, `go-libs/urlguard` SSRF endpoint validation, open-redirect `ValidateClickPath` enforcement, automatic HTTP `404`/`410`/FCM `UNREGISTERED` dead-token pruning, and sharded `go-libs/sse.Hub` live event broadcasting (`SSEBroadcaster`).
  - Added 11 REST & SSE endpoints in `internal/handler/push_handler.go` (wrapped in `ginmw.Envelope`, JWT-claim-bound identity preventing IDOR, and OpenAPI 3.1 schema `1.5.0`): `GET /api/v1/push/config`, `GET /api/v1/push/devices`, `PUT /api/v1/push/devices`, `DELETE /api/v1/push/devices/:deviceId`, `GET/PATCH /api/v1/push/preferences`, `POST /api/v1/push/receipts`, `POST /api/v1/push/test`, `GET /api/v1/notifications`, `POST /api/v1/notifications/read`, and `GET /api/v1/notifications/stream` (SSE with `Last-Event-ID` catch-up replay, heartbeat keepalives, per-request write-deadline removal, and graceful `srv.RegisterOnShutdown` hub teardown).

### Changed
- Synchronized `v0.6.0` and `github.com/abeta-dev/go-app-kit@v0.11.0` across `README.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `llms.txt`, `llms-full.txt`, `docs/architecture.md`, `docs/verticals-guide.md`, `skills/abeta-sdui-bff/SKILL.md`, `agents/bff-engineer.md`, `.github/copilot-instructions.md`, `.github/instructions/docs.instructions.md`, `.github/agents/docs-sync.agent.md`, `.github/ISSUE_TEMPLATE/bug_report.yml`, `.github/workflows/release.yml`, `scripts/extract_release_notes.py`, `internal/handler/openapi.go`, `internal/handler/handler_test.go`, and `llms_embed_test.go`.

## [0.5.2] - 2026-12-14

### Changed & Security
- **Ecosystem & Security Dependency Upgrade (`github.com/abeta-dev/go-libs@v0.10.0`, `github.com/abeta-dev/kmp/bff@v0.11.3`)**:
  - Upgraded `github.com/abeta-dev/go-libs` `v0.8.1` → **`v0.10.0`** (adding `fieldcrypto`, `urlguard`, `markdownutil`, `configlayer`, and `sse.Hub`, plus `httputil` CORS/URL/filename hardening, `cryptoutil` AEAD / `ginmw` / `tenantguard` / `httpmw` timeout / `piimask` / `logger` security hardening, `securityheaders.WithCSPResolver`, and `recovery.WithPanicHook`) and `github.com/abeta-dev/kmp/bff` `v0.11.2` → **`v0.11.3`**, while retaining `golang.org/x/net` **`v0.64.0`** (`GO-2026-7051` fix) and `golang.org/x/crypto` **`v0.60.0`**.
- **CI/CD Supply-Chain Hardening & Dependabot Updates (`#3`, `#4`)**:
  - Updated Docker builder base image `golang:1.26-alpine` → **`golang:1.27-alpine`** (`#3`) and Docker GitHub Actions (`setup-qemu-action@v4`, `setup-buildx-action@v4`, `login-action@v4`, `metadata-action@v6`, `build-push-action@v7`, `#4`).
  - Pinned every GitHub Action across `.github/workflows/release.yml` and `.github/workflows/ci.yml` to immutable 40-character commit SHAs (`actions/checkout` `v7.0.1`, `actions/setup-go` `v7.1.0`, `actions/upload-artifact` `v7.0.2`, `softprops/action-gh-release` `v3.0.5`, `docker/setup-qemu-action` `v4.4.0`, `docker/setup-buildx-action` `v4.4.1`, `docker/login-action` `v4.8.0`, `docker/metadata-action` `v6.2.0`, `docker/build-push-action` `v7.4.0`) with `persist-credentials: false` on read-only checkouts.
- **Documentation, OpenAPI & AI-Context Lock-Step Sync**:
  - Synchronized `v0.5.2`, `github.com/abeta-dev/kmp/bff@v0.11.3`, and `github.com/abeta-dev/go-libs@v0.10.0` across `README.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `llms.txt`, `llms-full.txt`, `docs/architecture.md`, `docs/verticals-guide.md`, `skills/abeta-sdui-bff/SKILL.md`, `agents/bff-engineer.md`, `.github/copilot-instructions.md`, `.github/instructions/*.instructions.md`, `.github/agents/*.agent.md`, `.github/ISSUE_TEMPLATE/bug_report.yml`, `internal/handler/openapi.go` (OpenAPI info `1.4.2`), `internal/handler/handler_test.go`, `llms_embed_test.go`, `scripts/check_docs_and_llms_freshness.py`, `scripts/extract_release_notes.py`, and `.github/workflows/release.yml`.

## [0.5.1] - 2026-12-14

### Security
- **Ecosystem & Security Dependency Patch (`github.com/abeta-dev/go-libs@v0.8.1`, `github.com/abeta-dev/kmp/bff@v0.11.2`)**:
  - Upgraded `github.com/abeta-dev/go-libs` `v0.7.1` → **`v0.8.1`** and `github.com/abeta-dev/kmp/bff` `v0.11.1` → **`v0.11.2`**, updating transitive `golang.org/x/net` `v0.62.0` → **`v0.64.0`** (patching **`GO-2026-7051`**) and `golang.org/x/crypto` `v0.59.0` → **`v0.60.0`**.

### Added
- **GitHub Copilot Instructions & Custom Agents Suite**:
  - Added repository-wide `.github/copilot-instructions.md` covering grounding order, Go `1.26.0` Clean Architecture, 7 stateful SDUI verticals, 1:1 SDUI `v1` wire contracts (`kmp/bff@v0.11.2`, 23 canonical snippet types), OpenAPI 3.1 parity, distroless OCI build, and `./scripts/verify_all.sh`.
  - Added path-scoped instructions in `.github/instructions/{go,docs,workflows}.instructions.md`.
  - Added 4 official GitHub Custom Agents in `.github/agents/{pr-reviewer,security-auditor,docs-sync,sdui-platform-engineer}.agent.md`.
- **Fork-Safe, SHA-Pinned GitHub Agent, Security & Supply-Chain Workflows**:
  - Added `.github/workflows/copilot-setup-steps.yml` (`copilot-setup-steps` job with SHA-pinned checkout/setup-go, module download, and `govulncheck`).
  - Added hardened maintainer-gated `/ai-review` workflow (`.github/workflows/ai-pr-review.yml`) verifying `admin`/`write` collaborator permission, checking out trusted `main` only, isolating untrusted PR payloads in `<UNTRUSTED_PR_DATA>`, auto-detecting `ANTHROPIC_API_KEY` / `GEMINI_API_KEY` / `OPENAI_API_KEY`, and posting a sticky advisory comment (`<!-- abeta-ai-pr-review -->`).
  - Added zero-secret, zero-checkout deterministic issue classifier & contributor router (`.github/workflows/issue-triage.yml`, `<!-- abeta-issue-triage -->`).
  - Added SHA-pinned CodeQL static analysis (`.github/workflows/codeql.yml`, `go` + `actions` matrix) and OpenSSF Scorecard supply-chain security workflow (`.github/workflows/scorecard.yml`, `publish_results: true`).
  - Added weekly grouped `.github/dependabot.yml` (`gomod`, `github-actions`, `docker`) and structured Issue Forms in `.github/ISSUE_TEMPLATE/{bug_report.yml,feature_request.yml,config.yml}` routing vulnerability reports to private GitHub Security Advisories.

### Changed
- Synchronized `v0.5.1`, `github.com/abeta-dev/kmp/bff@v0.11.2`, and `github.com/abeta-dev/go-libs@v0.8.1` across `README.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `llms.txt`, `llms-full.txt`, `docs/architecture.md`, `docs/verticals-guide.md`, `skills/abeta-sdui-bff/SKILL.md`, `agents/bff-engineer.md`, `internal/handler/openapi.go`, `internal/handler/handler_test.go`, `llms_embed_test.go`, `scripts/check_docs_and_llms_freshness.py`, `scripts/extract_release_notes.py`, and `.github/workflows/release.yml`.

## [0.5.0] - 2026-12-10

### Changed
- **Wire Protocol & Dependency Upgrade (`github.com/abeta-dev/kmp/bff@v0.11.1`, `github.com/abeta-dev/go-libs@v0.7.1`)**:
  - Upgraded core dependencies from `kmp/bff@v0.6.0` → **`kmp/bff@v0.11.1`** (aligned with `Abeta-dev/kmp` `v0.10.1`) and `go-libs@v0.4.0` → **`go-libs@v0.7.1`**.
  - Migrated all vertical and test `WithTracking` calls across all 7 verticals to compile-time `map[string]string` matching `kmp/bff@v0.11.1` and Kotlin `Map<String, String>` 1:1.
  - Delegated `CompressionMiddleware()` and `ETagMiddleware()` (`internal/handler/middleware.go`) to **`github.com/abeta-dev/kmp/bff/pkg/sdui/server`**, replacing per-request unpooled Brotli allocations with pooled `LGWin=18` quality-4 writers, an 8 MiB buffer cap, SSE passthrough, auth-safe `Cache-Control` downgrade, and `X-Client-App-Version` mismatch bypass.
  - Updated OpenAPI 3.1 contract (`/openapi.json`, schema version `1.4.0`) to cover all **23 canonical KMP `v1` `SnippetTypes`** (adding `custom_slot` and `graph_canvas`) and `kmp/bff@v0.11.1`.
  - Fixed `Dockerfile` OCI description label (`6 stateful vertical apps` → `7 stateful vertical apps`) and upgraded GitHub Actions workflows (`.github/workflows/{ci,release}.yml`) to `actions/checkout@v7`, `actions/setup-go@v7`, and `actions/upload-artifact@v7` with automated `CHANGELOG.md` release notes extraction and `proxy.golang.org` warming.

### Added
- **7-Vertical Showcase Gallery & Permanent PR Guardrails**:
  - Added missing 7th vertical screenshot (`docs/assets/screenshots/vertical-pay-phone.png`) and updated the `README.md` live gallery to showcase all **7 stateful verticals** (including Abeta Pay).
  - Added `CHANGELOG.md`, `scripts/check_docs_and_llms_freshness.py` (enforced in `scripts/verify_all.sh` and `.github/workflows/ci.yml`), `scripts/extract_release_notes.py`, `.github/PULL_REQUEST_TEMPLATE.md`, and extended `scripts/check_brand_hygiene.sh` to guard against user-local Documents/Downloads paths.
  - Synchronized `README.md`, `CHANGELOG.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `llms.txt`, `llms-full.txt`, `docs/architecture.md`, `docs/verticals-guide.md`, `skills/abeta-sdui-bff/SKILL.md`, and `agents/bff-engineer.md` to `v0.5.0` / `kmp/bff@v0.11.1` / `go-libs@v0.7.1`.

## [0.4.0] - 2026-11-24

### Added
- Upgraded to `github.com/abeta-dev/kmp/bff@v0.6.0` (**29 Wire Atoms / 31 Compose UI Atoms / 36 `ComposedNodeKind`s**, Express Quick-Commerce molecules, `SnippetEnvelope.Sticky`, deterministic `snippets.EnsureComponentIDs`).
- Added batched SDUI client analytics endpoints (`POST /api/v1/analytics/events` & `GET /api/v1/analytics/summary`) backed by thread-safe `InMemoryStore` with a 100-event ring buffer.
- Added unified `CI Quality Gate` (`ci-quality-gate`) aggregator job in `.github/workflows/ci.yml`.

## [0.3.0] - 2026-11-23

### Added
- Upgraded to `github.com/abeta-dev/kmp/bff@v0.5.0` (**28 Wire Atoms / 30 UI Atoms**, 12 extended production atoms).
- Added 7th stateful Super-App vertical **Abeta Pay** (`pay-home`, `pay-transfer`, `pay-cards`, `pay-receipt`, `POST /api/v1/pay/transfers`, `POST /api/v1/pay/cards/controls`).

## [0.2.0] - 2026-11-22

### Added
- Upgraded to `github.com/abeta-dev/kmp/bff@v0.3.0` (21 canonical `SnippetTypes`, `nudge_bar`, `marquee_strip`, `order_tracker`, server-molded `composed_block` recipes, and `FloatingCartSpec` free-delivery threshold nudges).

## [0.1.1] - 2026-11-21

### Fixed
- Fixed Windows release archive packaging in `.github/workflows/release.yml` using `zip -qr`.

## [0.1.0] - 2026-11-21

### Added
- Initial Go 1.26.0 Clean Architecture Multi-Vertical SDUI Domain BFF (`Abeta Fresh`, `Abeta Bites`, `Abeta Pulse`, `Abeta Mart`, `Abeta Spark`, `Abeta Trade`), optional `Abeta-dev/layout-engine` integration with automatic standalone fallback, OpenAPI 3.1 + Scalar docs, `/llms.txt` & `/llms-full.txt`, Render blueprint, and distroless multi-arch OCI container publishing.
