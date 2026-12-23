from __future__ import annotations

import datetime
import time
from collections.abc import Awaitable, Callable
from typing import Any

import attrs
import pytest

from kibotos import (
    AsyncWorkspace,
    ConflictError,
    KibotosError,
    NotFoundError,
    UnexpectedStatusError,
    WaitTimeoutError,
    WorkspaceData,
    WorkspaceResourcesInput,
    WorkspaceTemplateInput,
    resource_from_error,
)

from ..fake import Fake, NoAnswer, Reply, Request, failure, workspace
from .tools import client_for, workspace_for

WORKSPACES = "/v1/workspaces"
ONE = f"{WORKSPACES}/wks_1"
WAIT = f"{ONE}/wait"


def no_answer(_: Request) -> Reply:
    raise NoAnswer


async def test_create_waits(fake: Fake) -> None:
    fake.on("POST", WORKSPACES, Reply(202, workspace(status="creating")))
    pending = failure("wait_timeout", details={"workspace": workspace(status="creating")})
    fake.on("GET", WAIT, Reply(408, pending), no_answer, Reply(200, workspace()))
    created = await client_for(fake).workspaces.create(
        template="python-3.12",
        resources={"vcpus": 2, "memory_mib": 4096},
        timeout={"seconds": 3600, "action": "stop"},
    )
    assert (created.id, created.status, created.name) == ("wks_1", "available", None)
    assert fake.received(WORKSPACES)[0].json == {
        "template": {"id": "python-3.12"},
        "resources": {"vcpus": 2, "memory_mib": 4096},
        "timeout": {"seconds": 3600, "action": "stop"},
    }
    assert fake.received(WAIT, "GET")[0].query == {"status": ["available"], "timeout": ["60"]}


async def test_everything_a_workspace_can_be_created_with(fake: Fake) -> None:
    fake.on("POST", WORKSPACES, *[Reply(202, workspace(status="creating"))] * 2)
    client = client_for(fake)
    network = {"mode": "deny_all", "resolvers": [{"resolver_id": "r", "path": {"type": "direct"}}]}
    await client.workspaces.create(
        {"id": "t", "tag": "latest"},
        name="n",
        zone="z",
        network=network,
        volumes=["vol_1", {"id": "vol_2", "mount_path": "/data"}],
        packs=["desktop", {"id": "p", "revision": "r"}],
        directories=["/var/lib"],
        labels={"a": "b"},
        wait=False,
    )
    assert fake.requests[0].json == {
        "template": {"id": "t", "tag": "latest"},
        "name": "n",
        "zone": "z",
        "network": network,
        "volumes": [{"id": "vol_1"}, {"id": "vol_2", "mount_path": "/data"}],
        "packs": ["desktop", {"id": "p", "revision": "r"}],
        "directories": ["/var/lib"],
        "labels": {"a": "b"},
    }
    await client.workspaces.create(
        WorkspaceTemplateInput(id="t"), resources=WorkspaceResourcesInput(vcpus=1), wait=False
    )
    assert fake.requests[1].json == {"template": {"id": "t"}, "resources": {"vcpus": 1}}


async def test_a_workspace_that_fails(fake: Fake) -> None:
    why = {"code": "capacity_unavailable", "message": "The zone is full.", "retryable": True}
    failed = workspace(status="failed", failure=why)
    fake.on("POST", WORKSPACES, Reply(202, workspace(status="creating")))
    fake.on("GET", WAIT, Reply(409, failure("unexpected_status", details={"workspace": failed})))
    with pytest.raises(UnexpectedStatusError) as error:
        await client_for(fake).workspaces.create("t")
    message = "The workspace wks_1 ended as failed: The zone is full (capacity_unavailable)"
    assert error.value.message == message
    assert message in str(error.value)
    resource = resource_from_error(error.value)
    assert resource is not None
    assert (resource.kind, resource.id, resource.status) == ("workspace", "wks_1", "failed")
    assert resource.failure is not None
    assert resource.failure.message == "The zone is full."


async def test_wait_ends(fake: Fake) -> None:
    pending = failure("wait_timeout", details={"workspace": workspace(status="starting")})
    fake.always("GET", WAIT, Reply(408, pending))
    start = time.monotonic()
    with pytest.raises(WaitTimeoutError, match="its status is starting") as error:
        await workspace_for(fake).wait(["available", "stopped"], timeout=0.3)
    assert 0.3 <= time.monotonic() - start < 5
    assert error.value.resource is not None
    assert error.value.resource.status == "starting"


async def test_wait_does_not_hide_an_outage(fake: Fake) -> None:
    fake.always("GET", WAIT, Reply(503, failure("unavailable", retryable=True)))
    with pytest.raises(KibotosError, match="503"):
        await workspace_for(fake, max_retries=2).wait("available")
    assert len(fake.requests) == 3


async def test_data(fake: Fake) -> None:
    fake.on("GET", ONE, Reply(200, workspace(new_field={"a": 1}, status="hibernating")))
    found = await client_for(fake).workspaces.get("wks_1")
    assert found.status == "hibernating"
    assert found.labels == {"team": "a"}
    assert found.resources.vcpus == 2
    assert found.created_at == datetime.datetime(2026, 1, 1, tzinfo=datetime.UTC)
    assert found.to_dict()["new_field"] == {"a": 1}
    assert repr(found) == f"<{AsyncWorkspace.__name__} id='wks_1' status='hibernating'>"
    for field in attrs.fields(WorkspaceData):
        if field.name != "additional_properties":
            assert getattr(found, field.name) == getattr(found.data, field.name)


async def test_a_reference_has_no_data(fake: Fake) -> None:
    fake.on("GET", ONE, Reply(200, workspace()))
    reference = client_for(fake).workspaces.ref("wks_1")
    assert (reference.id, fake.requests) == ("wks_1", [])
    with pytest.raises(KibotosError, match=r"Call refresh\(\) first"):
        _ = reference.status
    await reference.refresh()
    assert reference.status == "available"


async def test_lists(fake: Fake) -> None:
    def page(request: Request) -> Reply:
        second = "page_token" in request.query
        return Reply(
            200,
            {
                "data": [workspace("wks_2" if second else "wks_1")],
                "next_page_token": None if second else "t2",
                "unavailable_zones": ["eu-1"],
            },
        )

    fake.always("GET", WORKSPACES, page)
    client = client_for(fake)
    first = await client.workspaces.list(status="available", labels={"a": "b"}, limit=1)
    assert [item.id for item in first] == ["wks_1"]
    assert (len(first), first.next_page_token, first.unavailable_zones) == (1, "t2", ["eu-1"])
    items = client.workspaces.iterate(zone="z", page_size=1)
    assert [item.id async for item in items] == ["wks_1", "wks_2"]
    assert items.unavailable_zones == ["eu-1"]
    assert [request.query for request in fake.requests] == [
        {"status": ["available"], "label.a": ["b"], "limit": ["1"]},
        {"zone": ["z"], "limit": ["1"]},
        {"zone": ["z"], "limit": ["1"], "page_token": ["t2"]},
    ]


async def test_a_list_does_not_go_round_in_circles(fake: Fake) -> None:
    following = {"": "a", "a": "b", "b": "a"}

    def page(request: Request) -> Reply:
        token = request.query.get("page_token", [""])[0]
        return Reply(
            200, {"data": [], "next_page_token": following[token], "unavailable_zones": []}
        )

    fake.always("GET", WORKSPACES, page)
    with pytest.raises(KibotosError, match="a page token came a second time"):
        async for _ in client_for(fake).workspaces.iterate():
            pass
    assert len(fake.requests) == 3


async def test_start_and_stop(fake: Fake) -> None:
    fake.on("POST", f"{ONE}/stop", Reply(202, workspace(status="stopping")))
    fake.on("POST", f"{ONE}/start", Reply(202, workspace(status="starting")))
    fake.on("GET", WAIT, Reply(200, workspace(status="stopped")), Reply(200, workspace()))
    handle = workspace_for(fake)
    await handle.stop(force=True)
    assert handle.status == "stopped"
    await handle.start(timeout={"seconds": 60})
    assert handle.status == "available"
    assert fake.received(f"{ONE}/stop")[0].json == {"force": True}
    assert fake.received(f"{ONE}/start")[0].json == {"timeout": {"seconds": 60}}
    waited = [request.query["status"] for request in fake.received(WAIT, "GET")]
    assert waited == [["stopped"], ["available"]]


async def test_changes(fake: Fake) -> None:
    handle = workspace_for(fake)

    async def sent(method: str, path: str, call: Any, status: int = 200) -> Any:
        fake.on(method, f"{ONE}{path}", Reply(status, workspace(name="changed")))
        await call()
        assert handle.name == "changed"
        body = fake.requests[-1].body
        return fake.requests[-1].json if body else None

    assert await sent("PATCH", "", lambda: handle.update(name="n", labels={"a": None})) == {
        "name": "n",
        "labels": {"a": None},
    }
    assert await sent("PATCH", "", lambda: handle.update(name=None)) == {"name": None}
    assert await sent("PATCH", "", lambda: handle.update(resources={"vcpus": 4})) == {
        "resources": {"vcpus": 4}
    }
    assert await sent("POST", "/timeout", lambda: handle.set_timeout(0)) == {"seconds": 0}
    rules = [{"egress_id": "e", "destinations": ["*"]}]
    assert await sent(
        "PUT",
        "/network",
        lambda: handle.set_network("deny_all", allow=["example.com"], egresses=rules),
        202,
    ) == {
        "mode": "deny_all",
        "allow": ["example.com"],
        "egresses": rules,
    }
    assert await sent("PUT", "/packs", lambda: handle.set_packs(["p"])) == {"packs": ["p"]}
    assert await sent("PUT", "/volumes", lambda: handle.set_volumes([])) == {"volumes": []}
    assert await sent("PUT", "/directories", lambda: handle.set_directories(["/a"])) == {
        "directories": ["/a"],
        "expected_directories_revision": 4,
    }
    assert await sent("DELETE", "", lambda: handle.delete(), 202) is None


async def test_attaching_and_detaching_keeps_the_other_volumes(fake: Fake) -> None:
    def volume(id: str, path: str, *, delete: bool = False) -> dict[str, Any]:
        return {"id": id, "mount_path": path, "delete_with_workspace": delete}

    one, two = volume("vol_1", "/one", delete=True), volume("vol_2", "/two")
    # What the handle saw first is out of date by the time of the change.
    handle = workspace_for(fake)
    fake.on("GET", ONE, Reply(200, workspace(volumes=[])))
    await handle.refresh()

    async def sent(attached: list[Any], change: Callable[[], Awaitable[None]]) -> Any:
        fake.on("GET", ONE, Reply(200, workspace(volumes=attached)))
        fake.on("PUT", f"{ONE}/volumes", Reply(200, workspace(volumes=[two])))
        await change()
        assert [item.id for item in handle.volumes] == ["vol_2"]
        return fake.requests[-1].json["volumes"]

    third = {"id": "vol_3", "mount_path": "/three"}
    assert await sent([one, two], lambda: handle.attach_volume("vol_3", mount_path="/three")) == [
        one,
        two,
        third,
    ]
    assert await sent([], lambda: handle.attach_volume("vol_3", mount_path="/three")) == [third]
    assert await sent(
        [one, two],
        lambda: handle.attach_volume("vol_1", mount_path="/new", delete_with_workspace=False),
    ) == [volume("vol_1", "/new"), two]
    assert await sent([one, two], lambda: handle.detach_volume("vol_1")) == [two]
    assert await sent([one], lambda: handle.detach_volume("vol_1")) == []

    changes = len(fake.received(f"{ONE}/volumes", "PUT"))
    fake.on("GET", ONE, Reply(200, workspace(volumes=[two])))
    with pytest.raises(NotFoundError, match="vol_1 is not attached to the workspace wks_1"):
        await handle.detach_volume("vol_1")
    assert len(fake.received(f"{ONE}/volumes", "PUT")) == changes


async def test_directories_are_compared_with_what_was_seen(fake: Fake) -> None:
    fake.on("GET", ONE, Reply(200, workspace()))
    fake.on("PUT", f"{ONE}/directories", Reply(409, failure("conflict")))
    with pytest.raises(ConflictError):
        await workspace_for(fake).set_directories([])
    assert fake.requests[-1].json["expected_directories_revision"] == 4


async def test_wrong_arguments(fake: Fake) -> None:
    workspaces = client_for(fake).workspaces
    with pytest.raises(TypeError, match="needs the key 'id'"):
        await workspaces.create({"tag": "x"})
    with pytest.raises(TypeError, match="packs is a list"):
        await workspaces.create("t", packs="desktop")
    with pytest.raises(ValueError, match="at least one status"):
        await workspaces.ref("wks_1").wait([])
    assert not fake.requests
