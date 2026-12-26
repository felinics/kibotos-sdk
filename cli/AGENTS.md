# kibo CLI design standard

This standard applies to the Kibotos CLI, its tests, and its user-facing documentation.

## Design for humans and agents

- Make the common terminal workflow short. A user should be able to type a command
  and supply its essential missing inputs without memorizing IDs or defaults.
- Provide a complete explicit invocation for every guided command. Scripts, CI,
  and AI agents supply arguments and flags with `--no-input` and `--json` or `-q`.
- Keep command syntax, output, and exit status stable for existing callers. Use
  arguments for primary targets and flags for tuning.
- Use **Kibotos** as the product name in help, prompts, errors, examples, docs,
  and skills. Use `kibo` for the binary and command names.

## Keep interaction minimal

- Start with one or two questions at most. Ask for a missing primary target and
  the core value needed to perform the action. Skip questions for supplied inputs.
- Eligible questions include a missing workspace, volume, template, or other
  target, and an essential port, address, protocol, command, path, or mount.
  A short optional name is appropriate in an existing guided creation flow.
- Some operations need multiple essential values. File move and upload can ask for
  two paths. Resolver creation asks for one upstream (an IP, host:port, or https:// URL; the protocol is inferred) and an optional name.
  Guided resize asks for three current resource values after choosing the workspace.
  Between the template and the name, guided workspace creation asks for a vCPU and memory preset and for the root disk.
  Resource flags and prompts accept units such as `4Gi` and `512Mi`, and a bare
  integer means MiB; the volume size flag keeps GiB.
  These flows stay inline and use defaults where the command has them.
- Keep optional tuning on flags. Examples include `--zone`, `--label`, `--workdir`,
  `--env`, `--timeout`, `--user`, `--tls`, `--ca-cert`, `--udp-enabled`,
  file `--mode`, `--range`, `--family`, `--listen`, `--revision`, `--start`,
  and `--end`.
- Use only `internal/prompt` for questions. `Select` handles arrow keys,
  `Input` handles a short validated line, `Password` reads a masked secret, and `Confirm` handles an explicit
  yes or no. Prompts go to stderr. Terminal selectors collapse to
  `✓ Label: value` and restore terminal state before returning.
- Reuse the same validation for prompted and explicit input where applicable.
  Give the question a clear label, add a safe default where useful, and allow
  cancellation without applying a mutation.
- Filter resource picker options by the operation's eligible states, zones, or
  bindings. For example, exec uses available workspaces, attach uses
  same-zone, available, unbound volumes, volume delete uses unattached volumes,
  lifecycle commands use the states the API accepts, and network egress and
  resolver pickers use the workspace zone (an explicit one from another zone
  returns `zone_mismatch`). Give an empty picker a clear message. The create/start suggestions on an empty picker are opt-in per command through `withStartHint`; use them only where an available workspace is needed, never for stop, restart, or delete. A default local download path that already exists needs `confirmDefaultOverwrite` (terminal question, or exit 2 without `--yes`); an explicit destination overwrites.
- Take a port as a positional argument, never a flag: `open`, `tunnel`, and
  `exposure create` use `[workspace] [port]`, and `exposure get` and `revoke` use
  `[workspace] [exposure_id|port]`. When a command takes `[workspace] [port]` and
  receives exactly one argument that is a plain integer, treat it as the port and
  pick the workspace; any other single argument is the workspace. A port given to
  `get` or `revoke` matches only the active, unexpired exposure on that port.
- Open a browser automatically only when `shouldOpenBrowser` allows it: the
  terminal is interactive (`a.isInteractive()`), the output is for humans (not
  `--json` or `-q`), `--no-open` was not passed, and the target is available. `open` checks the workspace state (a named one too) before it touches exposures, as `tunnel` does; `ws create` opens the desktop only with `--desktop`.
  The opt-out flag is `--no-open`; do not add an `--open` flag. Print the URL
  either way.
- The mount path flag is `--mount` everywhere. Do not add `--mount-path` or a
  `--volume` flag to `ws volume attach`; the volume is a positional argument.
- Use `confirmDestructive` for destructive actions such as delete, revoke,
  file removal, force-stop, clearing all volume bindings, clearing every Pack,
  and dropping network rules when switching to `deny_all`. Default to no.
  `--yes` skips these confirmations only. Non-interactive commands skip them
  automatically, except that clearing Packs needs an explicit `--clear`. A
  non-interactive `ws volume detach <workspace> <volume>` names its target and
  proceeds. Clearing every volume needs `--all` or `--clear`.
- Use the prompt reader for subsequent stdin data if a prompt has buffered
  bytes. Finish picker interaction before starting a remote PTY.

## Auto-orchestration & state transitions

- For resize and volume changes on a running workspace, ask one confirmation that names the stop, change, and start. Route the sequence through `withStoppedWorkspace`, and wrap mid-sequence failures with `transitionFailure`. With consent, stop, wait for `stopped`, apply the change, start, and wait for `available`. Pack changes on a running workspace ask before saving the new list and restarting. Opening a shell or `exec -it` on a stopped or failed workspace asks one `[Y/n]` question before starting it (`resolveSessionWorkspace`, with `sessionKind` supplying the command's own wording), and `--start` skips the question. Desktop shares `pickSessionWorkspace` and `awaitSessionWorkspace` but runs its own flow: in a terminal it asks the same question, but non-interactively without `--start` it warns on stderr (also under `-q` and `--json`) and exits 0 instead of returning `invalid_state`, because the URL is still useful. `--start` on `exec` requires `-it` and is a usage error otherwise. A starting or creating workspace is waited on without a question, and a stopping one is an `invalid_state` error; a stop-then-start restart goes through `restartWorkspaceAndWait`. Restarting a stopped or failed workspace starts it without a stop.
- The transition question defaults to `[Y/n]`. A change that also clears data (detaching the last volume or clearing Packs) defaults to No, and that one question covers the clear and the restart. Switching a workspace to `deny_all` has no restart; it uses its own default-No `confirmDestructive` question about the dropped rules. Ask at most one question. Declining returns `prompt.ErrCancelled` before any mutation.
- `--yes` answers destructive confirmations only (delete, revoke, clear, force-stop). It never answers a transition question and never starts or restarts a workspace on its own. Only `--restart --yes` skips the clearing question.
- Finish every check before the first question or stop. This includes volume zone, volume state, mount path, and no-op detection (`checkVolumeEligibility` and similar). A change that equals the current state prints a notice and returns without a transition.
- When a step fails after the stop, `transitionFailure` prints the current status and a recovery command (`kibo ws start` or `kibo ws restart`) and does not start the workspace after a failed change. JSON errors carry `transition.phase`.
- When `a.isInteractive()` is false, implicit transitions require explicit `--restart` or `--start` where supported. `--yes` alone does not authorize a transition. Without opt-in, offline mutations let the API enforce state and Pack changes take effect on the next start. Explicit opt-in runs without a transition prompt. Required inputs still fail with exit 2 before auth.
- A start sets a timeout of one hour unless the request says otherwise. Every stop-then-start of a running workspace passes `restartTimeout`, read before the stop, so that a workspace that never expires stays that way. An explicit timeout flag wins.
- A restart always waits for `stopped` before starting. For commands that support `--no-wait`, it skips only the final wait for `available`. Keep destructive `--force` confirmation default-no in a terminal unless `--yes` is set.

## Preserve the automation contract

`a.isInteractive()` is false under any of these conditions.

- `--no-input` or `-q` is set.
- The effective format is JSON, including `--json`, `-o json`, or the
  `KIBO_OUTPUT` / `KIBOTOS_OUTPUT` environment setting.
- `CI`, `KIBO_NO_INPUT`, or `KIBOTOS_NO_INPUT` is truthy.
- `TERM=dumb` or either stdin or stderr is a non-TTY.

`InteractiveOverride` controls the TTY check in tests. Production commands use
`a.isInteractive()` for all guided branches. A pipe on stdout alone leaves the
stdin and stderr checks in effect. Ask for explicit machine output in scripts.

### Validation and resource resolution

1. Parse the argument shape and validate explicitly passed flags before
   `a.requireClient()`. Check cross-flag conflicts at the same point.
2. In non-interactive mode, check required arguments and flags before
   `a.requireClient()`. Return `ExitUsage` (2) with an actionable `Hint`.
   Use `missingFlagError` for flags with a name in `details.missing_flags`.
3. Resolve resource references after local validation. Reuse the shared
   `resolve*` and pagination helpers. Canonical `wks_`, `vol_`, `egr_`,
   and `rsv_` IDs bypass lookup. Pack references are IDs and go directly
   to the requested API endpoint.
4. Picker state filters apply only when the reference is omitted. An explicit name resolves exactly like its ID, and the command or the API judges the state. Prefer an exact name match, then case-insensitive matches. Interactive
   ambiguity uses a picker. Non-interactive ambiguity returns `ambiguous_name`
   and candidate IDs with exit 2. A reference with zero matches goes to the API.
5. Fetch resource state when the operation needs it. `ws volume attach` can
   use the API default mount for a first volume, so an omitted `--mount` can
   only be rejected after reading the current bindings. Run every remote
   eligibility check (`checkVolumeEligibility`) before the first stop.

### Output and status

- Keep data, JSON results, IDs, and file bytes on stdout. Send prompts,
  spinners, warnings, hints, and errors to stderr.
- Keep JSON field names and shape stable. `exec --stream --json` emits one
  event per line. `files get --json` requires a local destination and emits
  download metadata. Preserve each command's quiet output.
- Wait by default for async mutations that expose wait flags. Use `--no-wait`
  to return immediately and preserve the existing `--wait-timeout` behavior.
- Route every wait through `a.waitWorkspace` or `a.waitVolume`, and every
  CLI-side poll timeout through `a.pollTimeout`. Never call `client.*.Wait`
  directly: the helpers show the spinner and record `a.activeWait`, which
  error hints use to name the resource.
- Auto-paginate lists unless the caller supplies `--limit` or `--page-token`.
  The SDK guards against repeated page tokens. Deduplicate unavailable-zone warnings
  where collecting pages.
- Accept readable units where supported, such as `4Gi` and `1h`. Readable
  units are the flag form (`--memory 4Gi`, `--disk 40Gi`); a bare integer still means MiB.

| Status | Contract |
| --- | --- |
| `0` | Success |
| `1` | API or runtime error, including cancelled prompts |
| `2` | Usage, validation, or ambiguous name |
| `3` | Missing, invalid, or expired authentication |
| `4`, `5` | No dedicated CLI meanings in the current contract |
| `130` | Remote `exec` process interrupted by SIGINT |
| Other `exec` statuses | Remote process status, `124` on timeout, or `128 + signal` for a signal |

Structured CLI and API errors go to stderr in JSON mode. Remote process status
travels with the exec result or exit event.

```json
{
  "error": {
    "code": "invalid_usage",
    "message": "workspace ID or name is required",
    "exit_code": 2,
    "hint": "Pass a workspace ID or name."
  }
}
```

API errors can also include `status`, `request_id`, `retryable`, and `details`.
The envelope adds optional `hint`, `usage` (usage errors), `resource`
(`kind`, `id`, `status`, `zone`, `failure`), and `transition` (`phase`,
`changes_applied`). Keep the API's `code`, `message`, and `details` unchanged
in JSON, except that the SDK adds the reason to the message of a wait that failed; a summary belongs only in the human `Error:` line.

Human error output goes to stderr in this order: `Error:`, `Details:` (scalar
values only, never raw JSON), `Request ID:`, `Usage:` (usage errors only),
and `Hint:`. Omit a line when it has no content.

## Builds

- `build` commands exist next to `register`: `template build`, `pack build`, and the same under `revision`. Everything they share is in `build.go` and `build_source.go`.
- Never take a secret or a registry password as a value of a flag or an argument, and never print one. `--secret` and `--registry-login` name an environment variable, a file, or stdin. Say so in the error when a value is passed.
- Check the directory, the Containerfile, and all flags before authentication.
- The log goes to stderr in human and JSON mode and is off with `-q`. The result on stdout is the template or Pack, in JSON the build.
- Ctrl-C does not ask. Before the files are sent, nobody else can complete the build, so cancel it. Afterwards leave it running, exit 1, and print how to follow and cancel it.
- Give every failure code of a build a hint in `hints.go`.

## Checklist for changing a command

- Write the short terminal usage and the complete explicit usage. Reflect both
  in Cobra help and keep defaults consistent with the request sent to the API.
- Exercise each guided branch with `InteractiveOverride` and scripted stdin.
  Assert prompt labels, filtered candidates, and the final API request.
- Test missing required input with `--no-input` and `--json`. Assert exit 2,
  an actionable hint, empty stdout, and zero auth or HTTP requests.
- Test JSON and quiet output. Cover canonical ID fast paths, exact and folded
  name lookup, ambiguity, and pagination for commands that resolve resources.
- Where confirmation applies, test cancel, accept, and `--yes`. Assert that
  cancellation never sends a mutation.
- Update `README.md`, `docs/` and its page index, and `../skills/use-kibo/`
  when syntax, behavior, or output changes.
- Give every new leaf command a test in `e2e/`. The suite runs the real binary and fails when a command was neither run nor skipped with a reason. `e2e/conformance.sh` runs it against the conformance server; `e2e/main_test.go` explains how to run it against a deployment.
- Run `go test -race ./...`, `go vet ./...`, and `go build ./cmd/kibo`
  from `cli/`. Check the product name in the changed user-facing files.
