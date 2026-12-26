# Changelog

All notable changes to the `kibo` CLI are documented in this file.

## [Unreleased]

## [0.4.1] - 2026-12-26

### Added

- `kibo update --check` checks for a newer stable CLI release. `kibo update` verifies and installs it.
- Stable builds give an interactive update hint at most once every 24 hours. Set `KIBO_NO_UPDATE_CHECK=1` to turn it off.

### Changed

- A workspace that never expires stays that way when `kibo` restarts it: `kibo ws restart`, `--restart` of `ws resize`, `ws volume`, `ws packs` and `desktop`, and the same restarts in a terminal. Before, it stopped one hour later. `kibo ws start` still needs `--no-timeout`.

## [0.4.0] - 2026-12-25

### Changed

- `kibo ws create` without `--template` asks for the resources of the workspace again: vCPUs and memory from a list, then the size of the root disk.
- The root disk of a workspace created without `--disk` is 10 GiB.

### Fixed

- With `--json`, a command that waits writes only the JSON error to stderr when it fails. Before, a progress line came first.
- `install.sh` says why it cannot write to the target directory. A full disk was reported as missing permissions.

## [0.3.3] - 2026-12-24

### Changed

- A build of a directory reads the first ignore file that exists of `<containerfile>.dockerignore`, `.containerignore` and `.dockerignore`, as the SDKs do. `.containerignore` is new.
- The pause before a retry is what the server asks for with `Retry-After` after every status, not only 429.

### Removed

- `--idempotency-key` of `kibo build cancel`. It has had no effect since 0.3.2.

### Fixed

- The help says that a workspace stops one hour after it was created or started without `--timeout` or `--no-timeout`, and what `--vcpus`, `--memory` and `--disk` default to.
- The hint for a build that failed with `platform_error` says that its workspace may have been stopped or deleted.

## [0.3.2] - 2026-12-24

### Changed

- `kibo build list` goes zone by zone, the oldest build first, and warns about zones that did not answer.
- `kibo build logs` prints only the last 100 KiB of a build that has ended. Before, the newest 8 MiB were kept for 7 days.
- Ctrl-C cancels a build from an image that has not started yet, as it does for one from a directory.
- A secret or registry password without a line of at least four characters is a usage error, and so is a display name or description of several lines.
- An image that would run as root gets the account `user` when it becomes a template.
- A build that is not started in time fails with `start_timeout` instead of `source_timeout`.

### Removed

- `--add-user` and `--no-cache`. The account is added when it is needed, and a build has no cache.
- `base_images` in the JSON of a build, and the failure `quota_exceeded`. The number of builds at the same time has no limit of its own.

### Fixed

- `kibo desktop` recognizes a desktop Pack that is attached but not running yet. It restarts the workspace with `--restart` and reports `restart_required` correctly when you run it again.

## [0.3.1] - 2026-12-24

### Fixed

- The example in the help of `kibo registry credential` uses a zone that exists on Kibotos.

## [0.3.0] - 2026-12-24

Commands, files, tunnels and the desktop use the direct connection to a workspace. Building `kibo` from source needs Go 1.26 or later.

### Added

- `kibo template build` and `kibo pack build` build a directory with a Containerfile, or convert an existing image, on Kibotos. Docker and Linux are not needed. `template revision build` and `pack revision build` add a revision. The log is shown while the build runs.
- `kibo build list`, `get`, `logs [-f]` and `cancel`.
- `kibo pack register`, `delete`, `revision register`, `revision delete`, `tag set` and `tag delete` for the Packs of your organization.
- `kibo desktop screenshot`, `click`, `type` and `press`.
- `kibo cp` copies directories, reads a file from stdin and writes one to stdout. It keeps permissions and symbolic links.

### Changed

- `kibo exec` has no time limit unless you pass `--timeout`. It was 30 seconds before. A `--timeout` above 600 seconds no longer needs `--stream`.
- The `started` event of `exec --stream --json` has no `incarnation` any more.
- Stdin of `exec` and uploads can have any size. The limits were 3 MiB and 1 GiB.
- `kibo registry credential` needs the repository the credential is for, for example `kibo registry credential tools`. The result has the new field `repository`.
- `files get --range` takes one range.
- File commands report the error codes `not_found`, `already_exists` and `invalid_request`.
- `kibo tunnel --unix-path` reaches only sockets of the platform below `/run/kibotos/services`.
- `kibo volume wait --status attached` is a usage error, because no volume reports this status. Read `workspace_id` instead.
- The error of a wait for something that failed contains the reason in `message`.
- `--drain-seconds` has no effect any more. Connections are cut when the change takes effect.
- A workspace named `screenshot`, `click`, `type` or `press` needs its ID in `kibo desktop`.
- An empty `--display-name` or `--description` of a new revision is an error.
- `kibo login` offers only organizations that can be used.

### Fixed

- Keys typed before a menu had appeared are no longer lost.
- A second Ctrl-C ends `kibo` while it is still cleaning up.

## [0.1.0] - 2026-11-21

### Added

- Initial release of `kibo`, the official command-line interface for Kibotos.
- Authentication & multi-profile management:
  - `kibo login` with interactive browser Device Authorization Flow (`--no-browser`, `--device-name`, `--console-url`) and non-interactive `--api-key` (`--skip-verify`).
  - `kibo whoami` (`--offline`), `kibo logout`, and `kibo profile list|use|delete`.
  - Atomic `0600` config storage in `~/.config/kibo/config.json` with flag > environment > profile > default precedence.
- Full Kibotos v1 resource commands with short aliases:
  - `kibo workspace` (`ws`, `workspaces`): `list`, `get`, `create`, `update`, `delete`, `start`, `stop`, `timeout`, `network`, `volume attach|detach`, `wait`.
  - `kibo volume` (`vol`, `volumes`): `list`, `get`, `create`, `update`, `resize`, `delete`, `wait`.
  - `kibo exposure` (`exp`, `exposures`): `list`, `get`, `create`, `revoke`.
  - `kibo zone` (`zones`): `list`.
  - `kibo template` (`tpl`, `templates`): `list`, `get`, `revisions`, `revision`.
  - `kibo version`.
- Scriptable `--json` / `-o json` mode with strictly valid JSON on `stdout`, structured error envelopes on `stderr`, `--wait` / `--wait-timeout` support on async mutations, and semantic exit codes (`0`, `1`, `2`, `3`).
- Paired `use-kibo` Agent Skill (`skills/use-kibo/`) for AI coding agents.
