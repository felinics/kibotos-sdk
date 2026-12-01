#!/usr/bin/env bash
# Verify that all Kibotos SDKs (TypeScript, Python, Go) and the kibo CLI share
# one identical lockstep version. Optionally assert they match an expected version.
#
# Usage:
#   ./scripts/check-versions.sh            # assert all packages match each other
#   ./scripts/check-versions.sh 0.2.0      # assert all packages equal 0.2.0
#   ./scripts/check-versions.sh v0.2.0     # leading 'v' is stripped automatically

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
EXPECTED="${1:-}"
EXPECTED="${EXPECTED#v}"

python3 - "$REPO_ROOT" "$EXPECTED" <<'PY'
import json
import pathlib
import re
import sys
import tomllib

repo = pathlib.Path(sys.argv[1])
expected = sys.argv[2]

def extract_regex(rel_path: str, pattern: str) -> str:
    text = (repo / rel_path).read_text(encoding="utf-8")
    m = re.search(pattern, text, re.MULTILINE)
    if not m:
        raise RuntimeError(f"Could not find version matching {pattern!r} in {rel_path}")
    return m.group(1)

ts_pkg = json.loads((repo / "sdks/typescript/package.json").read_text(encoding="utf-8"))["version"]
py_pkg = tomllib.load((repo / "sdks/python/pyproject.toml").open("rb"))["project"]["version"]

versions = [
    ("sdks/typescript/package.json", ts_pkg),
    ("sdks/typescript/src/http.ts", extract_regex("sdks/typescript/src/http.ts", r"export const SDK_VERSION = '([^']+)';")),
    ("sdks/python/pyproject.toml", py_pkg),
    ("sdks/python/src/kibotos/_transport.py", extract_regex("sdks/python/src/kibotos/_transport.py", r'SDK_VERSION:\s*Final\[str\]\s*=\s*"([^"]+)"')),
    ("sdks/go/client.go", extract_regex("sdks/go/client.go", r'^\s*Version\s*=\s*"([^"]+)"')),
    ("cli/cmd/kibo/main.go", extract_regex("cli/cmd/kibo/main.go", r'^\s*version\s*=\s*"([^"]+)"')),
    ("cli/internal/cli/root.go", extract_regex("cli/internal/cli/root.go", r'build\.Version\s*=\s*"([^"]+)"')),
]

unique = sorted({v for _, v in versions})
for path, ver in versions:
    print(f"  {path:<42} {ver}")

errors = []
if len(unique) != 1:
    errors.append(f"Version mismatch across packages: found {unique}")
if expected and any(v != expected for _, v in versions):
    errors.append(f"Expected all packages to be at version {expected!r}")

if errors:
    for err in errors:
        print(f"ERROR: {err}", file=sys.stderr)
    sys.exit(1)

print(f"OK: All SDKs and kibo CLI are aligned at v{unique[0]}.")
PY
