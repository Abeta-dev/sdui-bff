---
applyTo: "{README.md,AGENTS.md,CHANGELOG.md,SECURITY.md,llms*.txt,docs/**}"
---

# Documentation & LLM Manifest Instructions (`abeta-dev/sdui-bff`)

Follow these rules whenever editing documentation, release notes, or AI-context files:

## 1. Lock-Step Version & Contract Synchronization
- Source of truth for versions:
  - Go version, `github.com/abeta-dev/kmp/bff`, and `github.com/abeta-dev/go-libs` come from `go.mod`.
  - Release version (`v0.7.0`) comes from the top `## [X.Y.Z]` section of `CHANGELOG.md`.
- Whenever versions, vertical counts (`7`), screen counts (`17`), snippet counts (`23`), atom counts (`29 Wire / 31 Compose UI / 36 ComposedNodeKinds`), or action counts (`18`) change, update **all** synchronized surfaces in the same PR:
  - `CHANGELOG.md`, `README.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`
  - `llms.txt` and `llms-full.txt` (embedded at compile time via `llms_embed.go` and verified by `llms_embed_test.go`)
  - `docs/architecture.md` and `docs/verticals-guide.md`
  - `skills/abeta-sdui-bff/SKILL.md` and `agents/bff-engineer.md`
  - `.github/copilot-instructions.md`
  - `internal/handler/openapi.go` and `internal/handler/handler_test.go`

## 2. Keep `CHANGELOG.md` Machine-Parseable
- Maintain Keep a Changelog format (`## [X.Y.Z] - YYYY-MM-DD`) so `scripts/extract_release_notes.py` extracts release notes cleanly during tag releases.
- Never rewrite historical release sections when bumping to a new version.

## 3. Brand, Path & Freshness Hygiene
- Use strictly Abeta showcase brands (`Abeta Fresh`, `Abeta Bites`, `Abeta Pulse`, `Abeta Mart`, `Abeta Spark`, `Abeta Trade`, `Abeta Pay`) and `abeta-dev` / `Abeta-dev`.
- Never include third-party competitor brand names or machine-specific home, Documents, or Downloads filesystem paths anywhere in docs, examples, or comments.
- Run both guardrails after any documentation edit:
  ```bash
  ./scripts/check_brand_hygiene.sh
  python3 ./scripts/check_docs_and_llms_freshness.py
  go test -count=1 ./...
  ```
