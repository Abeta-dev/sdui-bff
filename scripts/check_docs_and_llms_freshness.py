#!/usr/bin/env python3
"""Verify that README, CHANGELOG, AGENTS/CLAUDE/GEMINI, docs, skills, agents,
Dockerfile, OpenAPI spec, and llms*.txt stay synchronized with go.mod and latest release metadata.

Run locally via ./scripts/verify_all.sh and in CI on every PR targeting main.
"""

from __future__ import annotations

import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent


def read_text(rel: str) -> str:
    return (ROOT / rel).read_text(encoding="utf-8")


def parse_go_mod() -> tuple[str, str, str]:
    text = read_text("go.mod")
    go_ver = re.search(r"^go\s+([0-9]+\.[0-9]+(?:\.[0-9]+)?)", text, re.M)
    bff_ver = re.search(r"github\.com/abeta-dev/kmp/bff\s+(v[0-9]+\.[0-9]+\.[0-9]+)", text)
    golibs_ver = re.search(r"github\.com/abeta-dev/go-libs\s+(v[0-9]+\.[0-9]+\.[0-9]+)", text)
    if not (go_ver and bff_ver and golibs_ver):
        raise RuntimeError("Unable to parse go / kmp/bff / go-libs versions from go.mod")
    return go_ver.group(1), bff_ver.group(1), golibs_ver.group(1)


def parse_release_version() -> str:
    changelog = read_text("CHANGELOG.md")
    m = re.search(r"^##\s+\[([0-9]+\.[0-9]+\.[0-9]+)\]", changelog, re.M)
    if not m:
        raise RuntimeError("Unable to parse top release version from CHANGELOG.md")
    return m.group(1)


def main() -> int:
    go_ver, bff_ver, golibs_ver = parse_go_mod()
    app_ver = parse_release_version()
    errors: list[str] = []

    def require(rel: str, needle: str, label: str) -> None:
        text = read_text(rel)
        if needle not in text:
            errors.append(f"{rel}: missing {label} ({needle!r})")

    # 1. Core docs & LLM indexes must advertise current versions and 23 snippet types.
    for rel in [
        "README.md",
        "AGENTS.md",
        "CLAUDE.md",
        "GEMINI.md",
        "llms.txt",
        "llms-full.txt",
        "docs/architecture.md",
        "docs/verticals-guide.md",
        "skills/abeta-sdui-bff/SKILL.md",
        "agents/bff-engineer.md",
        ".github/copilot-instructions.md",
    ]:
        require(rel, f"kmp/bff@{bff_ver}", "kmp/bff version")
        require(rel, "23", "23 canonical snippet types count")

    for rel in ["README.md", "AGENTS.md", "llms.txt", "llms-full.txt", ".github/copilot-instructions.md"]:
        require(rel, f"go-libs@{golibs_ver}", "go-libs version")
        require(rel, f"v{app_ver}", "sdui-bff release version")
        require(rel, go_ver, "Go toolchain version")

    # 2. OpenAPI & Dockerfile parity.
    require("internal/handler/openapi.go", f"(v{app_ver})", "OpenAPI release version")
    require("internal/handler/openapi.go", f"kmp/bff@{bff_ver}", "OpenAPI kmp/bff version")
    require("internal/handler/openapi.go", f"go-libs@{golibs_ver}", "OpenAPI go-libs version")
    require("internal/handler/openapi.go", "23 canonical", "OpenAPI 23 snippet types")
    require("Dockerfile", "7 stateful vertical apps", "Dockerfile 7 verticals label")
    if not (ROOT / "docs/assets/screenshots/vertical-pay-phone.png").is_file():
        errors.append("docs/assets/screenshots/vertical-pay-phone.png: missing 7th vertical screenshot")

    # 3. Guard against stale previous refs in non-changelog docs.
    stale_tokens = [
        "kmp/bff@v0.6.0",
        "kmp/bff@v0.11.1",
        "kmp/bff@v0.11.2",
        "go-libs@v0.4.0",
        "go-libs@v0.7.1",
        "go-libs@v0.8.1",
        "go-libs@v0.17.0",
        "go-app-kit@v0.18.0",
        "21 canonical",
        "21 snippet",
        "6-App Live Showcase",
        "All 6 Stateful Verticals",
        "6 stateful vertical apps",
    ]
    for rel in [
        "README.md",
        "AGENTS.md",
        "CLAUDE.md",
        "GEMINI.md",
        "llms.txt",
        "llms-full.txt",
        "docs/architecture.md",
        "docs/verticals-guide.md",
        "skills/abeta-sdui-bff/SKILL.md",
        "agents/bff-engineer.md",
        ".github/copilot-instructions.md",
        "Dockerfile",
        "internal/handler/openapi.go",
    ]:
        text = read_text(rel)
        for tok in stale_tokens:
            if tok in text:
                errors.append(f"{rel}: contains stale reference {tok!r}")

    if errors:
        print("FAILED: Docs, OpenAPI & llms*.txt freshness check found drift:", file=sys.stderr)
        for err in errors:
            print(f"  - {err}", file=sys.stderr)
        return 1

    print(
        f"PASSED: Docs, OpenAPI, Dockerfile, CHANGELOG & llms*.txt match "
        f"v{app_ver} (Go {go_ver}, kmp/bff@{bff_ver}, go-libs@{golibs_ver}, 23 SnippetTypes, 7 Verticals)."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
