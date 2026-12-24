# Kibotos Python SDK

The official Python client for [Kibotos](https://kibo.to), blocking and for asyncio. Create workspaces, run commands in them, move files, forward ports and control the desktop.

```bash
pip install kibotos
```

It needs Python 3.11 or later. Set `KIBOTOS_API_KEY` to your API key.

```python
import sys

from kibotos import Kibotos

with Kibotos() as client:
    workspace = client.workspaces.create(
        template="kibotos-coding",
        resources={"vcpus": 2, "memory_mib": 4096},
        timeout={"seconds": 3600, "action": "stop"},
    )

    # Run a command
    result = workspace.exec(["python3", "--version"])
    print(result.exit_code, result.stdout)

    # Follow a process
    process = workspace.spawn(["python3", "-u", "-m", "http.server", "8080"])

    # Files
    workspace.files.write("app/config.json", '{"debug": true}')
    print(workspace.files.read_text("app/config.json"))

    # Ports
    with workspace.forward_port(8080) as tunnel:
        print(f"http://127.0.0.1:{tunnel.local_port}")

    process.terminate()
    for chunk in process.output:
        sys.stdout.buffer.write(chunk.data)

    workspace.delete()
```

`AsyncKibotos` has the same methods with `await`:

```python
import asyncio

from kibotos import AsyncKibotos


async def main() -> None:
    async with AsyncKibotos() as client:
        workspace = await client.workspaces.create("kibotos-coding")
        print((await workspace.exec(["uname", "-a"])).stdout)
        await workspace.delete()


asyncio.run(main())
```

## Sessions and the layer below

`workspace.exec`, `workspace.files` and the others use `workspace.session`, which the SDK opens when it is first needed and renews. Open one of your own to see and control it. It ends when the workspace is restarted, and it does not change what `workspace.exec` uses:

```python
session = workspace.open_session()
print(session.exec(["uname", "-a"]).stdout)
print(session.credential().expires_at)
```

For what has no method yet, `client.call` calls any operation of the API, and `session.request` sends a request to the workspace:

```python
from kibotos.api import volumes

page = client.call(volumes.list_volumes, zone="nrt-1", limit=10)
response = session.request("GET", "/v1/files", params={"path": "/etc/hostname"})
```

`Kibotos(base_url=...)` or `KIBOTOS_API_URL` sets the address of the API.

## Documentation

- [Guide](https://docs.kibo.to/en/docs/sdk/python), also in [docs/](https://github.com/felinics/kibotos-sdk/tree/main/sdks/python/docs)
- [Changelog](https://github.com/felinics/kibotos-sdk/blob/main/sdks/python/CHANGELOG.md), with what to change when you come from 0.2
- [Example](https://github.com/felinics/kibotos-sdk/blob/main/examples/python/quickstart.py)

## Development

```bash
uv sync
uv run pytest                     # unit tests
uv run ruff check && uv run ruff format --check
uv run mypy && uv run pyright
```

- `src/kibotos/_async` is the source. `scripts/sync.py` writes the blocking code in `_sync` from it, and the blocking tests. Run it after every change; CI compares.
- `src/kibotos/_gen` is generated from `contracts/`. See [codegen/README.md](https://github.com/felinics/kibotos-sdk/blob/main/codegen/README.md).
- `tests/e2e` calls every public method. It runs against any deployment given by `KIBOTOS_API_URL` and `KIBOTOS_API_KEY` and deletes what it creates. `tests/e2e/deployment.py` lists more settings. `scripts/conformance.sh` runs it against the [conformance server](https://github.com/felinics/kibotos-sdk/blob/main/conformance/README.md) and checks that every operation was reached.
