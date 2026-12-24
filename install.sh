#!/bin/sh
# Official installer for the Kibotos CLI (`kibo`).
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/felinics/kibotos-sdk/main/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/felinics/kibotos-sdk/main/install.sh | sh -s -- --version 0.2.0
#   curl -fsSL https://raw.githubusercontent.com/felinics/kibotos-sdk/main/install.sh | sh -s -- --dir /usr/local/bin
#
# Environment variables:
#   KIBO_VERSION                 Install a specific version (e.g. 0.2.0 or v0.2.0)
#   KIBO_INSTALL_DIR             Target directory (default: ~/.local/bin, or /usr/local/bin as root)
#   KIBO_INSTALL_NO_VERIFY       Set to 1 to skip SHA256SUMS verification
#   KIBO_INSTALL_REPO            Override GitHub repository (default: felinics/kibotos-sdk)
#   KIBO_INSTALL_GITHUB_URL      Override GitHub web base URL (default: https://github.com)
#   KIBO_INSTALL_GITHUB_API_URL  Override GitHub API base URL (default: https://api.github.com)
#   GITHUB_TOKEN / GH_TOKEN      Optional token used only for GitHub API fallback requests

set -eu

BINARY_NAME="kibo"
TAG_PREFIX="v"
DEFAULT_REPO="felinics/kibotos-sdk"
DEFAULT_GITHUB_URL="https://github.com"
DEFAULT_GITHUB_API_URL="https://api.github.com"

TMP_DIR=""
TMP_INSTALL_FILE=""

cleanup() {
  if [ -n "${TMP_INSTALL_FILE:-}" ] && [ -e "$TMP_INSTALL_FILE" ]; then
    rm -f "$TMP_INSTALL_FILE"
  fi
  if [ -n "${TMP_DIR:-}" ] && [ -d "$TMP_DIR" ]; then
    rm -rf "$TMP_DIR"
  fi
}

trap cleanup EXIT INT TERM

log() {
  printf '%s\n' "$*" >&2
}

die() {
  printf 'Error: %s\n' "$*" >&2
  exit 1
}

# die_write reports a failed write with the reason that the system gave.
die_write() {
  case "$2" in
    *"No space left"* | *"quota exceeded"*)
      die "$1: ${2##*: }. Free some disk space, then run the installer again."
      ;;
    *)
      die "$1: ${2##*: }. Re-run with a writable directory (e.g. --dir \"\$HOME/.local/bin\") or with sudo."
      ;;
  esac
}

usage() {
  cat >&2 <<'EOF'
Install the official Kibotos CLI (kibo) from GitHub Releases.

Usage:
  install.sh [options]

Options:
  --version <ver>   Install a specific version (e.g. 0.2.0 or v0.2.0)
  --dir <path>      Installation directory (default: ~/.local/bin, or /usr/local/bin as root)
  --no-verify       Skip SHA256SUMS checksum verification
  -h, --help        Show this help message

Environment variables:
  KIBO_VERSION                 Same as --version
  KIBO_INSTALL_DIR             Same as --dir
  KIBO_INSTALL_NO_VERIFY       Set to 1 to skip checksum verification
  GITHUB_TOKEN / GH_TOKEN      Optional token for GitHub API fallback requests
EOF
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1
}

detect_downloader() {
  if need_cmd curl; then
    printf '%s' "curl"
  elif need_cmd wget; then
    printf '%s' "wget"
  else
    die "Either 'curl' or 'wget' is required to download ${BINARY_NAME}."
  fi
}

# Fetch a URL to stdout or to a destination file ($2).
# When $3 is "github-api", attach GitHub API headers and optional GITHUB_TOKEN/GH_TOKEN.
http_get() {
  url="$1"
  dest="${2:-}"
  mode="${3:-download}"
  token=""
  if [ "$mode" = "github-api" ]; then
    token="${GITHUB_TOKEN:-${GH_TOKEN:-}}"
  fi

  if [ "$DOWNLOADER" = "curl" ]; then
    if [ "$mode" = "github-api" ]; then
      if [ -n "$token" ]; then
        if [ -n "$dest" ]; then
          curl -fsSL \
            -H "Accept: application/vnd.github+json" \
            -H "X-GitHub-Api-Version: 2022-11-28" \
            -H "User-Agent: kibo-installer" \
            -H "Authorization: Bearer ${token}" \
            -o "$dest" "$url"
        else
          curl -fsSL \
            -H "Accept: application/vnd.github+json" \
            -H "X-GitHub-Api-Version: 2022-11-28" \
            -H "User-Agent: kibo-installer" \
            -H "Authorization: Bearer ${token}" \
            "$url"
        fi
      else
        if [ -n "$dest" ]; then
          curl -fsSL \
            -H "Accept: application/vnd.github+json" \
            -H "X-GitHub-Api-Version: 2022-11-28" \
            -H "User-Agent: kibo-installer" \
            -o "$dest" "$url"
        else
          curl -fsSL \
            -H "Accept: application/vnd.github+json" \
            -H "X-GitHub-Api-Version: 2022-11-28" \
            -H "User-Agent: kibo-installer" \
            "$url"
        fi
      fi
    else
      if [ -n "$dest" ]; then
        curl -fsSL -H "User-Agent: kibo-installer" -o "$dest" "$url"
      else
        curl -fsSL -H "User-Agent: kibo-installer" "$url"
      fi
    fi
  else
    if [ "$mode" = "github-api" ]; then
      if [ -n "$token" ]; then
        if [ -n "$dest" ]; then
          wget -qO "$dest" \
            --header="Accept: application/vnd.github+json" \
            --header="X-GitHub-Api-Version: 2022-11-28" \
            --header="User-Agent: kibo-installer" \
            --header="Authorization: Bearer ${token}" \
            "$url"
        else
          wget -qO- \
            --header="Accept: application/vnd.github+json" \
            --header="X-GitHub-Api-Version: 2022-11-28" \
            --header="User-Agent: kibo-installer" \
            --header="Authorization: Bearer ${token}" \
            "$url"
        fi
      else
        if [ -n "$dest" ]; then
          wget -qO "$dest" \
            --header="Accept: application/vnd.github+json" \
            --header="X-GitHub-Api-Version: 2022-11-28" \
            --header="User-Agent: kibo-installer" \
            "$url"
        else
          wget -qO- \
            --header="Accept: application/vnd.github+json" \
            --header="X-GitHub-Api-Version: 2022-11-28" \
            --header="User-Agent: kibo-installer" \
            "$url"
        fi
      fi
    else
      if [ -n "$dest" ]; then
        wget -qO "$dest" --header="User-Agent: kibo-installer" "$url"
      else
        wget -qO- --header="User-Agent: kibo-installer" "$url"
      fi
    fi
  fi
}

detect_os() {
  raw_os="$(uname -s 2>/dev/null || printf 'unknown')"
  case "$raw_os" in
    Linux)
      printf '%s' "linux"
      ;;
    Darwin)
      printf '%s' "darwin"
      ;;
    MINGW* | MSYS* | CYGWIN*)
      die "Windows is not supported by install.sh. Download the Windows .zip archive from ${GITHUB_URL}/${REPO}/releases."
      ;;
    *)
      die "Unsupported operating system: ${raw_os}. Pre-built binaries are available for linux, darwin, and windows at ${GITHUB_URL}/${REPO}/releases."
      ;;
  esac
}

detect_arch() {
  os_name="$1"
  raw_arch="$(uname -m 2>/dev/null || printf 'unknown')"
  case "$raw_arch" in
    x86_64 | amd64)
      if [ "$os_name" = "darwin" ] && need_cmd sysctl; then
        if [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || printf '0')" = "1" ]; then
          printf '%s' "arm64"
          return
        fi
      fi
      printf '%s' "amd64"
      ;;
    arm64 | aarch64)
      printf '%s' "arm64"
      ;;
    *)
      die "Unsupported CPU architecture: ${raw_arch}. Pre-built binaries are available for amd64 and arm64 at ${GITHUB_URL}/${REPO}/releases."
      ;;
  esac
}

normalize_version() {
  v="$1"
  v="${v#v}"
  if [ -z "$v" ]; then
    die "Version cannot be empty."
  fi
  case "$v" in
    */* | *[[:space:]]* | *\?* | *\#*)
      die "Invalid version string: ${1}"
      ;;
  esac
  printf '%s' "$v"
}

# Primary discovery (no GitHub API rate limit): follow the HTTP redirect on
# /releases/latest -> /releases/tag/vX.Y.Z.
resolve_latest_from_redirect() {
  latest_url="${GITHUB_URL}/${REPO}/releases/latest"
  final_url=""
  if [ "$DOWNLOADER" = "curl" ]; then
    final_url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' -H "User-Agent: kibo-installer" "$latest_url" 2>/dev/null || true)"
  else
    final_url="$(wget --spider -S --header="User-Agent: kibo-installer" "$latest_url" 2>&1 \
      | awk 'tolower($1) == "location:" { loc = $2 } END { gsub(/\r$/, "", loc); print loc }')"
  fi

  case "$final_url" in
    */releases/tag/v*)
      tag="${final_url##*/releases/tag/}"
      tag="${tag%%\?*}"
      tag="${tag%%\#*}"
      case "$tag" in
        */* | "")
          return 1
          ;;
        v*)
          printf '%s\n' "$tag"
          return 0
          ;;
      esac
      ;;
  esac
  return 1
}

# Parse a GitHub Releases API JSON array from file $1 and print the first
# published, non-draft, non-prerelease tag starting with "v" (without '/').
extract_latest_tag_from_json() {
  json_file="$1"

  if need_cmd python3; then
    python3 - "$json_file" "$TAG_PREFIX" <<'PY'
import json
import sys

path, prefix = sys.argv[1], sys.argv[2]
with open(path, "r", encoding="utf-8") as fh:
    data = json.load(fh)
if not isinstance(data, list):
    sys.exit(2)
for rel in data:
    if not isinstance(rel, dict):
        continue
    if rel.get("draft") or rel.get("prerelease"):
        continue
    tag = rel.get("tag_name")
    if isinstance(tag, str) and tag.startswith(prefix) and "/" not in tag:
        print(tag)
        break
PY
    return
  fi

  if need_cmd jq; then
    jq -r --arg prefix "$TAG_PREFIX" '
      if type != "array" then error("expected array") else . end
      | map(select((.draft | not) and (.prerelease | not) and ((.tag_name // "") | startswith($prefix)) and (((.tag_name // "") | contains("/")) | not)))
      | .[0].tag_name // ""
    ' "$json_file"
    return
  fi

  # Pure POSIX awk fallback: tracks JSON object depth and string literals so
  # nested objects or release body text cannot spoof top-level release fields.
  awk -v prefix="$TAG_PREFIX" '
    BEGIN {
      RS = "\n"
      depth = 0
      in_str = 0
      esc = 0
      expect_val = 0
      reading_key = 0
      reading_val = 0
      key = ""
      val = ""
      cur_tag = ""
      cur_draft = ""
      cur_pre = ""
      found = 0
    }
    function flush_release() {
      if (!found && cur_tag != "" && index(cur_tag, prefix) == 1 && index(cur_tag, "/") == 0 && cur_draft == "false" && cur_pre == "false") {
        print cur_tag
        found = 1
      }
      cur_tag = ""
      cur_draft = ""
      cur_pre = ""
    }
    function record_field(k, v) {
      if (k == "tag_name") cur_tag = v
      else if (k == "draft") cur_draft = v
      else if (k == "prerelease") cur_pre = v
    }
    {
      if (found) next
      n = length($0)
      for (i = 1; i <= n; i++) {
        c = substr($0, i, 1)
        if (in_str) {
          if (esc) {
            if (reading_key) key = key c
            else if (reading_val) val = val c
            esc = 0
            continue
          }
          if (c == "\\") {
            esc = 1
            continue
          }
          if (c == "\"") {
            in_str = 0
            if (reading_key) {
              reading_key = 0
            } else if (reading_val) {
              reading_val = 0
              record_field(key, val)
              key = ""
              val = ""
              expect_val = 0
            }
            continue
          }
          if (reading_key) key = key c
          else if (reading_val) val = val c
          continue
        }

        if (expect_val && depth == 1 && reading_val == 2) {
          if (c ~ /[a-zA-Z0-9._+-]/) {
            val = val c
            continue
          } else {
            record_field(key, val)
            key = ""
            val = ""
            expect_val = 0
            reading_val = 0
          }
        }

        if (c == "\"") {
          in_str = 1
          if (depth == 1) {
            if (expect_val) {
              reading_val = 1
              val = ""
            } else {
              reading_key = 1
              key = ""
            }
          }
        } else if (c == "{") {
          if (depth == 1 && expect_val) {
            key = ""
            expect_val = 0
          }
          depth++
          if (depth == 1) {
            cur_tag = ""
            cur_draft = ""
            cur_pre = ""
            key = ""
            expect_val = 0
          }
        } else if (c == "}") {
          if (depth == 1) {
            flush_release()
            if (found) exit 0
          }
          if (depth > 0) depth--
          key = ""
          expect_val = 0
        } else if (c == "[") {
          if (depth == 1 && expect_val) {
            key = ""
            expect_val = 0
          }
          if (depth >= 1) depth++
        } else if (c == "]") {
          if (depth > 1) depth--
        } else if (c == ":" && depth == 1 && key != "") {
          expect_val = 1
        } else if (c == "," && depth == 1) {
          key = ""
          val = ""
          expect_val = 0
          reading_val = 0
        } else if (depth == 1 && expect_val && c ~ /[tfn0-9-]/) {
          reading_val = 2
          val = c
        }
      }
      if (expect_val && depth == 1 && reading_val == 2) {
        record_field(key, val)
        key = ""
        val = ""
        expect_val = 0
        reading_val = 0
      }
    }
  ' "$json_file"
}

json_array_is_empty() {
  json_file="$1"
  stripped="$(tr -d ' \t\r\n' < "$json_file")"
  [ "$stripped" = "[]" ]
}

# Fallback using GitHub's public Atom feed when /releases/latest and API fail.
resolve_latest_from_atom() {
  atom_file="$TMP_DIR/releases.atom"
  atom_url="${GITHUB_URL}/${REPO}/releases.atom"
  if ! http_get "$atom_url" "$atom_file" "download" 2>/dev/null; then
    return 1
  fi
  # Match release tag hrefs like releases/tag/v0.2.0 and skip prereleases ('-').
  awk '
    {
      line = $0
      while (match(line, /\/releases\/tag\/v[^"<> \t\r\n\/%]+/)) {
        tag = substr(line, RSTART + 14, RLENGTH - 14)
        if (index(tag, "-") == 0) {
          print tag
          exit 0
        }
        line = substr(line, RSTART + RLENGTH)
      }
    }
  ' "$atom_file"
}

resolve_latest_version() {
  redirect_tag="$(resolve_latest_from_redirect || true)"
  if [ -n "$redirect_tag" ]; then
    normalize_version "$redirect_tag"
    return 0
  fi

  page=1
  api_failed=0
  while [ "$page" -le 5 ]; do
    json_file="$TMP_DIR/releases-page-${page}.json"
    api_url="${GITHUB_API_URL}/repos/${REPO}/releases?per_page=100&page=${page}"
    if ! http_get "$api_url" "$json_file" "github-api" 2>/dev/null; then
      api_failed=1
      break
    fi

    tag="$(extract_latest_tag_from_json "$json_file" 2>/dev/null || true)"
    if [ -n "$tag" ]; then
      normalize_version "$tag"
      return 0
    fi

    if json_array_is_empty "$json_file"; then
      break
    fi

    page=$((page + 1))
  done

  if [ "$api_failed" -eq 1 ]; then
    log "GitHub API request failed (possibly rate-limited); falling back to releases.atom..."
    atom_tag="$(resolve_latest_from_atom || true)"
    if [ -n "$atom_tag" ]; then
      normalize_version "$atom_tag"
      return 0
    fi
    die "Failed to determine the latest ${BINARY_NAME} release from GitHub. Pass --version <ver> (or set GITHUB_TOKEN) and retry."
  fi

  die "No published release (tag ${TAG_PREFIX}*) was found in ${REPO}. Check ${GITHUB_URL}/${REPO}/releases or pass --version <ver>."
}

compute_sha256() {
  file="$1"
  if need_cmd sha256sum; then
    sha256sum "$file" | awk '{ print tolower($1) }'
  elif need_cmd shasum; then
    shasum -a 256 "$file" | awk '{ print tolower($1) }'
  elif need_cmd openssl; then
    openssl dgst -sha256 "$file" | awk '{ print tolower($NF) }'
  else
    die "No SHA-256 tool found (need 'sha256sum', 'shasum', or 'openssl'). Re-run with --no-verify to bypass checksum verification."
  fi
}

verify_checksum() {
  archive_path="$1"
  archive_name="$2"
  sums_path="$3"

  expected="$(awk -v file="$archive_name" '$2 == file { print tolower($1); exit }' "$sums_path")"
  if [ -z "$expected" ]; then
    die "Checksum entry for ${archive_name} not found in SHA256SUMS."
  fi

  actual="$(compute_sha256 "$archive_path")"
  if [ "$actual" != "$expected" ]; then
    die "SHA-256 checksum mismatch for ${archive_name} (expected ${expected}, got ${actual})."
  fi
}

default_install_dir() {
  if [ -n "${KIBO_INSTALL_DIR:-}" ]; then
    printf '%s' "$KIBO_INSTALL_DIR"
  elif [ "$(id -u 2>/dev/null || printf '1')" = "0" ]; then
    printf '%s' "/usr/local/bin"
  elif [ -n "${HOME:-}" ]; then
    printf '%s' "${HOME}/.local/bin"
  else
    printf '%s' "/usr/local/bin"
  fi
}

print_path_hint() {
  install_dir="$1"
  case ":${PATH:-}:" in
    *":${install_dir}:"*)
      return 0
      ;;
  esac

  log ""
  log "Note: ${install_dir} is not currently on your PATH."
  shell_name="$(basename "${SHELL:-sh}")"
  case "$shell_name" in
    zsh)
      log "Add it to your shell profile (~/.zshrc):"
      log "  export PATH=\"${install_dir}:\$PATH\""
      ;;
    bash)
      log "Add it to your shell profile (~/.bashrc or ~/.bash_profile):"
      log "  export PATH=\"${install_dir}:\$PATH\""
      ;;
    fish)
      log "Add it to your Fish PATH:"
      log "  fish_add_path ${install_dir}"
      ;;
    *)
      log "Add it to your shell profile (~/.profile):"
      log "  export PATH=\"${install_dir}:\$PATH\""
      ;;
  esac
}

main() {
  REPO="${KIBO_INSTALL_REPO:-$DEFAULT_REPO}"
  GITHUB_URL="${KIBO_INSTALL_GITHUB_URL:-$DEFAULT_GITHUB_URL}"
  GITHUB_API_URL="${KIBO_INSTALL_GITHUB_API_URL:-$DEFAULT_GITHUB_API_URL}"
  GITHUB_URL="${GITHUB_URL%/}"
  GITHUB_API_URL="${GITHUB_API_URL%/}"

  VERSION="${KIBO_VERSION:-}"
  INSTALL_DIR="$(default_install_dir)"
  NO_VERIFY="${KIBO_INSTALL_NO_VERIFY:-0}"

  while [ "$#" -gt 0 ]; do
    case "$1" in
      --version)
        [ "$#" -ge 2 ] || die "--version requires a value."
        VERSION="$2"
        shift 2
        ;;
      --version=*)
        VERSION="${1#--version=}"
        shift
        ;;
      --dir)
        [ "$#" -ge 2 ] || die "--dir requires a path."
        INSTALL_DIR="$2"
        shift 2
        ;;
      --dir=*)
        INSTALL_DIR="${1#--dir=}"
        shift
        ;;
      --no-verify)
        NO_VERIFY="1"
        shift
        ;;
      -h | --help)
        usage
        exit 0
        ;;
      *)
        die "Unknown option: $1 (run with --help for usage)"
        ;;
    esac
  done

  if ! need_cmd tar; then
    die "'tar' is required to extract the ${BINARY_NAME} release archive."
  fi

  DOWNLOADER="$(detect_downloader)"
  OS="$(detect_os)"
  ARCH="$(detect_arch "$OS")"

  TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/kibo-install.XXXXXX")"

  if [ -z "$VERSION" ] || [ "$VERSION" = "latest" ]; then
    log "Finding latest ${BINARY_NAME} release..."
    VERSION="$(resolve_latest_version)"
  else
    VERSION="$(normalize_version "$VERSION")"
  fi

  TAG="${TAG_PREFIX}${VERSION}"
  ARCHIVE="${BINARY_NAME}_${VERSION}_${OS}_${ARCH}.tar.gz"
  BASE_DOWNLOAD_URL="${GITHUB_URL}/${REPO}/releases/download/${TAG}"
  ARCHIVE_URL="${BASE_DOWNLOAD_URL}/${ARCHIVE}"
  SUMS_URL="${BASE_DOWNLOAD_URL}/SHA256SUMS"

  log "Downloading ${BINARY_NAME} v${VERSION} (${OS}/${ARCH})..."
  if ! http_get "$ARCHIVE_URL" "$TMP_DIR/$ARCHIVE" "download"; then
    die "Failed to download ${ARCHIVE_URL}. Verify that release ${TAG} exists at ${GITHUB_URL}/${REPO}/releases."
  fi

  if [ "$NO_VERIFY" != "1" ]; then
    log "Verifying SHA-256 checksum..."
    if ! http_get "$SUMS_URL" "$TMP_DIR/SHA256SUMS" "download"; then
      die "Failed to download ${SUMS_URL}. Re-run with --no-verify only if you intentionally want to skip checksum verification."
    fi
    verify_checksum "$TMP_DIR/$ARCHIVE" "$ARCHIVE" "$TMP_DIR/SHA256SUMS"
  fi

  mkdir -p "$TMP_DIR/extract"
  tar -xzf "$TMP_DIR/$ARCHIVE" -C "$TMP_DIR/extract"

  BIN_SOURCE="$TMP_DIR/extract/${BINARY_NAME}"
  if [ ! -f "$BIN_SOURCE" ]; then
    BIN_SOURCE="$(find "$TMP_DIR/extract" -type f -name "$BINARY_NAME" | head -n 1)"
  fi
  if [ -z "$BIN_SOURCE" ] || [ ! -f "$BIN_SOURCE" ]; then
    die "Archive ${ARCHIVE} did not contain a '${BINARY_NAME}' binary."
  fi

  if ! write_error="$(LC_ALL=C mkdir -p "$INSTALL_DIR" 2>&1)"; then
    die_write "Cannot create directory '${INSTALL_DIR}'" "$write_error"
  fi

  TMP_INSTALL_FILE="${INSTALL_DIR}/.${BINARY_NAME}.tmp.$$"
  if ! write_error="$(LC_ALL=C cp "$BIN_SOURCE" "$TMP_INSTALL_FILE" 2>&1)"; then
    die_write "Cannot write to '${INSTALL_DIR}'" "$write_error"
  fi
  chmod 0755 "$TMP_INSTALL_FILE"
  mv -f "$TMP_INSTALL_FILE" "${INSTALL_DIR}/${BINARY_NAME}"
  TMP_INSTALL_FILE=""

  log "Installed ${BINARY_NAME} v${VERSION} to ${INSTALL_DIR}/${BINARY_NAME}"

  if "${INSTALL_DIR}/${BINARY_NAME}" --version >/dev/null 2>&1; then
    installed_ver="$("${INSTALL_DIR}/${BINARY_NAME}" version -q 2>/dev/null || printf '%s' "$VERSION")"
    log "Verified: ${BINARY_NAME} ${installed_ver}"
  fi

  print_path_hint "$INSTALL_DIR"

  existing_bin="$(command -v "$BINARY_NAME" 2>/dev/null || true)"
  if [ -n "$existing_bin" ] && [ "$existing_bin" != "${INSTALL_DIR}/${BINARY_NAME}" ]; then
    log ""
    log "Warning: another '${BINARY_NAME}' binary is earlier on your PATH: ${existing_bin}"
    log "Ensure ${INSTALL_DIR} precedes it on PATH (or remove the older binary)."
  fi

  log ""
  log "Get started:"
  log "  ${BINARY_NAME} login"
  log "  ${BINARY_NAME} whoami"
}

main "$@"
