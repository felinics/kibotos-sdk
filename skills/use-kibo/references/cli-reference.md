# `kibo` CLI Complete Reference

## Global Flags

Available on every `kibo` command:

| Flag | Default | Description |
| --- | --- | --- |
| `--json` | `false` | Write strictly valid JSON to `stdout` (shorthand for `-o json`) and disable interactive prompts |
| `-o, --output <format>` | `table` | Output format: `table` or `json` (env: `KIBO_OUTPUT` / `KIBOTOS_OUTPUT`) |
| `-q, --quiet` | `false` | Print bare output such as resource IDs or a Desktop URL and suppress progress messages |
| `--no-input` | `false` | Disable interactive prompts and fail fast on missing inputs (env: `KIBO_NO_INPUT` / `KIBOTOS_NO_INPUT` / `CI`) |
| `-y, --yes` | `false` | Skip interactive `[y/N]` confirmation prompts for destructive actions (delete, revoke, clear, force-stop). It never starts or restarts a workspace |
| `--no-color` | `false` | Disable colored output (also respects `NO_COLOR`) |
| `--profile <name>` | active profile | Profile name to use (env: `KIBO_PROFILE`) |
| `--org <id>` | active profile org | Organization ID for user sessions (env: `KIBO_ORG`); API keys are fixed to one organization, so an explicit `--org` with an API key exits `2` before any request |
| `--api-key <key>` | — | Kibotos API key for this command; `kibo login --api-key` saves it to the profile (env: `KIBOTOS_API_KEY`) |
| `--api-url <url>` | `https://api.kibo.to/v1` | Override Kibotos v1 API base URL |

Use `--no-input --json` with explicit IDs and required values for automation. Use
`-q` for bare values such as IDs and Desktop URLs. Essential missing inputs open guided prompts in a terminal.
JSON output, quiet mode, `--no-input`, `TERM=dumb`, truthy `CI` or no-input
environment variables, and non-terminal stdin or stderr disable prompts.
Missing required inputs fail before authentication with exit 2 and a hint.

## Configuration & Precedence

Config file location (first match wins):

1. `$KIBO_CONFIG_DIR/config.json`
2. `$KIBOTOS_CONFIG_DIR/config.json`
3. `$XDG_CONFIG_HOME/kibo/config.json`
4. `~/.config/kibo/config.json` (mode `0600`)

Credential & URL precedence (highest to lowest):

- **Profile**: `--profile` > `KIBO_PROFILE` > `KIBOTOS_PROFILE` > `current_profile` > `default`
- **API Key**: `--api-key` > `KIBOTOS_API_KEY` > `KIBO_API_KEY` > active profile `access_token` (from `kibo login`) > active profile `api_key`
- **API URL**: `--api-url` > `KIBOTOS_API_URL` > `KIBO_API_URL` > active profile `api_url` > `https://api.kibo.to/v1`
- **Console URL**: `--console-url` > `KIBOTOS_CONSOLE_URL` > `KIBO_CONSOLE_URL` > active profile `console_url` > `https://dash.kibo.to`

## Exit Codes

| Exit Code | Meaning | Agent Action |
| --- | --- | --- |
| `0` | Success | Parse `stdout` JSON |
| `1` | API or runtime error, including `wait_timeout` and `cancelled` | Parse `stderr` JSON (`error.code`, `error.retryable`, `error.request_id`) |
| `2` | Usage or validation error | Fix flags/arguments before re-running |
| `3` | Unauthenticated / HTTP `401` | Guide user to run `kibo login` or configure `KIBOTOS_API_KEY` |

`exec` also returns the remote exit code, 124 on timeout, or 128 plus the signal number. With `--json`, CLI and API errors use the structured envelope on stderr. Wait and restart progress is suppressed, so a wait timeout can be parsed directly. Login instructions, build logs and warnings still use stderr.

```json
{
  "error": {
    "code": "invalid_state",
    "message": "The API's original message",
    "exit_code": 1,
    "status": 409,
    "request_id": "req_...",
    "hint": "Optional remediation hint",
    "usage": "Usage errors only: kibo workspace get [id-or-name] [flags]",
    "resource": {
      "kind": "workspace",
      "id": "wks_...",
      "status": "failed",
      "zone": "nrt-1",
      "failure": { "code": "resource_exhausted", "message": "...", "retryable": true }
    },
    "transition": { "phase": "apply", "changes_applied": false },
    "details": { "workspace": { "id": "wks_...", "status": "failed", ... } }
  }
}
```

`retryable` appears only when it is `true`. `hint`, `usage`, `resource`, `transition`, and `details` are optional and only present when they apply. For API errors, `message` and `details` are the API's own. `wait_timeout` always has `status` `408`, plus the `request_id` and `details` of the last `408` when the server sent one. `resource` appears on failed waits, failed creations, and `wait_timeout`. `transition` appears when an implicit stop, apply, and start sequence fails, and records the `phase` that failed (`stop`, `apply`, or `start`) and whether the change was applied. Without `--json`, `stderr` shows `Error:` (a summary of the failed resource when there is one), `Details:` (scalars only), `Request ID:`, `Usage:` (usage errors only), and `Hint:` lines.

### Error and hint reference

| Code | When | Retryable | What to do |
| --- | --- | --- | --- |
| `wait_timeout` | A `--wait-timeout` window elapsed before the target status. `error.resource` has the last seen `status`. Exit `1`. | Yes | Run the command in `error.hint`: `kibo workspace wait <id> --status <statuses> --wait-timeout <longer>` (or `kibo volume wait`). For `delete` and network changes the hint is `kibo <kind> get <id>`. The change continues in Kibotos. |
| `wait_timeout` (settled) | `error.resource.status` is settled and not a target: workspace `available` or `stopped`, volume `available`. | Not by waiting | Do not wait again. Act as `error.hint` says, for example ``Workspace wks_123 is stopped and will not reach available on its own. Start it with `kibo ws start wks_123`, or wait for another status with `--status`.`` Another action is `kibo ws stop`. |
| `cancelled` | The command was interrupted (Ctrl-C) or its context cancelled. Exit `1`. | No | The change continues in Kibotos. Check it with `kibo <kind> get <id>`. |
| `request_timeout` | A single request to Kibotos timed out (not a wait window). Exit `1`. | Yes | Check network connectivity and retry. |
| `unexpected_status` | A waited-on resource entered `failed` (or `lost`). `error.resource.failure` has the cause. | Depends on `error.resource.failure.retryable` | Retryable: `kibo ws start <id>` later; for `resource_exhausted` and `capacity_unavailable` failures, also another zone (with `--zone` when the command has it). Not retryable: inspect with `get`, then delete. |
| `resource_exhausted` | Inside `unexpected_status`: `error.resource.failure.code` is `resource_exhausted` (zone out of capacity). | Per `failure.retryable` | Zone hint only when `failure.retryable` is true and `failure.code` is `resource_exhausted` or `capacity_unavailable`. With `--zone` on the command: ``Zone nrt-1 is out of capacity. Retry with `kibo ws start wks_123` later, create it in another zone with `--zone` (see `kibo zone list`), or delete it with `kibo ws delete wks_123`.`` Without it: ``Zone nrt-1 is out of capacity. Retry with `kibo ws start wks_123` later, recreate it in another zone (see `kibo zone list`), or delete it with `kibo ws delete wks_123`.`` Non-retryable failure: ``Inspect it with `kibo ws get wks_123`, or delete it with `kibo ws delete wks_123`.`` (zone and IDs are examples). |
| `capacity_unavailable` | HTTP `503` from a create or start request. | Yes | The hint names the zone when known. With `--zone` on the command: ``Zone nrt-1 is out of capacity. Retry later, or create it in another zone with `--zone` (see `kibo zone list`).`` Without it: ``Zone nrt-1 is out of capacity. Retry later, or recreate it in another zone (see `kibo zone list`).`` (zone is an example). |
| `resource_exhausted` | Standalone error, retryable. | Yes | Hint: `This error is retryable. Retry the command in a few seconds.` Advice (not emitted): if it keeps failing, try another `--zone` (`kibo zone list`). |
| `resource_exhausted` | Standalone error, not retryable (409). | No | Hint: `The request exceeds a Kibotos resource limit. Request fewer resources, or delete workspaces and volumes you no longer need.` |
| `resource_in_use` | Something still refers to the resource: tags or workspaces to a template or Pack, a workspace network policy to an egress or resolver. | No | Move or delete the tags and delete the workspaces, or change the policy (`kibo workspace network <workspace>`), then retry. |

## Authentication & Profile Commands

### `kibo login`

Authenticate interactively via browser Device Authorization Flow (default) or non-interactively with `--api-key`.

| Flag | Description |
| --- | --- |
| `--console-url <url>` | Console base URL for device authorization (default `https://dash.kibo.to`) |
| `--api-url <url>` | Override API base URL stored in the profile |
| `--profile <name>` | Profile name to save credentials into |
| `--device-name <label>` | Device label displayed during browser approval (default: hostname) |
| `--no-browser` | Print verification URL without attempting to open a browser |
| `--api-key <kb_...>` | Non-interactive login with an API key (verifies via `GET /v1/zones` unless `--skip-verify`) |
| `--skip-verify` | Skip live API check when using `--api-key` |
| `--org <id-or-name>` | Organization to save as the default (a terminal asks when several are active; unknown values warn and keep the server default) |

The verification URL and code go to `stderr` in every mode. `kibo login -q` prints only the profile name. With exactly one eligible (non-suspended) organization, login picks it without asking; a suspended server default is skipped. `login`, `org use`, `profile use` and `logout` print which organization or profile is now active, or `Already using ...` when nothing changed.

### `kibo logout`

Revoke the session on the server and clear saved credentials for the active profile (or `--profile <name>`). The profile, its URLs and its organization stay, and the active profile does not change. `--json` reports `credentials_removed`, `session_revoked` (`null` when nothing was revoked) and `revoke_error`.

### `kibo whoami`

Show active profile, auth source, organization, email, API URL, masked key, and live accessible zones. Values taken from `KIBO_PROFILE` or `KIBO_ORG` are annotated with the variable that was set, for example `(from KIBO_PROFILE)` or `(from KIBOTOS_ORG)`. `-q` prints only the profile name.

| Flag | Description |
| --- | --- |
| `--offline` | Skip live `GET /v1/zones` connectivity check |

### `kibo org` (aliases: `orgs`, `organization`, `organizations`)

- `kibo org list` — List organizations accessible to your signed-in CLI user session (`*` marks active org)
- `kibo org use [id-or-name]` — Switch the active organization for the current profile (prompts interactively if omitted in a terminal; with `--no-input` or `--json` a missing argument exits `2` before any request). Matches ID, then exact name, then case-insensitive name; an ambiguous name exits `2` with `ambiguous_name`. An expired session exits `3`

### `kibo profile` (alias: `profiles`)

- `kibo profile list` — List saved profiles (`*` marks the profile in effect; `--json` adds `effective_profile` and `effective_profile_source`)
- `kibo profile use [name]` — Set active profile (warns when `KIBO_PROFILE` overrides it)
- `kibo profile delete [name]` — Delete a saved profile (announces the new active profile on `stderr`)

### `kibo version`

Show CLI version, Go SDK version, Go runtime, and platform. Root options `kibo --version` and `kibo -v` produce the same result. Use `--json` for structured output or `-q` for only the CLI version.

### `kibo update`

- `kibo update --check --json` checks for a newer stable CLI version without installing it. Read `current_version`, `latest_version`, `update_available` and `updated`.
- `kibo update --no-input --json` installs a newer stable CLI from GitHub Releases after SHA-256 verification. It requires write access to the installation directory and no Kibotos credentials.
- Automatic checks run at most once per 24 hours in interactive use. They are disabled in JSON, quiet and non-interactive modes. `KIBO_NO_UPDATE_CHECK=1` disables only automatic checks.

## Zone Commands

### `kibo zone` (alias: `zones`)

- `kibo zone list [--limit <n>] [--page-token <tok>]`
  - Returns `{ "data": Zone[], "next_page_token": string | null }`. Each `Zone` includes `id`, `display_name`, `region`, `country` (ISO 3166-1 alpha-2 uppercase string or `null`), `status`, and `default`.
  - Table output columns: `ID`, `NAME`, `REGION`, `COUNTRY` (`-` when null/empty), `STATUS`, `DEFAULT`.
  - Auto-paginates all pages when neither `--limit` nor `--page-token` is passed.

## Managed registry

- `kibo registry credential [repository] [-z|--zone ID] [--lifetime DURATION]` issues a push credential for one repository, a name of your choice such as `tools` or `images/runner` without prefix, tag or digest. Automation requires it. Only images that are already in the format of Kibotos can be registered; `kibo template build` and `kibo pack build` take any image and need no credential. Aliases are `credentials` and `cred`. Lifetime is `1m` to `1h` (for example `15m`) and defaults to `1h`. In a terminal, a stderr hint shows where to push and the matching `kibo template register --image` command.
- Capture JSON privately for `registry`, `repository_prefix`, `repository`, `username`, `password`, `expires_at`, and `zone`. Quiet output is only the password. Use the same credential's username with `docker login --password-stdin`.

## Builds

- `kibo template build [path]` and `kibo pack build [path]` build a directory (default `.`) with a `Containerfile` or `Dockerfile`, a tar file, or a tar file from stdin (`-`), and register a new template or Pack. `--image REF` converts an existing image instead.
  - A Pack image needs the labels `app.kibotos.pack.schema=v1` and `app.kibotos.pack.mount=NAME` (the directory it is mounted at, the same in every revision). `app.kibotos.pack.path=bin` is optional and names the directories added to `PATH`, separated by commas. It usually starts with `FROM scratch`.
- `kibo template revision build [template] [path]` and `kibo pack revision build [pack] [path]` do the same for a new revision. Pass `--tag latest` to make it the one workspaces use by default.
  - `--display-name` and `--description` default to the name of the directory or image for a new template or Pack; a terminal asks for them. A tar file from stdin needs `--display-name`.
  - `-f|--file` names the Containerfile inside the directory. `--target` selects a stage. `--build-arg KEY=VALUE` (or `KEY` from the environment) is visible in the image. What the ignore file names is not sent: the first that exists of `<containerfile>.dockerignore`, `.containerignore` and `.dockerignore`.
  - `--secret NAME`, `--secret id=NAME,env=VAR` or `--secret id=NAME,src=FILE` passes a secret for `RUN --mount=type=secret`. `--registry-login registry=HOST,username=NAME,env=VAR` (or `src=FILE`, `src=-`) signs in to a private registry. Neither takes the value itself. A value has a line of at least four characters, and each character of such lines is a `*` in the log.
  - The key needs `templates:write` and `templates:read`, or `packs:write` and `packs:read`. Without the read scope, the build runs but kibo cannot follow it.
  - `--tag` is repeatable. `-z|--zone` selects the zone of a new template or Pack. `--user` and `--shell` exist only for templates; an image that runs as root gets the account `user`.
  - `--builder-vcpus`, `--builder-memory` and `--builder-disk` size the workspace the build runs in (2 vCPUs, 3Gi, 16Gi). `kibo ws list` shows this workspace while the build runs. Do not stop or delete it, because the build then fails with `platform_error`.
  - The log goes to stderr. JSON is the build, with `result.id` and `result.revision`. `-q` prints the template or Pack ID (the revision ID for `revision build`) and no log. `--no-wait` returns the started build; with `-q` it prints the build ID.
  - Ctrl-C leaves a started build running and exits `1` with a hint. A build that had not started yet is cancelled.
- `kibo build` (alias `builds`):
  - `kibo build list [--kind template|pack] [--status STATUS] [--zone ID] [--limit N] [--page-token TOKEN]` lists zone by zone, the oldest build first.
  - `kibo build get [build]`
  - `kibo build logs [build] [-f|--follow]` prints the log to stdout. The exit status does not tell whether the build succeeded. After the build has ended, only the last 100 KiB of the log are left.
  - `kibo build cancel [build]`. A build that is registering or has ended cannot be cancelled (`invalid_state`).

## Template Commands

### `kibo template` (aliases: `tpl`, `templates`)

- `kibo template list [--owner <platform|organization>] [--zone <zone>] [--limit <n>] [--page-token <tok>]`
  - Returns `{ "data": Template[], "unavailable_zones": string[], "next_page_token": string | null }`.
- `kibo template get <id>`
- `kibo template revision list [template] [--limit <n>] [--page-token <tok>]`
- `kibo template revision` has `get`, `list`, `build`, `register` and `delete`.
- `kibo template revision get [template] [revision]` picks the template and then the revision in a terminal (the default revision is preselected). Automation passes both IDs.

The catalog shows tags sorted as `tag=revision` and the owner. Organization template details include the zone. Revision details and lists include selection and delivery state/reason pairs.

- `kibo template register --image REPOSITORY@sha256:DIGEST` (alias `create`) creates an organization template and its first revision. `--image` (the registry host and tag are ignored) is mutually exclusive with `--repository` and `--digest`. `--display-name` defaults to the repository's last path part and `--description` to the display name; a terminal asks for the image, then both. Optional flags are `--zone`, `--user`, `--shell`, and repeatable `--tag`. JSON contains the template and nested `revision`. Quiet output is the template ID.
- `kibo template revision register [TEMPLATE] --image REPOSITORY@sha256:DIGEST` (aliases `add`, `create`) registers another revision; a terminal picks the template first. `--repository` plus `--digest` also works. Optional flags are `--display-name`, `--description`, `--user`, `--shell`, and repeatable `--tag`. Quiet output is the revision ID. Both registration commands require a pushed manifest digest matching `sha256:[0-9a-f]{64}`.
- `kibo template tag set TEMPLATE TAG REVISION` requires exactly one of `--expected-revision CURRENT` or `--expect-absent` when not in a terminal. In a terminal the precondition is derived from a fresh read and reported (`Tag stable currently points to r2; moving it to r3.` or `Tag canary is new.`). Quiet output is the target revision.
- Tag names (`template tag set/delete`, `template register --tag`, `ws create --template-tag`, and the tag in a Pack `id:tag`) must match `^[a-z0-9][a-z0-9._-]{0,62}$`: 1 to 63 lowercase letters, digits, `.`, `_` or `-`, starting with a letter or digit. Anything else (`Stable`, `v1+beta`) exits `2` before any request.
- `kibo template tag delete TEMPLATE TAG --expected-revision CURRENT`, `kibo template revision delete TEMPLATE REVISION`, and `kibo template delete TEMPLATE` confirm in a terminal unless `--yes` is set. In a terminal `tag delete` picks the tag and fills the expected revision itself; automation still passes `--expected-revision`. The `revision delete` picker never preselects the default revision and hides revisions that a tag references or that are already deleting; when none remain it exits 1 with `no_deletable_revisions`. Human output is `Deleted template base.`, `Deleted revision r1 of template base.` or `Deleted tag stable from template base.`. JSON reports `id` and `deleted`; `-q` prints the ID.
- Template writes support `--idempotency-key KEY`. Reuse the key only for a retry of the same request.

## Workspace Commands

### `kibo workspace` (aliases: `ws`, `workspaces`)

All workspace commands accepting `[id-or-name]` accept either a `wks_...` ID or a unique workspace name (or open an inline arrow-key selector in interactive TTY mode). Async mutations (`create`, `start`, `stop`, `delete`, `network`) **wait until completion by default**; pass `--no-wait` (or `--wait=false`) to return immediately.

- `kibo workspace list [--guest-condition responding|unresponsive] [-s|--status <s>] [-z|--zone <z>] [-l|--label k=v] [--limit <n>] [--page-token <tok>]`
  - `--label` is repeatable.
  - Status values: `creating`, `available`, `stopping`, `stopped`, `starting`, `deleting`, `failed`, `unknown`.
- `kibo workspace get [id-or-name]` shows Pack tags and resolved revisions, plus `last_stop`, `storage_observations` and `guest_observation` when reported.
- `kibo workspace create [-t|--template <id>] [flags]`
  - `-t, --template <id>` *(prompted in TTY; required non-interactively)*: Template ID (supports `template@revision`). The prompt lists templates with a usable revision in the effective zone, then asks for vCPUs, memory and root disk unless `--vcpus`, `--memory` or `--disk` is set
  - `--revision <rev>` pins a revision. Alternatively, use `--template-tag <tag>` to select the revision bound to a tag.
  - `-n, --name <name>`: Human-readable workspace name
  - `-z, --zone <zone>`: Target zone ID (defaults to org default zone)
  - `--vcpus <n>`: Number of vCPUs (default `1`)
  - `--memory <size>`: Memory allocation (`4Gi`, `4096`; bare integer is MiB; default `1Gi`)
  - `--disk <size>`: Root disk size (`20Gi`, `20480`; bare integer is MiB; default `10Gi`)
  - `--network <mode>`: `public_internet` or `deny_all`
  - `--volume <vol_id:/path>` binds an existing volume at creation. Repeat it for each mount or pass one volume ID or name with `--mount`.
  - `--pack <pack_id>` accepts a bare ID (follow latest), `id:tag` (follow a named tag), or `id@revision` (pin). Pass up to four unique IDs.
  - `--desktop` attaches a Pack that provides `desktop.v1`, counts it toward the four-Pack limit, and shows the Desktop URL in human output.
  - With `--desktop`, the browser opens in a terminal once the workspace is available; `--no-open` skips it. Without `--desktop`, create never opens a browser. With no `--zone`, the desktop Pack is looked up only in the default zone.
  - `--console-url <url>` overrides the HTTP or HTTPS base for desktop links. JSON and quiet mode produce the workspace object and workspace ID, respectively.
  - `--mount <path>`: Mount path for `--volume` (e.g. `/data`)
  - `--delete-with-workspace`: Delete the attached volume when the workspace is deleted (requires `--volume`)
  - `--timeout <dur>`: When the workspace expires (`1h`, `30m`, `3600`; bare integer is seconds). Without it, the workspace stops one hour after the start, or earlier if the limit of the organization is shorter.
  - `--timeout-action <action>`: `stop` (default) or `delete` (requires `--timeout`)
  - `--no-timeout`: Disable automatic expiration. Cannot be combined with `--timeout` or `--timeout-action`
  - `-l, --label k=v`: Workspace label (repeatable)
  - `--wait` *(default `true`)* / `--no-wait`: Block until status reaches `available` (default) or return immediately
  - `--wait-timeout <dur>`: Max wait duration (default `300s` / `5m`)
- `kibo workspace update [id-or-name] [-n|--name <n>] [--clear-name] [-l|--label k=v] [--unset-label k]`
  - `--name` and `--clear-name` are mutually exclusive. `--label` and `--unset-label` are repeatable. In a terminal with no change flag, it asks for a new name with the current name as the default. Non-interactive runs need at least one change flag and otherwise exit 2.
- `kibo workspace delete [id-or-name] [--no-wait] [--wait-timeout <dur>] [-y]`
  - Waits by default until deletion completes (`404`) and returns `"status": "deleted"`. Confirms in TTY unless `-y`, and the confirmation lists volumes that are deleted with the workspace. The picker lists every workspace that is not deleting.
- `kibo workspace start [id-or-name] [--timeout <dur>] [--timeout-action <stop|delete>] [--no-wait] [--wait-timeout <dur>]`
- `kibo workspace stop [id-or-name] [--force] [--no-wait] [--wait-timeout <dur>] [-y]`
- `kibo workspace restart [id-or-name] [--force] [--timeout <dur>] [--timeout-action <stop|delete>] [--no-wait] [--wait-timeout <dur>]`
  - Every start sets a new timeout: one hour, unless `--timeout` or `--no-timeout` says otherwise. A restart, also one with `--restart` of another command, keeps a running workspace that never expires that way.
  - Pickers list workspaces in states the API accepts: `start` lists stopped or failed, and `stop` and `restart` list available. Restarting a stopped or failed workspace starts it without a stop. Always waits for `stopped` before starting again. `--no-wait` skips the final wait for `available`. In a terminal, `--force` asks a default-no confirmation unless `-y` is set.
- `kibo workspace timeout [workspace] [duration] [--timeout <dur>] [--timeout-action <stop|delete>] [--no-timeout]`
  - Pass the duration as an argument or with `--timeout`, not both. `--no-timeout` cannot be combined with a duration. Automation requires a duration or `--no-timeout`. In a terminal the duration prompt defaults to `1h`. The flags are `--timeout`, `--timeout-action`, and `--no-timeout`.
- `kibo workspace network [id-or-name] --mode <public_internet|deny_all> [--no-wait] [--wait-timeout <dur>]`
  - Add repeatable `--allow <IP_OR_CIDR>` and `--deny <IP_OR_CIDR>`, up to one `--egress <egress_id=IP_OR_CIDR[,IP_OR_CIDR...]>`, and up to one `--resolver <resolver_id[=egress_id]>`. The resolver uses a direct path when the egress ID is omitted. Connections that change route are cut at once; `--drain-seconds` has no effect any more.
  - `--mode` with rule flags replaces the complete policy; `--mode` alone changes only the mode and keeps the rules (nothing is sent when the mode is already set). Without `--mode`, a terminal asks for the mode (the current one is the default and changes nothing) and keeps the existing rules; rules passed without `--mode` are merged into the current policy when it is `public_internet`, and fail with `invalid_state` (exit 1, before any request that changes it) on `deny_all`. A no-op still prints the workspace. Switching to `deny_all` removes every rule; a terminal confirms (default No) and `-y` skips it. Running workspaces wait by default until `network.applied` is true. Stopped workspaces apply the policy on the next start.
- `kibo ws network allow|deny [workspace] <ip-or-cidr...> [--remove]` updates the matching address list and deduplicates entries.
- `kibo ws network use-egress [workspace] [egress] [dest-cidr...] [--clear]` sets or clears the egress rule. Automation requires destination CIDRs when setting it. A terminal can prompt for the destinations with `0.0.0.0/0, ::/0` as the default (`0.0.0.0/0` only for a WireGuard egress without an IPv6 tunnel address, with a stderr note that IPv6 stays on the direct path).
- Network edits that start from the current policy (including the mode picker of a bare `kibo ws network`) send its revision when the API reports one. A concurrent change fails with `conflict` (exit 1) and the hint `The network policy of <workspace> changed after kibo read it. Run the command again to apply your change on top of the new policy.`; run the command again. `--mode` with rule flags replaces the policy and sends no revision.
- `kibo ws network use-resolver [workspace] [resolver] [--via-egress|--clear]` sets or clears the DNS resolver. `--via-egress` selects the existing workspace egress for DNS. Egress and resolver pickers list only the workspace's zone, and an explicit one from another zone exits 2. Clearing an egress fails with `invalid_state` while a resolver routes through it; switching to another egress moves that resolver along. All incremental network commands retain unrelated policy fields and support standard wait flags. Switch to `public_internet` before adding rules in `deny_all` mode.
- `kibo workspace volume attach [workspace] [volume] --mount /data [--delete-with-workspace]` adds one binding. IDs and names are accepted. In a terminal, omit `--mount` to be prompted for it. The first volume on a workspace uses the API default mount when `--mount` is omitted; later volumes require `--mount` in automation. The guided volume picker shows only same-zone, available, unbound volumes.
- `kibo workspace volume detach [workspace] [volume] [--all]` removes one binding when a volume is given. With no volume in a terminal, a single binding is confirmed and multiple bindings open a picker, including **All volumes**. With no volume in automation, pass `--all` to clear all bindings.
- `kibo workspace volume set [workspace] [vol_id:/path...] [--clear]` replaces all volume bindings (`ws volumes` is an alias of `ws volume`). In automation, pass bindings or `--clear` to detach every volume; a terminal prompts for the bindings and confirms clearing. If the workspace is omitted, the picker shows running, stopped or failed workspaces that have volumes. Detaching or clearing on a workspace without volumes is a no-op that prints the workspace.
- `kibo workspace resize [id-or-name] [--vcpus <n>] [--memory <size>] [--disk <size>]` changes at least one resource. Supply at least one flag in automation. Sizes accept units such as `4Gi`; a bare integer is MiB. Guided resize uses current values as defaults and sends changed fields; with no change it prints a notice and applies nothing. The root disk can only grow.
- `kibo workspace packs set [workspace] [pack_id...] [--clear]` replaces the ordered list for the next start using the same selectors as `ws create --pack`. In a terminal, omit the workspace to choose one; the prompt shows the current selectors as the default (Enter keeps them) and accepts `none` to clear. Clearing asks for confirmation (default No) unless `--yes` is set. In automation, pass selectors or `--clear` to remove every Pack.
- `kibo ws pack add [workspace] [pack_id]` appends a bare, tagged or pinned selector if missing. Other bindings retain their tags or pins. `kibo ws pack remove [workspace] [pack_id]` removes one existing binding. In a terminal, add lists only workspaces with fewer than four Packs and hides bound Packs; remove picks from the bound list.
- Resize and volume commands ask once before stopping, applying the change, and starting a running workspace in a terminal. Pack mutations ask once before saving and restarting a running workspace. Declining cancels before mutation. In automation, pass `--restart` to opt in. `--wait-timeout` applies to each transition. Resize, volume, and Pack commands accept `--no-wait` to skip the final wait for `available`. A failed transition reports the current status and the recovery command in `hint`, with `transition.phase` in JSON.
- `kibo workspace metrics [id-or-name] [--start <RFC3339>] [--end <RFC3339>]` reads host and guest time series. If both bounds are given, start must precede end. Only the workspace is prompted.
- `kibo workspace wait [id-or-name] [-s|--status <s1,s2>] [--wait-timeout <dur>]` (default `--status`: `available`; default `--wait-timeout`: `5m`)
  - `--status` accepts comma-separated values or repeated flags. A wait that runs out of time fails with `wait_timeout` (exit `1`); re-run with a longer `--wait-timeout`.

### `kibo desktop [workspace]` (also `kibo ws desktop`)

- Choose a workspace in a terminal or pass an ID or unique name. Attaches a Pack that provides `desktop.v1` if needed, preserving existing Pack bindings.
- `--start` starts a stopped workspace. A starting or creating workspace is waited on without a question; a stopping workspace fails with `invalid_state`. `--restart` restarts an available workspace that was started without the Pack. In a terminal, the command asks one `[Y/n]` question for the applicable action if its flag is omitted (`--yes` does not answer it). Without a flag in automation, a stopped workspace is not started and the command warns on stderr (also under `-q` and `--json`).
- `--wait` is enabled by default, with `--wait-timeout` set to `5m`. `--no-wait` skips waiting for the workspace to become available. A restart always waits for the stop before sending the start request.
- In a terminal with human output, the browser opens when the workspace is available and any required restart has been performed; `--no-open` skips it. `--console-url <url>` overrides the HTTP or HTTPS base. The link includes `?org=<id>` when the CLI has an organization ID.
- `--json` returns `workspace_id`, `status`, `desktop_enabled`, `pack_id`, `restart_required`, and `url`. `-q` prints the URL alone. When `restart_required` is true, run the command again with `--restart` to apply the Pack.
- `kibo desktop screenshot [workspace] [local-file|-]` saves a PNG. `kibo desktop click [workspace] [x] [y] [--button left|middle|right] [--double]`, `kibo desktop type [workspace] [text]` and `kibo desktop press [workspace] [key...]` send input. Positions are pixels of the screenshot; join keys with `+` (`ctrl+c`). A character is its own name and `plus` is the key `+`; the other names are `shift`, `ctrl`, `alt`, `super`, `enter`, `tab`, `escape`, `backspace`, `delete`, `insert`, `space`, `home`, `end`, `pageup`, `pagedown`, `up`, `down`, `left`, `right`, `f1` to `f12`. They need an available workspace with a running desktop, which takes a few seconds to appear after the start. A workspace named like one of these commands needs its ID.

## Execution, file transfers, and tunnels

- `kibo exec [workspace] [flags] [-- command [args...]]` runs explicit argv after `--`. Automation supplies both the workspace and argv. In a terminal, omit the workspace to choose an available one. Omit argv to enter one command interpreted by `/bin/sh -c`. Put the whole remote command after `--`: extra arguments without `--` and unknown flags exit 2 with a hint to do so. A lone `--` asks `Command:` in a terminal.
  - Flags are `--workdir <path>`, repeatable `--env KEY=VALUE`, `--timeout <seconds>`, `--user <user>`, `--stdin <text|->`, and `--stream`. Stdin can have any size.
  - There is no time limit by default; `--timeout` kills the command and exits `124`. Human output is printed as it arrives. `--json` prints one object at the end with `exit_code`, `signal`, `termination_reason`, `stdout`, `stderr`, `truncated` (each stream keeps its first 8 MiB) and `duration_ms`. `--stream --json` emits one event per line: `started`, `stdout`, `stderr`, `exited`.
  - `kibo exec [workspace] -it` opens a Bash or sh login shell on a Unix PTY. Pass `--start` to start a stopped workspace and `--wait-timeout <dur>` to bound each wait; `--start` requires `-it` and is otherwise a usage error. A stopped or failed workspace is handled as `kibo shell` does, with `exec -it` wording in the prompt and hints. Add `-- <command> [args...]` for an explicit PTY command. PTY requires terminal stdin and is incompatible with `--stream`, `--stdin`, and JSON.
- `kibo shell [workspace] [--workdir <path>] [--user <user>] [--env KEY=VALUE] [--start] [--wait-timeout <dur>]` opens a login shell on a Unix PTY. It asks one `[Y/n]` question before starting a stopped or failed workspace in a terminal; `--yes` does not answer it. Use `--start` to authorize the transition explicitly; non-interactive runs on a stopped workspace need it and otherwise fail with `invalid_state`. A starting workspace is waited on, and a stopping one fails with `invalid_state`.
- `kibo cp [src] [dst] [--user <user>] [--mode 0644] [--create-only]` copies a file or a directory between a local path and a `workspace:path` operand. An existing destination directory receives a source directory inside it; a source ending in `/.` copies only the content. Permissions and symbolic links are kept. A destination directory keeps the source filename. In a terminal `kibo cp` with no arguments asks "What do you want to copy?"; a lone local path asks for a workspace and uploads to `./<filename>`; a lone `workspace:/path` downloads to `./<filename>`. A defaulted `./<filename>` that already exists is never overwritten silently: a terminal asks (default No; `--yes` answers), and non-interactive runs without `--yes` exit 2 before any request with a hint to pass a destination. An explicit destination overwrites. Non-interactive calls need both operands and exit 2 otherwise. `-` as the source reads one file from stdin, and as the destination writes one to stdout. JSON downloads need a local file. Uploads support `--mode` and `--create-only`. JSON for a directory has `files` and `size_bytes`. A missing local source is reported before authentication.
- `kibo files ls [workspace] [path] [--depth <n>]` lists entries under the path. The default `.` resolves to the selected user's home directory.
- `kibo files stat [workspace] [path]` shows attributes. `kibo files get [workspace] [path] [local-file|-] [--range bytes=0-1023]` writes bytes to stdout when the remote path is an argument; the local-file question appears only when the remote path was prompted (default `./<filename>`, `-` for stdout; an existing default file asks before it is overwritten). A local directory target keeps the remote filename and its parent must exist. With `--json`, supply a local file to receive metadata.
- `kibo files put [workspace] [local-file|-] [path] [--mode 0644] [--create-only]` uploads from a local file or stdin. The remote path is optional for local files and defaults to `./<local-filename>`; a path ending in `/` gets the local filename. Uploading from stdin needs a remote file path.
- `kibo files mkdir [workspace] [path] [--mode 0755]`, `kibo files mv [workspace] [source] [destination]`, and `kibo files rm [workspace] [path]` manage workspace files. Terminal deletion asks for confirmation.
- All file commands accept `--user <user>`. They prompt only for the available workspace and missing required paths. Supply those explicitly in automation.
- `kibo tunnel [workspace] [port]` forwards a local TCP listener to guest loopback. Supply a positional port or `--unix-path <absolute-path>` in automation (only sockets of the platform below `/run/kibotos/services`, owned by `root:root` with the mode `0600`; your own programs should listen on TCP); a single integer argument is the port, and a port-only call in automation exits 2 asking for the workspace first. A terminal asks for the guest port if the target is omitted, with `8080` as the default. Optional flags are `--family ipv4|ipv6` for TCP and `--listen <host:port>` (default `127.0.0.1:<port>`, falling back to a free local port with a notice when taken; an explicit `--listen` that is taken fails with `listen_failed`). A workspace that is not available returns `invalid_state`. JSON startup output includes `workspace_id` and `listen`.

## Packs, Egresses, and Resolvers

- `kibo pack build`, `kibo pack revision build` create Packs of your organization (see Builds). `kibo pack register`, `kibo pack revision register`, `kibo pack tag set|delete`, `kibo pack revision delete` and `kibo pack delete` work like their `kibo template` counterparts and need `packs:write`. There is no list of the revisions of a Pack; `kibo pack get` shows the default revision and the tags. `kibo pack register --json` prints the revision with its `pack_id`; `-q` prints the Pack ID.
- `kibo pack list [--zone <id>] [--limit <n>] [--page-token <token>]` queries the catalog. `kibo pack get [pack_id]` picks a Pack in a terminal when the ID is omitted. `kibo pack revision get [pack] [revision]` shows a revision and, in a terminal, asks for the Pack and then picks one of the revisions named by its tags (default revision first; `Enter another revision…` types one; a Pack without tags asks directly). Inspect tags and architectures in the catalog and selection/delivery state and reasons on revisions. Always supply a Pack ID in automation. When some zones do not respond, a picker for Packs, templates, egresses or resolvers prints `Some zones did not respond, so their <resources> are not listed: <zones>` on stderr before it asks.
- `kibo egress list` and `kibo resolver list` accept `--zone`, repeatable `--label KEY=VALUE`, `--limit`, and `--page-token`. Lists auto-paginate unless a limit or cursor is supplied.
- Both resources support `get [id-or-name]`, `update [id-or-name]`, and `delete [id-or-name]`. Terminal commands pick a resource when omitted. Automation requires a canonical ID or a unique name. Names match exactly first, then case-insensitively. Ambiguity yields exit 2 and candidate IDs in automation. A terminal delete confirms the action. Deletion fails while a workspace policy references the resource.
- `kibo egress create` creates a SOCKS5, WireGuard or Shadowsocks egress. In a terminal it asks for the protocol only when it cannot infer one from the flags, then one question per protocol, then an optional name (Enter takes a suggested name; `-` leaves it empty). The server must have a public address. For SOCKS5 pass `--address <host:port>`. Other flags include `--name`, `--zone`, repeatable `--label`, `--username`, `--password` or `--password-env <variable>`, `--tls`, `--server-name`, `--ca-cert <PEM-file>`, and `--udp-enabled`.
- Create and update accept `--protocol` (`socks5`, `wireguard` or `shadowsocks`), which has no default: it is inferred from the flags (`--address`, `--username` or `--tls` mean SOCKS5; WireGuard flags or `--wireguard-config` mean WireGuard; `--shadowsocks-uri`, `--shadowsocks-uri-env` or `--method` mean Shadowsocks). `--wireguard-config <wg-quick .conf>` imports a WireGuard file (`DNS`, `AllowedIPs`, `PersistentKeepalive`, `ListenPort`, `Table`, `SaveConfig`, `FwMark` and the `PreUp`, `PostUp`, `PreDown` and `PostDown` hooks are ignored with a warning; explicit flags override it). `--shadowsocks-uri` and `--shadowsocks-uri-env` import an `ss://` SIP002 URI with a 2022 method (the `#tag` becomes the default name; plugins are rejected). `--udp-enabled` forwards UDP to policy destinations.
- For WireGuard, supply `--endpoint host:port`, `--peer-public-key`, `--private-key` or `--private-key-env`, and repeatable `--tunnel-address` (1–2 IPs, one per family). Optional flags are `--preshared-key` or `--preshared-key-env`, `--mtu` (1280–1420), and `--icmp-enabled`. The response exposes the derived and peer public keys.
- For Shadowsocks, supply `--address host:port`, `--password` or `--password-env`, and `--method` with one of `2022-blake3-aes-128-gcm`, `2022-blake3-aes-256-gcm`, or `2022-blake3-chacha20-poly1305`. Each secret accepts a literal or an environment variable name. Use the environment form in automation.
- `kibo resolver create --upstream <IP|host:port|https://URL>` configures the DNS upstream; the protocol is inferred (`https://` means HTTPS, anything else UDP). Pass `--protocol tcp` or `--protocol tls` for those transports. A terminal asks only for the upstream, then an optional name if `--name` was omitted. Creation flags also include `--zone` and repeatable `--label`.
- Egress and resolver updates accept `--name`, `--clear-name`, `--label`, and `--unset-label`. A flagless update in a terminal prompts for a new name. An egress update merges with the current configuration, but secrets are never returned and any config flag replaces the configuration, so supply them again on every configuration change, not only when changing the endpoint (WireGuard always needs the private key, SOCKS5 the password whenever a username is set, Shadowsocks always the password): a terminal prompts with hidden input, and scripts pass `--password-env`, `--shadowsocks-uri-env`, `--private-key-env` or `--wireguard-config`. A WireGuard preshared key is dropped unless passed again (with a warning), and an explicit `--protocol` reconfigures from scratch. `--udp-enabled` and `--icmp-enabled` change only when passed; `--tls=false` removes TLS. A resolver update keeps the current `tcp` or `tls` protocol when only `--upstream`'s address changes, and keeps the address when only `--protocol` changes. A rename that changes nothing prints `No changes to egress proxy (egr_test).` and exits 0; deletion prints `Deleted egress proxy (egr_test).` (`-q` prints the ID). A new configuration cuts existing connections; `--drain-seconds` has no effect any more.

## Volume Commands

### `kibo volume` (aliases: `vol`, `volumes`)

All volume commands accepting `[id-or-name]` accept either a `vol_...` ID or a unique volume name (or prompt in TTY). Async mutations (`create`, `resize`, `delete`) **wait by default**; pass `--no-wait` to return immediately.

- `kibo volume list [-z|--zone <z>] [--attached <true|false>] [-l|--label k=v] [--limit <n>] [--page-token <tok>]`
  - Status values: `creating`, `available`, `resizing`, `deleting`, `failed`, `lost` (its data is gone), `unknown`. A volume that a running workspace uses can also be reported as `attached`. Do not wait for that status: `workspace_id` names the workspace a volume is bound to.
- `kibo volume get [id-or-name]`
- `kibo volume create -s|--size <size> [-n|--name <n>] [-z|--zone <z>] [-l|--label k=v] [--no-wait] [--wait-timeout <dur>]`
  - `--size` accepts bare GiB (`50`) or units (`50Gi`, `1Ti`). Waits for `available` by default.
- `kibo volume update [id-or-name] [-n|--name <n>] [--clear-name] [-l|--label k=v] [--unset-label k]`
- `kibo volume resize [id-or-name] -s|--size <size> [--no-wait] [--wait-timeout <dur>]`
  - Grows an `available` volume to a larger size. Waits for `available` by default.
- `kibo volume delete [id-or-name] [--no-wait] [--wait-timeout <dur>] [-y]`
  - The picker lists only unattached volumes that are not deleting. An attached volume fails before the confirm with `volume_attached` and a `kibo ws volume detach` hint. In a terminal, resize, update and delete fetch a `vol_` ID once so prompts show the name and current size.
- `kibo volume wait [id-or-name] [-s|--status <s1,s2>] [--wait-timeout <dur>]` (default `--status`: `available`; default `--wait-timeout`: `5m`)

## Exposure Commands

`kibo open [workspace] [port] [--ttl <dur>] [--no-open]` reuses an active exposure for the port or creates one. The workspace must be available (a named one is checked too); otherwise it fails with `invalid_state` before any exposure request. A single integer argument is the port. In a terminal with no port, it offers the workspace's active exposures plus `Other port…`. `--ttl` is ignored with a warning when an exposure is reused. Human output in a terminal prints and opens the URL unless `--no-open` is set. Quiet, JSON, `--no-input`, and non-terminal runs never open the browser; quiet prints the URL alone and JSON returns the exposure object.

### `kibo exposure` (aliases: `exp`, `exposures`)

- `kibo exposure list [workspace] [--include-revoked] [--limit <n>] [--page-token <tok>]`
  - Status values: `active`, `revoked` (also after it expired).
- `kibo exposure get [workspace] [exposure_id|port]`
  - A lone `exp_...` is the exposure (workspace picked in a terminal; pass the workspace first non-interactively). A port matches active, unexpired exposures only; several matches are `ambiguous_name` (exit 2) when non-interactive.
- `kibo exposure create [workspace] [port] [--ttl <dur>]`
  - The port is the second positional argument (1-65535); a single integer argument is the port. `--ttl` accepts durations (`1h`, `30m`) or seconds (API default: `3600`).
- `kibo exposure revoke [workspace] [exposure_id|port] [-y]`

## Common API Error Codes

| HTTP | Code | Retryable | Meaning |
| --- | --- | --- | --- |
| `400` | `invalid_request`, `template_unavailable_in_zone`, `zone_mismatch` | No | Fix parameters (e.g., match volume and workspace zone) |
| `401` | `unauthenticated` | No | Exit `3`: re-authenticate via `kibo login` or `KIBOTOS_API_KEY` |
| `403` | `zone_not_permitted`, `permission_denied`, `organization_suspended` | No | Not allowed for this key or organization |
| `404` | `workspace_not_found`, `volume_not_found`, `exposure_not_found`, `template_not_found`, `template_revision_not_found` | No | Resource ID does not exist or was deleted |
| `408` | `wait_timeout` | Yes | Wait window elapsed before target state; inspect `details` and re-wait unless the resource has settled in another status |
| `409` | `operation_in_progress` | Yes | Another async transition is active; wait briefly and retry |
| `409` | `invalid_state`, `unexpected_status`, `volume_attached`, `resource_exhausted`, `zone_draining`, `idempotency_key_reused` | No | Precondition failed (e.g., stop workspace before attaching/detaching volume) |
| `429` | `rate_limited`, `resource_exhausted` | Yes | Back off and retry |
| `500` | `internal_error` | Yes | Transient server error |
| `503` | `capacity_unavailable`, `zone_unavailable`, `authentication_unavailable`, `outcome_unknown` | Yes | Transient zone/capacity issue; retry or try another zone |

File commands report `not_found`, `already_exists`, `conflict`, `permission_denied` and `invalid_request`. A failed build reports `build_failed`, `build_timeout`, `source_invalid`, `start_timeout`, `image_invalid`, `registration_rejected`, `capacity_unavailable` or `platform_error` with the build in `error.resource`.

For `storage_full`, use the workspace's storage observations to locate the affected filesystem. Free space or grow the corresponding root disk or volume. For `capability_unavailable`, check zone support. For `template_unavailable` or `pack_unavailable`, inspect the catalog and revision in the target zone.
