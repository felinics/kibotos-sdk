from __future__ import annotations

import pytest

from kibotos import KibotosError, NotFoundError

from ..deployment import (
    DESCRIPTION,
    LABELS,
    PACK_IMAGE,
    RUN,
    TEMPLATE,
    TEMPLATE_IMAGE,
    Deployment,
    skip,
)
from .tools import new_client


async def test_volumes(shared: Deployment) -> None:
    async with new_client() as client:
        volumes = client.volumes
        volume = await volumes.create(1, name=RUN, labels=LABELS)
        volume = await volumes.wait(volume.id, timeout=120)
        assert (volume.status, volume.size_gib, volume.name) == ("available", 1, RUN)
        changed = await volumes.update(volume.id, name=None, labels={"size": "s"})
        assert changed.name is None
        assert changed.labels == {**LABELS, "size": "s"}
        await volumes.resize(volume.id, 2)
        assert (await volumes.wait(volume.id, timeout=120)).size_gib == 2
        assert (await volumes.get(volume.id)).id == volume.id
        page = await volumes.list(labels=LABELS, attached=False, limit=1)
        assert len(page) == 1
        ids = [item.id async for item in volumes.iterate(labels=LABELS, page_size=1)]
        assert volume.id in ids
        await volumes.delete(volume.id)


async def test_egresses_and_resolvers(shared: Deployment) -> None:
    async with new_client() as client:
        egresses, resolvers = client.egresses, client.resolvers
        server = {"address": "proxy.example.com:1080"}
        egress = await egresses.create(socks5=server, name=RUN, labels=LABELS)
        assert (egress.protocol, egress.socks5 and egress.socks5.address) == (
            "socks5",
            "proxy.example.com:1080",
        )
        await egresses.update(egress.id, name=f"{RUN}-new")
        replaced = await egresses.replace(egress.id, socks5={"address": "proxy.example.com:1081"})
        assert replaced.socks5 is not None
        assert replaced.socks5.address.endswith(":1081")
        assert (await egresses.get(egress.id)).name == f"{RUN}-new"
        assert len(await egresses.list(labels=LABELS)) >= 1
        assert egress.id in [item.id async for item in egresses.iterate(labels=LABELS)]

        # The platform refuses addresses of reserved ranges, and accepts names that do not exist.
        server = {"address": "dns.example.com"}
        resolver = await resolvers.create(tls=server, name=RUN, labels=LABELS)
        assert resolver.protocol == "tls"
        await resolvers.update(resolver.id, labels={"size": "s"})
        await resolvers.replace(resolver.id, https={"url": "https://dns.example.com/dns-query"})
        found = await resolvers.get(resolver.id)
        assert (found.protocol, found.labels["size"]) == ("https", "s")
        assert len(await resolvers.list(labels=LABELS)) >= 1
        assert resolver.id in [item.id async for item in resolvers.iterate(labels=LABELS)]

        workspace = await client.workspaces.create(TEMPLATE, labels=LABELS)
        await workspace.set_network(
            "public_internet",
            egresses=[{"egress_id": egress.id, "destinations": ["203.0.113.0/24"]}],
            resolvers=[
                {
                    "resolver_id": resolver.id,
                    "path": {"type": "direct"},
                }
            ],
        )
        await workspace.refresh()
        assert [rule.egress_id for rule in workspace.network.egresses] == [egress.id]
        assert [rule.resolver_id for rule in workspace.network.resolvers] == [resolver.id]
        with pytest.raises(KibotosError):
            await egresses.delete(egress.id)
        await workspace.set_network("public_internet")
        await egresses.delete(egress.id)
        await resolvers.delete(resolver.id)
        await workspace.delete()
        with pytest.raises(NotFoundError):
            await egresses.get(egress.id)


async def test_the_catalog(shared: Deployment) -> None:
    async with new_client() as client:
        templates, packs = client.templates, client.packs
        assert len(await client.zones.list(limit=1)) == 1
        zones = [zone async for zone in client.zones.iterate(page_size=1)]
        assert any(zone.default for zone in zones)

        template = await templates.get(TEMPLATE)
        assert template.id == TEMPLATE
        assert len(await templates.list(limit=1)) == 1
        assert TEMPLATE in [item.id async for item in templates.iterate(owner="platform")]
        revisions = await templates.list_revisions(TEMPLATE, limit=1)
        every = [item.id async for item in templates.iterate_revisions(TEMPLATE, page_size=1)]
        assert revisions.data[0].id == every[0]
        assert (await templates.get_revision(TEMPLATE, every[0])).template_id == TEMPLATE

        found = [pack async for pack in packs.iterate(page_size=1)]
        assert len(await packs.list(limit=1)) == min(1, len(found))
        if not found:
            skip("the deployment has no Packs", "Packs.get", "Packs.get_revision")
        pack = await packs.get(found[0].id)
        assert pack.id == found[0].id
        if pack.default_revision is not None:
            revision = await packs.get_revision(pack.id, pack.default_revision)
            assert revision.pack_id == pack.id


REGISTERING = ["create", "create_revision", "delete_revision", "delete", "set_tag", "delete_tag"]


async def test_registering_a_template(shared: Deployment) -> None:
    if TEMPLATE_IMAGE is None:
        methods = [f"Templates.{name}" for name in REGISTERING]
        skip("KIBOTOS_E2E_TEMPLATE_IMAGE is not set", *methods)
    repository, _, digest = TEMPLATE_IMAGE.partition("@")
    async with new_client() as client:
        templates = client.templates
        template = await templates.create(
            display_name=RUN,
            description=DESCRIPTION,
            repository=repository,
            digest=digest,
            tags=["first"],
        )
        first = template.revision.id
        assert {"first": first}.items() <= template.tags.items()
        second = await templates.create_revision(template.id, repository=repository, digest=digest)
        tag = await templates.set_tag(template.id, "beta", revision=first, expect_absent=True)
        assert tag.revision == first
        await templates.set_tag(template.id, "beta", revision=second.id, expected_revision=first)
        tags = (await templates.get(template.id)).tags
        assert tags["beta"] == second.id
        for name, revision in tags.items():
            await templates.delete_tag(template.id, name, expected_revision=revision)
        for revision in {first, second.id}:
            await templates.delete_revision(template.id, revision)
        await templates.delete(template.id)
        with pytest.raises(NotFoundError):
            await templates.get(template.id)


async def test_registering_a_pack(shared: Deployment) -> None:
    if PACK_IMAGE is None:
        skip("KIBOTOS_E2E_PACK_IMAGE is not set", *[f"Packs.{name}" for name in REGISTERING])
    repository, _, digest = PACK_IMAGE.partition("@")
    async with new_client() as client:
        packs = client.packs
        pack = await packs.create(
            display_name=RUN, description=DESCRIPTION, repository=repository, digest=digest
        )
        more = await packs.create_revision(pack.pack_id, repository=repository, digest=digest)
        await packs.set_tag(pack.pack_id, "beta", revision=pack.id, expect_absent=True)
        for name, revision in (await packs.get(pack.pack_id)).tags.items():
            await packs.delete_tag(pack.pack_id, name, expected_revision=revision)
        for revision in {pack.id, more.id}:
            await packs.delete_revision(pack.pack_id, revision)
        await packs.delete(pack.pack_id)


async def test_the_registry(shared: Deployment) -> None:
    async with new_client() as client:
        try:
            credential = await client.registry.create_credential(RUN, lifetime_seconds=60)
        except KibotosError as error:
            if getattr(error, "status", 0) not in (404, 501):
                raise
            skip("the deployment has no registry", "Registry.create_credential")
        assert credential.registry
        assert credential.username
        assert credential.password not in repr(client.registry)
        assert credential.repository == RUN
