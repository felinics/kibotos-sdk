from __future__ import annotations

import io
import pathlib
import tarfile
from typing import Any

import pytest

from kibotos import (
    Build,
    ConflictError,
    KibotosError,
    PermissionDeniedError,
    UnexpectedStatusError,
    WaitTimeoutError,
)

from ..fake import Fake, Reply, Request, failure
from .test_files import FILES, Uploads, written
from .tools import client_for

BUILDS = "/v1/builds"
ONE = f"{BUILDS}/bld_1"


def build(status: str = "preparing", **more: Any) -> dict[str, Any]:
    source = {"type": "archive", "build_args": {}, "no_cache": False}
    return {
        "id": "bld_1",
        "kind": "template",
        "status": status,
        "zone": "nrt-1",
        "source": {**source, "containerfile": None, "image": None, "target": None},
        "display_name": "n",
        "revision_of": None,
        "tags": [],
        "created_at": "2026-01-01T00:00:00Z",
        "start_deadline_at": "2026-01-01T01:00:00Z",
        "started_at": None,
        "ended_at": None,
        "failure": None,
        "result": None,
        "workspace_id": "wks_1",
        **more,
    }


def upload(fake: Fake, limit: int = 0) -> Reply:
    return Reply(
        201,
        {
            "url": f"{fake.url}{FILES}",
            "credential": "secret-upload",
            "expires_at": "2099-01-01T00:00:00Z",
            "max_request_body_bytes": limit,
        },
    )


def log(data: str, offset: int, *, complete: bool = False) -> Reply:
    body = {"data": data, "offset": offset, "next_offset": offset + len(data)}
    return Reply(200, {**body, "complete": complete})


TEMPLATE = {
    "id": "tpl_1",
    "owner": "organization",
    "display_name": "n",
    "description": "d",
    "tags": {"latest": "r1"},
    "default_revision": "r1",
    "latest_revision": None,
    "zone": None,
    "zones": ["nrt-1"],
    "created_at": "2026-01-01T00:00:00Z",
    "updated_at": "2026-01-01T00:00:00Z",
}
REVISION: dict[str, Any] = {
    "created_at": "2026-01-01T00:00:00Z",
    "delivery_reason": None,
    "delivery_state": "ready",
    "failure": None,
    "id": "r1",
    "platform_directories": [],
    "process": {"env": {}, "shell": "/bin/sh", "user": None, "working_dir": None},
    "published_at": None,
    "ready_at": None,
    "selection_reason": None,
    "selection_state": "selectable",
    "size_mib": None,
    "source": None,
    "status": "ready",
    "template_id": "tpl_1",
    "zones": ["nrt-1"],
}
DONE = build("succeeded", result={"id": "tpl_1", "revision": "r1", "base_images": []})


async def test_build_a_directory(fake: Fake, tmp_path: pathlib.Path) -> None:
    (tmp_path / "Containerfile").write_text("FROM scratch\n")
    (tmp_path / "secret").write_text("x")
    (tmp_path / ".dockerignore").write_text("secret\n")
    preparing = failure("wait_timeout", details={"build": build()})
    fake.on("POST", BUILDS, Reply(202, build()))
    fake.on("POST", f"{ONE}/upload", Reply(408, preparing), upload(fake))
    fake.on("PUT", FILES, lambda request: Reply(200, written(request.body)))
    fake.on("POST", f"{ONE}/start", Reply(202, build("building")))
    fake.on("GET", f"{ONE}/logs", log("one", 0), log("", 3), log("two", 3, complete=True))
    fake.on("GET", f"{ONE}/wait", Reply(200, DONE))
    fake.on("GET", "/v1/templates/tpl_1", Reply(200, TEMPLATE))
    created: list[Build] = []
    text: list[str] = []
    fake.on("GET", "/v1/templates/tpl_1/revisions/r1", Reply(200, REVISION))
    template = await client_for(fake).templates.build(
        tmp_path,
        display_name="n",
        description="d",
        tags=["latest"],
        build_args={"A": "1"},
        secrets={"TOKEN": "hunter22"},
        on_build=created.append,
        on_log=text.append,
    )
    assert (template.id, template.revision.id) == ("tpl_1", "r1")
    assert [item.id for item in created] == ["bld_1"]
    assert text == ["one", "two"]
    assert fake.received(BUILDS)[0].json == {
        "kind": "template",
        "source": {"type": "archive", "build_args": {"A": "1"}},
        "display_name": "n",
        "description": "d",
        "tags": ["latest"],
    }
    assert fake.received(f"{ONE}/start")[0].json == {"secrets": {"TOKEN": "hunter22"}}
    sent = fake.received(FILES, "PUT")[0]
    assert sent.headers["authorization"] == "Bearer secret-upload"
    assert sent.query == {}
    with tarfile.open(fileobj=io.BytesIO(sent.body)) as archive:
        assert archive.getnames() == [".dockerignore", "Containerfile"]
    offsets = [request.query["offset"] for request in fake.received(f"{ONE}/logs", "GET")]
    assert offsets == [["0"], ["3"], ["3"]]


async def test_an_archive_in_parts(fake: Fake) -> None:
    fake.on("POST", f"{ONE}/upload", upload(fake, 4))
    uploads = Uploads(fake, None, lambda body: 2)
    result = await client_for(fake).builds.upload("bld_1", io.BytesIO(b"0123456789"))
    assert uploads.content == b"0123456789"
    assert result.size_bytes == 10


async def test_an_archive_that_nobody_can_take(fake: Fake) -> None:
    preparing = failure("wait_timeout", details={"build": build()})
    fake.always("POST", f"{ONE}/upload", Reply(408, preparing))
    with pytest.raises(WaitTimeoutError):
        await client_for(fake).builds.upload("bld_1", b"tar", timeout=0.1)


async def test_a_start_waits_until_the_build_is_ready(fake: Fake) -> None:
    preparing = Reply(408, failure("wait_timeout", details={"build": build()}))
    fake.on("POST", f"{ONE}/start", preparing, preparing, Reply(202, build("building")))
    assert (await client_for(fake).builds.start("bld_1")).status == "building"
    assert [request.json for request in fake.received(f"{ONE}/start")] == [{}, {}, {}]
    fake.always("POST", f"{ONE}/start", preparing)
    with pytest.raises(WaitTimeoutError):
        await client_for(fake).builds.start("bld_1", timeout=0.1)


async def test_an_error_does_not_show_the_secrets(fake: Fake) -> None:
    fake.on("POST", BUILDS, Reply(202, build()))
    fake.on("POST", f"{ONE}/start", Reply(400, failure("invalid_request")))
    fake.on("GET", ONE, Reply(200, build("awaiting_start")))
    fake.on("POST", f"{ONE}/cancel", Reply(200, build("canceled")))
    login = {"registry": "ghcr.io", "username": "octocat", "password": "hunter22"}
    with pytest.raises(KibotosError) as error:
        await client_for(fake).templates.build(
            image="x", secrets={"TOKEN": "hunter22"}, registry_logins=[login]
        )
    text = f"{error.value} {error.value!r} {vars(error.value)}"
    assert "hunter22" not in text
    assert len(fake.received(f"{ONE}/cancel")) == 1


async def test_build_an_image(fake: Fake) -> None:
    login = {"registry": "ghcr.io", "username": "octocat", "password": "hunter22"}
    fake.on("POST", BUILDS, Reply(202, build()))
    fake.on("POST", f"{ONE}/start", Reply(202, build("building")))
    fake.on("GET", f"{ONE}/wait", Reply(200, DONE))
    fake.on("GET", "/v1/templates/tpl_1", Reply(200, TEMPLATE))
    fake.on("GET", "/v1/templates/tpl_1/revisions/r1", Reply(200, REVISION))
    await client_for(fake).templates.build(
        image="docker.io/library/debian", revision_of="tpl_1", registry_logins=[login]
    )
    assert fake.received(BUILDS)[0].json == {
        "kind": "template",
        "source": {"type": "image", "image": "docker.io/library/debian"},
        "revision_of": "tpl_1",
    }
    assert fake.received(f"{ONE}/start")[0].json == {"registry_logins": [login]}


async def test_a_build_that_fails(fake: Fake) -> None:
    why = {"code": "build_failed", "message": "RUN false failed", "retryable": False}
    fake.on("POST", BUILDS, Reply(202, build()))
    fake.on("POST", f"{ONE}/start", Reply(202, build("building")))
    fake.on("GET", f"{ONE}/wait", Reply(200, build("failed", failure=why)))
    with pytest.raises(UnexpectedStatusError, match="RUN false failed"):
        await client_for(fake).packs.build(image="x", display_name="n", description="d")


@pytest.mark.parametrize("refused", ["upload", "start"])
async def test_a_build_that_fails_before_it_starts(
    fake: Fake, tmp_path: pathlib.Path, refused: str
) -> None:
    (tmp_path / "Containerfile").write_text("FROM scratch\n")
    why = {"code": "capacity_unavailable", "message": "The zone is full.", "retryable": True}
    fake.on("POST", BUILDS, Reply(202, build()))
    if refused == "start":
        fake.on("POST", f"{ONE}/upload", upload(fake))
        fake.on("PUT", FILES, lambda request: Reply(200, written(request.body)))
    fake.on("POST", f"{ONE}/{refused}", Reply(409, failure("invalid_state")))
    fake.on("GET", ONE, Reply(200, build("failed", failure=why)))
    with pytest.raises(UnexpectedStatusError) as error:
        await client_for(fake).templates.build(tmp_path, display_name="n", description="d")
    message = "The build bld_1 ended as failed: The zone is full (capacity_unavailable)"
    assert error.value.message == message
    assert isinstance(error.value.__cause__, ConflictError)
    assert error.value.resource is not None
    assert error.value.resource.failure is not None
    assert not fake.received(f"{ONE}/cancel")


@pytest.mark.parametrize("found", [Reply(200, build("building")), Reply(404, failure("not_found"))])
async def test_a_step_that_fails_cancels_the_build(fake: Fake, found: Reply) -> None:
    fake.on("POST", BUILDS, Reply(202, build()))
    fake.on("POST", f"{ONE}/start", Reply(202, build("building")))
    fake.on("GET", f"{ONE}/wait", Reply(403, failure("permission_denied")))
    fake.on("GET", ONE, found)
    fake.on("POST", f"{ONE}/cancel", Reply(200, build("canceled")))
    with pytest.raises(PermissionDeniedError):
        await client_for(fake).templates.build(image="x", display_name="n", description="d")
    assert len(fake.received(f"{ONE}/cancel")) == 1


async def test_a_build_nobody_waits_for_is_canceled(fake: Fake) -> None:
    def refuse(_: Build) -> None:
        raise RuntimeError("no")

    fake.on("POST", BUILDS, Reply(202, build()))
    fake.on("POST", f"{ONE}/cancel", Reply(200, build("canceled")))
    with pytest.raises(RuntimeError, match="no"):
        await client_for(fake).templates.build(image="x", on_build=refuse)


@pytest.mark.parametrize("sources", [{}, {"directory": ".", "image": "x"}])
async def test_one_source(fake: Fake, sources: dict[str, Any]) -> None:
    with pytest.raises(ValueError, match="exactly one of"):
        await client_for(fake).templates.build(**sources)


async def test_a_directory_that_does_not_exist(fake: Fake, tmp_path: pathlib.Path) -> None:
    with pytest.raises(NotADirectoryError):
        await client_for(fake).templates.build(tmp_path / "none")
    assert not fake.requests


async def test_wait_for_a_build(fake: Fake) -> None:
    def answer(request: Request) -> Reply:
        assert request.query["status"] == ["succeeded"]
        details = {"build": build("canceled")}
        return Reply(409, failure("unexpected_status", details=details))

    fake.on("GET", f"{ONE}/wait", answer)
    with pytest.raises(KibotosError) as error:
        await client_for(fake).builds.wait("bld_1")
    assert isinstance(error.value, UnexpectedStatusError)
    assert error.value.resource is not None
    assert error.value.resource.status == "canceled"
    assert error.value.message == "The build bld_1 ended as canceled"
