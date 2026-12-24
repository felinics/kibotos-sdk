#!/usr/bin/env bash
# Verify that all Kibotos SDKs (TypeScript, Python, Go) and the kibo CLI share
# one identical lockstep version. Optionally assert they match an expected version.
#
# Usage:
#   ./scripts/check-versions.sh            # assert all packages match each other
#   ./scripts/check-versions.sh 0.3.0      # assert all packages equal 0.3.0
#   ./scripts/check-versions.sh v0.3.0     # leading 'v' is stripped automatically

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

repo = pathlib.Path(sys.argv[1])
expected = sys.argv[2]

def read(rel_path: str) -> str:
    return (repo / rel_path).read_text(encoding="utf-8")

python_version = re.search(r'^__version__ = "([^"]+)"', read("sdks/python/src/kibotos/_version.py"), re.MULTILINE)
if not python_version:
    raise RuntimeError("No version in sdks/python/src/kibotos/_version.py")

# The version of kibo is that of the Go SDK.
versions = [
    ("sdks/typescript/package.json", json.loads(read("sdks/typescript/package.json"))["version"]),
    ("sdks/python/src/kibotos/_version.py", python_version.group(1)),
    ("sdks/go/VERSION", read("sdks/go/VERSION").strip()),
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
