#!/usr/bin/env bash
# End-to-end test suite for root install.sh against locally packaged release archives.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
INSTALL_SCRIPT="${REPO_ROOT}/install.sh"

# 1. POSIX syntax check
sh -n "$INSTALL_SCRIPT"
echo "PASS: sh -n install.sh"

# 2. Build a real archive for the host platform
HOST_OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
RAW_ARCH="$(uname -m)"
case "$RAW_ARCH" in
  x86_64 | amd64)
    if [[ "$HOST_OS" == "darwin" ]] && [[ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" == "1" ]]; then
      HOST_ARCH="arm64"
    else
      HOST_ARCH="amd64"
    fi
    ;;
  arm64 | aarch64) HOST_ARCH="arm64" ;;
  *)
    echo "Unsupported host arch for test: ${RAW_ARCH}" >&2
    exit 1
    ;;
esac

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/kibo-install-test.XXXXXX")"
SERVER_PID=""
cleanup() {
  if [[ -n "$SERVER_PID" ]]; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT INT TERM

DIST_DIR="${WORK_DIR}/dist"
VERSION="0.9.1"
VERSION="$VERSION" COMMIT="testcommit123" DATE="2026-12-01T00:00:00Z" \
  OUT_DIR="$DIST_DIR" TARGETS="${HOST_OS}/${HOST_ARCH}" \
  "${SCRIPT_DIR}/build-release.sh" >/dev/null

# 3. Start a local mock server mimicking GitHub /releases/latest redirect, Releases API, and Atom feed
PORT_FILE="${WORK_DIR}/port"
python3 - "$DIST_DIR" "$VERSION" "$PORT_FILE" <<'PY' &
import http.server
import json
import os
import socketserver
import sys

dist_dir, version, port_file = sys.argv[1], sys.argv[2], sys.argv[3]
tag = f"v{version}"

# Includes a prerelease, a draft, and body text containing deceptive JSON-like
# substrings to stress-test the pure POSIX awk fallback parser.
RELEASES_PRETTY = json.dumps([
    {
        "tag_name": "v0.10.0-rc.1",
        "draft": False,
        "prerelease": True,
        "author": {"login": "bot", "draft": False},
        "body": 'mentions "tag_name": "v9.9.9" and "draft": false',
    },
    {
        "tag_name": "v0.10.0",
        "draft": True,
        "prerelease": False,
        "body": "draft release",
    },
    {
        "draft": False,
        "prerelease": False,
        "tag_name": tag,
        "body": "stable unified release",
    },
    {
        "tag_name": "v0.8.0",
        "draft": False,
        "prerelease": False,
        "body": "older release",
    },
], indent=2).encode("utf-8")

RELEASES_MINIFIED = json.dumps(json.loads(RELEASES_PRETTY), separators=(",", ":")).encode("utf-8")

ATOM_XML = f"""<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <link rel="alternate" type="text/html" href="https://github.com/felinics/kibotos-sdk/releases/tag/v0.10.0-rc.1"/>
  </entry>
  <entry>
    <link rel="alternate" type="text/html" href="https://github.com/felinics/kibotos-sdk/releases/tag/v{version}"/>
  </entry>
</feed>
""".encode("utf-8")


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def _send(self, code, body, content_type="application/octet-stream", head_only=False):
        self.send_response(code)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        if not head_only:
            self.wfile.write(body)

    def _handle(self, head_only=False):
        path = self.path.split("?", 1)[0]

        # Primary mode: /releases/latest redirects to /releases/tag/v<version>
        if path == "/felinics/kibotos-sdk/releases/latest":
            self.send_response(302)
            self.send_header("Location", f"/felinics/kibotos-sdk/releases/tag/{tag}")
            self.end_headers()
            return
        if path == f"/felinics/kibotos-sdk/releases/tag/{tag}":
            self._send(200, b"ok", "text/html", head_only=head_only)
            return

        # Fallback mode: /no-redirect disables /releases/latest redirect to exercise API & Atom paths
        if path == "/no-redirect/felinics/kibotos-sdk/releases/latest":
            self._send(404, b"no redirect", "text/plain", head_only=head_only)
            return
        if path == "/no-redirect/felinics/kibotos-sdk/releases.atom":
            self._send(200, ATOM_XML, "application/atom+xml", head_only=head_only)
            return

        if path == "/api-pretty/repos/felinics/kibotos-sdk/releases":
            self._send(200, RELEASES_PRETTY, "application/json", head_only=head_only)
            return
        if path == "/api-minified/repos/felinics/kibotos-sdk/releases":
            self._send(200, RELEASES_MINIFIED, "application/json", head_only=head_only)
            return
        if path == "/api-ratelimit/repos/felinics/kibotos-sdk/releases":
            self._send(403, b'{"message":"API rate limit exceeded"}', "application/json", head_only=head_only)
            return

        bad_prefix = f"/bad-checksum/felinics/kibotos-sdk/releases/download/{tag}/"
        if path.startswith(bad_prefix):
            fname = path[len(bad_prefix):]
            if fname == "SHA256SUMS":
                bad = f"0000000000000000000000000000000000000000000000000000000000000000  kibo_{version}_{os.uname().sysname.lower()}_amd64.tar.gz\n"
                bad += f"0000000000000000000000000000000000000000000000000000000000000000  kibo_{version}_{os.uname().sysname.lower()}_arm64.tar.gz\n"
                self._send(200, bad.encode("utf-8"), "text/plain", head_only=head_only)
                return
            fpath = os.path.join(dist_dir, fname)
            if os.path.isfile(fpath):
                with open(fpath, "rb") as fh:
                    self._send(200, fh.read(), head_only=head_only)
                return

        for dl_prefix in (
            f"/felinics/kibotos-sdk/releases/download/{tag}/",
            f"/no-redirect/felinics/kibotos-sdk/releases/download/{tag}/",
        ):
            if path.startswith(dl_prefix):
                fname = path[len(dl_prefix):]
                fpath = os.path.join(dist_dir, fname)
                if os.path.isfile(fpath):
                    with open(fpath, "rb") as fh:
                        self._send(200, fh.read(), head_only=head_only)
                    return

        self._send(404, b"not found", "text/plain", head_only=head_only)

    def do_GET(self):
        self._handle(head_only=False)

    def do_HEAD(self):
        self._handle(head_only=True)


class ReusableTCPServer(socketserver.TCPServer):
    allow_reuse_address = True


with ReusableTCPServer(("127.0.0.1", 0), Handler) as httpd:
    port = httpd.server_address[1]
    with open(port_file, "w", encoding="utf-8") as fh:
        fh.write(str(port))
    httpd.serve_forever()
PY
SERVER_PID=$!

for _ in $(seq 1 50); do
  [[ -s "$PORT_FILE" ]] && break
  sleep 0.1
done
PORT="$(cat "$PORT_FILE")"
BASE_URL="http://127.0.0.1:${PORT}"

verify_installed_binary() {
  local bin_path="$1"
  [[ -x "$bin_path" ]] || { echo "FAIL: binary missing or not executable: $bin_path" >&2; exit 1; }
  local got_ver
  got_ver="$("$bin_path" version -q)"
  if [[ "$got_ver" != "$VERSION" ]]; then
    echo "FAIL: expected version ${VERSION}, got ${got_ver}" >&2
    exit 1
  fi
}

run_checked() {
  local label="$1"
  shift
  local log_file="${WORK_DIR}/last-test.log"
  if ! "$@" >"$log_file" 2>&1; then
    echo "FAIL: ${label}" >&2
    cat "$log_file" >&2
    exit 1
  fi
}

# Test A: Primary /releases/latest redirect (zero GitHub API calls)
DIR_A="${WORK_DIR}/bin-a"
run_checked "Test A (/releases/latest redirect)" env \
  KIBO_INSTALL_GITHUB_URL="$BASE_URL" \
  KIBO_INSTALL_GITHUB_API_URL="${BASE_URL}/api-ratelimit" \
  sh "$INSTALL_SCRIPT" --dir "$DIR_A"
verify_installed_binary "${DIR_A}/kibo"
echo "PASS: /releases/latest redirect discovery (no API calls needed)"

# Test B: GitHub API fallback (skips prereleases and drafts)
DIR_B="${WORK_DIR}/bin-b"
run_checked "Test B (GitHub API fallback)" env \
  KIBO_INSTALL_GITHUB_URL="${BASE_URL}/no-redirect" \
  KIBO_INSTALL_GITHUB_API_URL="${BASE_URL}/api-pretty" \
  sh "$INSTALL_SCRIPT" --dir "$DIR_B"
verify_installed_binary "${DIR_B}/kibo"
echo "PASS: GitHub API fallback discovery (skips prereleases and drafts)"

# Test C: Pure POSIX awk fallback (no python3 / jq in PATH) on BOTH pretty and minified JSON
SHIM_BIN="${WORK_DIR}/shim-bin"
mkdir -p "$SHIM_BIN"
for tool in sh awk sed grep tr tar gzip gunzip cp mv rm mkdir mktemp chmod find head uname id basename cat curl wget sha256sum shasum openssl sysctl; do
  if p="$(command -v "$tool" 2>/dev/null)"; then
    ln -sf "$p" "${SHIM_BIN}/${tool}"
  fi
done

DIR_C1="${WORK_DIR}/bin-c1"
run_checked "Test C1 (awk pretty JSON)" env \
  PATH="$SHIM_BIN" \
  KIBO_INSTALL_GITHUB_URL="${BASE_URL}/no-redirect" \
  KIBO_INSTALL_GITHUB_API_URL="${BASE_URL}/api-pretty" \
  sh "$INSTALL_SCRIPT" --dir "$DIR_C1"
verify_installed_binary "${DIR_C1}/kibo"
echo "PASS: pure POSIX awk JSON parser (pretty JSON, without python3/jq)"

DIR_C2="${WORK_DIR}/bin-c2"
run_checked "Test C2 (awk minified JSON)" env \
  PATH="$SHIM_BIN" \
  KIBO_INSTALL_GITHUB_URL="${BASE_URL}/no-redirect" \
  KIBO_INSTALL_GITHUB_API_URL="${BASE_URL}/api-minified" \
  sh "$INSTALL_SCRIPT" --dir "$DIR_C2"
verify_installed_binary "${DIR_C2}/kibo"
echo "PASS: pure POSIX awk JSON parser (minified JSON, without python3/jq)"

# Test D: Atom feed fallback when both /releases/latest and GitHub API fail
DIR_D="${WORK_DIR}/bin-d"
run_checked "Test D (Atom fallback)" env \
  KIBO_INSTALL_GITHUB_URL="${BASE_URL}/no-redirect" \
  KIBO_INSTALL_GITHUB_API_URL="${BASE_URL}/api-ratelimit" \
  sh "$INSTALL_SCRIPT" --dir "$DIR_D"
verify_installed_binary "${DIR_D}/kibo"
echo "PASS: releases.atom fallback when redirect and API both fail"

# Test E: Explicit pinned version (`v0.9.1`) via piped `sh -s --`
DIR_E="${WORK_DIR}/bin-e"
run_checked "Test E (piped explicit version)" bash -c \
  'cat "$1" | KIBO_INSTALL_GITHUB_URL="$2" sh -s -- --version "v$3" --dir "$4"' _ \
  "$INSTALL_SCRIPT" "$BASE_URL" "$VERSION" "$DIR_E"
verify_installed_binary "${DIR_E}/kibo"
echo "PASS: piped execution with explicit --version v${VERSION}"

# Test F: Checksum mismatch MUST fail and NOT install the binary
DIR_F="${WORK_DIR}/bin-f"
if KIBO_INSTALL_GITHUB_URL="${BASE_URL}/bad-checksum" \
  sh "$INSTALL_SCRIPT" --version "$VERSION" --dir "$DIR_F" >/dev/null 2>&1; then
  echo "FAIL: installer succeeded despite SHA-256 mismatch" >&2
  exit 1
fi
if [[ -e "${DIR_F}/kibo" ]]; then
  echo "FAIL: binary was left behind after SHA-256 mismatch" >&2
  exit 1
fi
echo "PASS: SHA-256 mismatch aborts cleanly without installing"

# Test G: a failed write names its reason and leaves nothing behind
FAIL_BIN="${WORK_DIR}/fail-bin"
mkdir -p "$FAIL_BIN"
cat >"${FAIL_BIN}/cp" <<'SH'
#!/bin/sh
echo partial >"$2"
echo "cp: error writing '$2': No space left on device" >&2
exit 1
SH
chmod +x "${FAIL_BIN}/cp"
DIR_G="${WORK_DIR}/bin-g"
if PATH="${FAIL_BIN}:$PATH" KIBO_INSTALL_GITHUB_URL="$BASE_URL" \
  sh "$INSTALL_SCRIPT" --version "$VERSION" --dir "$DIR_G" >"${WORK_DIR}/full.log" 2>&1; then
  echo "FAIL: installer succeeded on a full disk" >&2
  exit 1
fi
if ! grep -q "No space left on device. Free some disk space" "${WORK_DIR}/full.log" || grep -q sudo "${WORK_DIR}/full.log"; then
  echo "FAIL: a full disk is not reported as such" >&2
  cat "${WORK_DIR}/full.log" >&2
  exit 1
fi
if [[ -n "$(ls -A "$DIR_G")" ]]; then
  echo "FAIL: a partial file was left behind on a full disk" >&2
  exit 1
fi

DIR_H="${WORK_DIR}/bin-h"
echo "a file" >"$DIR_H"
if KIBO_INSTALL_GITHUB_URL="$BASE_URL" \
  sh "$INSTALL_SCRIPT" --version "$VERSION" --dir "${DIR_H}/bin" >"${WORK_DIR}/dir.log" 2>&1; then
  echo "FAIL: installer succeeded below a file" >&2
  exit 1
fi
if ! grep -q "Cannot create directory .*: Not a directory. Re-run with a writable directory" "${WORK_DIR}/dir.log"; then
  echo "FAIL: the reason of a failed mkdir is not reported" >&2
  cat "${WORK_DIR}/dir.log" >&2
  exit 1
fi
echo "PASS: failed writes name their reason"

echo "All install.sh tests passed!"
