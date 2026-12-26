---
name: use-kibo
description: Drive the official `kibo` CLI for Kibotos — fast, lightweight cloud microVM workspaces built for AI agents. Use whenever creating, inspecting, starting, stopping, networking, timing out, or deleting Kibotos workspaces, enabling remote desktop, managing persistent Kibotos volumes, exposing workspace ports over temporary HTTPS URLs, building templates and Packs from a Containerfile or an image, following and cancelling builds, issuing OCI push credentials, registering and tagging organization templates and Packs, selecting Pack tags or revisions, checking Kibotos zones, running workspace commands, copying files and directories, taking desktop screenshots and sending input, forwarding ports, managing egresses or resolvers, or diagnosing `kibo` authentication and profiles.
---

# `use-kibo` — Operating Kibotos via the `kibo` CLI

**Kibotos** gives AI agents instant, isolated cloud microVM workspaces with clean Linux templates, durable persistent volumes, fine-grained outbound network controls, and one-command temporary HTTPS port exposures (`*.kibo.run`).

This skill teaches you how to drive the official **`kibo`** CLI reliably, safely, and with clean JSON output.

## 1. Preflight: Verify `kibo` & Authentication

Before performing any resource action, verify that `kibo` is installed and authenticated:

```bash
kibo -v --json
kibo whoami --json
```

- **Not installed (`command not found`)**: On macOS or Linux, install the prebuilt binary from GitHub Releases (verifies `SHA256SUMS` and installs to `~/.local/bin` by default):
  ```bash
  curl -fsSL https://raw.githubusercontent.com/felinics/kibotos-sdk/main/install.sh | sh
  ```
  On Windows, guide the user to download the `.zip` archive from `https://github.com/felinics/kibotos-sdk/releases` and add `kibo.exe` to `PATH`. Then re-run `kibo -v --json`.
- **Exit `0`**: Authenticated and connected. Inspect `organization_name`, `api_url`, `profile`, and `zones` (note the default zone).
- **Exit `3` (`unauthenticated`)**: No valid credentials are configured. Guide the user to authenticate — do **not** fabricate keys:
  - **Interactive (recommended for humans)**: Ask the user to run `kibo login` (opens the browser Device Authorization Flow and saves a profile to `~/.config/kibo/config.json`). In remote/SSH terminals, use `kibo login --no-browser`.
  - **Headless / CI**: Set `KIBOTOS_API_KEY=kb_...` in the environment, or save it with `kibo login --api-key kb_...`.
- Use `kibo whoami --offline --json` only when you need to inspect local profile metadata without making a network call.

To check for an update when requested, run `kibo update --check --json`. Read `update_available` and `latest_version`. Run `kibo update --no-input --json` only when asked to upgrade the executable. Neither command requires Kibotos credentials. Skip update checks during routine preflight.

## 2. Agent Operating Discipline

Follow these rules on every `kibo` invocation:

1. **Pass explicit inputs and use `--no-input --json`.**
   - Pass resource IDs, required paths, and required flags without relying on pickers. Human users can omit essential inputs in a terminal for a guided flow.
   - Missing inputs return exit 2 before authentication. For egresses and resolvers, use canonical IDs or unique names and resolve an `ambiguous_name` error with one of the candidate IDs.
   - In `--json` mode, `stdout` carries JSON and interactive prompts are disabled. `exec --stream --json` emits one JSON event per line. Plain `files get` and `cp workspace:path -` stream file bytes to stdout. Use a local destination for JSON download metadata.
   - JSON mode omits wait and restart progress. Read structured errors (`{"error": {...}}`) from `stderr`. Login instructions, build logs and warnings can also appear there, so never pipe both streams into a JSON parser (`2>&1 | jq`).
   - For shell capture, `-q` (`--quiet`) prints bare IDs for resource commands and the bare URL for `desktop` and `open`. `open` also skips launching a browser with `--no-open` or `--json`.
   - Pass `--restart` only when a running workspace may be restarted for resize, volume, or Pack changes. Pack changes without this flag take effect on the next start. Use `--start` only when a stopped workspace may be powered on. `--yes` only answers destructive confirmations (delete, revoke, clear, force-stop); it never starts or restarts a workspace. Clearing every Pack in automation needs `--clear`.
2. **Async lifecycle commands wait by default (`--no-wait` for parallel fan-out)**:
   - Creation, start, stop, restart, deletion, live network changes, and volume creation/resize/deletion **wait until completion by default** (`--wait-timeout` defaults to `5m` / `300s`).
   - Pass `--no-wait` only when you intentionally want to trigger multiple operations in parallel and wait on them afterwards.
3. **Check exit codes & `retryable` errors**:
   - `0` = success
   - `1` = API or runtime error, including `wait_timeout` and `cancelled` (parse stderr JSON for `error.code`, `error.retryable`, `error.request_id`, and `error.hint`)
   - `2` = invalid usage, missing flag (`error.details.missing_flags`), ambiguous name (`error.details.candidates`), or flag validation error — inspect `error.hint` and fix the command rather than retrying
   - `3` = unauthenticated — prompt the user to run `kibo login` or set `KIBOTOS_API_KEY`
   - `exec` propagates the remote process status. Inspect its result or exit event before interpreting a nonzero status as a CLI error.
   - When a wait fails because a resource entered `failed`, `error.resource` carries its `kind`, `id`, `status`, `zone`, and `failure` (`code`, `message`, `retryable`). Read `error.resource.failure.retryable` to choose between `kibo ws start <id>` (or another `--zone`) and deleting the resource. `error.hint` holds the suggested command.
   - On `wait_timeout` (exit `1`, retryable) do not recreate the resource. Before waiting again, check `error.resource.status` (the last status seen). If it is a settled status that is not the target (a workspace that is `available` or `stopped`, or a volume that is `available`), Kibotos will not move it on its own: act as `error.hint` says (for example `kibo ws start <id>`) instead of waiting. Otherwise the change is still running: run `kibo workspace wait <id> --status available --wait-timeout 10m` (or `kibo volume wait`), or the exact command in `error.hint`. `ws wait` and `vol wait` default to `--status available` and `--wait-timeout 5m`.
   - For API errors, `error.message` and `error.details` are the API's own. `error.hint` is the CLI's suggested next step.
   - With `ws create -q`, the ID is printed as soon as the create request is accepted, so capture it before checking the exit code and clean up a failed workspace with `kibo ws delete`.
   - Retry safe requests after a short backoff when `error.retryable` is true. Check the outcome of execution or a file mutation before issuing it again.
4. **Protect secrets**:
   - Never print raw `kb_...` API keys or read `~/.config/kibo/config.json` into logs or chat responses. `kibo whoami` and `kibo profile list` always mask keys (`kb_...xxxx`).
5. **Confirm destructive operations**:
   - Commands in automation mode skip terminal confirmations. Confirm intent before deleting resources or files, force-stopping, revoking exposures, or clearing all bindings, unless the user already requested the action.

## 3. High-Frequency Kibotos Recipes

### Discover zones and manage custom templates

```bash
kibo zone list --json
kibo template list --json
kibo template get kibotos-coding --json
kibo template revision list kibotos-coding --json
```

### Build a template or a Pack

```bash
# A directory with a Containerfile or Dockerfile. The log goes to stderr, the build to stdout
kibo template build ./app --display-name App --description 'Runs my app' --no-input --json
# An existing image
kibo template build --image docker.io/library/python:3.12 --display-name Python --no-input --json
kibo pack build ./tools --display-name Tools --tag stable --no-input --json
# A new revision that workspaces use by default
kibo template revision build "$TEMPLATE_ID" ./app --tag latest --no-input --json
```

Kibotos runs the build, so Docker is not needed. Read `result.id` and `result.revision` of the JSON object; `-q` prints the ID of the template or Pack. The image of a Pack is `FROM scratch` with its files and `LABEL app.kibotos.pack.schema=v1 app.kibotos.pack.mount=NAME app.kibotos.pack.path=bin`; `path` is optional and names the directories added to `PATH`. Without the other two the build fails with `image_invalid`. A template cannot run as root: an image without a `USER` gets the account `user`. Pass secrets as `--secret NAME` (from the environment) or `--secret id=NAME,src=FILE`, never with `--build-arg`, which stays visible in the image. A failed build exits `1` with a code such as `build_failed`, `image_invalid` or `build_timeout`; read the end of the log on stderr or with `kibo build logs <build>`.

If your tool limits how long a command may run, start the build with `--no-wait -q`, which prints the build ID, and check `kibo build get <build> --json` until `status` is `succeeded`, `failed` or `canceled`. [Build workflow](references/workflows.md#workflow-9-build-and-promote-an-organization-template)

Images that are already in the format of Kibotos can be pushed with `kibo registry credential <repository>` and registered with `kibo template register --image repository@sha256:digest`. Keep the registry response out of transcripts and logs. Promote an existing template tag with `kibo template tag set` and `--expected-revision`, or create a tag with `--expect-absent`. Inspect selection and delivery states before using the revision.

### Spin Up a Kibotos Workspace (Waits Until Available by Default)

```bash
kibo workspace create \
  --template kibotos-coding \
  --name agent-sandbox \
  --vcpus 2 --memory 4Gi --disk 20Gi \
  --timeout 1h --timeout-action stop \
  --label purpose=agent-run \
  --json
```

A workspace stops one hour after it was created or started, unless you pass `--timeout` or `--no-timeout`. Its processes end then. For longer work, choose the time at the start or extend it with `kibo workspace timeout`. A restart by `kibo` keeps a workspace that never expires that way; `kibo ws start` needs `--no-timeout` again.

### Enable a Browser Desktop

```bash
kibo ws create -t kibotos-coding --desktop --no-input --json
kibo desktop wks_... --start --restart --no-input --json
kibo desktop wks_... --no-input -q
```

`desktop` (also `ws desktop`) looks up the `desktop.v1` Pack and attaches it if missing. Use `--start` or `--restart` when the user wants the corresponding lifecycle action. `--restart` restarts a running workspace only if it was started without the Pack. Inspect `status` and `restart_required` before using `url`. In a terminal the command opens the browser itself; pass `--no-open` to skip that. `-q` and `--json` never open it.

```bash
kibo desktop screenshot wks_... ./screen.png --no-input --json
kibo desktop click wks_... 640 360 --no-input --json
kibo desktop type wks_... 'hello' --no-input --json
kibo desktop press wks_... ctrl+s --no-input --json
```

Positions are pixels of the screenshot. The desktop takes a few seconds to appear after the start; until then a screenshot is black.

### Expose a Service Port over Temporary HTTPS

```bash
kibo exposure create wks_... 8080 --ttl 1h --json
# Returns the active HTTPS exposure URL
kibo exposure revoke wks_... 8080 --no-input --json
```

The port is a positional argument (`[workspace] [port]`; a single integer is the port). `exposure get` and `revoke` accept an exposure ID or a port, which matches the active, unexpired exposure on that port. `kibo open wks_... 8080 --no-input --json` reuses an active exposure instead of creating a duplicate; `--ttl` applies only to a new one and warns when an exposure is reused.

### Provision and Attach a Persistent Volume

Volumes must be in the same zone as the workspace. Attach them while the workspace is stopped, with `--restart` on a running workspace, or at creation time with `--volume`. The mount path flag is `--mount`, and the first volume uses the API default mount when it is omitted:

```bash
# Option A: Create volume, then create workspace with it mounted
kibo volume create --size 50Gi --name workspace-data --zone nrt-1 --json
kibo workspace create --template kibotos-coding --zone nrt-1 \
  --volume vol_... --mount /data --json

# Option B: Attach to an existing workspace
kibo workspace stop wks_... --json
kibo workspace volume attach wks_... vol_... --mount /data --json
kibo workspace start wks_... --json
```

### Execute commands, transfer files, and forward ports

```bash
kibo exec wks_... --no-input --json --workdir project --timeout 60 -- python3 main.py
kibo exec wks_... --stream --timeout 900 --no-input --json -- python3 -u main.py
kibo cp ./src wks_...:project --no-input --json   # A directory
kibo cp ./main.py wks_...:project/ --create-only --no-input --json
kibo cp wks_...:project/output.log ./output.log --no-input --json
kibo open wks_... 8080 --no-input --json
kibo tunnel wks_... 8080 --listen 127.0.0.1:18080 --no-input --json
```

Remote paths start at the home directory of the user; most directories outside of it belong to root. A command runs until it ends unless you pass `--timeout <seconds>`, which kills it and exits `124`. With `--json` the output is printed at the end; add `--stream` for one event per line while it runs. A user can run `kibo shell` from a Unix terminal to open a login shell; a stopped or failed workspace needs one `[Y/n]` answer or `--start` (also accepted by `exec -it`), and `--yes` does not answer it. Use `kibo exec` for machine-readable execution. A tunnel listens on `127.0.0.1:<port>` by default and falls back to a free local port with a notice when it is busy or cannot be bound; an explicit busy `--listen` fails with `listen_failed`. A tunnel emits its listener address at startup and stays open until canceled.

Run a longer script from a copy: `kibo cp ./setup.sh wks_...:setup.sh`, then `kibo exec wks_... -- bash setup.sh`. With `--stdin - -- bash -s`, a command that reads stdin takes the rest of the script, and the exit status can still be `0`.

### Keep programs running and use Docker

A background program goes on after `kibo exec` returns, but only if its output goes to a file: otherwise it ends when it next prints something. It also ends when the workspace stops, so start it again after every start:

```bash
kibo exec wks_... --no-input -- sh -c 'setsid python3 -m http.server 8000 > server.log 2>&1 < /dev/null &'
```

Docker works in workspaces of the template `kibotos-coding`. It needs its nftables backend:

```bash
# Once
kibo exec wks_... --user root --no-input -- sh -c 'curl -fsSL https://get.docker.com | sh'
echo '{"firewall-backend":"nftables"}' | kibo exec wks_... --user root --no-input --stdin - -- tee /etc/docker/daemon.json
# After every start of the workspace. Images, containers, and volumes are kept
kibo exec wks_... --user root --no-input -- sh -c '
  sysctl -w net.ipv4.ip_forward=1
  setsid dockerd > /var/log/dockerd.log 2>&1 < /dev/null &
  timeout 30 sh -c "until docker info > /dev/null 2>&1; do sleep 1; done"'
```

Run `docker` with `--user root`. Published ports (`-p 8080:80`) work, and `kibo tunnel` reaches them. Give the workspace enough root disk for the images.

### Configure Packs, resources, and networking

```bash
kibo pack get node-22 --no-input --json
kibo ws create --template "$TEMPLATE_ID" --template-tag stable --pack node-22:latest --no-input --json
kibo ws packs set wks_... node-22:latest kibotos-desktop-env@r2 --no-input --json
kibo ws pack add wks_... node-22 --no-input --json
kibo ws pack remove wks_... node-22 --no-input --json
kibo ws resize wks_... --memory 4Gi --restart --no-input --json
kibo ws metrics wks_... --no-input --json
kibo ws volume set wks_... vol_...:/data --no-input --json
kibo egress create --address proxy.example.com:1080 --name proxy --no-input --json
kibo egress create --protocol wireguard --endpoint vpn.example.com:51820 --peer-public-key "$PEER_PUBLIC_KEY" \
  --private-key-env WG_PRIVATE_KEY --tunnel-address 10.0.0.2 --no-input --json
kibo egress create --protocol shadowsocks --address proxy.example.com:443 \
  --method 2022-blake3-aes-256-gcm --password-env SS_PASSWORD --no-input --json
kibo resolver create --upstream https://dns.example/dns-query --no-input --json
kibo egress create --wireguard-config office.conf --no-input --json
kibo ws network allow wks_... 203.0.113.0/24 --no-input --json
kibo ws network use-egress wks_... egr_... 10.0.0.0/8 --no-input --json
kibo ws network use-resolver wks_... rsv_... --via-egress --no-input --json
```

Use `kibo ws list --guest-condition unresponsive --no-input --json` to find affected guests. Inspect `guest_observation`, `last_stop`, and `storage_observations` with `kibo ws get`. For `storage_full`, identify the writable layer or volume ID before freeing space or growing its disk.

The Pack list applies on the next start. Volume and Pack set commands replace the existing list, and the Pack order matters (at most four). Setting the same Pack list changes nothing. In automation, `ws packs set` needs `--clear` to remove every Pack, and `ws volume detach` needs `--all` to detach every volume. `ws resize` takes `--vcpus`, `--memory`, and `--disk` with units such as `4Gi`, and a bare integer means MiB. A resize that matches the current configuration changes nothing. The root disk can only grow. Incremental network subcommands preserve other policy fields. In `deny_all` mode, switch to `public_internet` before adding rules.

### Extend Timeout, Toggle Network, Stop, or Clean Up

```bash
# Extend available workspace timeout by 2 hours
kibo workspace timeout wks_... 2h --timeout-action stop --json

# Lock down outbound internet access (waits until applied by default)
kibo workspace network wks_... --mode deny_all --json

# Restart with a fresh timeout, waiting for availability
kibo ws restart wks_... --timeout 2h --no-input --json

# Stop or delete cleanly (waits until complete by default)
kibo workspace stop wks_... --json
kibo workspace delete wks_... --json
```

## 4. Detailed References

Load these references only when you need full flag tables, multi-step patterns, or error recovery details:

- [CLI Reference](references/cli-reference.md): Command syntax, interactive defaults, flags, environment variables, and error codes.
- [Workflows & Troubleshooting](references/workflows.md): End-to-end Kibotos agent recipes (ephemeral sandboxes, persistent volumes, air-gapped workspaces, multi-profile CI) and error recovery playbooks.
