"""Sessions the user opens, and the generated layer below the methods."""

from __future__ import annotations

import pytest

from kibotos import ConflictError, NotFoundError
from kibotos.api import volumes, workspaces
from kibotos.models import CreateVolumeRequest

from ..deployment import LABELS, RUN, TEMPLATE, Deployment
from .tools import new_client


async def test_a_session_of_ones_own(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        session = await workspace.open_session()
        assert session.workspace_id == workspace.id
        assert (await session.exec(["echo", "hello"])).stdout == "hello\n"
        await session.files.write(f"{RUN}-own", "x")
        assert await workspace.files.read_text(f"{RUN}-own") == "x"

        mine, theirs = await session.credential(), await workspace.session.credential()
        assert mine.id != theirs.id
        assert mine.generation == theirs.generation
        renewed = await session.renew()
        assert renewed.id != mine.id
        assert await session.credential() == renewed
        assert await workspace.session.credential() == theirs
        connecting = await session.credential({"tcp_port": 8080})
        assert set(connecting.scopes) > set(renewed.scopes)


async def test_below_the_methods_of_a_session(shared: Deployment) -> None:
    async with new_client() as client:
        session = client.workspaces.ref(shared.workspace.id).session
        await session.files.write(f"{RUN}-raw", "content")
        path = (await session.files.stat(f"{RUN}-raw")).path
        response = await session.request("GET", "/v1/files", params={"path": path})
        assert (response.status_code, response.content) == (200, b"content")
        missing = await session.request("GET", "/v1/files", params={"path": f"{path}-not"})
        assert missing.status_code == 404
        answer = await session.rpc.filesystem.stat({"path": path})
        assert answer.get("entry", {}).get("sizeBytes") == "7"
        process = session.rpc.processes.start({"argv": ["sh", "-c", "exit 3"], "pipe": {}})
        exits = [event["exited"] async for event in process if "exited" in event]
        assert [exited.get("exitCode") for exited in exits] == [3]


async def test_a_restart_ends_an_opened_session(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = await client.workspaces.create(
            TEMPLATE, name=RUN, labels=LABELS, timeout={"seconds": 1800, "action": "delete"}
        )
        session = await workspace.open_session()
        first = await session.credential()
        assert (await workspace.exec(["echo", "before"])).stdout == "before\n"
        await workspace.stop()
        with pytest.raises(ConflictError) as error:
            await session.renew()
        assert error.value.code == "invalid_state"

        await workspace.start()
        assert (await workspace.exec(["echo", "after"])).stdout == "after\n"
        assert (await workspace.session.credential()).generation > first.generation
        with pytest.raises(ConflictError, match="open_session") as error:
            await session.exec(["echo", "after"])
        assert error.value.code == "workspace_restarted"
        session = await workspace.open_session()
        assert (await session.exec(["echo", "again"])).stdout == "again\n"
        await workspace.delete()


async def test_operations_without_a_method(shared: Deployment) -> None:
    async with new_client() as client:
        body = CreateVolumeRequest.from_dict({"size_gib": 1, "name": RUN, "labels": LABELS})
        volume = await client.call(volumes.create_volume, body=body)
        ids: list[str] = []
        token: str | None = ""
        while token is not None:
            page = await client.call(volumes.list_volumes, zone=volume.zone, page_token=token)
            ids += [item.id for item in page.data]
            token = page.next_page_token
        assert volume.id in ids
        await client.volumes.wait(volume.id, timeout=120)
        await client.call(volumes.delete_volume, volume.id)
        with pytest.raises(NotFoundError):
            await client.call(workspaces.get_workspace, "wks_01jd8k3m9qv7x2n4p6r8t0w2z1")
