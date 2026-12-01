#!/usr/bin/env bash
# Cross-compile and package release archives + SHA256SUMS for the `kibo` CLI.
#
# Environment variables:
#   VERSION   Required semantic version without prefix (e.g. 0.1.0; cli/v and v prefixes are stripped)
#   COMMIT    Optional git commit SHA (defaults to `git rev-parse HEAD`)
#   DATE      Optional RFC3339 UTC build timestamp (defaults to current UTC time)
#   OUT_DIR   Output directory (defaults to <repo-root>/dist/cli)
#   TARGETS   Space-separated goos/goarch pairs (defaults to linux/darwin/windows x amd64/arm64)

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
CLI_DIR="${REPO_ROOT}/cli"

RAW_VERSION="${VERSION:-${1:-}}"
if [[ -z "$RAW_VERSION" ]]; then
  echo "Usage: VERSION=0.1.0 $0" >&2
  exit 1
fi

VERSION="${RAW_VERSION#cli/}"
VERSION="${VERSION#v}"

COMMIT="${COMMIT:-$(git -C "$REPO_ROOT" rev-parse HEAD 2>/dev/null || echo "unknown")}"
DATE="${DATE:-$(date -u +"%Y-%m-%dT%H:%M:%SZ")}"
OUT_DIR="${OUT_DIR:-${REPO_ROOT}/dist/cli}"
TARGETS="${TARGETS:-linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64}"

LDFLAGS="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.date=${DATE}"

rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR"
OUT_DIR="$(cd "$OUT_DIR" && pwd)"

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/kibo-release.XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT INT TERM

create_zip() {
  local src_dir="$1"
  local dest_zip="$2"
  if command -v zip >/dev/null 2>&1; then
    (cd "$src_dir" && zip -q -r "$dest_zip" .)
  elif command -v python3 >/dev/null 2>&1; then
    python3 - "$src_dir" "$dest_zip" <<'PY'
import os
import sys
import zipfile

src_dir, dest_zip = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(dest_zip, "w", compression=zipfile.ZIP_DEFLATED) as zf:
    for root, _, files in os.walk(src_dir):
        for name in sorted(files):
            full = os.path.join(root, name)
            rel = os.path.relpath(full, src_dir)
            zf.write(full, rel)
PY
  else
    echo "Error: neither 'zip' nor 'python3' is available to create ${dest_zip}" >&2
    exit 1
  fi
}

echo "Building kibo v${VERSION} (commit=${COMMIT}, date=${DATE}) -> ${OUT_DIR}"

for target in $TARGETS; do
  goos="${target%/*}"
  goarch="${target#*/}"

  ext=""
  if [[ "$goos" == "windows" ]]; then
    ext=".exe"
  fi

  stage_dir="${WORK_DIR}/kibo_${VERSION}_${goos}_${goarch}"
  mkdir -p "$stage_dir"

  echo "  -> ${goos}/${goarch}"
  (
    cd "$CLI_DIR"
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
      go build -trimpath -ldflags "$LDFLAGS" -o "${stage_dir}/kibo${ext}" ./cmd/kibo
  )

  cp "${REPO_ROOT}/LICENSE" "${stage_dir}/LICENSE"
  cp "${CLI_DIR}/README.md" "${stage_dir}/README.md"
  cp "${CLI_DIR}/CHANGELOG.md" "${stage_dir}/CHANGELOG.md"

  archive_base="kibo_${VERSION}_${goos}_${goarch}"
  if [[ "$goos" == "windows" ]]; then
    create_zip "$stage_dir" "${OUT_DIR}/${archive_base}.zip"
  else
    COPYFILE_DISABLE=1 tar -czf "${OUT_DIR}/${archive_base}.tar.gz" -C "$stage_dir" kibo LICENSE README.md CHANGELOG.md
  fi
done

(
  cd "$OUT_DIR"
  files=(kibo_*)
  if command -v sha256sum >/dev/null 2>&1; then
    LC_ALL=C sha256sum "${files[@]}" | LC_ALL=C sort -k2 > SHA256SUMS
  elif command -v shasum >/dev/null 2>&1; then
    LC_ALL=C shasum -a 256 "${files[@]}" | LC_ALL=C sort -k2 > SHA256SUMS
  else
    echo "Error: neither 'sha256sum' nor 'shasum' is available." >&2
    exit 1
  fi
)

echo "Generated artifacts in ${OUT_DIR}:"
ls -la "$OUT_DIR"
echo ""
echo "SHA256SUMS:"
cat "${OUT_DIR}/SHA256SUMS"
