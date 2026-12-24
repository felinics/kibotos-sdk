# Generated code

`contracts/` holds copies of the published API contracts. A bot opens a pull request when they change; do not edit them here.

| Contract | Describes | Generated for the SDKs |
| --- | --- | --- |
| `contracts/v1.yaml` | the v1 REST API | requests, responses and calls |
| `contracts/dataplane/openapi.yaml` | reading and writing files of a workspace | requests, responses and calls |
| `contracts/dataplane/descriptor.binpb` | processes, file system and desktop of a workspace (Connect RPC) | messages and clients |
| `contracts/dataplane/asyncapi.yaml` | connections to ports and sockets of a workspace (WebSocket) | path, opcodes, limits and target parameters |

Generate everything, or one SDK:

```bash
mise install
mise run generate
mise run generate:python
```

CI runs `mise run generate-check` and fails when the generated code is out of date.

- The output is internal: `sdks/go/internal/gen`, `sdks/typescript/src/gen` and `sdks/python/src/kibotos/_gen`. Users import from the hand-written layer above it, which re-exports the types one by one, so that a renamed schema fails to compile here instead of in their code.
- `sdks/go/rpc` is public, because users of `Session.RPC` need the messages. It is the only Go package for these definitions a program can contain: Protocol Buffers registers every message once, and a second copy stops the program at the start.
- `conformance/internal/gen` holds the types of the [conformance server](../conformance/README.md). It has a copy of its own, so that a mistake in an SDK's generated code cannot hide in the server it is tested against.
- All generator versions are pinned in `mise.toml`, `generate.sh` and the `buf.gen.*.yaml` files. Upgrade one in a pull request of its own and read the diff of the output.
- `spec.py` adjusts the input of a generator where it needs help. For Python it lets enums hold values the SDK does not know yet: a new workspace status must not break a released SDK.
- `rpc_python.py` generates the Python messages as JSON objects instead of using a Protocol Buffers runtime, so that the SDK does not add one to the user's dependencies.
- For Go, `spec.py --plain-requests` makes optional fields of requests plain values that are left out when they are zero, while a value that can be missing in an answer stays a pointer.
