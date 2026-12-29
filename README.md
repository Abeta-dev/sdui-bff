# Abeta SDUI Domain BFF (`abeta-dev/sdui-bff`)

[![CI](https://github.com/Abeta-dev/sdui-bff/actions/workflows/ci.yml/badge.svg)](https://github.com/Abeta-dev/sdui-bff/actions/workflows/ci.yml)
[![Release](https://github.com/Abeta-dev/sdui-bff/actions/workflows/release.yml/badge.svg)](https://github.com/Abeta-dev/sdui-bff/actions/workflows/release.yml)
[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-00ADD8.svg?logo=go)](https://go.dev/)
[![llms.txt](https://img.shields.io/badge/AI_Docs-llms.txt-10B981.svg)](llms.txt)
[![Deploy to Render](https://img.shields.io/badge/Deploy_Free-Render-46E3B7.svg?logo=render&logoColor=black)](https://render.com/deploy?repo=https://github.com/Abeta-dev/sdui-bff)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

**Abeta SDUI Domain BFF** (`github.com/abeta-dev/sdui-bff`, `v0.8.0`) is a standalone **Go 1.26.0** Clean Architecture **Backend-for-Frontend (BFF)** powering **7 stateful Super-App vertical experiences** (**Abeta Fresh**, **Abeta Bites**, **Abeta Pulse**, **Abeta Mart**, **Abeta Spark**, **Abeta Trade**, and **Abeta Pay**) over Server-Driven UI (SDUI) wire contracts alongside multi-platform Push Notifications (W3C Web Push RFC 8291/8292 VAPID, FCM HTTP v1 & Direct APNs HTTP/2 (.p8) via `github.com/abeta-dev/go-app-kit@v0.27.0`) and a durable Notification Inbox + live SSE stream (`go-libs/sse.Hub`).

It consumes typed `v1` SDUI contracts directly from [`github.com/abeta-dev/kmp/bff@v0.11.3`](https://github.com/Abeta-dev/kmp) (**29 Wire Atoms** / **31 Compose UI Atoms** incl. `CountdownAtom`, `MediaPagerAtom`, and the 12 extended production atoms `QrCode`, `OtpInput`, `Select`, `SegmentedControl`, `RadioGroup`, `Rating`, `Price`, `Badge`, `AlertBanner`, `StatTile`, `KeyValueRow`, `Chip`, **23 canonical SnippetTypes** including sticky `search_bar`, `swipe_deck`, `chip_group`, `nudge_bar`, `marquee_strip`, `order_tracker`, server-molded `composed_block` recipes, `custom_slot`, and `graph_canvas` with **36 `ComposedNodeKind`s** plus reusable `pkg/sdui/molecules` Express Quick-Commerce molecules, deterministic `snippets.EnsureComponentIDs` across every screen, **18 ActionTypes**, **7 ambient `MotionLoopEffect`s**, **Free-Delivery threshold `FloatingCartSpec` docks**, and end-to-end batched analytics ingestion via `POST /api/v1/analytics/events` & `GET /api/v1/analytics/summary`) wrapped in [`github.com/abeta-dev/go-libs@v0.24.0`](https://github.com/Abeta-dev/go-libs) `ginmw.Envelope` responses, and optionally integrates with [`Abeta-dev/layout-engine`](https://github.com/Abeta-dev/layout-engine) for dynamic CMS-managed layout hydration with automatic standalone fallback.

> **LLM & AI-Agent Ready**: Read the concise [`llmstxt.org`](https://llmstxt.org/) index in **[`llms.txt`](llms.txt)**, the full single-file reference in **[`llms-full.txt`](llms-full.txt)**, or fetch live **`GET /llms.txt`** and **`GET /llms-full.txt`** directly from any running instance (`http://localhost:8085/llms.txt`).

---

## The 3-Repo Abeta SDUI Platform

| Repository | Role | Default Port / Runtime |
| :--- | :--- | :--- |
| **[`Abeta-dev/kmp`](https://github.com/Abeta-dev/kmp)** | Kotlin Multiplatform + Compose Multiplatform SDUI Client Kit (`v0.10.1` / `bff@v0.11.3` contracts, 29 Wire Atoms / 31 Compose UI Atoms, 23 snippet renderers incl. Atomic Snippet Molding `composed_block` with 36 `ComposedNodeKind`s, Express Quick-Commerce molecules, `EnsureComponentIDs`, batched analytics DTOs, 18 OCP actions, 7 ambient `MotionLoopEffect`s, `:sample-app` 7-in-1 Super-App Showcase, `:storybook` 20 stories, `:watch-companion`) | Android · iOS · macOS · Desktop JVM · WasmJS · watchOS · Wear OS |
| **[`Abeta-dev/layout-engine`](https://github.com/Abeta-dev/layout-engine)** | Multi-tenant Dynamic SDUI Layout Engine & Visual Layout Studio (rule targeting, UTC scheduling, dynamic slotting, immutable snapshots, rollback, fallback) | `:8090` (SQLite WAL or PostgreSQL 17) |
| **[`Abeta-dev/sdui-bff`](https://github.com/Abeta-dev/sdui-bff)** *(this repo)* | Stateful Multi-Vertical Domain BFF (`v0.8.0`) orchestrating domain state, search/filtering, interactive mutations (`follow_up_actions`), batched analytics telemetry, multi-platform Web Push/FCM + durable Notification Inbox & SSE stream (`go-app-kit@v0.27.0`), deterministic `EnsureComponentIDs`, and optional Layout Engine screen composition | `:8085` (zero-dependency standalone or integrated via `LAYOUT_ENGINE_URL`) |

---

## Architecture Overview

Dependencies follow the **Uncle Bob Dependency Rule** strictly inward (`internal/domain` has zero Gin, `net/http`, handler, usecase, vertical, or infra imports — enforced in CI by `internal/domain/arch_test.go`).

```mermaid
flowchart TB
    subgraph Clients["Multiplatform Clients (Abeta-dev/kmp)"]
        KMP["Android · iOS · macOS · Desktop JVM · WasmJS · Watch\n--bff-url=http://localhost:8085"]
    end

    subgraph BFF["Abeta SDUI Domain BFF — Go 1.26.0 (:8085)"]
        CMD["cmd/sdui-bff\nEnv Config · OCP Vertical Registration · HTTP/2 & h2c · Graceful Shutdown"]
        HANDLER["internal/handler\nGin Router · Brotli/Gzip · SHA-256 ETag · OpenAPI 3.1 (/openapi.json, /docs)\nOptional JWT & Rate Limit · go-libs/ginmw Envelopes"]
        USECASE["internal/usecase\nScreenComposer (EnsureComponentIDs + Layout Engine + Fallback) · ActionExecutor · AnalyticsService"]
        DOMAIN["internal/domain\nPure Models, Sentinel Errors & Ports (VerticalModule, LayoutEngineClient, AnalyticsStore)\nZero HTTP/Gin/Infra imports — enforced by arch_test.go"]
        VERTICALS["internal/verticals/*\n7 OCP VerticalModule Implementations\nFresh (Express Molecules) · Bites · Pulse · Mart · Spark · Trade · Pay"]
        INFRA["internal/infra/{layoutclient,analyticsstore}\nOptional Layout Client (5s, 4 MiB cap) · Thread-Safe Analytics Store (100-event ring)"]

        CMD --> HANDLER
        CMD --> USECASE
        CMD --> VERTICALS
        CMD --> INFRA
        HANDLER --> USECASE
        USECASE --> DOMAIN
        VERTICALS -. "implements domain.VerticalModule" .-> DOMAIN
        INFRA -. "implements domain ports" .-> DOMAIN
    end

    subgraph CMS["Optional Dynamic CMS Layer"]
        LE["Abeta-dev/layout-engine (:8090)\nRule Targeting · Slotting · Visual Studio (/studio)"]
        PG[("PostgreSQL 17\n(or SQLite WAL)")]
        LE --> PG
    end

    KMP <-- "ginmw.Envelope + v1 PageResponse + Analytics\n(29 Wire Atoms · 36 ComposedNodeKinds · 23 Snippets · 18 Actions)" --> HANDLER
    INFRA -. "GET /api/v1/screens/:slug\n(when LAYOUT_ENGINE_URL is set)" .-> LE
```

---

## 7 Stateful Super-App Verticals

Each vertical is registered as an Open/Closed (`OCP`) `domain.VerticalModule` with live filtering, search, state transitions, deterministic `snippets.EnsureComponentIDs` normalization, **v0.11.3 extended production UI atoms** (`MediaPager`, `QrCode`, `OtpInput`, `Select`, `SegmentedControl`, `RadioGroup`, `Rating`, `Price`, `Badge`, `AlertBanner`, `StatTile`, `KeyValueRow`, `Chip` molded via `composed_block` across **36 `ComposedNodeKind`s**), reusable `pkg/sdui/molecules` Express Quick-Commerce molecules (`ExpressProductTile`, `VariantPickerSheetAction`, `CategoryGridSection`, `ImpulseUpsellRail`, `DeliveryInstructionsCard`), quick-commerce animations & nudges (`marquee_strip` tickers, urgency `nudge_bar` with `CountdownAtom` & ambient loops, Free-Delivery threshold `FloatingCartSpec` docks, animated 4-step `order_tracker`), and rich `follow_up_actions` (`trigger_feedback` celebrations, toasts, and navigation).

| Vertical App | Category | Tenant ID | Theme Preset | Screen Routes (`GET /api/v1/screens/:id`) | v0.11.3 Molded Atoms, Molecules & Highlights | Domain Mutation Endpoints |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **Abeta Fresh** | Quick-Commerce (8-Min Grocery) | `abeta-fresh` | `EMERALD` | `fresh-home`, `store-home` | Sticky `search_bar`, hero `MediaPagerAtom`, `CategoryGridSection` (3/4/6 cols), `ExpressProductTile` w/ `box_alignment` ribbons + `VariantPickerSheetAction` bottom sheet, `ImpulseUpsellRail`, `DeliveryInstructionsCard`, `marquee_strip`, `fresh_flash_nudge` (`420s` countdown + `wiggle`), `MoldLoyaltyStampRecipe`, molded `Select` delivery slot + `KeyValueRow` savings + `Badge`, `$15` Free-Delivery cart dock | `POST /api/v1/fresh/orders/express`, `POST /api/v1/orders/express` |
| **Abeta Bites** | Food Delivery & Dining | `abeta-bites` | `AMBER` | `bites-home`, `bites-restaurant`, `bites-order-track` | `marquee_strip`, molded `Rating` + `Price` + `RadioGroup` speed + `KeyValueRow` highlights, `$18` Free Priority Delivery dock, animated 4-step `order_tracker` (`#BTS-xxxx`) | `POST /api/v1/bites/orders` |
| **Abeta Pulse** | Live Events, Movies & Experiences | `abeta-pulse` | `INDIGO` | `pulse-home`, `pulse-event-detail` | Early-bird urgency `nudge_bar` (`540s` countdown), molded `AlertBanner` + `Rating` + `QrCode` mobile e-pass preview on detail | `POST /api/v1/pulse/bookings` |
| **Abeta Mart** | Multi-Category Marketplace | `abeta-mart` | `INDIGO` | `mart-home`, `mart-product-detail` | `marquee_strip`, `MoldFlashDealRecipe`, molded `Price` (MRP + discount pill) + `Rating` + `Chip` + `KeyValueRow` highlights, `$25` Free-Delivery cart dock | `POST /api/v1/mart/orders` |
| **Abeta Spark** | Swipe Discovery & Matchmaking | `abeta-spark` | `AMBER` | `spark-deck`, `spark-matches` | Prime Boost `nudge_bar` (`heartbeat` badge), interactive `swipe_deck`, live match persistence | `POST /api/v1/spark/swipe` |
| **Abeta Trade** | B2B Wholesale & RFQ Procurement | `abeta-trade` | `EMERALD` | `trade-home`, `trade-supplier` | Molded MOQ Bulk Savings `composed_block` (`RollingCounter` + `StatTile` telemetry), landed-cost `StatTile` + `KeyValueRow` breakdown on RFQ screen | `POST /api/v1/trade/rfq` |
| **Abeta Pay** | Fintech Wallet & Smart Cards | `abeta-pay` | `INDIGO` | `pay-home`, `pay-transfer`, `pay-cards`, `pay-receipt` | Balance/cashback `StatTile`s, `MarqueeStrip`, live `#PAY-3081` `OrderTracker`, scan-to-pay `QrCode` + `Chip`, `SegmentedControl` + `RadioGroup` + masked 4-digit `OtpInput` + `KeyValueRow` transfer flow, card `Badge` + `AlertBanner` controls, itemized receipt + OS `share` | `POST /api/v1/pay/transfers`, `POST /api/v1/pay/cards/controls` |

### Core Discovery, Action, Analytics & Ops Endpoints
- `GET /api/v1/apps` — Super-App catalog describing all 7 vertical apps
- `GET /api/v1/screens` — List all 17 discoverable screen routes across all 7 verticals
- `GET /api/v1/screens/:screenId` — Fetch a `v1` `PageResponse` with deterministic `EnsureComponentIDs` (supports `?q=`, `?filter=`, `?city=`, `?id=`, `?cursor=`, and `X-Tenant-ID`, `X-Platform`, `X-City`, `X-User-Segment`, `X-Window-Class`)
- `POST /api/v1/actions/execute` — Execute generic SDUI actions and return `follow_up_actions`
- `POST /api/v1/analytics/events` — Ingest batched SDUI client analytics events (`page_open`, `snippet_impression`, `node_impression`, `interaction_click`, `track_event`, up to 200/batch)
- `GET /api/v1/analytics/summary` — Retrieve live aggregated analytics counters (`by_event_name`, `by_category`, `by_page_id`, `by_component_id`) and bounded 100-event ring buffer
- `GET /api/v1/push/config`, `GET|PUT /api/v1/push/devices`, `DELETE /api/v1/push/devices/:deviceId`, `GET|PATCH /api/v1/push/preferences`, `POST /api/v1/push/receipts`, `POST /api/v1/push/test` — Multi-platform Web Push (VAPID RFC 8291/8292) & FCM HTTP v1 device registry, category/quiet-hours preferences, engagement receipts, and test dispatch (`github.com/abeta-dev/go-app-kit@v0.27.0`)
- `GET /api/v1/notifications`, `POST /api/v1/notifications/read`, `GET /api/v1/notifications/stream` — Durable notification inbox, read-sync mutation, and live Server-Sent Events (`go-libs/sse.Hub`) stream with `Last-Event-ID` catch-up replay
- `GET /llms.txt` & `GET /llms-full.txt` — Live plain-text `llmstxt.org` AI-agent documentation served from embedded repo files
- `GET /openapi.json` & `GET /docs` — Live OpenAPI 3.1 schema and interactive Scalar API documentation
- `GET /healthz` & `GET /readyz` — Liveness and readiness probes (`/readyz` returns 503 when a configured layout engine or the Postgres push database can't be reached)

---

## Visual 7-App Live Showcase

Every screenshot below was rendered live by `Abeta-dev/kmp` (`:sample-app`, `v0.10.1`) consuming `v1` SDUI payloads directly from `Abeta-dev/sdui-bff` (`:8085`) across adaptive Desktop (`Expanded`) and Phone (`Compact`) viewports.

### Adaptive Desktop Layout (`Expanded` — Abeta Fresh)

![Abeta Fresh — Adaptive Desktop Live Showcase](docs/assets/screenshots/vertical-fresh-desktop.png)

### All 7 Stateful Verticals (`Compact` Phone Layouts)

<table>
  <tr>
    <td align="center" width="33%">
      <img src="docs/assets/screenshots/vertical-fresh-phone.png" alt="Abeta Fresh — 8-Min Quick Commerce" width="240" /><br />
      <strong>Abeta Fresh</strong><br />
      <sub>Quick-Commerce Grocery (<code>fresh-home</code>)</sub>
    </td>
    <td align="center" width="33%">
      <img src="docs/assets/screenshots/vertical-bites-phone.png" alt="Abeta Bites — Food Delivery & Dining" width="240" /><br />
      <strong>Abeta Bites</strong><br />
      <sub>Food Delivery &amp; Prep Track (<code>bites-home</code>)</sub>
    </td>
    <td align="center" width="33%">
      <img src="docs/assets/screenshots/vertical-pulse-phone.png" alt="Abeta Pulse — Live Events & Ticketing" width="240" /><br />
      <strong>Abeta Pulse</strong><br />
      <sub>Events, Cinema &amp; Dining (<code>pulse-home</code>)</sub>
    </td>
  </tr>
  <tr>
    <td align="center" width="33%">
      <img src="docs/assets/screenshots/vertical-mart-phone.png" alt="Abeta Mart — Multi-Category Marketplace" width="240" /><br />
      <strong>Abeta Mart</strong><br />
      <sub>Multi-Category Marketplace (<code>mart-home</code>)</sub>
    </td>
    <td align="center" width="33%">
      <img src="docs/assets/screenshots/vertical-spark-phone.png" alt="Abeta Spark — Swipe Discovery Deck" width="240" /><br />
      <strong>Abeta Spark</strong><br />
      <sub>Interactive Swipe Discovery (<code>spark-deck</code>)</sub>
    </td>
    <td align="center" width="33%">
      <img src="docs/assets/screenshots/vertical-trade-phone.png" alt="Abeta Trade — B2B Wholesale & RFQ" width="240" /><br />
      <strong>Abeta Trade</strong><br />
      <sub>B2B Wholesale &amp; RFQ (<code>trade-home</code>)</sub>
    </td>
  </tr>
  <tr>
    <td align="center" colspan="3">
      <img src="docs/assets/screenshots/vertical-pay-phone.png" alt="Abeta Pay — Instant Payments & Smart Cards" width="240" /><br />
      <strong>Abeta Pay</strong><br />
      <sub>Fintech Wallet, P2P &amp; Smart Cards (<code>pay-home</code>)</sub>
    </td>
  </tr>
</table>

---

## Quick Start

### Mode 1: Standalone (Zero External Dependencies)

Requires only **Go 1.26.0** — no Docker, PostgreSQL, or Layout Engine needed:

```bash
git clone https://github.com/Abeta-dev/sdui-bff.git
cd sdui-bff
go run ./cmd/sdui-bff
```

The BFF starts on **`:8085`** with all 7 stateful verticals ready immediately:

```bash
curl http://localhost:8085/healthz
curl http://localhost:8085/api/v1/apps
curl "http://localhost:8085/api/v1/screens/fresh-home?city=Bengaluru"
curl "http://localhost:8085/api/v1/screens/pay-home"
```

### Mode 2: Connected to Local `Abeta-dev/layout-engine`

Start `Abeta-dev/layout-engine` on `:8090`, then run `sdui-bff` pointing to it:

```bash
LAYOUT_ENGINE_URL=http://localhost:8090 go run ./cmd/sdui-bff
# or via Makefile:
make run-with-layout-engine
```

When `LAYOUT_ENGINE_URL` is set, `sdui-bff` queries the Layout Engine first (forwarding `X-Tenant-ID`, `X-Platform`, `X-City`, `X-User-Segment`, and `X-Window-Class`) and falls back gracefully to standalone vertical rendering on `404`, timeout, or network error.

### Mode 3: Full 3-Service Platform Stack (Docker Compose)

Launch **PostgreSQL 17** + **`Abeta-dev/layout-engine` (`:8090`)** + **`Abeta-dev/sdui-bff` (`:8085`)** together:

```bash
docker compose up --build
```

- **SDUI BFF API**: [http://localhost:8085/docs](http://localhost:8085/docs)
- **Layout Engine Visual Studio**: [http://localhost:8090/studio](http://localhost:8090/studio)

---

## Connecting `Abeta-dev/kmp` (`sample-app`)

Launch the `Abeta-dev/kmp` 7-in-1 Super-App Showcase pointed directly at `sdui-bff`:

```bash
(cd ../kmp/kmp && ./gradlew :sample-app:run --args="--bff-url=http://localhost:8085")
```

Run headless end-to-end verification across all 7 verticals:

```bash
(cd ../kmp/kmp && ./gradlew :sample-app:run --args="--headless --bff-url=http://localhost:8085")
```

---

## Configuration

Copy [.env.example](.env.example) to `.env` for local overrides:

| Variable | Default | Description |
| :--- | :--- | :--- |
| `PORT` | `8085` | HTTP server listen port |
| `GIN_MODE` | `release` | Gin mode (`release`, `debug`, `test`) |
| `LAYOUT_ENGINE_URL` | *(empty)* | Optional `Abeta-dev/layout-engine` base URL (e.g. `http://localhost:8090`) |
| `LOG_LEVEL` | `info` | Structured log verbosity (`debug`, `info`, `warn`, `error`) |
| `HTTP_ADDR` | `:$PORT` | Full listen address; overrides `PORT` |
| `JWT_SECRET` | *(empty)* | HS256 JWT secret (32+ bytes) that turns on bearer auth for `/api/v1`. Without it every caller shares one demo identity and `POST /api/v1/push/test` returns 403 |
| `JWT_ISSUER` / `JWT_AUDIENCE` | *(empty)* | When set with `JWT_SECRET`, tokens must carry a matching `iss` claim / `aud` entry. Setting either without `JWT_SECRET`, or a `JWT_SECRET` under 32 bytes, stops startup |
| `ALLOW_HEADER_IDENTITY` | `false` | Local demos only: lets unauthenticated push and inbox calls choose their tenant and user with `X-Tenant-ID` / `X-User-ID`. Anyone could then act as any user. Requests with a JWT always use its claims, and a token with no subject or `user_id` gets 401 |
| `RATE_LIMIT_RPS` | `0` | Optional global rate limit (requests/sec); `0` disables throttling |
| `CORS_ALLOWED_ORIGINS` | `*` | Comma-separated allowed origins; set your app origins in production |
| `HTTP_READ_TIMEOUT` / `HTTP_WRITE_TIMEOUT` / `HTTP_IDLE_TIMEOUT` | `10s` / `15s` / `60s` | Server timeouts |
| `SHUTDOWN_TIMEOUT` | `10s` | Graceful shutdown budget |
| `DATABASE_URL` | *(empty)* | Postgres URL for durable push devices and inbox; when set, startup pings the database and fails if the store can't be reached or used, and `/readyz` returns 503 while the database is unreachable |
| `PUSH_ENCRYPTION_KEY` | *(empty)* | Required with `DATABASE_URL`: key (32+ bytes) that encrypts stored push secrets |
| `PUSH_AUTO_MIGRATE` | `false` | Apply the push schema on startup; a failed migration stops startup |
| `PUSH_ALLOW_MEMORY_FALLBACK` | `false` | Keep serving with in-memory push storage when `DATABASE_URL` is set but unusable |
| `PUSH_VAPID_SUBJECT` / `PUSH_VAPID_PUBLIC_KEY` / `PUSH_VAPID_PRIVATE_KEY` | *(empty)* | Web Push (VAPID) credentials |
| `FCM_PROJECT_ID` / `FCM_CLIENT_EMAIL` / `FCM_PRIVATE_KEY_PEM` | *(empty)* | Firebase Cloud Messaging HTTP v1 credentials |
| `APNS_TEAM_ID` / `APNS_KEY_ID` / `APNS_BUNDLE_ID` / `APNS_PRIVATE_KEY_PEM` / `APNS_SANDBOX` | *(empty)* / `false` | Apple Push (.p8 token) credentials |

---

## Development & Verification

```bash
make run                     # Start standalone on :8085
make run-with-layout-engine  # Start on :8085 wired to http://localhost:8090
make test                    # Run go test -count=1 -race -cover ./...
make vet                     # Run go vet ./...
make fmt                     # Format Go sources with gofmt
make verify                  # Run full ./scripts/verify_all.sh pipeline
make docker-build            # Build local distroless OCI image
make docker-up               # Start full 3-service Compose stack
```

---

## Documentation & AI Agent Guides

- [llms.txt](llms.txt) · [llms-full.txt](llms-full.txt) — `llmstxt.org` AI-agent index and complete single-file technical reference (also served live at `GET /llms.txt` and `GET /llms-full.txt`)
- [docs/architecture.md](docs/architecture.md) — Clean Architecture layers, `VerticalModule` OCP design, Layout Engine hydration, and KMP wire invariants
- [docs/verticals-guide.md](docs/verticals-guide.md) — Deep guide to all 7 stateful vertical apps, endpoints, interactive snippets, molded v0.11.3 atoms & Express molecules, and adding new verticals
- [AGENTS.md](AGENTS.md) · [CLAUDE.md](CLAUDE.md) · [GEMINI.md](GEMINI.md) · [.github/copilot-instructions.md](.github/copilot-instructions.md) — Multi-IDE AI coding agent contracts, custom GitHub agents (`.github/agents/`), and verification gates
- [skills/abeta-sdui-bff/SKILL.md](skills/abeta-sdui-bff/SKILL.md) · [agents/bff-engineer.md](agents/bff-engineer.md) — Domain engineering skill and Code Owner persona
- [CHANGELOG.md](CHANGELOG.md) · [LICENSE](LICENSE) — Release history and Apache License 2.0
