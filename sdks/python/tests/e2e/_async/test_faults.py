"""What goes wrong, on the conformance server only: it has a control API to cause it."""

from __future__ import annotations

import pathlib
from collections.abc import Iterator
from typing import Any

import pytest

from kibotos import (
    APIError,
    ConflictError,
    KibotosError,
    StorageFullError,
    UnexpectedStatusError,
    resource_from_error,
)

from ..deployment import DESCRIPTION, LABELS, RUN, TEMPLATE, Deployment, control
from .tools import new_client

pytestmark = pytest.mark.fault_injection


@pytest.fixture(autouse=True)
def _healthy_again() -> Iterator[None]:
    settings = control("GET", "/settings")
    yield
    control("DELETE", "/faults")
    control("PATCH", "/settings", settings)


def fault(operation: str, **more: Any) -> None:
    control("POST", "/faults", {"operation": operation, **more})


def requests(operation: str) -> list[dict[str, Any]]:
    return [r for r in control("GET", "/requests") if r["operation"] == operation]


async def test_an_answer_that_is_lost_does_not_create_two_workspaces(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        fault("createWorkspace", after=True, disconnect=True)
        labels = {**LABELS, "lost": "answer"}
        workspace = await client.workspaces.create(TEMPLATE, labels=labels)
        assert [w.id async for w in client.workspaces.iterate(labels=labels)] == [workspace.id]
        await workspace.delete()


async def test_failures_that_pass(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        fault("getTemplate", status=503, raw_body="<html>busy</html>")
        fault("getTemplate", status=429, code="rate_limited", retryable=True, retry_after="0")
        assert (await client.templates.get(TEMPLATE)).id == TEMPLATE
        fault("getTemplate", status=418, raw_body="<html>teapot</html>")
        with pytest.raises(APIError) as error:
            await client.templates.get(TEMPLATE)
        assert (error.value.status, error.value.code) == (418, "http_error")


async def test_a_workspace_that_does_not_start(shared: Deployment) -> None:
    async with new_client() as client:
        with pytest.raises(UnexpectedStatusError) as error:
            await client.workspaces.create("broken", labels=LABELS)
        resource = resource_from_error(error.value)
        assert resource is not None
        assert resource.status == "failed"
        assert resource.failure is not None
        await client.workspaces.ref(resource.id).delete()


async def test_a_process_stream_that_breaks_again_and_again(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        fault("ProcessService/Start", break_after_messages=3)
        fault("ProcessService/Attach", break_after_messages=2)
        fault("ProcessService/Attach", disconnect=True)
        script = "; ".join(f"echo {n}; sleep 0.05" for n in range(10))
        result = await workspace.exec(["sh", "-c", script])
        assert result.stdout == "".join(f"{n}\n" for n in range(10))
        assert (result.exit_code, result.truncated) == (0, False)


async def test_input_is_written_once(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        process = await workspace.spawn(["cat"], stdin=True)
        await process.write("a")
        fault("ProcessService/SendInput", after=True, disconnect=True)
        await process.write("b")
        await process.write("c")
        await process.close_stdin()
        assert (await process.wait()).stdout == "abc"


async def test_an_upload_that_breaks_off(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        files = client.workspaces.ref(shared.workspace.id).files
        content = bytes(range(256)) * 12_000
        fault("appendUpload", skip=1, break_request_after_bytes=300_000)
        fault("appendUpload", after=True, disconnect=True)
        before = len(requests("getUploadOffset"))
        await files.upload(content, f"{RUN}-broken")
        assert len(requests("getUploadOffset")) > before
        fault("readFile", break_after_bytes=1_000_000)
        fault("readFile", status=503, code="unavailable", reason="UNAVAILABLE", retryable=True)
        assert await files.read(f"{RUN}-broken") == content


async def test_an_upload_that_fails_leaves_nothing(shared: Deployment) -> None:
    async with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        # For the last part, which is small. A client that still sends a large one while the server
        # answers and hangs up sees either the answer or a broken connection.
        fault("appendUpload", skip=1, status=507, code="resource_exhausted", reason="STORAGE_FULL")
        before = len(requests("cancelUpload"))
        with pytest.raises(StorageFullError):
            await files.upload(bytes((1 << 20) + 10), f"{RUN}-full")
        assert len(requests("cancelUpload")) == before + 1
        assert not await files.exists(f"{RUN}-full")


@pytest.mark.parametrize("how", ["expire", "revoke"])
async def test_a_session_that_ends(shared: Deployment, how: str) -> None:
    async with new_client(initial_backoff=0.01) as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        await workspace.files.write(f"{RUN}-session", "x")
        control("POST", f"/sessions/{how}", {"workspace_id": workspace.id})
        assert await workspace.files.read_text(f"{RUN}-session") == "x"
        control("POST", f"/sessions/{how}", {"workspace_id": workspace.id})
        assert (await workspace.exec(["echo", "x"])).stdout == "x\n"


async def test_an_opened_session_that_expires(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        control("PATCH", "/settings", {"session_ttl_seconds": 1})
        session = await workspace.open_session()
        first = await session.credential()
        # The credential expires while the process runs, and the connection breaks after that.
        fault("ProcessService/Start", break_after_messages=3)
        script = "echo 1; sleep 1.5; echo 2; sleep 0.5; echo 3"
        assert (await session.exec(["sh", "-c", script])).stdout == "1\n2\n3\n"
        assert (await session.exec(["echo", "x"])).stdout == "x\n"
        assert (await session.credential()).generation == first.generation
        assert (await session.credential()).id != first.id


async def test_a_restart_by_somebody_else(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        workspace = await client.workspaces.create(TEMPLATE, labels=LABELS)
        session = await workspace.open_session()
        await workspace.exec(["true"])
        control("POST", f"/workspaces/{workspace.id}/restart")
        await workspace.wait("available")
        assert (await workspace.exec(["echo", "again"])).stdout == "again\n"
        for _ in range(2):
            with pytest.raises(ConflictError, match="open_session") as error:
                await session.files.stat("/")
            assert error.value.code == "workspace_restarted"
        await workspace.delete()


async def test_a_process_that_outlives_its_session(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        process = await workspace.spawn(["cat"], stdin=True)
        await process.write("a")
        control("POST", "/sessions/revoke", {"workspace_id": workspace.id})
        await process.write("b")
        await process.close_stdin()
        assert (await process.wait()).stdout == "ab"


async def test_a_restart_ends_processes(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        workspace = await client.workspaces.create(TEMPLATE, labels=LABELS)
        process = await workspace.spawn(["sleep", "60"])
        control("POST", f"/workspaces/{workspace.id}/restart")
        with pytest.raises(ConflictError, match="was restarted") as error:
            await process.wait()
        assert error.value.code == "workspace_restarted"
        await workspace.wait("available")
        assert (await workspace.exec(["echo", "again"])).stdout == "again\n"
        await workspace.delete()


async def test_a_connection_that_is_closed_with_an_error(shared: Deployment) -> None:
    async with new_client(initial_backoff=0.01) as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        fault("service", close_code=1011, close_reason="unavailable: it broke")
        with pytest.raises(KibotosError, match="it broke"):
            async with workspace.connect(7) as connection:
                while await connection.recv():
                    pass


@pytest.mark.parametrize("source", ["image", "directory"])
async def test_a_build_that_fails_on_the_side_of_the_platform(
    shared: Deployment, tmp_path: pathlib.Path, source: str
) -> None:
    (tmp_path / "Containerfile").write_text("FROM debian:13-slim\n")
    async with new_client() as client:

        def end(build: Any) -> None:
            control(
                "POST",
                f"/builds/{build.id}/fail",
                {"code": "platform_error", "message": "no luck", "retryable": True},
            )

        with pytest.raises(UnexpectedStatusError, match="no luck"):
            await client.templates.build(
                tmp_path if source == "directory" else None,
                image="debian:13-slim" if source == "image" else None,
                add_user=True,
                display_name=f"{RUN}-unlucky",
                description=DESCRIPTION,
                on_build=end,
            )


async def test_a_zone_that_does_not_answer(shared: Deployment) -> None:
    async with new_client() as client:
        control("PATCH", "/settings", {"unavailable_zones": ["global-2"]})
        items = client.workspaces.iterate(labels=LABELS)
        assert shared.workspace.id in [workspace.id async for workspace in items]
        assert items.unavailable_zones == ["global-2"]
        assert (await client.workspaces.list(labels=LABELS)).unavailable_zones == ["global-2"]


async def test_a_newer_server(shared: Deployment) -> None:
    """It sends fields, events and values that this version of the SDK does not know."""
    control("PATCH", "/settings", {"future": True})
    async with new_client() as client:
        workspace = await client.workspaces.create(TEMPLATE, labels=LABELS)
        await workspace.refresh()
        assert workspace.to_dict().keys() - {"id"}
        assert [item async for item in client.workspaces.iterate(labels=LABELS)]
        assert [item async for item in client.templates.iterate()]
        assert [item async for item in client.packs.iterate()]
        assert [item async for item in client.zones.iterate()]
        volume = await client.volumes.create(1, labels=LABELS)
        await client.volumes.get(volume.id)
        assert [item async for item in client.volumes.iterate(labels=LABELS)]
        [item async for item in client.builds.iterate()]
        await workspace.metrics()
        await workspace.expose(8080)
        assert await workspace.exposures()
        result = await workspace.exec(["sh", "-c", "echo out; sleep 0.1; echo more"])
        assert result.stdout == "out\nmore\n"
        await workspace.files.write("a", "x")
        assert (await workspace.files.stat("a")).name == "a"
        assert await workspace.files.list(".")
        async with workspace.files.watch(".") as events:
            await workspace.files.write("b", "x")
            async for event in events:
                if event.path.endswith("/b"):
                    break
        async with workspace.connect(7) as connection:
            await connection.send("x")
            assert await connection.recv() == b"x"
        await workspace.delete()
