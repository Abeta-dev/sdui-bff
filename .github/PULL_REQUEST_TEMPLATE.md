## Summary

<!-- Describe what changed, why, and any breaking or migration notes. -->

## Mandatory PR Guardrails Checklist

Every pull request targeting `main` is verified by automated CI gates (`./scripts/check_brand_hygiene.sh`, `./scripts/check_docs_and_llms_freshness.py`, `gofmt`, `go vet`, `go test -count=1 -race ./...`, static binary build, and distroless OCI Docker build). Please confirm all applicable items before requesting merge:

- [ ] **Clean Architecture & Wire Parity**: Zero HTTP/Gin/infra imports inside `internal/domain` (`arch_test.go`), 1:1 `v1` wire parity with `github.com/abeta-dev/kmp/bff` across all canonical `SnippetTypes` (`23`), `ComposedNodeKinds` (`36`), and `ActionTypes` (`18`), deterministic `snippets.EnsureComponentIDs`, and `ginmw.Envelope` compliance.
- [ ] **7-Vertical & Layout Engine Parity**: All 7 stateful verticals (`fresh`, `bites`, `pulse`, `mart`, `spark`, `trade`, `pay`) pass race-enabled unit and handler integration tests in standalone and Layout-Engine-connected modes.
- [ ] **Docs, OpenAPI & `llms*.txt` Freshness**: Updated `README.md`, `CHANGELOG.md`, `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `llms.txt`, `llms-full.txt`, `docs/*.md`, `skills/abeta-sdui-bff/SKILL.md`, `agents/bff-engineer.md`, `Dockerfile` labels, and `/openapi.json` version/description (verified by `./scripts/check_docs_and_llms_freshness.py`).
- [ ] **Local-Path & Brand Hygiene**: Zero forbidden brand names, zero secrets (`gitleaks`), and zero machine-specific or user-local home/Documents/Downloads paths, verified by `./scripts/check_brand_hygiene.sh`.

## Verification Evidence

```bash
./scripts/verify_all.sh
```
