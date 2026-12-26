# Changelog

All notable changes to the Kibotos Go SDK (`github.com/felinics/kibotos-sdk/sdks/go`) are documented in this file.

## [Unreleased]

## [0.4.1] - 2026-12-26

No changes. This version is released together with `kibo` 0.4.1.

## [0.4.0] - 2026-12-25

### Changed

- The root disk of a workspace created without `DiskMib` is 10 GiB.

## [0.3.3] - 2026-12-24

### Changed

- A build of a directory reads the first ignore file that exists of `<containerfile>.dockerignore`, `.containerignore` and `.dockerignore`, as the other SDKs do. `.containerignore` is new.
- The pause before a retry is what the server asks for with `Retry-After` after every status, not only 429.

## [0.3.2] - 2026-12-24

### Changed

- `Builds.Start` takes a `StartBuildRequest` with the secrets and the registry logins, which `CreateBuildRequest` no longer has. It also starts builds from an image, and waits until the build is ready. `Templates.Build` and `Packs.Build` work as before.
- A build waits as `BuildStatusAwaitingStart`, and fails with `BuildFailureCodeStartTimeout` if it is not started in time. These replace `BuildStatusAwaitingSource` and `BuildFailureCodeSourceTimeout`.
- `Build.WorkspaceID` is always set.
- `Builds.List` and `Builds.Iter` go zone by zone, the oldest build first.
- An image that would run as root gets the account `user` when it becomes a template.
- After a build has ended, only the last 100 KiB of its log are left. Before, the newest 8 MiB were kept for 7 days.
- Each secret and registry password of a build needs a line of at least four characters, and a display name or description is a single line.

### Added

- `Builds.Pages`, whose pages name the zones that did not answer.

### Removed

- `AddUser` and `NoCache`, `BuildResult.BaseImages` with the type `BuildBaseImage`, and `BuildFailureCodeQuotaExceeded`. A build has no cache, and the number of builds at the same time has no limit of its own.
- The API ignores the `Idempotency-Key` of `Builds.Start` and `Builds.Cancel`. Repeating these calls is safe without it.

## [0.3.1] - 2026-12-24

### Fixed

- The examples in the docs use a template and a zone that exist on Kibotos.

## [0.3.0] - 2026-12-24

The SDK was rewritten. Requests and answers are generated from the API contracts, and commands, files and connections use the direct connection to a workspace.

It needs Go 1.26 or later.

### What replaces what

A workspace is now a handle with methods. `client.Workspaces.Get(ctx, id)` returns one, and `client.Workspaces.Ref(id)` does without a request.

| 0.2 | 0.3 |
| --- | --- |
| `Workspaces.Create`, then `Workspaces.Wait` | `Workspaces.Create`. It waits; `WithoutWait()` does not. |
| `CreateWorkspaceParams` | `CreateWorkspaceRequest` |
| `WorkspaceTemplateSpec`, `*WorkspaceResourcesSpec`, `*TimeoutSpec` | `TemplateRef`, `Resources`, `Timeout`, without pointers |
| `VCPUs`, `MemoryMiB`, `DiskMiB`, `SizeGiB` | `Vcpus`, `MemoryMib`, `DiskMib`, `SizeGib` |
| `NoTimeout: true`, `Workspaces.ClearTimeout` | `Timeout{Seconds: NoTimeout}` |
| `Packs: []string{"node-22"}` | `Packs: []PackRef{{ID: "node-22"}}` |
| `Workspaces.SetPacks(ctx, id, []string{...})` | `ws.SetPacks(ctx, []PackRef{...})` |
| `Workspaces.Start(ctx, id, params)` | `ws.Start(ctx)`, `WithStartTimeout(timeout)` |
| `Workspaces.Stop(ctx, id, params)` | `ws.Stop(ctx)`, `WithForce()` |
| `Workspaces.Wait(ctx, id, WaitWorkspaceParams{...})` | `ws.Wait(ctx, statuses...)`, limited by the context |
| `Workspaces.Update`, `Delete`, `SetTimeout`, `SetNetwork`, `SetVolumes` | the same method of `ws` |
| `Workspaces.AttachVolume(ctx, id, params)`, `DetachVolume(ctx, id)` | `ws.AttachVolume(ctx, mount)`, `ws.DetachVolume(ctx, volumeID)`. They keep the other volumes. |
| `Workspaces.GetMetrics` | `ws.Metrics` |
| `Workspaces.Exec` | `ws.Command(name, args...).Output(ctx)`, `CombinedOutput`, `Run` |
| `Workspaces.ExecStream` | `cmd.Stdout` and `cmd.Stderr`, or `cmd.Spawn(ctx)` and `process.Output(ctx)` |
| `Workspaces.DialWS` | `cmd.Spawn(ctx)`; `cmd.Terminal` for a terminal |
| `Workspaces.ReadFile`, `WriteFile` | `ws.Files.ReadFile`, `WriteFile`; `Open`, `Upload` for large files |
| `Workspaces.ListFiles`, `StatFile` | `ws.Files.ReadDir`, `ReadTree`, `Stat` |
| `Workspaces.MakeDir`, `MoveFile`, `DeleteFile` | `ws.Files.MkdirAll`, `Rename`, `Remove` |
| `Workspaces.Proxy` | `http.Transport{DialContext: ws.DialContext}` |
| `Workspaces.DialTunnel` | `ws.DialContext`, `ws.ForwardPort` |
| `Workspaces.DialDesktopVNC` | `ws.DialContext(ctx, "unix", "/run/kibotos/services/desktop/vnc.sock")` |
| `Exposures.Create(ctx, id, CreateExposureParams{...})` | `ws.Expose(ctx, port, ttl)` |
| `Volumes.Resize(ctx, id, ResizeVolumeParams{...})` | `Volumes.Resize(ctx, id, sizeGiB)` |
| `Volumes.Wait(ctx, id, WaitVolumeParams{...})` | `Volumes.Wait(ctx, id, statuses...)` |
| `*WorkspaceListParams` and the like, or `nil` | `ListWorkspacesRequest{}` and the like |
| `MultiZonePage[T]` | `Page[T]` |
| `Resolver` fields such as `UDP: &ResolverAddress{...}` in requests | the same without a pointer |
| `TemplateOwnerPlatform` | `CatalogOwnerPlatform` |
| `FailureInfo` | `Failure` |

### Added

- Commands like `os/exec`, processes that survive the program that started them, and a terminal of any size.
- Files of any size, which continue after a broken connection, and `Files.Watch`.
- `ws.DialContext`, a `net.Conn` to TCP services and to the Unix sockets of the platform, and `ws.ForwardPort`.
- `ws.Desktop`: screenshots, mouse, keyboard and clipboard.
- `ws.Session` and `ws.OpenSession`: the session behind these calls, with its credential, requests of your own and the generated clients.
- `client.Do`: operations and parameters that the SDK has no method for.
- `Templates.Build`, `Packs.Build` and `client.Builds`: build a Containerfile or convert an image on Kibotos.
- All operations for Packs of your organization.
- `WithOrganization` and `WithDefaultHeader`.
- `Iter` for all lists, and `Pages` to see which zones did not answer.
- The error of a workspace, volume or build that failed while you waited includes the reason.
- `ConnectionError`, and more helpers such as `IsConflict` and `IsPermissionDenied`.

### Changed

- `Version` is a variable and no longer a constant.
- `DrainSeconds` has no effect any more: connections whose route changes are cut.
- A request option that a call does not know is an error.

## [0.1.0] - 2026-11-21

### Added

- Initial release of the official zero-dependency Go SDK for the Kibotos v1 API (Go 1.24+).
- `NewClient`, `NewClientFromEnv`, functional `ClientOption`s (`WithBaseURL`, `WithTimeout`, `WithMaxRetries`, `WithRetryBackoff`, `WithUserAgent`, `WithHTTPClient`), and per-request `RequestOption`s (`WithIdempotencyKey`, `WithHeader`).
- Full v1 service coverage:
  - `client.Zones`: `List`, `Iter`
  - `client.Templates`: `List`, `Iter`, `Get`, `ListRevisions`, `GetRevision`
  - `client.Workspaces`: `Create`, `List`, `Iter`, `Get`, `Update`, `Delete`, `Start`, `Stop`, `SetTimeout`, `SetNetwork`, `AttachVolume`, `DetachVolume`, `Wait`
  - `client.Volumes`: `Create`, `List`, `Iter`, `Get`, `Update`, `Resize`, `Delete`, `Wait`
  - `client.Exposures`: `Create`, `List`, `Iter`, `Get`, `Revoke`
- Generic `Nullable[T]` (`Some`/`Null`) PATCH helpers, `Ptr[T]`, `iter.Seq2` pagination iterators, chunked `Wait` for timeouts exceeding 60 seconds, automatic UUID v4 `Idempotency-Key` headers on `POST` mutations, and `*APIError` helper predicates (`IsNotFound`, `IsRetryable`, `IsRateLimited`, `IsWaitTimeout`, `IsUnauthenticated`, `IsUnexpectedStatus`).
