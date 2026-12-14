---
applyTo: ".github/workflows/**"
---

# GitHub Actions & Supply-Chain Security Instructions (`abeta-dev/sdui-bff`)

All workflow files in `.github/workflows/` MUST satisfy CodeQL (`actions`), OpenSSF Scorecard, and fork-safe CI/CD security standards:

## 1. Immutable Action Pinning
- Pin every `uses:` action reference to an immutable **40-character full commit SHA** followed by an inline semver comment (e.g., `actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1`).
- Never introduce floating branch refs (`@main`, `@master`) or unpinned mutable tags in new or updated steps.

## 2. Least-Privilege Token Permissions & Checkout Safety
- Always declare a minimal top-level `permissions:` block (e.g., `permissions: contents: read` or `permissions: {}`).
- Grant elevated permissions (`pull-requests: write`, `issues: write`, `security-events: write`, `id-token: write`, `packages: write`) strictly at the job level where required.
- Pass `persist-credentials: false` to `actions/checkout` unless the job explicitly pushes commits or tags.
- Set explicit `timeout-minutes:` and `concurrency:` on every workflow.

## 3. Fork-Safe Triggers & Zero Script Injection
- **NEVER** interpolate `${{ github.event.* }}` expressions (PR titles, bodies, branch names, commit messages, comment bodies, issue titles/bodies) directly inside `run:` shell scripts.
- Always pass event fields via step `env:` variables and parse them safely inside Python 3 (`os.environ`) or properly quoted shell arguments without `eval`.
- Never use `pull_request_target` with an untrusted PR head checkout.
- Maintainer-gated `issue_comment` workflows MUST:
  1. Verify collaborator `admin`/`write` permission via the GitHub REST API before accessing secrets or calling external APIs.
  2. Check out trusted `main` only (`ref: main`, `persist-credentials: false`).
  3. Isolate all untrusted PR titles, descriptions, filenames, and diffs inside `<UNTRUSTED_PR_DATA>...</UNTRUSTED_PR_DATA>` delimiters when sending prompts to LLMs.

## 4. Verification
- Validate every workflow file parses cleanly with `yaml.safe_load` and contains zero `${{ github.event.` occurrences inside any `run:` block.
- Keep `./scripts/check_brand_hygiene.sh` passing (no hardcoded secrets, competitor brands, or machine-specific paths).
