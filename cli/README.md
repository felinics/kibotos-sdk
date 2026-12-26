# `kibo` — Official Kibotos CLI

`kibo` is the official command-line interface for **Kibotos**. Manage microVM workspaces, run commands, transfer files, open tunnels, build templates and Packs, and configure volumes, exposures, and networking from your terminal, CI pipeline, or AI agent.

## Installation

### Quick Install (macOS & Linux)

Download and verify the latest prebuilt `kibo` release from [GitHub Releases](https://github.com/felinics/kibotos-sdk/releases):

```bash
curl -fsSL https://raw.githubusercontent.com/felinics/kibotos-sdk/main/install.sh | sh
```

By default, `kibo` is installed to `~/.local/bin` (or `/usr/local/bin` when run as root). Re-run the command to upgrade, or customize the version and install directory:

```bash
# Pin a specific version
curl -fsSL https://raw.githubusercontent.com/felinics/kibotos-sdk/main/install.sh | sh -s -- --version 0.4.1

# Install to a custom directory
curl -fsSL https://raw.githubusercontent.com/felinics/kibotos-sdk/main/install.sh | sh -s -- --dir /usr/local/bin
```

### Download a Pre-Built Archive (macOS, Linux & Windows)

Pre-built archives (`linux`, `darwin`, `windows` for `amd64` and `arm64`) with `SHA256SUMS` are published on [GitHub Releases](https://github.com/felinics/kibotos-sdk/releases) under unified version tags `v*`. Download the archive for your platform, verify its checksum, and place `kibo` (or `kibo.exe`) on your `PATH`.

### Build from Source (Development)

Requires Go 1.26+:

```bash
cd cli
go build -o /usr/local/bin/kibo ./cmd/kibo
```

Or run directly during development:

```bash
go run ./cmd/kibo --help
```

## Updates

```bash
kibo update --check             # Check without installing
kibo update                     # Install the latest stable version
kibo update --check --json      # Check from a script
```

These commands work without signing in. An update verifies the release archive against `SHA256SUMS` before replacing the executable. The installation directory must be writable. A newer local version is kept.

Stable release builds check for updates at most once every 24 hours after a successful interactive API command. A new version produces one hint on stderr. Checks never install anything automatically. A failed check also counts toward the 24 hours. CI, non-interactive sessions, JSON, quiet mode, and local commands such as `kibo version` and `kibo whoami --offline` skip automatic checks.

Set `KIBO_NO_UPDATE_CHECK=1` to disable automatic checks. Explicit checks and updates always contact GitHub. See [Updates](docs/updates.mdx) for the output and cache behavior.

## Authentication

### Interactive Browser Login (Device Authorization Flow)

```bash
kibo login
```

`kibo` displays a one-time verification code and opens the Kibotos Console in your browser to sign in on this device. This issues a **user-level CLI session token (`kbs_...`)** managed in **Account → Sessions** (no organization API key is minted), and lets you switch organizations anytime with `kibo org list` / `kibo org use` or `--org <id>`. Use `--no-browser` in remote or SSH sessions. With several active organizations, a terminal login asks which one to use; pass `--org <id-or-name>` to choose it up front. `--org` applies only to user sessions, and an API key is fixed to one organization.

### Non-Interactive / CI Login

```bash
kibo login --api-key kb_...
```

Or pass credentials per-command via environment variables:

```bash
export KIBOTOS_API_KEY="kb_..."
kibo whoami
```

### Configuration & Precedence

Profiles are stored in `~/.config/kibo/config.json` (mode `0600`). Override the directory with `KIBO_CONFIG_DIR`, `KIBOTOS_CONFIG_DIR`, or `XDG_CONFIG_HOME`.

Resolution precedence (highest to lowest):

1. Flags: `--api-key`, `--api-url`, `--profile`, and `--console-url` on commands that accept it
2. Environment variables:
   - API key: `KIBOTOS_API_KEY` > `KIBO_API_KEY`
   - API URL: `KIBOTOS_API_URL` > `KIBO_API_URL`
   - Console URL: `KIBOTOS_CONSOLE_URL` > `KIBO_CONSOLE_URL`
   - Profile: `KIBO_PROFILE` > `KIBOTOS_PROFILE`
3. Active profile in `config.json` (`current_profile`, defaulting to `default`)
4. Defaults: API `https://api.kibo.to/v1`, Console `https://dash.kibo.to`

## Quick Start

```bash
# Check active identity and accessible zones
kibo whoami

# Choose a template and optionally name the workspace
kibo ws create

# Choose an available workspace and enter a command
kibo exec

# Or create directly with human-friendly flags (waits until available by default!)
# Without --timeout or --no-timeout, a workspace stops one hour after it was created or started
kibo ws create -t kibotos-coding -n devbox --memory 4Gi --timeout 4h

# Expose port 8080 over a temporary HTTPS URL (supports workspace names as well as IDs)
kibo open devbox 8080 --ttl 1h

# Create a persistent volume and attach it, restarting devbox if needed
kibo vol create -s 50Gi -n datasets
kibo ws volume attach devbox datasets --mount /data --restart

# Open a login shell or copy a file into the workspace
kibo shell devbox
kibo cp ./report.txt devbox:/tmp/
kibo cp   # guided: "What do you want to copy?", then the paths

# Clean up (prompts for confirmation in interactive TTY; pass -y to skip)
kibo ws delete devbox
```

## Remote desktop

```bash
kibo ws create -t kibotos-coding -n desktop-dev --desktop
kibo desktop desktop-dev --no-open
```

`kibo desktop` opens a workspace picker in a terminal. It attaches the `desktop.v1` Pack if needed and asks one `[Y/n]` question before starting a stopped workspace or restarting a running workspace that was started without the Pack (`--yes` does not answer it). In a terminal it opens the URL in your browser unless you pass `--no-open`. For automation, pass the workspace and use `--start` or `--restart` to authorize that lifecycle step.

```bash
kibo ws create -t kibotos-coding --desktop --no-input --json
kibo ws desktop wks_123 --start --restart --no-input --json
kibo desktop wks_123 --no-input -q
```

`ws create` prints the workspace ID in quiet mode and includes the Desktop URL in human output. `desktop` prints only the URL with `-q` and includes it in the `url` field with `--json`.

See and control the desktop from a script or an agent:

```bash
kibo desktop screenshot wks_123 ./screen.png --no-input --json
kibo desktop click wks_123 640 360 --no-input
kibo desktop type wks_123 'hello' --no-input
kibo desktop press wks_123 ctrl+s --no-input
```

[Desktop flags and activation](docs/workspaces.mdx#remote-desktop)

## Build templates and Packs

Kibotos builds a Containerfile or converts an existing image. You need neither Docker nor Linux.

```bash
kibo template build ./app --display-name App
kibo template build --image docker.io/library/python:3.12
kibo template revision build tpl_123 ./app --tag latest
kibo pack build ./tools --secret NPM_TOKEN --build-arg VERSION=2
kibo build list
kibo build logs -f bld_123
```

The image of a Pack holds only its files and needs [labels that describe it](docs/builds.mdx#write-the-containerfile-of-a-pack).

The log goes to stderr and the new template or Pack to stdout. Ctrl-C leaves a started build running and prints how to follow or cancel it. [Build flags, secrets, and failures](docs/builds.mdx)

## Registry and organization templates

If you build images yourself and they are already in the format of Kibotos, push and register them. Run `kibo registry credential <repository>` to issue a short-lived credential for one repository. Its JSON contains the registry, repository prefix, repository, username, password, zone, and expiry. Quiet output is the password. Capture the response privately and pass its password to `docker login --password-stdin`. Register the pushed image as `repository@sha256:digest` (`--image`). [Registry login and template lifecycle](docs/templates-and-packs.mdx)

```bash
credential=$(kibo registry credential tools --zone nrt-1 --lifetime 10m --no-input --json)
TEMPLATE_ID=$(kibo template register --zone nrt-1 \
  --image "$REPOSITORY@$DIGEST" --tag stable --no-input -q)
REVISION=$(kibo template revision register "$TEMPLATE_ID" --image "$REPOSITORY@$NEXT_DIGEST" --no-input -q)
kibo template revision get "$TEMPLATE_ID" "$REVISION" --no-input --json
kibo template tag set "$TEMPLATE_ID" candidate "$REVISION" --expect-absent --no-input --json
```

In a terminal, `template register` asks for the image (`repository@sha256:digest`) and then confirms the display name and description, which default to the repository name, so `--image ... --no-input` is enough. Tag set and tag delete pick the template, tag and revision and read the precondition for you; scripts pass `--expected-revision` or `--expect-absent`. Move an existing tag with `--expected-revision`. When retiring resources, use `kibo template tag delete` with the expected revision, `kibo template revision delete` for an unused revision, and `kibo template delete` for an empty template. Deletions prompt in a terminal and accept `--yes`; revision deletion skips revisions that a tag references. All template writes accept `--idempotency-key`. `kibo pack` has the same `register`, `revision`, `tag`, and `delete` commands for the Packs of your organization.

## Guided commands

Use these short forms in a terminal. Supply any known target or value to skip its prompt.

| Command | Guided flow |
| --- | --- |
| `kibo exec` / `kibo exec -- uname -a` / `kibo exec -it` | Pick an available workspace. Enter a shell command when no argv or PTY is requested. The command goes after `--`; extra arguments without it exit 2 with a hint. `-it` opens a login shell and accepts `--start` (only with `-it`) and `--wait-timeout` |
| `kibo files ls` / `stat` / `get` / `put` / `mkdir` / `mv` / `rm` | Pick an available workspace. Supply only missing required paths. `ls` defaults to `.`, `put` defaults the remote path to `./<file name>`, `get` defaults to stdout (when the remote path was prompted, it also asks for a local file, default `./<file name>`), and `rm` confirms deletion |
| `kibo cp` | Copies a file or a directory. Without arguments, asks "What do you want to copy?". A lone local path uploads to `./<file name>`; a lone `workspace:/path` downloads to `./<file name>`, asking before it replaces an existing file (automation needs `--yes` or an explicit destination). `-` is stdin or stdout |
| `kibo shell` | Pick an available, starting, or stopped workspace and open a login shell. Starting a stopped or failed workspace requires one `[Y/n]` answer or `--start` (`--yes` does not answer it) |
| `kibo open` | Pick an available workspace (a named one must be available too), then pick one of its active exposures or `Other port…`, or enter a port (default `8080`). Reuses an active exposure for the port and opens its HTTPS URL in your browser unless you pass `--no-open` |
| `kibo tunnel` | Pick an available workspace and enter a guest TCP port. Enter accepts `8080`. Listens on `127.0.0.1:<port>`, or a free port with a notice when it is busy or cannot be bound |
| `kibo desktop` | Pick a workspace and confirm a start or a restart if needed to activate the Desktop Pack |
| `kibo template build` / `pack build` / `revision build` | Build the current directory. Pick the template or Pack (`revision build`), or enter the display name and description of a new one |
| `kibo build get` / `logs` / `cancel` | Pick a build |
| `kibo template register` / `revision register` | Pick the template (revision register), then enter the image; display name and description default from the repository |
| `kibo pack get` | Pick a Pack by ID; if some zones do not respond, a warning on stderr names them |
| `kibo egress create` / `get` / `update` / `delete` | Create from a SOCKS5 address, a WireGuard `--wireguard-config` file, or an `ss://` URI; the protocol is inferred from the flags. Updates merge with the current configuration, so only secrets must be passed again. For other actions, pick the egress. Flagless updates prompt for a name and deletion asks for confirmation |
| `kibo resolver create` / `get` / `update` / `delete` | Create with one upstream (an IP, host:port, or https:// URL; the protocol is inferred, or pass `--protocol tcp` or `tls`) and an optional name. For other actions, pick the resolver. Flagless updates prompt for a name and deletion asks for confirmation |
| `kibo ws resize` | Pick a running, stopped, or failed workspace. Enter resource changes (units such as `4Gi`; a bare integer is MiB) or keep current values. An unchanged result prints a notice and applies nothing |
| `kibo ws volume set` / `kibo ws volume attach` / `kibo ws volume detach` | Pick an eligible workspace. Clearing bindings asks for confirmation (default No). Attach offers same-zone available volumes and asks for a mount path when required |
| `kibo ws pack add` / `remove` / `set` | Pick a workspace and a Pack, or edit the ordered list for `set` (the current list is the default, `none` clears it with a default-No confirmation) |
| `kibo ws network` | Pick a workspace and a mode. Existing rules are kept, and switching to `deny_all` asks before dropping them (default No). Egress and resolver choices are limited to the workspace zone |
| `kibo ws start` / `stop` / `restart` / `delete` | Pick a workspace in a state the API accepts for that command. Restarting a stopped or failed workspace starts it. The delete confirmation lists the volumes that are deleted with it |
| `kibo volume delete` | Pick an unattached volume. An attached volume fails with `volume_attached` and a `kibo ws volume detach` hint before any confirmation |

## Explicit commands for scripts and agents

Send everything required as arguments and flags. Prefer canonical IDs for stable references. Use `kibo --version`, `kibo -v --json`, or `kibo version -q` to check the binary version.

Resize, volume changes, and Pack updates on a running workspace offer one `[Y/n]` restart confirmation in a terminal. The default is No when the change also clears the last volume or all Packs, and `--yes` never answers it. Declining cancels the change. In non-interactive mode, pass `--restart` to allow a restart and `--start` to allow a stopped workspace to start for `shell`, `exec -it`, and `desktop`. Without these flags, running resize and volume mutations rely on the API state check and Pack changes apply at the next start. A restart keeps a workspace that never expires that way; any other gets a new timeout of one hour.

```bash
kibo exec wks_123 --no-input --json --workdir project --env MODE=test --timeout 60 -- python3 main.py
printf 'hello' | kibo exec wks_123 --no-input --json --stdin - -- cat

kibo cp ./src wks_123:project --no-input --json
kibo cp ./main.py wks_123:project/ --create-only --no-input --json
kibo cp wks_123:project/output.log ./output.log --no-input --json
kibo open wks_123 8080 --no-input -q
kibo files mkdir wks_123 project/archive --no-input --json
kibo files put wks_123 ./main.py project/main.py --mode 0644 --create-only --no-input --json
kibo files ls wks_123 project --depth 2 --no-input --json
kibo files stat wks_123 project/main.py --no-input --json
kibo files get wks_123 project/main.py ./main.py --no-input --json
kibo files mv wks_123 project/main.py project/archive/main.py --no-input --json
kibo files rm wks_123 project/archive/main.py --no-input --json

kibo tunnel wks_123 8080 --listen 127.0.0.1:18080 --no-input --json
kibo tunnel wks_123 --unix-path /run/kibotos/services/desktop/vnc.sock --listen 127.0.0.1:18081 --no-input --json
```

Paths in a workspace start at the home directory of the user unless they begin with `/`. Most directories outside of it belong to root.

`exec` prints output as it arrives, runs without a time limit unless you pass `--timeout`, and forwards the remote exit status. Use `--stream --json` for one JSON event per line. Download to a local file with `files get --json` to receive metadata, or omit JSON and the destination to stream raw bytes. A single integer argument to `open`, `tunnel`, or `exp create` is the port. A tunnel with `--listen` fails with `listen_failed` when the address is busy. A tunnel prints its local address at startup and stays open until cancelled. [Exec, files, and tunnels](docs/exec-files-and-tunnels.mdx)

```bash
kibo pack list --zone nrt-1 --no-input --json
kibo pack revision get node-22 r42 --no-input --json
kibo workspace create --template "$TEMPLATE_ID" --template-tag stable \
  --pack node-22:latest --pack kibotos-desktop-env --no-input --json
kibo workspace list --guest-condition unresponsive --no-input --json
kibo ws resize wks_123 --vcpus 4 --memory 8Gi --disk 40Gi --restart --no-input --json
kibo ws restart wks_123 --timeout 1h --wait-timeout 3m --no-input --json
kibo ws metrics wks_123 --start 2026-11-16T10:00:00Z --end 2026-11-16T11:00:00Z --no-input --json
kibo ws volume attach wks_123 vol_1 --mount /data --no-input --json
kibo ws volume detach wks_123 vol_1 --no-input --json
kibo ws volume set wks_123 vol_1:/data vol_2:/cache --no-input --json
kibo ws packs set wks_123 node-22 kibotos-desktop-env --no-input --json
kibo ws pack add wks_123 node-22 --restart --no-input --json
kibo ws pack remove wks_123 node-22 --no-input --json
kibo ws packs set wks_123 --clear --no-input --json
```

A bare Pack ID follows latest, `id:tag` follows a named tag, and `id@revision` pins a revision. Supply up to four distinct IDs to create or set. For templates, choose one of `--template-tag` and `--revision`. Use `workspace get` to inspect resolved Packs, the last stop, storage observations, and guest health. The guest-condition filter also accepts `responding`.

Resources can be resized while a workspace is stopped or failed. The root disk can only grow. Pack changes take effect on the next start. In scripts, `ws volume set` needs `--clear` (and `ws volume detach` needs `--all`) to detach every volume, and `ws packs set` needs `--clear` to remove every Pack. [Workspace configuration](docs/workspaces.mdx)

```bash
kibo egress create --name proxy --address proxy.example.com:1080 --username agent \
  --password-env PROXY_PASSWORD --tls --udp-enabled --no-input --json
kibo egress create --protocol wireguard --endpoint vpn.example.com:51820 \
  --peer-public-key "$PEER_PUBLIC_KEY" --private-key-env WG_PRIVATE_KEY \
  --tunnel-address 10.0.0.2 --udp-enabled --no-input --json
kibo egress create --protocol shadowsocks --address proxy.example.com:443 \
  --method 2022-blake3-aes-256-gcm --password-env SS_PASSWORD --no-input --json
kibo egress create --wireguard-config office.conf --no-input --json
kibo egress create --shadowsocks-uri-env SS_URI --no-input --json
kibo egress update egr_123 --password-env PROXY_PASSWORD --no-input --json
kibo egress list --no-input --json
kibo egress get egr_123 --no-input --json
kibo egress update egr_123 --name proxy-east --no-input --json
kibo resolver create --name dns --upstream 10.0.0.53:53 --no-input --json
kibo resolver list --no-input --json
kibo resolver get rsv_123 --no-input --json
kibo resolver update rsv_123 --upstream https://dns.example/dns-query --no-input --json
kibo ws network wks_123 --mode public_internet \
  --egress egr_123=10.0.0.0/8 --resolver rsv_123=egr_123 --no-input --json
kibo ws network allow wks_123 203.0.113.0/24 --no-input --json
kibo ws network deny wks_123 198.51.100.2 --remove --no-input --json
kibo ws network use-egress wks_123 egr_123 10.0.0.0/8 --no-input --json
kibo ws network use-resolver wks_123 rsv_123 --via-egress --no-input --json
```

After removing references from workspace policies, delete the resources with `kibo egress delete egr_123 --no-input --json` and `kibo resolver delete rsv_123 --no-input --json`.

Both networking resources support `list`, `get`, `create`, `update`, and `delete`. Updates accept metadata flags or a complete replacement configuration. Use `--mode` together with rule flags to replace the whole workspace policy. The network subcommands edit one field while retaining the rest. [Networking](docs/networking.mdx)

## Ergonomics: Interactive vs. Scripting / AI Agents

- **Interactive terminal (TTY)**:
  - Omitting required flags or resource IDs opens minimal inline arrow-key pickers (`↑`/`↓` + `Enter`, e.g., `kibo ws create`, `kibo ws stop`, `kibo exp create`) — no heavy full-screen TUI.
  - Async mutations (`workspace create/start/stop/delete/network`, `volume create/resize/delete`) **wait by default**. Human output shows progress on stderr. JSON mode omits wait and restart progress so scripts can parse wait errors directly. Use `--no-wait` to return immediately.
  - Destructive commands (`delete`, `revoke`, `stop --force`, and clearing Packs, volumes, or network rules) ask `[y/N]` confirmation in interactive terminals (skip with `-y` / `--yes`, which never starts or restarts a workspace).
  - Supports human-friendly units (`--memory 4Gi`, `--disk 20Gi`, `--size 50Gi`, `--timeout 1h30m`, `--template kibotos-coding@r42`) and unique workspace, volume, egress, and resolver names in place of IDs.
  - Colored status output via ANSI (automatically disabled on non-TTY or when `NO_COLOR` / `--no-color` is set).
- **Scripting & AI Agents (Non-Interactive)**:
  - Automatically enters non-interactive mode when stdin or stderr is a pipe, `TERM=dumb`, or prompts are disabled by `--json`, `-q`, `--no-input`, `CI=true`, or `KIBO_NO_INPUT=1`. Explicit stdin transfers still read their input.
  - Pass `--json` (or `-o json`, or set `KIBO_OUTPUT=json`) for JSON on `stdout` and structured JSON errors (with actionable `hint` / `details.missing_flags`) on `stderr`.
  - Pass `-q` / `--quiet` for bare output on `stdout`, such as a workspace ID from `ws create` or a URL from `desktop`. `ws create -q` prints the ID as soon as the create request is accepted, before it waits, so the ID is still available if the workspace later fails.
  - Failed waits and creations explain themselves. Human output uses up to five lines on `stderr` (`Error:`, `Details:`, `Request ID:`, `Usage:` for usage errors, and `Hint:`). The JSON envelope keeps the API's `message` and `details` and adds `hint`, `usage`, `resource` (`kind`, `id`, `status`, `zone`, `failure`), and `transition`. See [Scripting & JSON Mode](docs/index.mdx#scripting--json-mode).
  - `ws wait` and `vol wait` default to `--status available` and `--wait-timeout 5m`. When the wait runs out of time the error code is `wait_timeout` and the hint shows how to keep waiting, or what to run instead when the resource has settled in another status (for example `kibo ws start` for a stopped workspace).
  - An unknown subcommand returns exit 2 (`invalid_usage`) with a `Did you mean` suggestion.
  - Missing required input returns exit 2 with a hint before authentication.
  - Exit codes:
    - `0`: Success
    - `1`: API, runtime, `wait_timeout`, or `cancelled` error (`wait_timeout` and `request_timeout` are retryable)
    - `2`: Usage, missing flag, ambiguous name, or validation error
    - `3`: Unauthenticated (no credentials or HTTP `401`)
    - `exec` may return a remote exit code, `124` for a timeout, or `128 + signal`

For AI coding agents driving `kibo`, see the paired [`use-kibo`](../skills/use-kibo/SKILL.md) skill.
