#!/usr/bin/env python3
"""Extract structured release notes for a vX.Y.Z tag from CHANGELOG.md.

Used by .github/workflows/release.yml so GitHub Releases publish full release notes
plus zero-auth Go, Docker (GHCR), and cross-platform install snippets.
"""

from __future__ import annotations

import argparse
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent


def extract_section(changelog: str, tag: str) -> tuple[str | None, str]:
    ver = tag.lstrip("v")
    headings = list(re.finditer(r"^##\s+\[([^\n]+)$", changelog, re.M))
    matched_idx = None
    for idx, match in enumerate(headings):
        if f"[{ver}]" in match.group(0):
            matched_idx = idx
            break
    if matched_idx is None:
        return None, ver

    start = headings[matched_idx].end()
    end = headings[matched_idx + 1].start() if matched_idx + 1 < len(headings) else len(changelog)
    body = changelog[start:end].strip()
    body = re.sub(r"\n+---\s*$", "", body).strip()
    return body, ver


def build_footer(ver: str) -> str:
    return (
        "\n\n---\n\n"
        "### Install & Distribution Channels\n\n"
        "```bash\n"
        f"# Run distroless multi-arch OCI container image (linux/amd64, linux/arm64)\n"
        f"docker pull ghcr.io/abeta-dev/sdui-bff:{ver}\n"
        f"docker run -p 8085:8085 ghcr.io/abeta-dev/sdui-bff:{ver}\n\n"
        f"# Import Go module\n"
        f"go get github.com/abeta-dev/sdui-bff@v{ver}\n"
        "```\n\n"
        f"- **GHCR Multi-Arch Distroless Container**: `ghcr.io/abeta-dev/sdui-bff:{ver}`\n"
        f"- **Go Module Proxy**: https://pkg.go.dev/github.com/abeta-dev/sdui-bff@v{ver}\n"
        f"- **Cross-Platform Static Binaries**: Attached below (`linux`/`darwin`/`windows`, `amd64`/`arm64`) + `checksums.txt`\n"
        "- **Interactive API Docs & AI Index**: `http://localhost:8085/docs` · `http://localhost:8085/openapi.json` · `http://localhost:8085/llms.txt`\n"
    )


def main() -> int:
    parser = argparse.ArgumentParser(description="Extract GitHub Release notes from CHANGELOG.md.")
    parser.add_argument("--tag", required=True, help="Release tag (e.g., v0.5.0)")
    parser.add_argument("--out", required=True, help="Output markdown path")
    args = parser.parse_args()

    changelog = (ROOT / "CHANGELOG.md").read_text(encoding="utf-8")
    section, ver = extract_section(changelog, args.tag)
    if not section:
        print(f"WARNING: No CHANGELOG.md entry found for {args.tag}", file=sys.stderr)
        return 1

    full_notes = f"## Abeta SDUI Domain BFF `v{ver}`\n\n" + section + build_footer(ver)
    out_path = pathlib.Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(full_notes, encoding="utf-8")
    print(f"Wrote release notes for {args.tag} to {out_path} ({len(full_notes)} bytes)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
