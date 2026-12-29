# CLAUDE.md — Claude Code Instructions for `abeta-dev/sdui-bff`

This repository is **Abeta SDUI Domain BFF (`github.com/abeta-dev/sdui-bff`, `v0.7.2`)**, a standalone Go `1.26.0` Clean Architecture multi-vertical Server-Driven UI (SDUI) Backend-for-Frontend consuming `github.com/abeta-dev/kmp/bff@v0.11.3` (**29 Wire Atoms** / **31 Compose UI Atoms** / **36 `ComposedNodeKind`s**, **23 canonical SnippetTypes** incl. `custom_slot` & `graph_canvas`, Express Quick-Commerce `molecules`, `EnsureComponentIDs`, pooled `LGWin=18` server middlewares, and shared `analytics` DTOs), `github.com/abeta-dev/go-app-kit@v0.27.0` (pure-stdlib Web Push RFC 8291/8292 VAPID, FCM HTTP v1 & Direct APNs HTTP/2 (.p8) push engine + durable Notification Inbox/SSE), and `github.com/abeta-dev/go-libs@v0.24.0`.

Read [AGENTS.md](AGENTS.md) for the complete architectural contract. Below is the operational quick reference for every session.

---

## Skill & Owner Routing

Before editing code, load:
- **Engineering Skill**: [skills/abeta-sdui-bff/SKILL.md](skills/abeta-sdui-bff/SKILL.md)
- **Code Owner Persona**: [agents/bff-engineer.md](agents/bff-engineer.md)
- **Deep Guides**: [docs/architecture.md](docs/architecture.md), [docs/verticals-guide.md](docs/verticals-guide.md)

---

## Architecture & Invariants

- **Clean Architecture Boundaries**:
  - `cmd/sdui-bff`: Entrypoint, env configuration (`PORT=8085`, `LAYOUT_ENGINE_URL`, `JWT_SECRET` / `JWT_ISSUER` / `JWT_AUDIENCE` validated at startup, `ALLOW_HEADER_IDENTITY`, `RATE_LIMIT_RPS`, `DATABASE_URL` pinged at startup with fail-fast unless `PUSH_ALLOW_MEMORY_FALLBACK`), `VerticalModule` registration, HTTP/2 + `h2c` server, graceful shutdown.
  - `internal/domain`: Pure entities (`AppDescriptor`, `ScreenSummary`, `ScreenRequest`, `ActionExecuteRequest`, `ActionResult`, `ExpressOrderRequest`, `BookingRequest`, `SwipeRequest`, `SparkMatch`, `RFQRequest`, `RFQRecord`, `TransferRequest`, `CardControlRequest`, `TransferRecord`) and ports (`VerticalModule`, `LayoutEngineClient`, `ScreenComposer`, `ActionExecutor`, `AnalyticsStore`, `AnalyticsService`). Zero HTTP/Gin/infra/vertical imports (guarded by `internal/domain/arch_test.go`).
  - `internal/usecase`: `ScreenComposer` (Layout Engine hydration + OCP `VerticalModule` dispatch + deterministic `snippets.EnsureComponentIDs`), `ActionExecutor`, and `AnalyticsService` (`IngestBatch`, `Summary`).
  - `internal/handler`: Gin router, vertical endpoints, analytics endpoints (`POST /api/v1/analytics/events`, `GET /api/v1/analytics/summary`), Brotli/gzip compression, SHA-256 `ETag`, OpenAPI 3.1 (`/openapi.json`) & Scalar UI (`/docs`), `/healthz`, `/readyz`, `go-libs/ginmw` envelopes.
  - `internal/infra/{layoutclient,analyticsstore}`: Optional HTTP client for `Abeta-dev/layout-engine` (5s timeout, 4 MiB response cap, targeting header forwarding, clean standalone no-op when `LAYOUT_ENGINE_URL` is unset) and concurrency-safe `InMemoryStore` (counters by `event_name`/`category`/`page_id`/`component_id` + bounded 100-event ring buffer).
  - `internal/verticals/*`: 7 OCP `VerticalModule` implementations (**Abeta Fresh** with sticky `search_bar`, hero `MediaPagerAtom`, and Express `molecules`, **Abeta Bites**, **Abeta Pulse**, **Abeta Mart**, **Abeta Spark**, **Abeta Trade**, **Abeta Pay**) with mutex-protected stateful stores.
- **CI Quality Gate**: `.github/workflows/ci.yml` aggregates all upstream jobs behind the unified **`CI Quality Gate`** (`ci-quality-gate`) job.
- **KMP String-Only Tracking Properties**: All `TrackingContract.properties` maps MUST use string values only (`map[string]string`) so Kotlin `kotlinx.serialization` decodes cleanly across all KMP targets.
- **Brand & Path Hygiene**: Strictly use Abeta showcase brands (`Abeta Fresh`, `Abeta Bites`, `Abeta Pulse`, `Abeta Mart`, `Abeta Spark`, `Abeta Trade`, `Abeta Pay`) and `abeta-dev` / `Abeta-dev`. Never commit third-party brand names or local filesystem paths.

---

## Essential Commands

```bash
# Run standalone on :8085 (zero external dependencies)
go run ./cmd/sdui-bff

# Run connected to a local Abeta-dev/layout-engine on :8090
LAYOUT_ENGINE_URL=http://localhost:8090 go run ./cmd/sdui-bff

# Brand & path hygiene check
./scripts/check_brand_hygiene.sh

# Format, vet, and race-enabled unit/integration tests
gofmt -w .
go vet ./...
go test -count=1 -race -cover ./...

# Full verification suite
./scripts/verify_all.sh
```
