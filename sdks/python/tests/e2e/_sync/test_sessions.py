# Written by scripts/sync.py from _async/test_sessions.py. DO NOT EDIT.
"""Sessions the user opens, and the generated layer below the methods."""

from __future__ import annotations

import pytest

from kibotos import ConflictError, NotFoundError
from kibotos.api import volumes, workspaces
from kibotos.models import CreateVolumeRequest

from ..deployment import LABELS, RUN, TEMPLATE, Deployment
from .tools import new_client


def test_a_session_of_ones_own(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        session = workspace.open_session()
        assert session.workspace_id == workspace.id
        assert (session.exec(["echo", "hello"])).stdout == "hello\n"
        session.files.write(f"{RUN}-own", "x")
        assert workspace.files.read_text(f"{RUN}-own") == "x"

        mine, theirs = session.credential(), workspace.session.credential()
        assert mine.id != theirs.id
        assert mine.generation == theirs.generation
        renewed = session.renew()
        assert renewed.id != mine.id
        assert session.credential() == renewed
        assert workspace.session.credential() == theirs
        connecting = session.credential({"tcp_port": 8080})
        assert set(connecting.scopes) > set(renewed.scopes)


def test_below_the_methods_of_a_session(shared: Deployment) -> None:
    with new_client() as client:
        session = client.workspaces.ref(shared.workspace.id).session
        session.files.write(f"{RUN}-raw", "content")
        path = (session.files.stat(f"{RUN}-raw")).path
        response = session.request("GET", "/v1/files", params={"path": path})
        assert (response.status_code, response.content) == (200, b"content")
        missing = session.request("GET", "/v1/files", params={"path": f"{path}-not"})
        assert missing.status_code == 404
        answer = session.rpc.filesystem.stat({"path": path})
        assert answer.get("entry", {}).get("sizeBytes") == "7"
        process = session.rpc.processes.start({"argv": ["sh", "-c", "exit 3"], "pipe": {}})
        exits = [event["exited"] for event in process if "exited" in event]
        assert [exited.get("exitCode") for exited in exits] == [3]


def test_a_restart_ends_an_opened_session(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.create(
            TEMPLATE, name=RUN, labels=LABELS, timeout={"seconds": 1800, "action": "delete"}
        )
        session = workspace.open_session()
        first = session.credential()
        assert (workspace.exec(["echo", "before"])).stdout == "before\n"
        workspace.stop()
        with pytest.raises(ConflictError) as error:
            session.renew()
        assert error.value.code == "invalid_state"

        workspace.start()
        assert (workspace.exec(["echo", "after"])).stdout == "after\n"
        assert (workspace.session.credential()).generation > first.generation
        with pytest.raises(ConflictError, match="open_session") as error:
            session.exec(["echo", "after"])
        assert error.value.code == "workspace_restarted"
        session = workspace.open_session()
        assert (session.exec(["echo", "again"])).stdout == "again\n"
        workspace.delete()


def test_operations_without_a_method(shared: Deployment) -> None:
    with new_client() as client:
        body = CreateVolumeRequest.from_dict({"size_gib": 1, "name": RUN, "labels": LABELS})
        volume = client.call(volumes.create_volume, body=body)
        ids: list[str] = []
        token: str | None = ""
        while token is not None:
            page = client.call(volumes.list_volumes, zone=volume.zone, page_token=token)
            ids += [item.id for item in page.data]
            token = page.next_page_token
        assert volume.id in ids
        client.volumes.wait(volume.id, timeout=120)
        client.call(volumes.delete_volume, volume.id)
        with pytest.raises(NotFoundError):
            client.call(workspaces.get_workspace, "wks_01jd8k3m9qv7x2n4p6r8t0w2z1")
