from __future__ import annotations

import pytest

from kibotos import (
    AsyncWorkspace,
    ConflictError,
    KibotosError,
    NotFoundError,
    UnexpectedStatusError,
)

from ..deployment import LABELS, RUN, TEMPLATE, Deployment, skip
from .tools import new_client


async def test_the_life_of_a_workspace(shared: Deployment) -> None:
    async with new_client() as client:
        volume = await client.volumes.create(1, name=RUN, labels=LABELS)
        await client.volumes.wait(volume.id, timeout=120)
        workspace = await client.workspaces.create(
            template={"id": TEMPLATE},
            name=RUN,
            resources={"vcpus": 1, "memory_mib": 1024},
            timeout={"seconds": 1800, "action": "stop"},
            network={"mode": "public_internet"},
            volumes=[{"id": volume.id, "mount_path": "/data"}],
            labels={**LABELS, "color": "red"},
        )
        assert isinstance(workspace, AsyncWorkspace)
        assert (workspace.status, workspace.name) == ("available", RUN)
        assert workspace.template.id == TEMPLATE
        assert workspace.resources.vcpus == 1
        assert workspace.timeout is not None
        assert workspace.timeout.action == "stop"
        assert [(v.id, v.mount_path) for v in workspace.volumes] == [(volume.id, "/data")]

        # Data
        await workspace.update(name=f"{RUN}-new", labels={"color": None, "size": "s"})
        assert workspace.name == f"{RUN}-new"
        assert workspace.labels == {**LABELS, "size": "s"}
        await workspace.set_timeout(0)
        assert workspace.timeout is None
        await workspace.set_timeout(900, "delete")
        assert workspace.timeout is not None
        assert workspace.timeout.action == "delete"
        await workspace.set_network(
            "public_internet", allow=["203.0.113.0/24"], deny=["198.51.100.0/24"]
        )
        await workspace.wait("available")
        await workspace.refresh()
        assert workspace.network.mode == "public_internet"
        assert workspace.network.allow == ["203.0.113.0/24"]

        # Files survive a stop, processes and sessions do not.
        await workspace.files.write("/data/kept", "x", user="root")
        process = await workspace.spawn(["sleep", "600"])
        await workspace.stop()
        assert workspace.status == "stopped"
        with pytest.raises(KibotosError):
            await process.wait()
        with pytest.raises(ConflictError):
            await workspace.exec(["true"])

        # What can only change while it is stopped
        await workspace.update(resources={"vcpus": 2})
        await workspace.set_directories(["/var/lib/example"])
        assert workspace.directories == ["/var/lib/example"]
        await workspace.set_packs([])
        assert workspace.packs == []
        await workspace.set_volumes([])
        assert workspace.volumes == []
        other = await client.volumes.create(1, name=RUN, labels=LABELS)
        await client.volumes.wait(other.id, timeout=120)
        await workspace.attach_volume(volume.id, mount_path="/other")
        await workspace.attach_volume(other.id, mount_path="/more")
        await workspace.attach_volume(volume.id, mount_path="/data", delete_with_workspace=True)
        assert {(v.id, v.mount_path, v.delete_with_workspace) for v in workspace.volumes} == {
            (volume.id, "/data", True),
            (other.id, "/more", False),
        }
        await workspace.detach_volume(other.id)
        assert [v.id for v in workspace.volumes] == [volume.id]
        with pytest.raises(NotFoundError, match="is not attached"):
            await workspace.detach_volume(other.id)
        await client.volumes.delete(other.id)

        await workspace.start(timeout={"seconds": 1800, "action": "delete"})
        assert workspace.status == "available"
        assert workspace.resources.vcpus == 2
        assert await workspace.files.read("/data/kept", user="root") == b"x"

        await workspace.delete()
        assert workspace.status == "deleting"
        with pytest.raises((NotFoundError, UnexpectedStatusError)):
            await workspace.wait("available", timeout=60)


async def test_finding_workspaces(shared: Deployment) -> None:
    async with new_client() as client:
        first = await client.workspaces.create(TEMPLATE, name=RUN, labels=LABELS, wait=False)
        assert first.id
        found = await client.workspaces.get(shared.workspace.id)
        assert (found.id, found.name) == (shared.workspace.id, RUN)
        reference = client.workspaces.ref(found.id)
        await reference.refresh()
        assert reference.to_dict()["id"] == found.id
        page = await client.workspaces.list(labels=LABELS, limit=1)
        assert len(page) == 1
        ids = [item.id async for item in client.workspaces.iterate(labels=LABELS, page_size=1)]
        assert {first.id, found.id} <= set(ids)
        assert len(ids) == len(set(ids))
        available = client.workspaces.iterate(labels=LABELS, status="available", zone=found.zone)
        assert found.id in [item.id async for item in available]
        await first.wait("available", timeout=300)
        await first.delete()
        with pytest.raises(NotFoundError):
            await client.workspaces.get("wks_00000000000000000000000000")


async def test_a_template_that_does_not_exist(shared: Deployment) -> None:
    async with new_client() as client:
        with pytest.raises(KibotosError):
            await client.workspaces.create(f"{RUN}-none", labels=LABELS)


async def test_metrics(shared: Deployment) -> None:
    async with new_client() as client:
        metrics = await client.workspaces.ref(shared.workspace.id).metrics()
        assert metrics.step_seconds > 0


async def test_exposures(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        try:
            exposure = await workspace.expose(8080, ttl_seconds=600)
        except KibotosError as error:
            if error.code != "capability_unavailable":  # type: ignore[attr-defined]
                raise
            names = ["create", "get", "list", "iterate", "revoke"]
            skip(
                "the deployment has no exposures",
                "Workspace.expose",
                "Workspace.exposures",
                *[f"Exposures.{name}" for name in names],
            )
        assert exposure.url.startswith("https://")
        assert (await client.exposures.get(workspace.id, exposure.id)).port == 8080
        other = await client.exposures.create(workspace.id, 8081, ttl_seconds=600)
        active = [item.id for item in await workspace.exposures()]
        assert {exposure.id, other.id} <= set(active)
        assert (await client.exposures.revoke(workspace.id, exposure.id)).status == "revoked"
        await client.exposures.revoke(workspace.id, other.id)
        assert exposure.id not in [item.id for item in await workspace.exposures()]
        page = await client.exposures.list(workspace.id, include_revoked=True, limit=1)
        assert len(page) == 1
        everything = client.exposures.iterate(workspace.id, include_revoked=True, page_size=1)
        assert {exposure.id, other.id} <= {item.id async for item in everything}


async def test_two_zones(shared: Deployment) -> None:
    async with new_client() as client:
        home = shared.workspace.zone
        others = [
            zone.id
            async for zone in client.zones.iterate()
            if zone.id != home and zone.status == "available"
        ]
        if not others:
            skip("the deployment has a single zone")
        workspace = await client.workspaces.create(TEMPLATE, zone=others[0], labels=LABELS)
        assert workspace.zone == others[0]
        assert (await workspace.exec(["echo", "far"])).stdout == "far\n"
        zones = {item.zone async for item in client.workspaces.iterate(labels=LABELS)}
        assert {home, others[0]} <= zones
        await workspace.delete()
