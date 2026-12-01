#!/usr/bin/env bash
# Bump all Kibotos SDKs (TypeScript, Python, Go) and the kibo CLI together in lockstep.
#
# Usage:
#   ./scripts/bump-version.sh 0.2.0
#   ./scripts/bump-version.sh v0.2.0

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

RAW_VERSION="${1:-}"
if [[ -z "$RAW_VERSION" ]]; then
  echo "Usage: $0 <version> (e.g. 0.2.0)" >&2
  exit 1
fi

VERSION="${RAW_VERSION#v}"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
  echo "Error: invalid SemVer version '${RAW_VERSION}'. Expected X.Y.Z or X.Y.Z-prerelease." >&2
  exit 1
fi

python3 - "$REPO_ROOT" "$VERSION" <<'PY'
import pathlib
import re
import sys

repo = pathlib.Path(sys.argv[1])
ver = sys.argv[2]

def sub_once(rel_path: str, pattern: str, replacement: str) -> None:
    p = repo / rel_path
    text = p.read_text(encoding="utf-8")
    new_text, count = re.subn(pattern, replacement, text, count=1, flags=re.MULTILINE)
    if count != 1:
        raise RuntimeError(f"Expected 1 match in {rel_path}, got {count}")
    p.write_text(new_text, encoding="utf-8")

sub_once("sdks/typescript/package.json", r'^(\s*"version":\s*")[^"]+(")', rf'\g<1>{ver}\g<2>')
sub_once("sdks/typescript/src/http.ts", r"^(export const SDK_VERSION = ')[^']+(';)", rf"\g<1>{ver}\g<2>")
sub_once("sdks/python/pyproject.toml", r'^(version\s*=\s*")[^"]+(")', rf'\g<1>{ver}\g<2>')
sub_once("sdks/python/src/kibotos/_transport.py", r'^(SDK_VERSION:\s*Final\[str\]\s*=\s*")[^"]+(")', rf'\g<1>{ver}\g<2>')
sub_once("sdks/go/client.go", r'^(\s*Version\s*=\s*")[^"]+(")', rf'\g<1>{ver}\g<2>')
sub_once("cli/cmd/kibo/main.go", r'^(\s*version\s*=\s*")[^"]+(")', rf'\g<1>{ver}\g<2>')
sub_once("cli/internal/cli/root.go", r'^(\s*build\.Version\s*=\s*")[^"]+(")', rf'\g<1>{ver}\g<2>')

# Keep Go SDK docs User-Agent example aligned with the current version.
go_docs = repo / "sdks/go/docs/index.mdx"
if go_docs.is_file():
    text = go_docs.read_text(encoding="utf-8")
    updated = re.sub(r'"kibotos-go/[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?"', f'"kibotos-go/{ver}"', text)
    if updated != text:
        go_docs.write_text(updated, encoding="utf-8")
PY

"${SCRIPT_DIR}/check-versions.sh" "$VERSION"
