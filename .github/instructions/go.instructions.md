---
applyTo: "**/*.go"
---

# Go 1.26.0 Engineering Instructions (`abeta-dev/sdui-bff`)

Follow these rules for every `.go` file across `cmd/`, `internal/`, and root package `sduibff`:

## 1. Clean Architecture & Package Boundaries
- Enforce strict inward dependencies: `cmd/sdui-bff` → `internal/handler` → `internal/usecase` → `internal/domain` ← `internal/infra` & `internal/verticals/*`.
- `internal/domain` MUST NEVER import `github.com/gin-gonic/gin`, `net/http`, `internal/handler`, `internal/infra`, `internal/usecase`, or `internal/verticals`. Run `go test ./internal/domain/...` (`arch_test.go`) after touching domain files.
- Every vertical app under `internal/verticals/<name>/` MUST implement `domain.VerticalModule` with a compile-time interface assertion (`var _ domain.VerticalModule = (*Module)(nil)`). Never add `switch screenID` routing in `internal/usecase` or `internal/handler`.

## 2. SDUI `v1` Wire Contracts & `go-libs` Envelopes
- Import wire types directly from `github.com/abeta-dev/kmp/bff@v0.11.3` (`pkg/sdui/{actions,analytics,atoms,molecules,server,snippets,theming}`) — never redefine SDUI wire structs locally.
- Preserve 1:1 parity across all **23 canonical `SnippetTypes`**, **29 Wire Atoms / 31 Compose UI Atoms**, **36 `ComposedNodeKind`s**, **18 `ActionTypes`**, and **7 `MotionLoopEffect`s**.
- Every screen returned by `DefaultScreenComposer.GetScreen` MUST be normalized via `snippets.EnsureComponentIDs(&page)`.
- **String-Only Tracking**: All `TrackingContract.properties` maps MUST be `map[string]string` (convert ints/bools/floats with `strconv`) to stay 100% compatible with Kotlin `kotlinx.serialization`.
- Wrap every `/api/v1/*` HTTP response using `github.com/abeta-dev/go-libs@v0.17.0` `ginmw` helpers (`ginmw.RespondSuccess`, `ginmw.RespondError`, `ginmw.RespondErrorWithDetail`).
- Delegate compression and ETag handling to `github.com/abeta-dev/kmp/bff/pkg/sdui/server` (`internal/handler/middleware.go`).

## 3. Concurrency, Security & Safety Bounds
- Guard all mutable in-memory state across verticals and `internal/infra/analyticsstore` with `sync.RWMutex` or atomic operations; zero data races under `go test -count=1 -race -cover ./...`.
- Enforce bounded network I/O and memory caps on all outbound clients (e.g., `internal/infra/layoutclient`: `5s` fetch timeout, `1.5s` health timeout, `io.LimitReader` `4 MiB` response cap) and validate all mutation request payloads (returning `domain.ErrInvalidInput` / `400` or `domain.ErrNotFound` / `404`).
- Never log secrets, JWT tokens, or sensitive PIN/auth fields.
- Keep `internal/handler/openapi.go`, `internal/handler/handler_test.go`, and `llms_embed_test.go` synchronized whenever adding endpoints, schemas, snippet types, or bumping dependency/release versions.

## 4. Testing, Coverage & Formatting
- Every Go package containing non-test `.go` files MUST contain at least one `_test.go` file so Go `1.26.0` `-cover` completes cleanly.
- Write table-driven tests covering happy paths, validation errors (`400`), missing resources (`404`), Layout Engine fallback (`standalone-fallback`), and concurrent access.
- Run `gofmt -w .`, `go vet ./...`, `go test -count=1 -race -cover ./...`, and `CGO_ENABLED=0 go build -trimpath -o /dev/null ./cmd/sdui-bff` before finishing.
