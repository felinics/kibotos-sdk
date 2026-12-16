"""Asynchronous tests for AsyncKibotos across all resources, retries, and wait()."""

from __future__ import annotations

import json
import unittest
from unittest.mock import AsyncMock, patch

import httpx

from kibotos import (
    APIConnectionError,
    AsyncKibotos,
    RateLimitError,
    UnexpectedStatusError,
    WaitTimeoutError,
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


class TestAsyncClient(unittest.IsolatedAsyncioTestCase):
    async def test_async_pagination_and_resources(self) -> None:
        async def handler(request: httpx.Request) -> httpx.Response:
            method, path = request.method, request.url.path
            if method == "GET" and path == "/v1/zones":
                token = request.url.params.get("page_token")
                if token is None:
                    return httpx.Response(
                        200,
                        json={"data": [make_zone("global-1")], "next_page_token": "z2"},
                    )
                return httpx.Response(
                    200,
                    json={"data": [make_zone("us-1", default=False)], "next_page_token": None},
                )
            if method == "GET" and path == "/v1/templates":
                return httpx.Response(
                    200,
                    json={
                        "data": [make_template("python-3.12")],
                        "unavailable_zones": [],
                        "next_page_token": None,
                    },
                )
            if method == "GET" and path == "/v1/templates/python-3.12/revisions/r42":
                return httpx.Response(200, json=make_template_revision("r42"))
            if method == "POST" and path == "/v1/workspaces":
                body = json.loads(request.content.decode())
                self.assertEqual(body["template"], {"id": "python-3.12"})
                return httpx.Response(202, json=make_workspace("wks_async", status="creating"))
            if method == "GET" and path == "/v1/workspaces":
                self.assertEqual(request.url.params.get("label.owner"), "bot")
                return httpx.Response(
                    200,
                    json={
                        "data": [make_workspace("wks_async")],
                        "unavailable_zones": [],
                        "next_page_token": None,
                    },
                )
            if method == "POST" and path == "/v1/volumes":
                return httpx.Response(202, json=make_volume("vol_async", status="creating"))
            if method == "POST" and path == "/v1/workspaces/wks_async/exposures":
                return httpx.Response(
                    201, json=make_exposure("exp_async", workspace_id="wks_async")
                )
            if method == "DELETE" and path == "/v1/workspaces/wks_async/exposures/exp_async":
                return httpx.Response(
                    200,
                    json=make_exposure(
                        "exp_async",
                        workspace_id="wks_async",
                        status="revoked",
                        revoked_at="2026-11-21T12:15:00Z",
                    ),
                )
            return httpx.Response(404, json=make_error(status=404, code="not_found"))

        async with AsyncKibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            zones = [z async for z in client.zones.iterate()]
            self.assertEqual([z.id for z in zones], ["global-1", "us-1"])

            templates = [t async for t in client.templates.iterate()]
            self.assertEqual([t.id for t in templates], ["python-3.12"])

            rev = await client.templates.get_revision("python-3.12", "r42")
            self.assertEqual(rev.id, "r42")

            wks = await client.workspaces.create(template="python-3.12")
            self.assertEqual(wks.id, "wks_async")

            found_wks = [w async for w in client.workspaces.iterate(labels={"owner": "bot"})]
            self.assertEqual([w.id for w in found_wks], ["wks_async"])

            vol = await client.volumes.create(size_gib=20)
            self.assertEqual(vol.id, "vol_async")

            exp = await client.exposures.create("wks_async", port=8080)
            self.assertEqual(exp.id, "exp_async")

            revoked = await client.exposures.revoke("wks_async", "exp_async")
            self.assertEqual(revoked.status, "revoked")

    async def test_async_retry_with_retry_after_and_idempotency_key_reuse(self) -> None:
        seen_keys: list[str] = []
        attempts = 0

        async def handler(request: httpx.Request) -> httpx.Response:
            nonlocal attempts
            attempts += 1
            seen_keys.append(request.headers["Idempotency-Key"])
            if attempts == 1:
                return httpx.Response(
                    429,
                    headers={"Retry-After": "0.5"},
                    json=make_error(status=429, code="rate_limited", retryable=True),
                )
            return httpx.Response(202, json=make_volume("vol_01", status="creating"))

        with patch("kibotos._transport.asyncio.sleep", new_callable=AsyncMock) as mock_sleep:
            async with AsyncKibotos(
                "kb_test",
                max_retries=2,
                transport=httpx.MockTransport(handler),
            ) as client:
                vol = await client.volumes.create(size_gib=10)

        self.assertEqual(vol.id, "vol_01")
        self.assertEqual(attempts, 2)
        self.assertEqual(seen_keys[0], seen_keys[1])
        mock_sleep.assert_awaited_once_with(0.5)

    async def test_async_wait_chunks_over_60s(self) -> None:
        chunks: list[str] = []
        clock = FakeClock()

        async def handler(request: httpx.Request) -> httpx.Response:
            chunks.append(request.url.params["timeout"])
            clock.advance(float(request.url.params["timeout"]))
            if len(chunks) < 3:
                return httpx.Response(
                    408,
                    json=make_error(status=408, code="wait_timeout", retryable=True),
                )
            return httpx.Response(200, json=make_workspace("wks_01", status="available"))

        with patch("kibotos._wait.monotonic", clock):
            async with AsyncKibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
                wks = await client.workspaces.wait(
                    "wks_01", status=["available", "failed"], timeout=130
                )

        self.assertEqual(wks.status, "available")
        self.assertEqual(chunks, ["60", "60", "10"])

    async def test_async_wait_keeps_full_wall_clock_budget_when_server_408s_early(self) -> None:
        clock = FakeClock()
        chunks: list[str] = []

        async def handler(request: httpx.Request) -> httpx.Response:
            chunks.append(request.url.params["timeout"])
            clock.advance(5)
            return httpx.Response(408, json=make_error(status=408, code="wait_timeout", retryable=True))

        with patch("kibotos._wait.monotonic", clock):
            async with AsyncKibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
                with self.assertRaises(WaitTimeoutError):
                    await client.workspaces.wait("wks_01", status="available", timeout=30)
        self.assertEqual(chunks, ["30", "25", "20", "15", "10", "5"])

    async def test_async_wait_does_not_retry_5xx_past_the_budget(self) -> None:
        clock = FakeClock()
        calls = 0
        sleeps: list[float] = []

        async def fake_sleep(delay: float) -> None:
            sleeps.append(delay)
            clock.advance(delay)

        async def handler(request: httpx.Request) -> httpx.Response:
            nonlocal calls
            calls += 1
            return httpx.Response(503, json=make_error(status=503, code="unavailable", retryable=True))

        with (
            patch("kibotos._wait.monotonic", clock),
            patch("kibotos._transport._monotonic", clock),
            patch("kibotos._transport.asyncio.sleep", fake_sleep),
        ):
            async with AsyncKibotos(
                "kb_test", max_retries=20, transport=httpx.MockTransport(handler)
            ) as client:
                with self.assertRaises(WaitTimeoutError) as ctx:
                    await client.workspaces.wait("wks_01", status="available", timeout=2)

        self.assertEqual(ctx.exception.code, "wait_timeout")
        self.assertGreater(calls, 1)
        self.assertLess(clock.now - 1000.0, 2.0)
        self.assertLess(sum(sleeps), 2.0)

    async def test_async_wait_retry_then_hang_stays_within_budget_plus_grace(self) -> None:
        clock = FakeClock()
        seen: list[tuple[str, float]] = []

        async def fake_sleep(delay: float) -> None:
            clock.advance(delay)

        async def handler(request: httpx.Request) -> httpx.Response:
            read = request.extensions["timeout"]["read"]
            seen.append((request.url.params["timeout"], read))
            if len(seen) == 1:
                return httpx.Response(
                    503,
                    headers={"Retry-After": "20"},
                    json=make_error(status=503, code="unavailable", retryable=True),
                )
            clock.advance(read)
            raise httpx.ReadTimeout("hang", request=request)

        with (
            patch("kibotos._wait.monotonic", clock),
            patch("kibotos._transport._monotonic", clock),
            patch("kibotos._transport.asyncio.sleep", fake_sleep),
        ):
            async with AsyncKibotos(
                "kb_test", max_retries=3, transport=httpx.MockTransport(handler)
            ) as client:
                with self.assertRaises(WaitTimeoutError):
                    await client.workspaces.wait("wks_01", status="available", timeout=30)

        self.assertLessEqual(clock.now - 1000.0, 45.0)
        self.assertEqual(seen[0], ("30", 45.0))
        self.assertEqual(seen[1], ("10", 25.0))

    async def test_async_wait_repolls_when_only_the_chunk_limit_ran_out(self) -> None:
        clock = FakeClock()
        chunks: list[str] = []

        async def fake_sleep(delay: float) -> None:
            clock.advance(delay)

        async def handler(request: httpx.Request) -> httpx.Response:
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
            patch("kibotos._transport.asyncio.sleep", fake_sleep),
        ):
            async with AsyncKibotos(
                "kb_test", max_retries=3, transport=httpx.MockTransport(handler)
            ) as client:
                wks = await client.workspaces.wait("wks_01", status="available", timeout=300)

        self.assertEqual(wks.status, "available")
        self.assertEqual(chunks, ["60", "60"])

    async def test_async_set_network_always_sends_a_stable_idempotency_key(self) -> None:
        keys: list[str | None] = []

        async def handler(request: httpx.Request) -> httpx.Response:
            keys.append(request.headers.get("Idempotency-Key"))
            if len(keys) == 1:
                return httpx.Response(
                    503, json=make_error(status=503, code="unavailable", retryable=True)
                )
            return httpx.Response(200, json=make_workspace())

        with patch("kibotos._transport.asyncio.sleep", new_callable=AsyncMock):
            async with AsyncKibotos(
                "kb_test", max_retries=3, transport=httpx.MockTransport(handler)
            ) as client:
                await client.workspaces.set_network("wks_01", mode="deny_all", expected_revision=3)
                await client.workspaces.set_network("wks_01", mode="deny_all")
                await client.workspaces.set_network(
                    "wks_01", mode="deny_all", idempotency_key="mine"
                )
        assert keys[0]
        self.assertEqual(keys[1], keys[0])
        assert keys[2]
        self.assertNotEqual(keys[2], keys[0])
        self.assertEqual(keys[3], "mine")

    async def test_async_network_revision_round_trip(self) -> None:
        bodies: list[dict[str, object]] = []

        async def handler(request: httpx.Request) -> httpx.Response:
            bodies.append(json.loads(request.content.decode()))
            network = {"mode": "deny_all", "applied": True}
            if len(bodies) == 1:
                network["revision"] = 7
            return httpx.Response(200, json=make_workspace(extra={"network": network}))

        async with AsyncKibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            with_rev = await client.workspaces.set_network(
                "wks_01", mode="deny_all", expected_revision=6
            )
            without = await client.workspaces.set_network("wks_01", mode="deny_all")
        self.assertEqual(with_rev.network.revision, 7)
        self.assertIsNone(without.network.revision)
        self.assertEqual(bodies, [{"mode": "deny_all", "expected_revision": 6}, {"mode": "deny_all"}])

    async def test_async_unexpected_status_resource(self) -> None:
        async def handler(request: httpx.Request) -> httpx.Response:
            return httpx.Response(
                409,
                json=make_error(
                    status=409,
                    code="unexpected_status",
                    details={"volume": make_volume(status="lost")},
                ),
            )

        async with AsyncKibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            with self.assertRaises(UnexpectedStatusError) as ctx:
                await client.volumes.wait("vol_01", status="available")
        snap = ctx.exception.resource
        assert snap is not None
        self.assertEqual((snap.kind, snap.id, snap.status), ("volume", "vol_01", "lost"))
        self.assertIsNotNone(snap.volume)

    async def test_async_wait_exhaustion_is_typed(self) -> None:
        clock = FakeClock()

        async def handler(request: httpx.Request) -> httpx.Response:
            clock.advance(float(request.url.params["timeout"]))
            return httpx.Response(
                408,
                json=make_error(
                    status=408,
                    code="wait_timeout",
                    retryable=True,
                    details={"volume": make_volume(status="creating")},
                ),
            )

        with patch("kibotos._wait.monotonic", clock):
            async with AsyncKibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
                with self.assertRaises(WaitTimeoutError) as ctx:
                    await client.volumes.wait("vol_01", status=["available", "lost"], timeout=65)
        err = ctx.exception
        self.assertEqual((err.resource_kind, err.resource_id), ("volume", "vol_01"))
        self.assertEqual(err.target_statuses, ["available", "lost"])
        self.assertEqual(err.last_status, "creating")
        self.assertEqual(
            err.message,
            "Timed out after 65s waiting for volume vol_01 to reach available or lost (last status: creating)",
        )
        self.assertIsInstance(err.__cause__, WaitTimeoutError)

    async def test_async_wait_client_timeout_repolls_without_transport_retries(self) -> None:
        now = [1000.0]
        limits: list[tuple[str, float]] = []

        async def handler(request: httpx.Request) -> httpx.Response:
            read = request.extensions["timeout"]["read"]
            limits.append((request.url.params["timeout"], read))
            now[0] += read
            raise httpx.ReadTimeout("slow", request=request)

        with patch("kibotos._wait.monotonic", lambda: now[0]):
            async with AsyncKibotos(
                "kb_test", max_retries=3, transport=httpx.MockTransport(handler)
            ) as client:
                with self.assertRaises(WaitTimeoutError) as ctx:
                    await client.workspaces.wait("wks_01", status="available", timeout=100)
        self.assertEqual(limits, [("60", 75.0), ("25", 40.0)])
        self.assertIsInstance(ctx.exception.__cause__, APIConnectionError)

    async def test_async_wait_timeout_and_rate_limit_errors(self) -> None:
        clock = FakeClock()

        async def timeout_handler(request: httpx.Request) -> httpx.Response:
            clock.advance(float(request.url.params["timeout"]))
            return httpx.Response(
                408,
                json=make_error(status=408, code="wait_timeout", retryable=True),
            )

        with patch("kibotos._wait.monotonic", clock):
            async with AsyncKibotos(
                "kb_test", transport=httpx.MockTransport(timeout_handler)
            ) as client:
                with self.assertRaises(WaitTimeoutError):
                    await client.volumes.wait("vol_01", status="available", timeout=65)

        async def rl_handler(request: httpx.Request) -> httpx.Response:
            return httpx.Response(
                429,
                headers={"Retry-After": "4"},
                json=make_error(status=429, code="rate_limited", retryable=True),
            )

        async with AsyncKibotos(
            "kb_test", max_retries=0, transport=httpx.MockTransport(rl_handler)
        ) as client:
            with self.assertRaises(RateLimitError) as ctx:
                await client.zones.list()
        self.assertEqual(ctx.exception.retry_after, 4.0)

    async def test_async_all_mutation_and_detail_methods(self) -> None:
        async def handler(request: httpx.Request) -> httpx.Response:
            method, path = request.method, request.url.path
            if method == "GET" and path == "/v1/templates/python-3.12":
                return httpx.Response(200, json=make_template("python-3.12"))
            if method == "GET" and path == "/v1/templates/python-3.12/revisions":
                return httpx.Response(
                    200,
                    json={"data": [make_template_revision("r42")], "next_page_token": None},
                )
            if method == "GET" and path == "/v1/workspaces/wks_01":
                return httpx.Response(200, json=make_workspace("wks_01"))
            if method == "PATCH" and path == "/v1/workspaces/wks_01":
                return httpx.Response(200, json=make_workspace("wks_01", name="renamed"))
            if method == "POST" and path == "/v1/workspaces/wks_01/stop":
                return httpx.Response(202, json=make_workspace("wks_01", status="stopping"))
            if method == "POST" and path == "/v1/workspaces/wks_01/start":
                return httpx.Response(202, json=make_workspace("wks_01", status="starting"))
            if method == "POST" and path == "/v1/workspaces/wks_01/timeout":
                return httpx.Response(200, json=make_workspace("wks_01", status="available"))
            if method == "PUT" and path == "/v1/workspaces/wks_01/network":
                return httpx.Response(202, json=make_workspace("wks_01", network_mode="deny_all"))
            if method == "PUT" and path == "/v1/workspaces/wks_01/volume":
                return httpx.Response(
                    200,
                    json=make_workspace(
                        "wks_01",
                        volume={
                            "id": "vol_01",
                            "mount_path": "/data",
                            "delete_with_workspace": True,
                        },
                    ),
                )
            if method == "DELETE" and path == "/v1/workspaces/wks_01/volume":
                return httpx.Response(200, json=make_workspace("wks_01", volume=None))
            if method == "DELETE" and path == "/v1/workspaces/wks_01":
                return httpx.Response(202, json=make_workspace("wks_01", status="deleting"))
            if method == "GET" and path == "/v1/volumes":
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
                return httpx.Response(200, json=make_volume("vol_01", name="vol-new"))
            if method == "POST" and path == "/v1/volumes/vol_01/resize":
                return httpx.Response(
                    202, json=make_volume("vol_01", size_gib=80, status="resizing")
                )
            if method == "DELETE" and path == "/v1/volumes/vol_01":
                return httpx.Response(202, json=make_volume("vol_01", status="deleting"))
            if method == "GET" and path == "/v1/workspaces/wks_01/exposures":
                return httpx.Response(
                    200,
                    json={"data": [make_exposure("exp_01")], "next_page_token": None},
                )
            if method == "GET" and path == "/v1/workspaces/wks_01/exposures/exp_01":
                return httpx.Response(200, json=make_exposure("exp_01"))
            return httpx.Response(404, json=make_error(status=404, code="not_found"))

        async with AsyncKibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            tpl = await client.templates.get("python-3.12")
            self.assertEqual(tpl.id, "python-3.12")
            revs = await client.templates.list_revisions("python-3.12")
            self.assertEqual(len(revs.data), 1)

            wks = await client.workspaces.get("wks_01")
            self.assertEqual(wks.id, "wks_01")
            wks = await client.workspaces.update("wks_01", name="renamed")
            self.assertEqual(wks.name, "renamed")
            self.assertEqual((await client.workspaces.stop("wks_01", force=False)).status, "stopping")
            self.assertEqual((await client.workspaces.start("wks_01")).status, "starting")
            self.assertEqual(
                (await client.workspaces.set_timeout("wks_01", seconds=600, action="stop")).status,
                "available",
            )
            self.assertEqual(
                (await client.workspaces.set_network("wks_01", mode="deny_all")).network.mode,
                "deny_all",
            )
            attached = await client.workspaces.attach_volume(
                "wks_01", volume_id="vol_01", mount_path="/data", delete_with_workspace=True
            )
            assert attached.volume is not None
            self.assertTrue(attached.volume.delete_with_workspace)
            self.assertIsNone((await client.workspaces.detach_volume("wks_01")).volume)
            self.assertEqual((await client.workspaces.delete("wks_01")).status, "deleting")

            vols = [v async for v in client.volumes.iterate(attached=False)]
            self.assertEqual([v.id for v in vols], ["vol_01"])
            self.assertEqual((await client.volumes.get("vol_01")).size_gib, 50)
            self.assertEqual((await client.volumes.update("vol_01", name="vol-new")).name, "vol-new")
            self.assertEqual((await client.volumes.resize("vol_01", size_gib=80)).size_gib, 80)
            self.assertEqual((await client.volumes.delete("vol_01")).status, "deleting")

            exps = [e async for e in client.exposures.iterate("wks_01")]
            self.assertEqual([e.id for e in exps], ["exp_01"])
            self.assertEqual((await client.exposures.get("wks_01", "exp_01")).port, 8080)

    async def test_async_workspace_timeout_explicit_seconds_serialization(self) -> None:
        recorded: list[tuple[str, str, dict[str, object] | None]] = []

        async def handler(request: httpx.Request) -> httpx.Response:
            body = json.loads(request.content.decode()) if request.content else None
            recorded.append((request.method, request.url.path, body))
            status = 200 if request.url.path.endswith("/timeout") else 202
            return httpx.Response(status, json=make_workspace("wks_01", status="available"))

        async with AsyncKibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            await client.workspaces.clear_timeout("wks_01")
            await client.workspaces.set_timeout("wks_01", seconds=0)
            await client.workspaces.create(template="python-3.12", no_timeout=True)
            await client.workspaces.start("wks_01", no_timeout=True)

            with self.assertRaises(ValueError):
                await client.workspaces.create(
                    template="python-3.12",
                    no_timeout=True,
                    timeout={"seconds": 3600},
                )
            with self.assertRaises(ValueError):
                await client.workspaces.start(
                    "wks_01",
                    no_timeout=True,
                    timeout={"seconds": 3600},
                )

        self.assertEqual(
            recorded,
            [
                ("POST", "/v1/workspaces/wks_01/timeout", {"seconds": 0}),
                ("POST", "/v1/workspaces/wks_01/timeout", {"seconds": 0}),
                ("POST", "/v1/workspaces", {"template": {"id": "python-3.12"}, "timeout": {"seconds": 0}}),
                ("POST", "/v1/workspaces/wks_01/start", {"timeout": {"seconds": 0}}),
            ],
        )


if __name__ == "__main__":
    unittest.main()
