# GitHub Copilot Instructions — `abeta-dev/sdui-bff`

This repository is **Abeta SDUI Domain BFF** (`github.com/abeta-dev/sdui-bff`, `v0.6.0`), a standalone **Go `1.26.0`** Clean Architecture Backend-for-Frontend powering **7 stateful SDUI verticals** plus multi-platform Web Push/FCM & durable Notification Inbox/SSE (`github.com/abeta-dev/go-app-kit@v0.11.0`) for `Abeta-dev/kmp` and `@abeta.dev/push` with optional dynamic CMS hydration from `Abeta-dev/layout-engine`.

---

## 1. Mandatory Grounding Order

Before proposing architecture changes, writing code, or reviewing pull requests, ground yourself in this exact order:

1. [`AGENTS.md`](../AGENTS.md) — non-negotiable architectural truth gates and verification commands.
2. [`docs/architecture.md`](../docs/architecture.md) — Clean Architecture layering, domain ports, Layout Engine hydration, and transport/security controls.
3. [`docs/verticals-guide.md`](../docs/verticals-guide.md) — all 7 stateful verticals, 17 screen routes, mutation payloads, and the Open/Closed (`OCP`) recipe for adding new verticals.
4. [`skills/abeta-sdui-bff/SKILL.md`](../skills/abeta-sdui-bff/SKILL.md) and [`agents/bff-engineer.md`](../agents/bff-engineer.md) — domain playbook and Code Owner checklist.
5. Source verification across `internal/domain/`, `internal/usecase/`, `internal/handler/`, `internal/infra/`, `internal/verticals/`, and `cmd/sdui-bff/`.

Path-scoped rules live in [`.github/instructions/`](instructions/):
- [`go.instructions.md`](instructions/go.instructions.md) (`**/*.go`)
- [`docs.instructions.md`](instructions/docs.instructions.md) (`{README.md,AGENTS.md,CHANGELOG.md,SECURITY.md,llms*.txt,docs/**}`)
- [`workflows.instructions.md`](instructions/workflows.instructions.md) (`.github/workflows/**`)

---

## 2. Core Platform & Architectural Invariants

1. **Strict Go `1.26.0` Clean Architecture (Uncle Bob Dependency Rule)**:
   - Layer direction is strictly inward: `cmd/sdui-bff` → `internal/handler` → `internal/usecase` → `internal/domain` ← `internal/infra` & `internal/verticals/*`.
   - `internal/domain` MUST remain pure Go with zero imports of `github.com/gin-gonic/gin`, `net/http`, `internal/handler`, `internal/infra`, `internal/usecase`, or `internal/verticals` (enforced in CI by `internal/domain/arch_test.go`).
2. **7 Stateful SDUI Verticals (`domain.VerticalModule`, OCP)**:
   - **Abeta Fresh** (`abeta-fresh`), **Abeta Bites** (`abeta-bites`), **Abeta Pulse** (`abeta-pulse`), **Abeta Mart** (`abeta-mart`), **Abeta Spark** (`abeta-spark`), **Abeta Trade** (`abeta-trade`), and **Abeta Pay** (`abeta-pay`).
   - Every vertical implements `domain.VerticalModule` (`var _ domain.VerticalModule = (*Module)(nil)`) and guards mutable state with `sync.RWMutex` (strictly race-free under `go test -count=1 -race -cover ./...`).
   - Never add monolithic `switch screenID` blocks in `internal/usecase` or `internal/handler`.
3. **1:1 SDUI `v1` Wire Schema (`github.com/abeta-dev/kmp/bff@v0.11.3`)**:
   - Reuse typed wire contracts directly from `github.com/abeta-dev/kmp/bff@v0.11.3` (`pkg/sdui/{actions,analytics,atoms,molecules,server,snippets,theming}`): **29 Wire Atoms / 31 Compose UI Atoms**, **23 canonical SnippetTypes** (including sticky `search_bar`, `swipe_deck`, `chip_group`, `nudge_bar`, `marquee_strip`, `order_tracker`, `composed_block`, `custom_slot`, `graph_canvas` across **36 `ComposedNodeKind`s**), Express Quick-Commerce `molecules`, **18 ActionTypes**, **7 ambient `MotionLoopEffect`s**, and `FloatingCartSpec` Free-Delivery threshold docks.
   - `internal/usecase/composer.go` MUST normalize every returned `PageResponse` through `snippets.EnsureComponentIDs(&page)`.
   - **String-Only Tracking Rule**: Every `TrackingContract.properties` map MUST use `map[string]string` (string values only) to match Kotlin `kotlinx.serialization` `Map<String, String>`.
   - Wrap all `/api/v1/*` JSON responses in `github.com/abeta-dev/go-libs@v0.10.0` `ginmw.Envelope` (`ginmw.RespondSuccess`, `ginmw.RespondError`, `ginmw.RespondErrorWithDetail`) and return structured `follow_up_actions` on mutations.
4. **Dual-Mode Standalone & Layout Engine Hydration**:
   - When `LAYOUT_ENGINE_URL` is unset, `sdui-bff` starts cleanly on `:8085` with zero external dependencies (`X-SDUI-Source: standalone`).
   - When configured, `internal/infra/layoutclient.Client` enforces bounded timeouts (`5s` screen fetch, `1.5s` health), a `4 MiB` response cap, forwards targeting headers (`X-Tenant-ID`, `X-Platform`, `X-City`, `X-User-Segment`, `X-Window-Class`), and degrades gracefully to `standalone-fallback` on errors or `404`.
5. **OpenAPI 3.1, Embedded `llms*.txt` & Distroless OCI Build Parity**:
   - Keep `internal/handler/openapi.go` (`/openapi.json`, `/docs`), `llms.txt` / `llms-full.txt` (`llms_embed.go` & `llms_embed_test.go`), `README.md`, `CHANGELOG.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `docs/*.md`, `skills/`, and `agents/` synchronized with `go.mod` and the release version (`v0.6.0`).
   - Keep `Dockerfile` building a static `CGO_ENABLED=0` binary (`-trimpath`) into `gcr.io/distroless/static-debian12:nonroot` running as `nonroot:nonroot` on port `8085` with the `7 stateful vertical apps` OCI description label intact.
6. **Brand, Path & Security Hygiene**:
   - Use strictly Abeta showcase brands (`Abeta Fresh`, `Abeta Bites`, `Abeta Pulse`, `Abeta Mart`, `Abeta Spark`, `Abeta Trade`, `Abeta Pay`) and `abeta-dev` / `Abeta-dev`.
   - Never commit third-party competitor brand names, hardcoded secrets, or machine-specific home/Documents/Downloads filesystem paths.
   - Anchor `/sdui-bff` in `.gitignore` so `cmd/sdui-bff/` is never ignored.

---

## 3. Custom GitHub Agents (`.github/agents/`)

Use the specialized agents under [`.github/agents/`](agents/) for focused tasks:

| Agent | Role & Scope | Access Mode |
| :--- | :--- | :--- |
| [`pr-reviewer`](agents/pr-reviewer.agent.md) | Architectural, Clean Architecture, wire-parity, concurrency, and test PR review | Read-only (`read`, `search`) |
| [`security-auditor`](agents/security-auditor.agent.md) | Go, container, and GitHub Actions supply-chain security audit (`govulncheck`, CodeQL, Scorecard) | Read-only (`read`, `search`) |
| [`docs-sync`](agents/docs-sync.agent.md) | Lock-step sync of release versions, `go.mod` deps, OpenAPI 3.1, `llms*.txt`, skills, and docs | Read/Write (`read`, `edit`, `search`, `execute`) |
| [`sdui-platform-engineer`](agents/sdui-platform-engineer.agent.md) | End-to-end Go SDUI BFF feature, vertical, wire-endpoint, and race-test engineering | Read/Write (`read`, `edit`, `search`, `execute`) |

---

## 4. Required Verification Gate

Before concluding any change, run the full local verification pipeline and report exact observed results:

```bash
./scripts/verify_all.sh
```

This runs:
1. `./scripts/check_brand_hygiene.sh`
2. `python3 ./scripts/check_docs_and_llms_freshness.py`
3. `gofmt -l .`
4. `go vet ./...`
5. `go test -count=1 -race -cover ./...`
6. `CGO_ENABLED=0 go build ./cmd/sdui-bff`
