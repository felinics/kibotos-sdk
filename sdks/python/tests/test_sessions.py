"""Workspace sessions, directories and organization Packs."""

import json
import unittest
import uuid

import httpx

from kibotos import AsyncKibotos, Kibotos, ServiceTarget

from tests._fixtures import make_workspace

TCP = {"tcp_family": "ipv4", "tcp_port": 5432}
UNIX = {"unix_path": "/run/app.sock"}
IMAGE = {"repository": "org/tools", "digest": "sha256:" + "1" * 64}
PACK = {**IMAGE, "display_name": "Tools", "description": "Build tools", "tags": ["stable"]}
MOVE = {"revision": "r1", "expected_revision": "r0"}
SESSION = {
    "id": "ses_1",
    "workspace_id": "wks_1",
    "endpoint": "https://ws.example",
    "credential": "short-lived",
    "generation": 3,
    "scopes": ["files:read"],
    "expires_at": "2026-01-01T00:05:00Z",
    "max_request_body_bytes": 0,
}
WORKSPACE = {
    **make_workspace("wks_1"),
    "directories": ["/data"],
    "directories_revision": 2,
    "directory_observations": [
        {"path": "/old", "mounted": False, "retains_data": True, "unmounted_reason": "removed"}
    ],
}
REVISION = {
    "id": "r1",
    "pack_id": "pck/1",
    "architecture": "x86_64",
    "guest_requirements": [],
    "provided_capabilities": [],
    "published_at": "2026-01-01T00:00:00Z",
    "version": "1",
    "zones": ["z"],
}
SESSIONS = b"/v1/workspaces/wks_1/sessions"
ROOT = b"/v1/packs/pck%2F1"
RENEWAL = {"expected_generation": 3, "service_targets": [TCP, UNIX]}
CREATE = {"template": {"id": "base"}, "directories": ["/data"]}
CLEAR = {"directories": [], "expected_directories_revision": 2}
EXCHANGES = [
    ("POST", SESSIONS, {}, SESSION),
    ("POST", SESSIONS, RENEWAL, SESSION),
    ("POST", b"/v1/workspaces", CREATE, WORKSPACE),
    ("PUT", b"/v1/workspaces/wks_1/directories", CLEAR, WORKSPACE),
    ("POST", b"/v1/packs", PACK, REVISION),
    ("POST", ROOT + b"/revisions", IMAGE, REVISION),
    ("PUT", ROOT + b"/tags/beta%2F1", MOVE, {"tag": "beta/1", "revision": "r1"}),
    ("DELETE", ROOT + b"/tags/beta%2F1?expected_revision=r1", None, None),
    ("DELETE", ROOT + b"/revisions/r1", None, None),
    ("DELETE", ROOT, None, None),
]


def mock(test):
    pending = list(EXCHANGES)

    def handle(request):
        method, path, body, response = pending.pop(0)
        test.assertEqual((request.method, request.url.raw_path), (method, path))
        test.assertEqual(json.loads(request.content) if request.content else None, body)
        test.assertEqual(uuid.UUID(request.headers["Idempotency-Key"]).version, 4)
        return httpx.Response(204) if response is None else httpx.Response(200, json=response)

    test.addCleanup(lambda: test.assertEqual(pending, []))
    return httpx.MockTransport(handle)


class TestSessions(unittest.TestCase):
    def test_sessions_directories_and_packs(self):
        with Kibotos("test", transport=mock(self)) as client:
            ws = client.workspaces
            first = ws.create_session("wks_1")
            self.assertEqual((first.generation, first.scopes), (3, ["files:read"]))
            self.assertNotIn("short-lived", repr(first))
            ws.create_session(
                "wks_1", expected_generation=first.generation, service_targets=[ServiceTarget(**TCP), UNIX]
            )
            created = ws.create(template="base", directories=["/data"])
            self.assertEqual(created.directory_observations[0].unmounted_reason, "removed")
            ws.set_directories(
                "wks_1", directories=[], expected_directories_revision=created.directories_revision
            )
            packs = client.packs
            published = packs.create(**PACK)
            self.assertEqual(published.pack_id, "pck/1")
            packs.create_revision("pck/1", **IMAGE)
            tag = packs.set_tag("pck/1", "beta/1", **MOVE)
            self.assertEqual((tag.tag, tag.revision), ("beta/1", "r1"))
            packs.delete_tag("pck/1", "beta/1", expected_revision="r1")
            packs.delete_revision("pck/1", "r1")
            packs.delete("pck/1")


class TestAsyncSessions(unittest.IsolatedAsyncioTestCase):
    async def test_sessions_directories_and_packs(self):
        async with AsyncKibotos("test", transport=mock(self)) as client:
            ws = client.workspaces
            first = await ws.create_session("wks_1")
            self.assertEqual((first.generation, first.scopes), (3, ["files:read"]))
            self.assertNotIn("short-lived", repr(first))
            await ws.create_session(
                "wks_1", expected_generation=first.generation, service_targets=[ServiceTarget(**TCP), UNIX]
            )
            created = await ws.create(template="base", directories=["/data"])
            self.assertEqual(created.directory_observations[0].unmounted_reason, "removed")
            await ws.set_directories(
                "wks_1", directories=[], expected_directories_revision=created.directories_revision
            )
            packs = client.packs
            published = await packs.create(**PACK)
            self.assertEqual(published.pack_id, "pck/1")
            await packs.create_revision("pck/1", **IMAGE)
            tag = await packs.set_tag("pck/1", "beta/1", **MOVE)
            self.assertEqual((tag.tag, tag.revision), ("beta/1", "r1"))
            await packs.delete_tag("pck/1", "beta/1", expected_revision="r1")
            await packs.delete_revision("pck/1", "r1")
            await packs.delete("pck/1")
