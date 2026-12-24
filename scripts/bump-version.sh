#!/usr/bin/env bash
# Set the version of the SDKs (TypeScript, Python, Go) and the kibo CLI, which
# are released together. Each package keeps its version in one file, because it is
# published on its own; the code reads it from there. kibo has the version of the
# Go SDK.
#
# Usage:
#   ./scripts/bump-version.sh 0.3.0
#   ./scripts/bump-version.sh v0.3.0

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

RAW_VERSION="${1:-}"
if [[ -z "$RAW_VERSION" ]]; then
  echo "Usage: $0 <version> (e.g. 0.3.0)" >&2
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

def sub_once(rel_path: str, pattern: str) -> None:
    p = repo / rel_path
    text, count = re.subn(pattern, rf"\g<1>{ver}\g<2>", p.read_text(encoding="utf-8"), count=1, flags=re.MULTILINE)
    if count != 1:
        raise RuntimeError(f"No version in {rel_path}")
    p.write_text(text, encoding="utf-8")

sub_once("sdks/typescript/package.json", r'^(\s*"version":\s*")[^"]+(")')
sub_once("sdks/python/src/kibotos/_version.py", r'^(__version__ = ")[^"]+(")')
(repo / "sdks/go/VERSION").write_text(ver + "\n", encoding="utf-8")

# The install commands in the docs name the newest release.
if "-" not in ver:
    for doc in ("cli/README.md", "cli/docs/index.mdx"):
        sub_once(doc, r"(install\.sh \| sh -s -- --version )[0-9][0-9A-Za-z.-]*()")
PY

"${SCRIPT_DIR}/check-versions.sh" "$VERSION"
