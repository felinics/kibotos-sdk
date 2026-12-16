"""Comprehensive synchronous tests for all Kibotos v1 resources."""

from __future__ import annotations

import json
import unittest
from unittest.mock import patch

import httpx

from kibotos import (
    APIConnectionError,
    Kibotos,
    UnexpectedStatusError,
    WaitTimeoutError,
    WorkspaceNetwork,
    WorkspaceResources,
    WorkspaceTemplateRef,
    WorkspaceTimeoutSpec,
    WorkspaceVolume,
)
from tests._fixtures import (
    FakeClock,
    make_error,
    make_exposure,
    make_template,
    make_template_revision,
    make_volume,
    make_workspace,
    make_zone,
)


class TestSyncResources(unittest.TestCase):
    def test_zones_list_and_iterate(self) -> None:
        calls: list[httpx.Request] = []

        def handler(request: httpx.Request) -> httpx.Response:
            calls.append(request)
            token = request.url.params.get("page_token")
            if token is None:
                return httpx.Response(
                    200,
                    json={"data": [make_zone("global-1")], "next_page_token": "tok_2"},
                )
            return httpx.Response(
                200,
                json={"data": [make_zone("eu-1", country=None, default=False)], "next_page_token": None},
            )

        with Kibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            zones = list(client.zones.iterate(limit=1))

        self.assertEqual([z.id for z in zones], ["global-1", "eu-1"])
        self.assertEqual([z.country for z in zones], ["JP", None])
        self.assertEqual(calls[0].url.params["limit"], "1")
        self.assertEqual(calls[1].url.params["page_token"], "tok_2")

    def test_templates_endpoints(self) -> None:
        def handler(request: httpx.Request) -> httpx.Response:
            path = request.url.path
            if path == "/v1/templates":
                self.assertEqual(request.url.params.get("owner"), "platform")
                self.assertEqual(request.url.params.get("zone"), "global-1")
                token = request.url.params.get("page_token")
                if token is None:
                    return httpx.Response(
                        200,
                        json={
                            "data": [make_template("python-3.12")],
                            "unavailable_zones": ["ap-1"],
                            "next_page_token": "p2",
                        },
                    )
                return httpx.Response(
                    200,
                    json={
                        "data": [make_template("node-22")],
                        "unavailable_zones": [],
                        "next_page_token": None,
                    },
                )
            if path == "/v1/templates/python-3.12":
                return httpx.Response(200, json=make_template("python-3.12"))
            if path == "/v1/templates/python-3.12/revisions":
                return httpx.Response(
                    200,
                    json={"data": [make_template_revision("r42")], "next_page_token": None},
                )
            if path == "/v1/templates/python-3.12/revisions/r42":
                return httpx.Response(200, json=make_template_revision("r42"))
            return httpx.Response(404, json=make_error(status=404, code="not_found"))

        with Kibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            page = client.templates.list(owner="platform", zone="global-1")
            self.assertEqual(page.unavailable_zones, ["ap-1"])
            self.assertEqual(page.data[0].id, "python-3.12")

            all_templates = list(client.templates.iterate(owner="platform", zone="global-1"))
            self.assertEqual([t.id for t in all_templates], ["python-3.12", "node-22"])

            tpl = client.templates.get("python-3.12")
            self.assertEqual(tpl.default_revision, "r42")
            assert tpl.latest_revision is not None
            self.assertEqual(tpl.latest_revision.id, "r43")

            revs = client.templates.list_revisions("python-3.12")
            self.assertEqual(len(revs.data), 1)
            rev = client.templates.get_revision("python-3.12", "r42")
            self.assertEqual(rev.size_mib, 1024)

    def test_workspaces_lifecycle_and_filters(self) -> None:
        recorded: list[tuple[str, str, dict[str, object] | None, list[tuple[str, str]]]] = []

        def handler(request: httpx.Request) -> httpx.Response:
            body = json.loads(request.content.decode()) if request.content else None
            recorded.append(
                (request.method, request.url.path, body, list(request.url.params.multi_items()))
            )
            method, path = request.method, request.url.path
            if method == "POST" and path == "/v1/workspaces":
                return httpx.Response(202, json=make_workspace(status="creating"))
            if method == "GET" and path == "/v1/workspaces":
                token = request.url.params.get("page_token")
                if token is None:
                    return httpx.Response(
                        200,
                        json={
                            "data": [make_workspace("wks_01")],
                            "unavailable_zones": [],
                            "next_page_token": "next_wks",
                        },
                    )
                return httpx.Response(
                    200,
                    json={
                        "data": [make_workspace("wks_02")],
                        "unavailable_zones": [],
                        "next_page_token": None,
                    },
                )
            if method == "GET" and path == "/v1/workspaces/wks_01":
                return httpx.Response(200, json=make_workspace("wks_01"))
            if method == "PATCH" and path == "/v1/workspaces/wks_01":
                return httpx.Response(200, json=make_workspace("wks_01", name=None, labels={"k": "v"}))
            if method == "POST" and path == "/v1/workspaces/wks_01/stop":
                return httpx.Response(202, json=make_workspace("wks_01", status="stopping"))
            if method == "POST" and path == "/v1/workspaces/wks_01/start":
                return httpx.Response(202, json=make_workspace("wks_01", status="starting"))
            if method == "POST" and path == "/v1/workspaces/wks_01/timeout":
                return httpx.Response(200, json=make_workspace("wks_01", status="available"))
            if method == "PUT" and path == "/v1/workspaces/wks_01/network":
                return httpx.Response(
                    202, json=make_workspace("wks_01", network_mode="deny_all")
                )
            if method == "PUT" and path == "/v1/workspaces/wks_01/volume":
                return httpx.Response(
                    200,
                    json=make_workspace(
                        "wks_01",
                        volume={
                            "id": "vol_01",
                            "mount_path": "/data",
                            "delete_with_workspace": False,
                        },
                    ),
                )
            if method == "DELETE" and path == "/v1/workspaces/wks_01/volume":
                return httpx.Response(200, json=make_workspace("wks_01", volume=None))
            if method == "DELETE" and path == "/v1/workspaces/wks_01":
                return httpx.Response(202, json=make_workspace("wks_01", status="deleting"))
            return httpx.Response(404, json=make_error(status=404, code="not_found"))

        with Kibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            created = client.workspaces.create(
                template=WorkspaceTemplateRef(id="python-3.12", revision="r42"),
                name="agent-runner",
                zone="global-1",
                resources=WorkspaceResources(vcpus=2, memory_mib=4096, disk_mib=20480),
                network=WorkspaceNetwork(mode="public_internet"),
                volume=WorkspaceVolume(id="vol_01", mount_path="/data", delete_with_workspace=False),
                timeout=WorkspaceTimeoutSpec(seconds=3600, action="stop"),
                labels={"team": "ml"},
            )
            self.assertEqual(created.status, "creating")

            all_wks = list(
                client.workspaces.iterate(
                    status="available",
                    zone="global-1",
                    labels={"team": "ml", "env": "prod"},
                    limit=1,
                )
            )
            self.assertEqual([w.id for w in all_wks], ["wks_01", "wks_02"])

            fetched = client.workspaces.get("wks_01")
            self.assertEqual(fetched.id, "wks_01")

            updated = client.workspaces.update(
                "wks_01",
                name=None,
                labels={"k": "v", "del_me": None},
            )
            self.assertIsNone(updated.name)

            stopped = client.workspaces.stop("wks_01", force=True)
            self.assertEqual(stopped.status, "stopping")

            started = client.workspaces.start(
                "wks_01",
                timeout=WorkspaceTimeoutSpec(seconds=7200, action="stop"),
            )
            self.assertEqual(started.status, "starting")

            extended = client.workspaces.set_timeout("wks_01", seconds=1800, action="stop")
            self.assertEqual(extended.status, "available")

            net_wks = client.workspaces.set_network("wks_01", mode="deny_all")
            self.assertEqual(net_wks.network.mode, "deny_all")

            vol_wks = client.workspaces.attach_volume(
                "wks_01",
                volume_id="vol_01",
                mount_path="/data",
                delete_with_workspace=False,
            )
            assert vol_wks.volume is not None
            self.assertEqual(vol_wks.volume.id, "vol_01")

            detached = client.workspaces.detach_volume("wks_01")
            self.assertIsNone(detached.volume)

            deleted = client.workspaces.delete("wks_01")
            self.assertEqual(deleted.status, "deleting")

        # Verify label.<k>=<v> query serialization on GET /v1/workspaces.
        list_params = recorded[1][3]
        self.assertIn(("status", "available"), list_params)
        self.assertIn(("zone", "global-1"), list_params)
        self.assertIn(("label.team", "ml"), list_params)
        self.assertIn(("label.env", "prod"), list_params)

        # Verify PATCH sends explicit null for name and deleted label.
        patch_body = recorded[4][2]
        self.assertEqual(patch_body, {"name": None, "labels": {"k": "v", "del_me": None}})

    def test_workspace_timeout_explicit_seconds_serialization(self) -> None:
        recorded: list[tuple[str, str, dict[str, object] | None]] = []

        def handler(request: httpx.Request) -> httpx.Response:
            body = json.loads(request.content.decode()) if request.content else None
            recorded.append((request.method, request.url.path, body))
            status = 200 if request.url.path.endswith("/timeout") else 202
            return httpx.Response(status, json=make_workspace("wks_01", status="available"))

        with Kibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            client.workspaces.clear_timeout("wks_01")
            client.workspaces.set_timeout("wks_01", seconds=0)
            client.workspaces.create(template="python-3.12", no_timeout=True)
            client.workspaces.create(
                template="python-3.12",
                timeout=WorkspaceTimeoutSpec(seconds=0),
            )
            client.workspaces.start("wks_01", no_timeout=True)

            with self.assertRaises(ValueError):
                client.workspaces.create(
                    template="python-3.12",
                    no_timeout=True,
                    timeout=WorkspaceTimeoutSpec(seconds=3600),
                )
            with self.assertRaises(ValueError):
                client.workspaces.start(
                    "wks_01",
                    no_timeout=True,
                    timeout=WorkspaceTimeoutSpec(seconds=3600),
                )

        self.assertEqual(
            recorded,
            [
                ("POST", "/v1/workspaces/wks_01/timeout", {"seconds": 0}),
                ("POST", "/v1/workspaces/wks_01/timeout", {"seconds": 0}),
                ("POST", "/v1/workspaces", {"template": {"id": "python-3.12"}, "timeout": {"seconds": 0}}),
                ("POST", "/v1/workspaces", {"template": {"id": "python-3.12"}, "timeout": {"seconds": 0}}),
                ("POST", "/v1/workspaces/wks_01/start", {"timeout": {"seconds": 0}}),
            ],
        )

    def test_workspace_wait_chunks_over_60s_and_raises_on_exhaustion(self) -> None:
        observed_timeouts: list[str] = []
        observed_statuses: list[list[str]] = []
        clock = FakeClock()

        def handler_succeeds(request: httpx.Request) -> httpx.Response:
            observed_timeouts.append(request.url.params["timeout"])
            clock.advance(float(request.url.params["timeout"]))
            observed_statuses.append(request.url.params.get_list("status"))
            if len(observed_timeouts) < 3:
                return httpx.Response(
                    408,
                    json=make_error(
                        status=408,
                        code="wait_timeout",
                        message="timed out waiting",
                        retryable=True,
                        details={"workspace": make_workspace(status="creating")},
                    ),
                )
            return httpx.Response(200, json=make_workspace(status="available"))

        with (
            patch("kibotos._wait.monotonic", clock),
            Kibotos("kb_test", transport=httpx.MockTransport(handler_succeeds)) as client,
        ):
            wks = client.workspaces.wait("wks_01", status=["available", "failed"], timeout=125)

        self.assertEqual(wks.status, "available")
        self.assertEqual(observed_timeouts, ["60", "60", "5"])
        self.assertEqual(observed_statuses[0], ["available", "failed"])

        # Exhausted timeout raises WaitTimeoutError with details preserved.
        def always_timeout_handler(req: httpx.Request) -> httpx.Response:
            clock.advance(float(req.url.params["timeout"]))
            return httpx.Response(
                408,
                json=make_error(
                    status=408,
                    code="wait_timeout",
                    retryable=True,
                    details={"workspace": make_workspace(status="creating")},
                ),
            )

        always_timeout = httpx.MockTransport(always_timeout_handler)
        with (
            patch("kibotos._wait.monotonic", clock),
            Kibotos("kb_test", transport=always_timeout) as client,
            self.assertRaises(WaitTimeoutError) as ctx,
        ):
            client.workspaces.wait("wks_01", status="available", timeout=70)
        self.assertEqual(ctx.exception.code, "wait_timeout")
        self.assertIn("workspace", ctx.exception.details)
        err = ctx.exception
        self.assertEqual(err.resource_kind, "workspace")
        self.assertEqual(err.resource_id, "wks_01")
        self.assertEqual(err.target_statuses, ["available"])
        self.assertEqual(err.last_status, "creating")
        self.assertEqual(err.timeout, 70)
        self.assertEqual(
            str(err.message),
            "Timed out after 70s waiting for workspace wks_01 to reach available (last status: creating)",
        )
        self.assertIsInstance(err.__cause__, WaitTimeoutError)
        self.assertIsNot(err.__cause__, err)
        self.assertEqual(err.__cause__.request_id, "req_test123")
        assert err.resource is not None
        self.assertEqual(err.resource.status, "creating")

        # UnexpectedStatusError propagates immediately without retrying.
        unexpected_calls = 0

        def handler_unexpected(request: httpx.Request) -> httpx.Response:
            nonlocal unexpected_calls
            unexpected_calls += 1
            return httpx.Response(
                409,
                json=make_error(
                    status=409,
                    code="unexpected_status",
                    message="workspace reached failed",
                    retryable=False,
                ),
            )

        with (
            Kibotos("kb_test", transport=httpx.MockTransport(handler_unexpected)) as client,
            self.assertRaises(UnexpectedStatusError),
        ):
            client.workspaces.wait("wks_01", status="available", timeout=120)
        self.assertEqual(unexpected_calls, 1)

    def test_unexpected_status_resource(self) -> None:
        handler = httpx.MockTransport(
            lambda req: httpx.Response(
                409,
                json=make_error(
                    status=409,
                    code="unexpected_status",
                    details={
                        "workspace": make_workspace(
                            status="failed",
                            extra={
                                "failure": {"code": "boom", "message": "it broke", "retryable": False}
                            },
                        )
                    },
                ),
            )
        )
        with (
            Kibotos("kb_test", transport=handler) as client,
            self.assertRaises(UnexpectedStatusError) as ctx,
        ):
            client.workspaces.wait("wks_01", status="available")
        snap = ctx.exception.resource
        assert snap is not None
        self.assertEqual((snap.kind, snap.id, snap.status), ("workspace", "wks_01", "failed"))
        assert snap.failure is not None
        self.assertEqual(snap.failure.code, "boom")
        self.assertIsNotNone(snap.workspace)
        self.assertIsNone(snap.volume)

        # An incomplete payload still yields a snapshot, without the full model.
        partial = UnexpectedStatusError(
            "x", status=409, code="unexpected_status",
            details={"volume": {"id": "vol_9", "status": "lost"}},
        )
        snap = partial.resource
        assert snap is not None
        self.assertEqual((snap.kind, snap.id, snap.status, snap.zone), ("volume", "vol_9", "lost", ""))
        self.assertIsNone(snap.volume)

    def test_wait_client_timeout_repolls_without_transport_retries(self) -> None:
        now = [1000.0]
        limits: list[tuple[str, float]] = []

        def handler(request: httpx.Request) -> httpx.Response:
            read = request.extensions["timeout"]["read"]
            limits.append((request.url.params["timeout"], read))
            now[0] += read  # the per-request limit elapses
            raise httpx.ReadTimeout("slow", request=request)

        with (
            patch("kibotos._wait.monotonic", lambda: now[0]),
            Kibotos("kb_test", max_retries=3, transport=httpx.MockTransport(handler)) as client,
            self.assertRaises(WaitTimeoutError) as ctx,
        ):
            client.workspaces.wait("wks_01", status="available", timeout=100)

        # chunk 60 -> limit 60+15; then 25s remain -> chunk 25, limit 25+15.
        self.assertEqual(limits, [("60", 75.0), ("25", 40.0)])
        self.assertEqual(ctx.exception.last_status, "")
        self.assertEqual(
            ctx.exception.message,
            "Timed out after 100s waiting for workspace wks_01 to reach available",
        )
        self.assertIsInstance(ctx.exception.__cause__, APIConnectionError)

    def test_wait_keeps_full_wall_clock_budget_when_server_408s_early(self) -> None:
        clock = FakeClock()
        chunks: list[str] = []

        def handler(request: httpx.Request) -> httpx.Response:
            chunks.append(request.url.params["timeout"])
            clock.advance(5)  # the server gives up long before the requested chunk
            return httpx.Response(408, json=make_error(status=408, code="wait_timeout", retryable=True))

        with (
            patch("kibotos._wait.monotonic", clock),
            Kibotos("kb_test", transport=httpx.MockTransport(handler)) as client,
            self.assertRaises(WaitTimeoutError),
        ):
            client.workspaces.wait("wks_01", status="available", timeout=30)
        self.assertEqual(chunks, ["30", "25", "20", "15", "10", "5"])

    def test_wait_does_not_retry_5xx_past_the_budget(self) -> None:
        clock = FakeClock()
        calls = 0
        sleeps: list[float] = []

        def fake_sleep(delay: float) -> None:
            sleeps.append(delay)
            clock.advance(delay)

        def handler(request: httpx.Request) -> httpx.Response:
            nonlocal calls
            calls += 1
            return httpx.Response(503, json=make_error(status=503, code="unavailable", retryable=True))

        with (
            patch("kibotos._wait.monotonic", clock),
            patch("kibotos._transport._monotonic", clock),
            patch("kibotos._transport.time.sleep", fake_sleep),
            Kibotos("kb_test", max_retries=20, transport=httpx.MockTransport(handler)) as client,
            self.assertRaises(WaitTimeoutError) as ctx,
        ):
            client.workspaces.wait("wks_01", status="available", timeout=2)

        self.assertEqual(ctx.exception.code, "wait_timeout")
        self.assertGreater(calls, 1)
        # Elapsed fake time never passes the 2s budget, so no sleep was scheduled beyond it.
        self.assertLess(clock.now - 1000.0, 2.0)
        self.assertLess(sum(sleeps), 2.0)

    def test_wait_retry_then_hang_stays_within_budget_plus_grace(self) -> None:
        clock = FakeClock()
        seen: list[tuple[str, float]] = []

        def fake_sleep(delay: float) -> None:
            clock.advance(delay)

        def handler(request: httpx.Request) -> httpx.Response:
            read = request.extensions["timeout"]["read"]
            seen.append((request.url.params["timeout"], read))
            if len(seen) == 1:
                return httpx.Response(
                    503,
                    headers={"Retry-After": "20"},
                    json=make_error(status=503, code="unavailable", retryable=True),
                )
            clock.advance(read)  # the server hangs until the client limit
            raise httpx.ReadTimeout("hang", request=request)

        with (
            patch("kibotos._wait.monotonic", clock),
            patch("kibotos._transport._monotonic", clock),
            patch("kibotos._transport.time.sleep", fake_sleep),
            Kibotos("kb_test", max_retries=3, transport=httpx.MockTransport(handler)) as client,
            self.assertRaises(WaitTimeoutError),
        ):
            client.workspaces.wait("wks_01", status="available", timeout=30)

        # 30s budget + 15s grace = 45s, even though the retry started 20s into the chunk.
        self.assertLessEqual(clock.now - 1000.0, 45.0)
        # The retry asks the server for the remaining 10s and is limited to what is left of the chunk.
        self.assertEqual(seen[0], ("30", 45.0))
        self.assertEqual(seen[1], ("10", 25.0))

    def test_wait_repolls_when_only_the_chunk_limit_ran_out(self) -> None:
        clock = FakeClock()
        chunks: list[str] = []

        def fake_sleep(delay: float) -> None:
            clock.advance(delay)

        def handler(request: httpx.Request) -> httpx.Response:
            chunks.append(request.url.params["timeout"])
            if len(chunks) == 1:
                return httpx.Response(
                    503,
                    headers={"Retry-After": "80"},
                    json=make_error(status=503, code="unavailable", retryable=True),
                )
            return httpx.Response(200, json=make_workspace(status="available"))

        with (
            patch("kibotos._wait.monotonic", clock),
            patch("kibotos._transport._monotonic", clock),
            patch("kibotos._transport.time.sleep", fake_sleep),
            Kibotos("kb_test", max_retries=3, transport=httpx.MockTransport(handler)) as client,
        ):
            wks = client.workspaces.wait("wks_01", status="available", timeout=300)

        self.assertEqual(wks.status, "available")
        self.assertEqual(chunks, ["60", "60"])

    def test_set_network_always_sends_a_stable_idempotency_key(self) -> None:
        keys: list[str | None] = []

        def handler(request: httpx.Request) -> httpx.Response:
            self.assertEqual(request.method, "PUT")
            keys.append(request.headers.get("Idempotency-Key"))
            if len(keys) == 1:
                return httpx.Response(
                    503, json=make_error(status=503, code="unavailable", retryable=True)
                )
            return httpx.Response(200, json=make_workspace())

        with (
            patch("kibotos._transport.time.sleep"),
            Kibotos("kb_test", max_retries=3, transport=httpx.MockTransport(handler)) as client,
        ):
            client.workspaces.set_network("wks_01", mode="deny_all", expected_revision=3)
            client.workspaces.set_network("wks_01", mode="deny_all")
            client.workspaces.set_network("wks_01", mode="deny_all", idempotency_key="mine")
        assert keys[0]
        self.assertEqual(keys[1], keys[0])  # retry of the same call
        assert keys[2]
        self.assertNotEqual(keys[2], keys[0])  # separate call
        self.assertEqual(keys[3], "mine")

    def test_network_revision_round_trip(self) -> None:
        bodies: list[dict[str, object]] = []

        def handler(request: httpx.Request) -> httpx.Response:
            bodies.append(json.loads(request.content.decode()))
            network = {"mode": "deny_all", "applied": True}
            if len(bodies) == 1:
                network["revision"] = 7
            return httpx.Response(200, json=make_workspace(extra={"network": network}))

        with Kibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            with_rev = client.workspaces.set_network("wks_01", mode="deny_all", expected_revision=6)
            without = client.workspaces.set_network("wks_01", mode="deny_all")
        self.assertEqual(with_rev.network.revision, 7)
        self.assertIsNone(without.network.revision)
        self.assertEqual(bodies, [{"mode": "deny_all", "expected_revision": 6}, {"mode": "deny_all"}])

    def test_volumes_endpoints_and_wait(self) -> None:
        list_params_seen: list[tuple[str, str]] = []
        wait_chunks: list[str] = []
        clock = FakeClock()

        def handler(request: httpx.Request) -> httpx.Response:
            method, path = request.method, request.url.path
            if method == "POST" and path == "/v1/volumes":
                body = json.loads(request.content.decode())
                self.assertEqual(body["size_gib"], 50)
                return httpx.Response(202, json=make_volume(status="creating"))
            if method == "GET" and path == "/v1/volumes":
                list_params_seen.extend(request.url.params.multi_items())
                return httpx.Response(
                    200,
                    json={
                        "data": [make_volume("vol_01")],
                        "unavailable_zones": [],
                        "next_page_token": None,
                    },
                )
            if method == "GET" and path == "/v1/volumes/vol_01":
                return httpx.Response(200, json=make_volume("vol_01"))
            if method == "PATCH" and path == "/v1/volumes/vol_01":
                body = json.loads(request.content.decode())
                self.assertEqual(body, {"name": "datasets-v2", "labels": {"tier": "hot"}})
                return httpx.Response(
                    200, json=make_volume("vol_01", name="datasets-v2", labels={"tier": "hot"})
                )
            if method == "POST" and path == "/v1/volumes/vol_01/resize":
                body = json.loads(request.content.decode())
                self.assertEqual(body, {"size_gib": 100})
                return httpx.Response(202, json=make_volume("vol_01", size_gib=100, status="resizing"))
            if method == "GET" and path == "/v1/volumes/vol_01/wait":
                wait_chunks.append(request.url.params["timeout"])
                if len(wait_chunks) == 1:
                    clock.advance(60)
                    return httpx.Response(
                        408, json=make_error(status=408, code="wait_timeout", retryable=True)
                    )
                return httpx.Response(200, json=make_volume("vol_01", size_gib=100, status="available"))
            if method == "GET" and path == "/v1/volumes/vol_lost":
                return httpx.Response(200, json=make_volume("vol_lost", status="lost"))
            if method == "DELETE" and path == "/v1/volumes/vol_01":
                return httpx.Response(202, json=make_volume("vol_01", status="deleting"))
            return httpx.Response(404, json=make_error(status=404, code="not_found"))

        with (
            patch("kibotos._wait.monotonic", clock),
            Kibotos("kb_test", transport=httpx.MockTransport(handler)) as client,
        ):
            vol = client.volumes.create(size_gib=50, name="datasets", zone="global-1")
            self.assertEqual(vol.status, "creating")

            vols = list(client.volumes.iterate(zone="global-1", attached=False, labels={"env": "dev"}))
            self.assertEqual([v.id for v in vols], ["vol_01"])
            self.assertIn(("attached", "false"), list_params_seen)
            self.assertIn(("label.env", "dev"), list_params_seen)

            fetched = client.volumes.get("vol_01")
            self.assertEqual(fetched.size_gib, 50)

            updated = client.volumes.update("vol_01", name="datasets-v2", labels={"tier": "hot"})
            self.assertEqual(updated.name, "datasets-v2")

            resizing = client.volumes.resize("vol_01", size_gib=100)
            self.assertEqual(resizing.status, "resizing")

            ready = client.volumes.wait("vol_01", status="available", timeout=90)
            self.assertEqual(ready.status, "available")
            self.assertEqual(wait_chunks, ["60", "30"])

            lost = client.volumes.get("vol_lost")
            self.assertEqual(lost.status, "lost")

            deleting = client.volumes.delete("vol_01")
            self.assertEqual(deleting.status, "deleting")

    def test_exposures_endpoints(self) -> None:
        def handler(request: httpx.Request) -> httpx.Response:
            method, path = request.method, request.url.path
            if method == "POST" and path == "/v1/workspaces/wks_01/exposures":
                body = json.loads(request.content.decode())
                self.assertEqual(body, {"port": 8080, "ttl_seconds": 1800})
                return httpx.Response(201, json=make_exposure("exp_01"))
            if method == "GET" and path == "/v1/workspaces/wks_01/exposures":
                self.assertEqual(request.url.params.get("include_revoked"), "true")
                return httpx.Response(
                    200,
                    json={"data": [make_exposure("exp_01")], "next_page_token": None},
                )
            if method == "GET" and path == "/v1/workspaces/wks_01/exposures/exp_01":
                return httpx.Response(200, json=make_exposure("exp_01"))
            if method == "DELETE" and path == "/v1/workspaces/wks_01/exposures/exp_01":
                return httpx.Response(
                    200,
                    json=make_exposure(
                        "exp_01",
                        status="revoked",
                        revoked_at="2026-11-21T12:10:00Z",
                    ),
                )
            return httpx.Response(404, json=make_error(status=404, code="not_found"))

        with Kibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            exp = client.exposures.create("wks_01", port=8080, ttl_seconds=1800)
            self.assertEqual(exp.url, "https://k7x2n4p6r8t0w2y6.kibo.run")

            items = list(client.exposures.iterate("wks_01", include_revoked=True))
            self.assertEqual([e.id for e in items], ["exp_01"])

            fetched = client.exposures.get("wks_01", "exp_01")
            self.assertEqual(fetched.port, 8080)

            revoked = client.exposures.revoke("wks_01", "exp_01")
            self.assertEqual(revoked.status, "revoked")
            self.assertIsNotNone(revoked.revoked_at)


if __name__ == "__main__":
    unittest.main()
