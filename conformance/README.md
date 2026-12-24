# Conformance server

A fake Kibotos deployment that every SDK in this repository is tested against. It implements all of `contracts/`: the v1 API, the file API, the Connect services and the service WebSocket. Everything lives in memory on loopback, and no command runs on your machine.

Each request and each answer is checked against the contracts. A request with an unknown field, a missing required field, a wrong enum value or an unknown query parameter gets a 400 and is recorded as a violation.

## Start

```sh
mise run conformance -- --ready-file /abs/ready.json --exit-on-stdin-close
```

Without mise, run `go -C conformance run . --ready-file /abs/ready.json` from the root of the repository. The module is separate, so `go run ./conformance` does not work. Use absolute paths: both commands change into `conformance/`.

When the server is ready it prints one line of JSON and writes it to the file:

```json
{"api_url": "http://127.0.0.1:50001/v1", "api_key": "kb_...", "control_url": "http://127.0.0.1:50003"}
```

- Ports and the API key are new on each start. Wait until the file exists; it appears complete.
- The server ends on SIGINT and SIGTERM. Use `--exit-on-stdin-close` in test suites: `go run` does not pass signals on, and this way the server also ends when the test process dies.
- Start one server for each test process, or do not use `reset` and server-wide settings while tests run in parallel. Faults, `expire` and `revoke` can be limited to one workspace.

## Coverage

```sh
go -C conformance run . report --url "$CONTROL_URL" --require-all --allow getOpenAPIJSON,getOpenAPIYAML
```

With `--require-all` the command fails when an operation was never answered with success, and when no request had one of the parameters of the contracts. It always fails when there is a violation, unless you pass `--ignore-violations`.

- Operations are named by operationId (`createWorkspace`, `readFile`), RPC (`ProcessService/Start`), and for the WebSocket `service`, `receiveData`, `receiveHalfClose`, `sendData` and `sendEof`.
- Parameters are the query parameters and the properties of a body, at any depth: `listBuilds?zone`, `createBuild.source.target`. A list adds nothing to the name. A parameter counts in every request that follows the contract, also in one that fails, for example with a 404. So a test can send all of them without creating what they refer to.
- `--allow` takes the operations and parameters that a client leaves out on purpose. One that is allowed covers what is in it: `createWorkspace.network` covers `createWorkspace.network.allow`.

Each SDK has one test that sends the parameters the others leave out. When a new one appears in the contracts, that report names it until a method of each SDK can send it.

## Control API

All bodies are JSON. Errors answer 400 with `{"error": "..."}`.

| Request | Effect |
| --- | --- |
| `GET /report` | Coverage of each operation and its parameters, `uncovered`, `unsent` and `violations` |
| `GET /requests` | Each request with its headers, status and kind of credential |
| `POST /reset` | Removes all resources, settings, faults and requests. The report stays unless `?report=true` |
| `GET`, `PATCH /settings` | See below |
| `GET`, `POST`, `DELETE /faults` | See below |
| `POST /sessions/expire`, `POST /sessions/revoke` | For all sessions, or `{"workspace_id": "..."}` |
| `POST /workspaces/{id}/restart` | Starts a new execution, as after a crash: new generation, old sessions revoked |
| `POST /workspaces/{id}/fail` | Status `failed` with an optional `{"code", "message"}` |
| `GET /workspaces/{id}/desktop/actions` | The desktop actions that were performed |
| `POST /builds/fail` | The next build that is created fails in the status `preparing`, before it takes an archive or a start. Optional `{"code", "message", "retryable"}`; the default is a retryable `capacity_unavailable`. Call it several times for several builds |
| `POST /builds/{id}/fail` | Ends a build that exists, in any status, with an optional `{"code", "message", "retryable"}` |
| `GET /builds/{id}/content` | The entries of the archive a build was started with |

### Settings

| Name | Default | Meaning |
| --- | --- | --- |
| `page_size` | 2 | Most items on a page, whatever `limit` asks for |
| `transition_ms` | 30 | Time in a status such as `creating` or `building` |
| `session_ttl_seconds` | 600 | Lifetime of new sessions |
| `max_request_body_bytes` | 1 MiB | Reported by new sessions. A larger body gets an HTML 413, as from a proxy, and is a violation |
| `heartbeat_ms`, `ping_ms` | 1000, 30000 | Idle time before a stream heartbeat or a WebSocket ping |
| `replay_bytes` | 1 MiB | Output kept for a resumed `Attach`, per channel |
| `disk_bytes` | 256 MiB | File content a workspace holds before writes fail with `STORAGE_FULL` |
| `build_start_seconds` | 3600 | Time from the creation of a build until it fails with `start_timeout` |
| `build_log_bytes` | 100 KiB | How much of the log is left after a build has ended |
| `unavailable_zones` | `[]` | Lists skip these zones and name them; their resources answer 503 |
| `future` | `false` | Answers contain what the contracts do not have: unknown fields and stream events, unknown enum values, empty strings in some enums and Packs without a default revision. This is not a violation |

### Faults

A fault applies to the next calls of one operation:

```json
{"operation": "createWorkspace", "times": 2, "status": 503, "retry_after": "1"}
```

| Field | Meaning |
| --- | --- |
| `operation` | Name from the report; required |
| `workspace_id`, `times`, `skip` | Limit to a workspace; number of calls (default 1, `-1` for all); calls to let through first |
| `delay_ms` | Wait before serving |
| `status`, `code`, `reason`, `message`, `retryable`, `retry_after`, `details` | Answer with an error. Any status works, also one the contract does not list. `code` is a v1 or Connect code, `reason` a `FailureReason` |
| `raw_body` | Replaces the error body, as a proxy would |
| `disconnect` | Close the connection without an answer, not even a status line. Some HTTP clients then send the request again by themselves; use `times: -1` to see the failure |
| `after` | With an error or `disconnect`: the call takes effect first |
| `break_after_bytes`, `break_after_messages`, `break_request_after_bytes` | Cut the answer, the stream or the request at that point |
| `close_code`, `close_reason` | End a service connection with this close frame |
| `merge` | JSON merge patch for a successful v1 answer |

## Limits of the platform

The platform enforces limits that the contracts do not mention. The server enforces them too: a request beyond one fails with `invalid_argument` and is recorded as a violation that starts with `limit of the platform`.

| Call | Limit |
| --- | --- |
| `PerformActions` | 1 to 64 actions |
| Pressed keys | 1 to 8 keys in one chord |
| Typed text | 1 to 1024 bytes of UTF-8 in one action, 4096 bytes in one request |
| Clipboard text | 1 to 65536 bytes of UTF-8 |
| Click | Count 1 to 3 |
| Scroll | Amount 1 to 16 |
| Wait | 1 to 2000 ms in one action, 10 s in one request |
| `SendInput` | 65536 bytes of data in one request |
| `ListDir` | Depth 1 to 64 |

A key is a single character or one of `shift`, `ctrl`, `alt`, `super`, `enter`, `tab`, `escape`, `backspace`, `delete`, `insert`, `space`, `home`, `end`, `pageup`, `pagedown`, `up`, `down`, `left`, `right` and `f1` to `f12`, in upper or lower case. Another name fails with `invalid_argument` but is not a violation.

Two more rules refuse a request without a violation:

- **Unix sockets.** The platform connects only to sockets below `/run/kibotos/services`. Any other path answers the handshake with 403, `permission_denied` and `unix service path is outside the managed directory`. The directory and the socket belong to `root:root`, the socket has mode `0600`, and no part of the path may be a symbolic link. Creating the session does not check this.
- **Addresses of an egress.** It must be public. A private or special-purpose address, such as one in `10.0.0.0/8`, `203.0.113.0/24` or `fc00::/7`, answers 400 `invalid_request`, and so does `localhost`. Other host names, such as `proxy.example.com:1080`, are accepted without a lookup; the platform also refuses names that resolve to such an address. Resolvers take any address.

## What a workspace has

- Accounts `user` (home `/home/user`) and `root`. Zones `nrt-1` (default), `nrt-2` and `nrt-3`, which is draining. Templates `kibotos-coding` and `kibotos-minimal`. Workspaces of the template `broken` fail to start. An image digest of zeros does not exist in the registry.
- Commands: `echo`, `printf`, `cat`, `head -c`, `wc -c`, `wc -l`, `seq`, `true`, `false`, `exit`, `sleep`, `env`, `export`, `pwd`, `cd`, `id`, `whoami`, `tty`, `stty size`, `stty watch`, `trap '' TERM`, `kill`, `command -v`, `ln -s` with `-f` and `-n`, `sh` and `bash`. `lines COUNT SECONDS` writes to stdout and stderr with pauses. The shell knows `;`, `&&`, `||`, `|`, `if`, `exec`, quotes, variables and redirections. On a terminal `sh` and `bash` show the prompt `$ ` and run one line at a time, so an `if` has to fit on one line.
- Services: echo on TCP 7, HTTP on 8080 (`/`, `/echo`, `/bytes/{count}`), 9000 greets first and then half-closes, 9001 answers size and SHA-256 after the client half-closes, 9002 sends 4 MiB. They also listen on `/run/kibotos/services/{echo,http,greeter,digest,large}.sock`.
- A build has an ordinary workspace from the beginning, which is in the list of workspaces while the build runs. To stop or delete it ends the build with `platform_error`. An upload and a start wait up to 30 seconds while the build is `preparing`. A start takes the secrets. The log has a `*` for each of their bytes, so offsets stay the same, and holds only the output of the build: why a check of the image failed is in `failure`. The limit of builds at the same time is not enforced.
- Builds read tar archives, plain or with gzip, and run `RUN` lines in the fake shell, with the secrets in `/run/secrets` as `RUN --mount=type=secret` has them. A command it does not know succeeds; `RUN false` fails the build. Instructions other than `FROM`, `ARG`, `USER`, `LABEL` and `RUN` are accepted and do nothing: `COPY` copies no files and `WORKDIR` makes no directory, so a `RUN` line cannot use them. A template needs an image with an account other than root in `USER`, or `add_user`; `user` alone is not enough. A Pack needs the labels `app.kibotos.pack.schema=v1` and `app.kibotos.pack.mount=<directory name>`. A base image counts as one that runs as root and has no labels. Archives with xz or zstd are accepted unread. The server cannot look into an image: a Pack built from one and everything registered by digest are accepted without these checks.

## Add an operation

The server refuses to start when `contracts/` has an operation it does not implement, and names it. After a contract change run `mise run generate:conformance`, then add the operation to the file of its resource in `internal/platform` or `internal/dataplane`.
