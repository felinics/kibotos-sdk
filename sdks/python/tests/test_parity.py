"""Request and response contracts shared by the synchronous and asynchronous SDKs."""

import json
from contextlib import asynccontextmanager

import httpx
import pytest

from kibotos import (
    APIError,
    AsyncKibotos,
    CapabilityUnavailableError,
    ConflictError,
    EgressShadowsocksInput,
    EgressWireGuardInput,
    Kibotos,
    StorageFullError,
    WorkspacePackSelectorInput,
    WorkspaceTemplateInput,
)
from tests._fixtures import make_template, make_template_revision, make_workspace


@pytest.fixture(params=[Kibotos, AsyncKibotos], ids=["sync", "async"])
def connect(request):
    client_type = request.param

    @asynccontextmanager
    async def open_client(handler):
        client = client_type("test", transport=httpx.MockTransport(handler), max_retries=1)

        async def result(value):
            return await value if client_type is AsyncKibotos else value

        if client_type is AsyncKibotos:
            async with client:
                yield client, result
        else:
            with client:
                yield client, result

    return open_client


@pytest.mark.asyncio
@pytest.mark.parametrize(
    ("status", "code", "flag", "kind"),
    [
        (507, "storage_full", True, StorageFullError),
        (501, "capability_unavailable", True, CapabilityUnavailableError),
        (503, "storage_full", True, StorageFullError),
        (503, "capability_unavailable", True, CapabilityUnavailableError),
        (409, "template_unavailable", True, ConflictError),
        (409, "pack_unavailable", True, ConflictError),
        (409, "resource_exhausted", True, ConflictError),
        (503, "server_error", False, APIError),
        (429, "rate_limited", False, APIError),
    ],
)
async def test_terminal_errors(connect, status, code, flag, kind):
    attempts = 0

    def handle(request):
        nonlocal attempts
        attempts += 1
        return httpx.Response(status, json={"error": {"code": code, "retryable": flag}})

    async with connect(handle) as (client, result):
        with pytest.raises(kind) as error:
            await result(client.workspaces.get("ws"))
    assert error.value.retryable is False
    assert error.value.code == code
    assert attempts == 1


@pytest.mark.asyncio
async def test_template_lifecycle(connect):
    revision = {
        **make_template_revision("r2", template_id="demo", status="disabled"),
        "selection_state": "not_selectable",
        "selection_reason": "disabled",
        "delivery_state": "ready",
        "delivery_reason": None,
        "published_at": "2026-01-01T00:00:00Z",
    }
    template = make_template(
        "demo",
        owner="organization",
        extra={
            "revision": revision,
            "zone": "z",
            "tags": {"stable": "r2"},
        },
    )
    credential = {
        "registry": "registry.example",
        "repository_prefix": "org/",
        "zone": "z",
        "username": "writer",
        "password": "example",
        "expires_at": "2026-01-01T01:00:00Z",
    }
    issue = {"zone": "z", "lifetime_seconds": 60}
    create = {
        "display_name": "Demo",
        "description": "Demo image",
        "zone": "z",
        "tags": ["stable"],
        "repository": "org/demo",
        "digest": "sha256:" + "1" * 64,
    }
    next_revision = {"repository": "org/demo", "digest": "sha256:" + "2" * 64, "user": "runner"}
    bind = {"revision": "r1", "expect_absent": True}
    move = {"revision": "r2", "expected_revision": "r1"}
    tag_path = b"/v1/templates/demo/tags/canary%2Ftest"
    exchanges = [
        ("POST", b"/v1/registry/credentials", issue, 201, credential),
        ("POST", b"/v1/templates", create, 201, template),
        ("POST", b"/v1/templates/demo/revisions", next_revision, 201, revision),
        ("PUT", tag_path, bind, 200, {"tag": "canary/test", "revision": "r1"}),
        ("PUT", tag_path, move, 200, {"tag": "canary/test", "revision": "r2"}),
        ("DELETE", tag_path + b"?expected_revision=r2", None, 204, None),
        ("DELETE", b"/v1/templates/demo/revisions/r2", None, 204, None),
        ("DELETE", b"/v1/templates/demo", None, 204, None),
    ]

    def handle(request):
        method, path, body, status, response = exchanges.pop(0)
        assert (request.method, request.url.raw_path) == (method, path)
        assert (json.loads(request.content) if request.content else None) == body
        assert request.headers["Idempotency-Key"] == f"step-{len(exchanges) + 1}"
        return httpx.Response(status, json=response) if response else httpx.Response(status)

    def key():
        return f"step-{len(exchanges)}"

    async with connect(handle) as (client, result):
        cred = await result(client.registry.create_credential(**issue, idempotency_key=key()))
        assert (
            cred.repository_prefix == "org/"
            and cred.password == "example"
            and cred.expires_at.hour == 1
        )
        tpl = await result(client.templates.create(**create, idempotency_key=key()))
        assert tpl.zone == "z" and tpl.tags["stable"] == tpl.revision.id
        rev = await result(
            client.templates.create_revision(tpl.id, **next_revision, idempotency_key=key())
        )
        assert rev.source is None and rev.status == "disabled" and rev.published_at.year == 2026
        assert (rev.selection_state, rev.delivery_reason) == ("not_selectable", None)
        for cas in [bind, move]:
            tag = await result(
                client.templates.set_tag(tpl.id, "canary/test", **cas, idempotency_key=key())
            )
            assert (tag.revision, tag.tag) == (cas["revision"], "canary/test")
        assert (
            await result(
                client.templates.delete_tag(
                    tpl.id, tag.tag, expected_revision=tag.revision, idempotency_key=key()
                )
            )
            is None
        )
        assert (
            await result(client.templates.delete_revision(tpl.id, rev.id, idempotency_key=key()))
            is None
        )
        assert await result(client.templates.delete(tpl.id, idempotency_key=key())) is None
    assert not exchanges


@pytest.mark.asyncio
async def test_workspace_selections_and_observations(connect):
    observed = "2026-01-01T00:00:00Z"
    workspace = make_workspace(
        extra={
            "last_stop": {"cause": "execution_lost", "durability": None, "message": "host lost"},
            "packs": [
                {"id": "compiler", "tag": "stable", "revision": "r2", "provided_capabilities": []}
            ],
            "storage_observations": [
                {"target": "volume", "volume_id": "vol", "observed_at": observed}
            ],
            "guest_observation": {
                "observed_at": observed,
                "condition": "unresponsive",
                "unresponsive_since": observed,
                "error": "timeout",
                "memory_condition": "saturated",
                "memory_saturated_since": observed,
                "memory_kill_count": 2,
                "latest_memory_kill": {
                    "anon_bytes": 50,
                    "command": "worker",
                    "full_stall_permille": 870,
                    "pid": 9,
                    "process_count": 3,
                    "rss_bytes": 80,
                    "killed_at": observed,
                    "window_ms": 900,
                    "saturated_for_ms": 800,
                },
                "process_limits": {
                    "guest_oom_kills": 1,
                    "managed_oom_kills": 0,
                    "managed_task_limit_hits": 0,
                    "session_task_limit_hits": 1,
                },
                "tmpfs": [{"path": "/tmp", "size_bytes": 100, "used_bytes": 40}],
                "default_account": {
                    "available": False,
                    "name": "user",
                    "unavailable_reason": "no_home",
                },
            },
        }
    )
    packed = ["desktop", {"id": "compiler", "tag": "stable"}, {"id": "node", "revision": "r1"}]
    pages = []

    def handle(request):
        if request.method == "POST":
            assert request.url.path == "/v1/workspaces"
            assert json.loads(request.content) == {
                "template": {"id": "demo", "tag": "stable"},
                "packs": packed,
            }
        elif request.method == "PUT":
            assert request.url.path == "/v1/workspaces/ws/packs"
            assert json.loads(request.content) == {"packs": packed}
        else:
            assert request.url.path == "/v1/workspaces"
            assert request.url.params["guest_condition"] == "unresponsive"
            pages.append(request.url.params.get("page_token"))
            return httpx.Response(
                200,
                json={"data": [workspace], "next_page_token": "p2" if len(pages) == 1 else None},
            )
        return httpx.Response(200, json=workspace)

    async with connect(handle) as (client, result):
        packs = ["desktop", WorkspacePackSelectorInput(id="compiler", tag="stable"), packed[2]]
        ws = await result(
            client.workspaces.create(
                template=WorkspaceTemplateInput(id="demo", tag="stable"), packs=packs
            )
        )
        assert ws.packs[0].tag == "stable"
        await result(client.workspaces.set_packs("ws", packs=packs))
        items = client.workspaces.iter(guest_condition="unresponsive")
        workspaces = [w async for w in items] if isinstance(client, AsyncKibotos) else list(items)
    assert pages == [None, "p2"]
    for ws in workspaces:
        assert ws.last_stop.durability is None and ws.last_stop.cause == "execution_lost"
        assert ws.storage_observations[0].volume_id == "vol"
        g = ws.guest_observation
        assert (
            g.latest_memory_kill.window_ms == 900 and g.latest_memory_kill.saturated_for_ms == 800
        )
        assert g.process_limits.guest_oom_kills == 1 and g.tmpfs[0].used_bytes == 40
        assert (
            g.default_account.unavailable_reason == "no_home" and g.unresponsive_since.year == 2026
        )


@pytest.mark.asyncio
@pytest.mark.parametrize("protocol", ["wireguard", "shadowsocks"])
async def test_egress_protocols(connect, protocol):
    icmp = protocol == "wireguard"
    if icmp:
        cfg = EgressWireGuardInput(
            endpoint="vpn:51820",
            peer_public_key="peer",
            private_key="secret",
            preshared_key="shared",
            addresses=["10.0.0.1"],
            mtu=1320,
        )
        public = {
            "endpoint": "vpn:51820",
            "peer_public_key": "peer",
            "public_key": "derived",
            "addresses": ["10.0.0.1"],
            "mtu": 1320,
        }
    else:
        public = {"address": "proxy:1234", "method": "2022-blake3-aes-256-gcm"}
        cfg = EgressShadowsocksInput(**public, password="secret")
    flags = {"protocol": protocol, "udp_enabled": True, "icmp_enabled": icmp}
    config = {protocol: cfg, **flags}
    methods = []

    def handle(request):
        methods.append(request.method)
        assert request.url.path == (
            "/v1/egresses" if request.method == "POST" else "/v1/egresses/e"
        )
        if request.method != "GET":
            expected = {protocol: cfg.model_dump(exclude_unset=True), **flags}
            if request.method == "PUT":
                expected["drain_seconds"] = 0
            assert json.loads(request.content) == expected
        return httpx.Response(
            201 if request.method == "POST" else 200,
            json={
                "id": "e",
                "zone": "z",
                "created_at": "2026-01-01T00:00:00Z",
                "updated_at": "2026-01-01T00:00:00Z",
                "revision": 2,
                protocol: public,
                **flags,
            },
        )

    async with connect(handle) as (client, result):
        created = await result(client.egresses.create(**config))
        fetched = await result(client.egresses.get(created.id))
        updated = await result(client.egresses.replace(fetched.id, **config, drain_seconds=0))
    assert methods == ["POST", "GET", "PUT"]
    for egress in (created, fetched, updated):
        assert egress.icmp_enabled == icmp and egress.socks5 is None
        assert getattr(egress, protocol).model_dump() == public
