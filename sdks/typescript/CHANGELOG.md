# Changelog

All notable changes to `@kibotos/sdk` are documented in this file.

## [Unreleased]

## [0.4.1] - 2026-12-26

No changes. This version is released together with `kibo` 0.4.1.

## [0.4.0] - 2026-12-25

### Changed

- The root disk of a workspace created without `disk_mib` is 10 GiB.

## [0.3.3] - 2026-12-24

### Changed

- A build of a directory reads the first ignore file that exists of `<containerfile>.dockerignore`, `.containerignore` and `.dockerignore`, as the other SDKs do. `<containerfile>.dockerignore` is new.
- Calls into a workspace follow `Retry-After` after every status, not only 429.
- `templates.build` and `packs.build` from an image pass `containerfile`, `target` and `build_args` on, so that the API refuses them. They were ignored before.

### Removed

- The option `idempotencyKey` in the types of `builds.start` and `builds.cancel`. It has had no effect since 0.3.2.

## [0.3.2] - 2026-12-24

### Changed

- `builds.start(id, { secrets, registry_logins })` takes the secrets and the registry logins, which `builds.create` no longer has. The request options are the third argument now. It also starts builds from an image, and waits until the build is ready. `templates.build` and `packs.build` work as before.
- A build waits as `awaiting_start`, and fails with `start_timeout` if it is not started in time. These replace `awaiting_source` and `source_timeout`.
- `workspace_id` of a build is always a string.
- `builds.list` and `builds.iterate` go zone by zone, the oldest build first, and name the zones that did not answer.
- An image that would run as root gets the account `user` when it becomes a template.
- After a build has ended, only the last 100 KiB of its log are left. Before, the newest 8 MiB were kept for 7 days.
- Each secret and registry password of a build needs a line of at least four characters, and a display name or description is a single line.

### Removed

- `add_user` and `no_cache`, `base_images` of a result with the type `BuildBaseImage`, and the failure `quota_exceeded`. A build has no cache, and the number of builds at the same time has no limit of its own.
- The API ignores the `Idempotency-Key` of `builds.start` and `builds.cancel`. Repeating these calls is safe without it.

## [0.3.1] - 2026-12-24

### Fixed

- The examples in the docs use a template and a zone that exist on Kibotos.

## [0.3.0] - 2026-12-24

A new SDK for the same platform. Commands, files, ports and the desktop are now on the workspace itself, and everything goes on after a broken connection. Code for 0.2 has to be changed: the endpoints it used for commands, files, tunnels and the desktop no longer exist.

### Added

- `workspaces.create`, `get`, `list` and `iterate` return a `Workspace` with everything that can be done with it. `create`, `start` and `stop` wait for the result.
- `ws.spawn` for processes and terminals, with output, input, signals and `ws.attach` to return to one.
- `ws.files` with uploads and downloads of any size, and `watch`.
- `ws.forwardPort` for a local port, and `ws.connect` and `ws.connectSocket` for single connections.
- `ws.desktop` with screenshots, mouse, keyboard and clipboard.
- `templates.build` and `packs.build` from a directory, an archive or an image, and `builds` for the single steps.
- All methods for Packs of your own, `ws.setDirectories`, and `iterate` for every list.
- `ws.session` and `ws.openSession()`: the session behind `exec`, `files` and the others, with its credential, `fetch` for requests of your own, and `rpc` for the services of the platform with their types in `@kibotos/sdk/rpc`.
- `kibotos.call` for every operation of the API, with the operations and types in `@kibotos/sdk/api`.
- The `organization` option of the client.

### Changed

- Node.js 22 is the oldest version.
- `exec` has no time limit unless you set `timeoutMs`. In 0.2 a command ended after 30 seconds.
- `wait` waits for five minutes by default, as `create`, `start` and `stop` do. In 0.2 it was 30 seconds.
- An `UnexpectedStatusError` says in its message what failed and why.
- `drain_seconds` has no effect any more: connections whose route changes are cut at once.
- `delete` of a workspace returns nothing.
- `iterate` returns a `PageIterator`, which names zones that did not answer in `unavailableZones`.
- A failure inside a workspace throws the same classes as one of the API, with a `reason`.

### What Replaces What

`id` is the ID of a workspace. Without a request, `kibotos.workspaces.ref(id)` gives the `ws` for it.

| 0.2 | 0.3 |
| --- | --- |
| `workspaces.create(...)`, then `workspaces.wait(id, ...)` | `workspaces.create(...)` |
| `workspaces.create(...)` without waiting | `workspaces.create(..., { wait: false })` |
| `workspaces.wait(id, { status })` | `ws.wait({ status })` |
| `workspaces.start(id, body)`, `stop(id, body)`, `update(id, body)`, `delete(id)` | `ws.start(body)`, `ws.stop(body)`, `ws.update(body)`, `ws.delete()` |
| `workspaces.setTimeout(id, body)`, `clearTimeout(id)` | `ws.setTimeout(body)`, `ws.setTimeout({ seconds: 0 })` |
| `noTimeout: true` | `timeout: { seconds: 0 }` |
| `workspaces.setNetwork(id, body)` | `ws.setNetwork(body)` |
| `workspaces.setVolumes(id, { volumes })`, `setPacks(id, { packs })` | `ws.setVolumes(volumes)`, `ws.setPacks(packs)` |
| `workspaces.attachVolume(id, body)`, `detachVolume(id)` | `ws.attachVolume(body)`, `ws.detachVolume(volumeId)`. They keep the other volumes. |
| `workspaces.getMetrics(id, params)` | `ws.metrics(params)` |
| `workspaces.exec(id, { argv, working_dir, timeout_seconds })` | `ws.exec(argv, { cwd, timeoutMs })` |
| `result.exit_code`, `result.termination_reason` | `result.exitCode`, `result.terminationReason` |
| `workspaces.execStream(id, { argv })` | `ws.spawn(argv)` and its `output` |
| `workspaces.listFiles`, `statFile` | `ws.files.list`, `ws.files.stat` |
| `workspaces.readFile(id, path)` | `ws.files.read(path)`, `readText(path)`, or `stream(path)` for a part or a stream |
| `workspaces.writeFile(id, path, body)` | `ws.files.write(path, data)`, or `upload(source, path)` for a `Blob` or a stream |
| `workspaces.makeDir`, `moveFile`, `deleteFile` | `ws.files.makeDir`, `ws.files.move`, `ws.files.remove` |
| `mode: '0755'` | `mode: 0o755` |
| `workspaces.connectWS` with a `process` stream | `ws.spawn(argv, { pty })` or `{ stdin: true }` |
| `workspaces.connectWS` with an `fs.watch` stream | `ws.files.watch(path)` |
| `workspaces.connectTunnel`, `connectWS` with a `tunnel` stream | `ws.forwardPort(port)` or `ws.connect(port)` |
| `workspaces.connectDesktop`, `desktopVNCUrl` | `ws.desktop` |
| `workspaces.connectProxy`, `proxyUrl`, `proxyWSUrl` | `ws.forwardPort(port)`, or `ws.expose(port)` for a public address |
| `wsUrl`, `tunnelWSUrl`, `wsHeaders`, `encodeBinaryFrame`, `decodeBinaryFrame`, `WorkspaceChannel` | Not needed any more. `ws.session.credential()` has the address and the credential for a client of your own. |
| `exposures.create(id, { port, ttl_seconds })` | `ws.expose(port, { ttlSeconds })` |
| `iter` | `iterate` |
| The type `Workspace` for the plain fields | `WorkspaceData`. `Workspace` is the class. |
| The types `ExecResponse`, `FileWriteResult`, `CreateTemplateResponse` | `ExecResult`, `WrittenFile`, `TemplateWithRevision` |
| The types `WorkspaceVolumeAttachmentInput`, `SetWorkspaceNetworkRequest`, `SetWorkspaceTimeoutRequest` | `WorkspaceVolumeInput`, `WorkspaceNetworkInput`, `WorkspaceTimeoutInput` |

## [0.1.0] - 2026-11-21

### Added

- Initial release of `@kibotos/sdk`, the official zero-dependency TypeScript and JavaScript SDK for the Kibotos v1 API.
- Standard Web API transport (`fetch`, `AbortSignal`, `crypto.randomUUID`) compatible with Node 20+, Bun, Deno, and Cloudflare Workers.
- Full typed resource coverage:
  - `client.zones`: `list`, `iterate`
  - `client.templates`: `list`, `iterate`, `get`, `listRevisions`, `getRevision`
  - `client.workspaces`: `create`, `list`, `iterate`, `get`, `update`, `delete`, `start`, `stop`, `setTimeout`, `setNetwork`, `attachVolume`, `detachVolume`, `wait`
  - `client.volumes`: `create`, `list`, `iterate`, `get`, `update`, `resize`, `delete`, `wait`
  - `client.exposures`: `create`, `list`, `iterate`, `get`, `revoke`
- Automatic `AsyncIterable` pagination via `iterate()` and multi-chunk long polling in `wait()` for timeouts exceeding 60 seconds.
- Automatic UUID v4 `Idempotency-Key` headers on `POST` mutations, exponential backoff retries honoring `Retry-After`, and typed `KibotosError` hierarchy.
