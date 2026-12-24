from __future__ import annotations

import io
import pathlib
import tarfile

import pytest

from kibotos import Build, KibotosError, NotFoundError, UnexpectedStatusError

from ..deployment import (
    CONTROL_URL,
    DESCRIPTION,
    LABELS,
    PACK_SOURCE,
    RUN,
    TEMPLATE,
    Deployment,
    log,
    skip,
)
from .tools import new_client

ALL = ["build", "create", "get", "list", "iterate", "upload", "start", "cancel", "wait", "logs"]


async def ready(shared: Deployment) -> None:
    """Skips a test on a deployment without builds."""
    async with new_client() as client:
        try:
            await client.builds.list(limit=1)
        except KibotosError as error:
            if getattr(error, "status", 0) not in (404, 501):
                raise
            methods = [f"Builds.{name}" for name in [*ALL[1:], "follow_logs"]]
            skip("the deployment has no builds", *methods, "Templates.build", "Packs.build")


async def test_a_template_from_a_directory(shared: Deployment, tmp_path: pathlib.Path) -> None:
    await ready(shared)
    (tmp_path / "Containerfile").write_text(
        "FROM debian:13-slim\nARG GREETING\nCOPY hello.txt /hello.txt\n"
        'RUN echo "building $GREETING"\n'
    )
    (tmp_path / "hello.txt").write_text("hello")
    (tmp_path / "secret.txt").write_text("do not send")
    (tmp_path / ".dockerignore").write_text("secret.txt\n")
    created: list[Build] = []
    log: list[str] = []
    async with new_client() as client:
        template = await client.templates.build(
            tmp_path,
            display_name=RUN,
            description=DESCRIPTION,
            add_user=True,
            build_args={"GREETING": RUN},
            on_build=created.append,
            on_log=log.append,
        )
        assert template.owner == "organization"
        assert f"building {RUN}" in "".join(log)
        build = await client.builds.get(created[0].id)
        assert build.result is not None
        assert (build.result.id, build.result.revision) == (template.id, template.revision.id)

        again = await client.templates.build(
            tmp_path, revision_of=template.id, add_user=True, tags=["latest"]
        )
        assert (again.id, again.tags["latest"]) == (template.id, again.revision.id)
        listed = [item.id async for item in client.templates.iterate(owner="organization")]
        assert template.id in listed


async def test_a_pack_from_a_directory(shared: Deployment, tmp_path: pathlib.Path) -> None:
    await ready(shared)
    (tmp_path / "Containerfile").write_text(
        "FROM scratch\nCOPY bin/ /bin/\n"
        "LABEL app.kibotos.pack.schema=v1\nLABEL app.kibotos.pack.mount=my-tools\n"
    )
    (tmp_path / "bin").mkdir()
    (tmp_path / "bin/hello").write_text("#!/bin/sh\necho hello\n")
    (tmp_path / "bin/hello").chmod(0o755)
    async with new_client() as client:
        revision = await client.packs.build(
            tmp_path, display_name=f"{RUN}-built", description=DESCRIPTION
        )
        assert (await client.packs.get(revision.pack_id)).display_name == f"{RUN}-built"
        workspace = await client.workspaces.create(
            TEMPLATE, name=RUN, labels=LABELS, packs=[revision.pack_id]
        )
        assert [pack.id for pack in workspace.packs] == [revision.pack_id]
        if CONTROL_URL:
            log("NOT CHECKED: the conformance server cannot run the program of a Pack")
        else:
            result = await workspace.exec(["/opt/kibotos/packs/my-tools/bin/hello"], check=True)
            assert result.stdout == "hello\n"
        await workspace.delete()


async def test_a_pack_from_an_image(shared: Deployment) -> None:
    if PACK_SOURCE is None:
        skip("KIBOTOS_E2E_PACK_SOURCE is not set")
    await ready(shared)
    async with new_client() as client:
        revision = await client.packs.build(
            image=PACK_SOURCE, display_name=RUN, description=DESCRIPTION
        )
        assert (await client.packs.get(revision.pack_id)).display_name == RUN


async def test_step_by_step(shared: Deployment) -> None:
    await ready(shared)
    archive = io.BytesIO()
    with tarfile.open(fileobj=archive, mode="w") as tar:
        content = (
            b"FROM debian:13-slim\n"
            b"RUN --mount=type=secret,id=token cat /run/secrets/token && echo\nRUN false\n"
        )
        info = tarfile.TarInfo("Containerfile")
        info.size = len(content)
        tar.addfile(info, io.BytesIO(content))
    async with new_client() as client:
        builds = client.builds
        build = await builds.create(
            "template",
            {"type": "archive"},
            display_name=f"{RUN}-failing",
            description=DESCRIPTION,
        )
        await builds.upload(build.id, archive.getvalue())
        await builds.start(build.id, secrets={"token": "hunter22"})
        text = "".join([part async for part in builds.follow_logs(build.id)])
        assert "false" in text
        assert "********\n" in text
        assert "hunter22" not in text
        logs = await builds.logs(build.id, offset=1)
        assert (logs.complete, logs.offset) == (True, 1)
        with pytest.raises(UnexpectedStatusError):
            await builds.wait(build.id)
        ended = await builds.wait(build.id, "failed")
        assert ended.failure is not None
        assert ended.failure.code == "build_failed"
        assert build.id in [item.id async for item in builds.iterate(status="failed")]


async def test_cancel(shared: Deployment) -> None:
    await ready(shared)
    async with new_client() as client:
        builds = client.builds
        build = await builds.create(
            "template",
            {"type": "archive"},
            display_name=f"{RUN}-canceled",
            description=DESCRIPTION,
        )
        assert (await builds.cancel(build.id)).status == "canceled"
        assert build.id in [item.id async for item in builds.iterate(kind="template", page_size=1)]
        with pytest.raises(NotFoundError):
            await builds.get("bld_00000000000000000000000000")
