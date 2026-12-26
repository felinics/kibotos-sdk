# Changelog

All notable changes to the `kibotos` Python SDK are documented in this file.

## [Unreleased]

## [0.4.1] - 2026-12-26

No changes. This version is released together with `kibo` 0.4.1.

## [0.4.0] - 2026-12-25

### Changed

- The root disk of a workspace created without `disk_mib` is 10 GiB.

## [0.3.3] - 2026-12-24

### Changed

- A build of a directory reads the first ignore file that exists of `<containerfile>.dockerignore`, `.containerignore` and `.dockerignore`, as the other SDKs do. Only `.dockerignore` was read before.

## [0.3.2] - 2026-12-24

### Changed

- `builds.start` takes `secrets` and `registry_logins`, which `builds.create` no longer has. It also starts builds from an image, and waits until the build is ready, for up to `timeout` seconds. `templates.build` and `packs.build` work as before.
- A build waits as `awaiting_start`, and fails with `start_timeout` if it is not started in time. These replace `awaiting_source` and `source_timeout`.
- `workspace_id` of a build is always a string.
- `builds.list` and `builds.iterate` go zone by zone, the oldest build first, and name the zones that did not answer.
- An image that would run as root gets the account `user` when it becomes a template.
- After a build has ended, only the last 100 KiB of its log are left. Before, the newest 8 MiB were kept for 7 days.
- Each secret and registry password of a build needs a line of at least four characters, and a display name or description is a single line.

### Removed

- `add_user` and `no_cache`, `base_images` of a result with the type `BuildBaseImage`, and the failure `quota_exceeded`. A build has no cache, and the number of builds at the same time has no limit of its own.
- `idempotency_key` of `builds.start` and `builds.cancel`. Repeating these calls is safe without it.

## [0.3.1] - 2026-12-24

### Fixed

- The examples in the docs use a template and a zone that exist on Kibotos.

## [0.3.0] - 2026-12-24

A new SDK on top of generated code. A workspace is now an object with methods, commands and files go straight to the workspace over connections the SDK looks after, and port forwarding, the desktop and image builds are part of it. **Most calls have changed since 0.2**, and those of 0.2 for commands, files, tunnels and the desktop use endpoints the API no longer has. The table below says what replaces what.

### Added

- `workspaces.create`, `get`, `list` and `iterate` return `Workspace` objects. `workspaces.ref(id)` makes one without a request.
- `workspace.exec`, `spawn` and `attach`, with input, terminals, signals, and output that goes on where it stopped after a connection has broken.
- `workspace.files`: `read`, `read_text`, `open`, `download`, `write`, `upload`, `stat`, `exists`, `list`, `make_dir`, `move`, `remove` and `watch`. Large uploads and downloads go on where they stopped.
- `workspace.forward_port`, `connect` and `connect_socket`.
- `workspace.desktop`: screenshots, mouse, keyboard and clipboard.
- `workspace.session` and `workspace.open_session()`: the access that commands, files, connections and the desktop use, with `credential()`, `renew()`, `request()` and in `rpc` the generated clients of the services in a workspace.
- `client.call` with the operations in `kibotos.api`, for what has no method yet. `kibotos.models` and `kibotos.rpc` have the types.
- `client.templates.build` and `client.packs.build` from a directory, a tar file or an image, and `client.builds` for the single steps.
- `create`, `create_revision`, `delete`, `delete_revision`, `set_tag` and `delete_tag` for Packs, `iterate_revisions` for templates, `iterate` for Packs, egresses and resolvers, and `client.registry.create_credential`.
- The option `organization`, for tokens that belong to a person.

### Changed

- Python 3.11 or later. The dependencies are `httpx2`, `attrs` and `websockets`; `httpx` and `pydantic` are gone.
- `workspaces.create`, `start` and `stop` wait until the workspace is ready. Pass `wait=False` for the behaviour of 0.2.
- `wait` waits for up to 5 minutes unless you pass `timeout`, and not for 30 seconds. `UnexpectedStatusError` says in its message why the workspace, volume or build failed.
- `exec` has no time limit unless you pass `timeout`. In 0.2 a command ended after 30 seconds. It keeps up to 10 MiB of output instead of 1 MiB.
- Errors of a workspace are the same classes as those of the API, with the new attribute `reason`.
- `delete` of a workspace returns nothing.
- An API key is no longer sent to a workspace. The SDK gets a separate short-lived credential for it.

### What replaces what

`ws` is a workspace: the result of `client.workspaces.create(...)`, `get(id)` or `ref(id)`.

| 0.2 | 0.3 |
| --- | --- |
| `ws = client.workspaces.create(...)`, then `client.workspaces.wait(ws.id, status="available")` | `ws = client.workspaces.create(...)` |
| `client.workspaces.create(..., volume={...})` | `client.workspaces.create(..., volumes=[{...}])` |
| `client.workspaces.start(id)`, `stop(id)`, `delete(id)`, `update(id, ...)`, `wait(id, ...)` | `ws.start()`, `ws.stop()`, `ws.delete()`, `ws.update(...)`, `ws.wait(...)` |
| `client.workspaces.set_timeout(id, ...)`, `clear_timeout(id)` | `ws.set_timeout(...)`, `ws.set_timeout(0)` |
| `client.workspaces.set_network(id, ...)`, `set_packs`, `set_volumes` | The same methods of `ws`, without the ID. `drain_seconds` had no effect and is gone |
| `client.workspaces.attach_volume(id, volume_id=...)`, `detach_volume(id)`, which detached all other volumes | `ws.attach_volume(volume_id, ...)` and `ws.detach_volume(volume_id)`, which keep them |
| `client.workspaces.get_metrics(id, ...)` | `ws.metrics(...)` |
| `client.workspaces.exec(id, {"argv": [...], "timeout_seconds": 60})` | `ws.exec([...], timeout=60)`. `working_dir` is `cwd` now, and `max_output_bytes` is `max_output` |
| `client.workspaces.exec_stream(id, ...)` | `ws.spawn([...])` and `process.output` |
| `client.workspaces.read_file(id, path)` | `ws.files.read(path)` |
| `client.workspaces.read_file(id, path, stream=True, range=...)` | `ws.files.open(path, offset=..., length=...)` |
| `client.workspaces.write_file(id, path, data)` | `ws.files.write(path, data)`, or `ws.files.upload(source, path)` for files and streams |
| `client.workspaces.list_files`, `stat_file`, `make_dir`, `move_file`, `delete_file` | `ws.files.list`, `stat`, `make_dir`, `move`, `remove` |
| `ws_url`, `ws_headers`, `encode_open_frame`, `encode_binary_frame`, `decode_binary_frame` | `ws.spawn(..., stdin=True)` or `pty={...}` |
| `tunnel_ws_url(id, port=...)`, `tunnel_ws_url(id, unix_path=...)` | `ws.forward_port(port)` or `ws.connect(port)`, `ws.connect_socket(path)`. The platform only allows sockets below `/run/kibotos/services` |
| `proxy_url(id, port, path)`, `proxy_ws_url` | `ws.forward_port(port)`, or `ws.expose(port)` for a public address |
| `desktop_vnc_url(id)` | `ws.desktop` |
| `client.exposures.create(id, port=...)` | `ws.expose(port)`. The old call still works |
| `client.resolvers.create(protocol="udp", udp={...})`, and `protocol` of egresses | `client.resolvers.create(udp={...})`. `protocol` follows from the settings and can be left out |
| `iterate(limit=...)` | `iterate(page_size=...)` |
| `WorkspacePage`, `VolumePage` and other pages | `Page` |
| `UNSET` | Leave the argument out, or pass `OMIT` |
| `model.model_dump()` | `model.to_dict()` |
| `AsyncKibotosClient` | `AsyncKibotos` |
| `APIConnectionError.original_error` | `error.__cause__` |
| `WaitTimeoutError.resource_id`, `resource_kind`, `last_status` | `error.resource.id`, `kind`, `status` |

## [0.1.0] - 2026-11-21

### Added

- Initial release of `kibotos`, the official Python SDK for the Kibotos v1 API (Python 3.10+).
- Synchronous (`Kibotos`) and asynchronous (`AsyncKibotos`) clients with context manager support (`with` / `async with`), built on `httpx` and Pydantic v2 (`py.typed` included).
- Full resource coverage for both sync and async clients:
  - `client.zones`: `list`, `iterate`
  - `client.templates`: `list`, `iterate`, `get`, `list_revisions`, `get_revision`
  - `client.workspaces`: `create`, `list`, `iterate`, `get`, `update`, `delete`, `start`, `stop`, `set_timeout`, `set_network`, `attach_volume`, `detach_volume`, `wait`
  - `client.volumes`: `create`, `list`, `iterate`, `get`, `update`, `resize`, `delete`, `wait`
  - `client.exposures`: `create`, `list`, `iterate`, `get`, `revoke`
- `UNSET` sentinel PATCH semantics on `update()` so omitted fields remain untouched while explicit `None` clears values.
- Automatic `iterate()` pagination, chunked `wait()` for timeouts longer than 60 seconds, automatic UUID v4 `Idempotency-Key` headers on `POST` mutations, exponential backoff retries honoring `Retry-After`, and typed `KibotosError` exceptions.
