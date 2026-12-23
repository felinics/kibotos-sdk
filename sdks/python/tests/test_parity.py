"""Request and response contracts shared by the synchronous and asynchronous SDKs."""

import json
import unittest
from contextlib import contextmanager
from uuid import UUID

import httpx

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


class TruncatedStream(httpx.SyncByteStream, httpx.AsyncByteStream):
    def __iter__(self):
        yield b'{"error":'
        raise httpx.ReadError("truncated body")

    async def __aiter__(self):
        for chunk in self:
            yield chunk


@contextmanager
def terminal_response(test, status, code, flag, kind, *, truncated=False):
    attempts = []

    def handle(request):
        headers = {"Request-Id": "req_test"}
        if truncated:
            response = httpx.Response(status, headers=headers, stream=TruncatedStream())
        else:
            response = httpx.Response(
                status, headers=headers, json={"error": {"code": code, "retryable": flag}}
            )
        attempts.append(response)
        return response

    with test.assertRaises(kind) as error:
        yield httpx.MockTransport(handle)
    test.assertEqual(len(attempts), 1)
    test.assertTrue(attempts[0].is_closed)
    test.assertEqual(error.exception.status, status)
    test.assertEqual(error.exception.request_id, "req_test")
    test.assertIs(error.exception.retryable, False)
    if not truncated:
        test.assertEqual(error.exception.code, code)


@contextmanager
def tag_retry(test, key):
    keys = []

    def handle(request):
        test.assertEqual(json.loads(request.content), {"revision": "r1", "expect_absent": True})
        keys.append(request.headers["Idempotency-Key"])
        if len(keys) == 1:
            return httpx.Response(503, headers={"Retry-After": "0"})
        return httpx.Response(200, json={"tag": "stable", "revision": "r1"})

    yield httpx.MockTransport(handle)
    test.assertEqual(len(keys), 2)
    test.assertEqual(keys[0], keys[1])
    if key is None:
        test.assertEqual(UUID(keys[0]).version, 4)
    else:
        test.assertEqual(keys[0], key)


ISSUE = {"repository": "demo", "zone": "z", "lifetime_seconds": 60}
CREATE = {
    "display_name": "Demo",
    "description": "Demo image",
    "zone": "z",
    "tags": ["stable"],
    "repository": "org/demo",
    "digest": "sha256:" + "1" * 64,
}
NEXT_REVISION = {"repository": "org/demo", "digest": "sha256:" + "2" * 64, "user": "runner"}
BIND = {"revision": "r1", "expect_absent": True}
MOVE = {"revision": "r2", "expected_revision": "r1"}


@contextmanager
def template_exchanges():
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
        "repository": "demo",
        "repository_prefix": "org/",
        "zone": "z",
        "username": "writer",
        "password": "example",
        "expires_at": "2026-01-01T01:00:00Z",
    }
    tag_path = b"/v1/templates/demo/tags/canary%2Ftest"
    exchanges = [
        ("POST", b"/v1/registry/credentials", ISSUE, 201, credential),
        ("POST", b"/v1/templates", CREATE, 201, template),
        ("POST", b"/v1/templates/demo/revisions", NEXT_REVISION, 201, revision),
        ("PUT", tag_path, BIND, 200, {"tag": "canary/test", "revision": "r1"}),
        ("PUT", tag_path, MOVE, 200, {"tag": "canary/test", "revision": "r2"}),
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

    yield httpx.MockTransport(handle), key
    assert not exchanges


@contextmanager
def workspace_exchanges():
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

    packs = ["desktop", WorkspacePackSelectorInput(id="compiler", tag="stable"), packed[2]]
    yield httpx.MockTransport(handle), packs
    assert pages == [None, "p2"]


def check_observations(workspaces):
    assert len(workspaces) == 2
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


@contextmanager
def egress_exchanges(protocol):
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

    yield httpx.MockTransport(handle), config, public
    assert methods == ["POST", "GET", "PUT"]


class TestSyncParity(unittest.TestCase):
    def check_terminal(self, status, code, flag, kind, *, truncated=False):
        with (
            terminal_response(self, status, code, flag, kind, truncated=truncated) as transport,
            Kibotos("test", transport=transport, max_retries=1) as client,
        ):
            client.workspaces.get("ws")

    def test_storage_full_507(self):
        self.check_terminal(507, "storage_full", True, StorageFullError)

    def test_capability_unavailable_501(self):
        self.check_terminal(501, "capability_unavailable", True, CapabilityUnavailableError)

    def test_storage_full_503(self):
        self.check_terminal(503, "storage_full", True, StorageFullError)

    def test_capability_unavailable_503(self):
        self.check_terminal(503, "capability_unavailable", True, CapabilityUnavailableError)

    def test_template_unavailable_409(self):
        self.check_terminal(409, "template_unavailable", True, ConflictError)

    def test_pack_unavailable_409(self):
        self.check_terminal(409, "pack_unavailable", True, ConflictError)

    def test_resource_exhausted_409(self):
        self.check_terminal(409, "resource_exhausted", True, ConflictError)

    def test_server_error_503(self):
        self.check_terminal(503, "server_error", False, APIError)

    def test_rate_limited_429(self):
        self.check_terminal(429, "rate_limited", False, APIError)

    def test_truncated_507(self):
        self.check_terminal(507, None, None, StorageFullError, truncated=True)

    def test_truncated_501(self):
        self.check_terminal(501, None, None, CapabilityUnavailableError, truncated=True)

    def check_tag_retry(self, key):
        with (
            tag_retry(self, key) as transport,
            Kibotos("test", transport=transport, max_retries=1) as client,
        ):
            tag = client.templates.set_tag(
                "demo", "stable", revision="r1", expect_absent=True, idempotency_key=key
            )
            self.assertEqual(tag.revision, "r1")

    def test_set_tag_reuses_generated_key(self):
        self.check_tag_retry(None)

    def test_set_tag_preserves_explicit_key(self):
        self.check_tag_retry("caller-key")

    def test_template_lifecycle(self):
        with (
            template_exchanges() as (transport, key),
            Kibotos("test", transport=transport) as client,
        ):
            cred = client.registry.create_credential(**ISSUE, idempotency_key=key())
            self.assertEqual(cred.repository_prefix, "org/")
            self.assertEqual(cred.password, "example")
            self.assertEqual(cred.expires_at.hour, 1)
            tpl = client.templates.create(**CREATE, idempotency_key=key())
            self.assertEqual(tpl.zone, "z")
            self.assertEqual(tpl.tags["stable"], tpl.revision.id)
            rev = client.templates.create_revision(tpl.id, **NEXT_REVISION, idempotency_key=key())
            self.assertIsNone(rev.source)
            self.assertEqual(rev.status, "disabled")
            self.assertEqual(rev.published_at.year, 2026)
            self.assertEqual((rev.selection_state, rev.delivery_reason), ("not_selectable", None))
            for cas in (BIND, MOVE):
                tag = client.templates.set_tag(tpl.id, "canary/test", **cas, idempotency_key=key())
                self.assertEqual((tag.revision, tag.tag), (cas["revision"], "canary/test"))
            self.assertIsNone(
                client.templates.delete_tag(
                    tpl.id, tag.tag, expected_revision=tag.revision, idempotency_key=key()
                )
            )
            self.assertIsNone(
                client.templates.delete_revision(tpl.id, rev.id, idempotency_key=key())
            )
            self.assertIsNone(client.templates.delete(tpl.id, idempotency_key=key()))

    def test_workspace_selections_and_observations(self):
        with (
            workspace_exchanges() as (transport, packs),
            Kibotos("test", transport=transport) as client,
        ):
            ws = client.workspaces.create(
                template=WorkspaceTemplateInput(id="demo", tag="stable"), packs=packs
            )
            self.assertEqual(ws.packs[0].tag, "stable")
            client.workspaces.set_packs("ws", packs=packs)
            items = client.workspaces.iter(guest_condition="unresponsive")
            check_observations(list(items))

    def check_egress(self, protocol):
        with (
            egress_exchanges(protocol) as (transport, config, public),
            Kibotos("test", transport=transport) as client,
        ):
            created = client.egresses.create(**config)
            fetched = client.egresses.get(created.id)
            updated = client.egresses.replace(fetched.id, **config, drain_seconds=0)
            for egress in (created, fetched, updated):
                self.assertEqual(egress.icmp_enabled, protocol == "wireguard")
                self.assertIsNone(egress.socks5)
                self.assertEqual(getattr(egress, protocol).model_dump(), public)

    def test_wireguard_egress(self):
        self.check_egress("wireguard")

    def test_shadowsocks_egress(self):
        self.check_egress("shadowsocks")


class TestAsyncParity(unittest.IsolatedAsyncioTestCase):
    async def check_terminal(self, status, code, flag, kind, *, truncated=False):
        with terminal_response(self, status, code, flag, kind, truncated=truncated) as transport:
            async with AsyncKibotos("test", transport=transport, max_retries=1) as client:
                await client.workspaces.get("ws")

    async def test_storage_full_507(self):
        await self.check_terminal(507, "storage_full", True, StorageFullError)

    async def test_capability_unavailable_501(self):
        await self.check_terminal(501, "capability_unavailable", True, CapabilityUnavailableError)

    async def test_storage_full_503(self):
        await self.check_terminal(503, "storage_full", True, StorageFullError)

    async def test_capability_unavailable_503(self):
        await self.check_terminal(503, "capability_unavailable", True, CapabilityUnavailableError)

    async def test_template_unavailable_409(self):
        await self.check_terminal(409, "template_unavailable", True, ConflictError)

    async def test_pack_unavailable_409(self):
        await self.check_terminal(409, "pack_unavailable", True, ConflictError)

    async def test_resource_exhausted_409(self):
        await self.check_terminal(409, "resource_exhausted", True, ConflictError)

    async def test_server_error_503(self):
        await self.check_terminal(503, "server_error", False, APIError)

    async def test_rate_limited_429(self):
        await self.check_terminal(429, "rate_limited", False, APIError)

    async def test_truncated_507(self):
        await self.check_terminal(507, None, None, StorageFullError, truncated=True)

    async def test_truncated_501(self):
        await self.check_terminal(501, None, None, CapabilityUnavailableError, truncated=True)

    async def check_tag_retry(self, key):
        with tag_retry(self, key) as transport:
            async with AsyncKibotos("test", transport=transport, max_retries=1) as client:
                tag = await client.templates.set_tag(
                    "demo", "stable", revision="r1", expect_absent=True, idempotency_key=key
                )
                self.assertEqual(tag.revision, "r1")

    async def test_set_tag_reuses_generated_key(self):
        await self.check_tag_retry(None)

    async def test_set_tag_preserves_explicit_key(self):
        await self.check_tag_retry("caller-key")

    async def test_template_lifecycle(self):
        with template_exchanges() as (transport, key):
            async with AsyncKibotos("test", transport=transport) as client:
                cred = await client.registry.create_credential(**ISSUE, idempotency_key=key())
                self.assertEqual(cred.repository_prefix, "org/")
                self.assertEqual(cred.password, "example")
                self.assertEqual(cred.expires_at.hour, 1)
                tpl = await client.templates.create(**CREATE, idempotency_key=key())
                self.assertEqual(tpl.zone, "z")
                self.assertEqual(tpl.tags["stable"], tpl.revision.id)
                rev = await client.templates.create_revision(
                    tpl.id, **NEXT_REVISION, idempotency_key=key()
                )
                self.assertIsNone(rev.source)
                self.assertEqual(rev.status, "disabled")
                self.assertEqual(rev.published_at.year, 2026)
                self.assertEqual(
                    (rev.selection_state, rev.delivery_reason), ("not_selectable", None)
                )
                for cas in (BIND, MOVE):
                    tag = await client.templates.set_tag(
                        tpl.id, "canary/test", **cas, idempotency_key=key()
                    )
                    self.assertEqual((tag.revision, tag.tag), (cas["revision"], "canary/test"))
                self.assertIsNone(
                    await client.templates.delete_tag(
                        tpl.id, tag.tag, expected_revision=tag.revision, idempotency_key=key()
                    )
                )
                self.assertIsNone(
                    await client.templates.delete_revision(tpl.id, rev.id, idempotency_key=key())
                )
                self.assertIsNone(await client.templates.delete(tpl.id, idempotency_key=key()))

    async def test_workspace_selections_and_observations(self):
        with workspace_exchanges() as (transport, packs):
            async with AsyncKibotos("test", transport=transport) as client:
                ws = await client.workspaces.create(
                    template=WorkspaceTemplateInput(id="demo", tag="stable"), packs=packs
                )
                self.assertEqual(ws.packs[0].tag, "stable")
                await client.workspaces.set_packs("ws", packs=packs)
                items = client.workspaces.iter(guest_condition="unresponsive")
                check_observations([ws async for ws in items])

    async def check_egress(self, protocol):
        with egress_exchanges(protocol) as (transport, config, public):
            async with AsyncKibotos("test", transport=transport) as client:
                created = await client.egresses.create(**config)
                fetched = await client.egresses.get(created.id)
                updated = await client.egresses.replace(fetched.id, **config, drain_seconds=0)
            for egress in (created, fetched, updated):
                self.assertEqual(egress.icmp_enabled, protocol == "wireguard")
                self.assertIsNone(egress.socks5)
                self.assertEqual(getattr(egress, protocol).model_dump(), public)

    async def test_wireguard_egress(self):
        await self.check_egress("wireguard")

    async def test_shadowsocks_egress(self):
        await self.check_egress("shadowsocks")
