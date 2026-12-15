"""Tests for retry/backoff, Retry-After, Idempotency-Key reuse, and error hierarchy."""

from __future__ import annotations

import unittest
import uuid
from datetime import datetime, timedelta, timezone
from email.utils import format_datetime
from unittest.mock import patch

import httpx

from kibotos import (
    APIConnectionError,
    APIError,
    AuthenticationError,
    ConflictError,
    Kibotos,
    KibotosError,
    NotFoundError,
    PermissionDeniedError,
    RateLimitError,
    UnexpectedStatusError,
    WaitTimeoutError,
)
from kibotos import errors as kerrors
from kibotos.errors import parse_retry_after, resource_from_error
from tests._fixtures import make_error, make_workspace


class TestTransportAndErrors(unittest.TestCase):
    def test_idempotency_key_auto_generated_and_reused_across_retries(self) -> None:
        seen_keys: list[str] = []
        attempts = 0

        def handler(request: httpx.Request) -> httpx.Response:
            nonlocal attempts
            attempts += 1
            seen_keys.append(request.headers["Idempotency-Key"])
            if attempts < 3:
                return httpx.Response(
                    503,
                    headers={"Request-Id": f"req_{attempts}"},
                    json=make_error(
                        status=503,
                        code="capacity_unavailable",
                        message="try again",
                        retryable=True,
                        request_id=f"req_{attempts}",
                    ),
                )
            return httpx.Response(202, json=make_workspace(status="creating"))

        with patch("kibotos._transport.time.sleep") as mock_sleep, Kibotos(
            "kb_test",
            max_retries=3,
            transport=httpx.MockTransport(handler),
        ) as client:
            wks = client.workspaces.create(template="python-3.12")

        self.assertEqual(wks.status, "creating")
        self.assertEqual(attempts, 3)
        self.assertEqual(len(seen_keys), 3)
        self.assertEqual(len(set(seen_keys)), 1)
        # Verify auto-generated key is a valid UUID v4.
        parsed_uuid = uuid.UUID(seen_keys[0])
        self.assertEqual(parsed_uuid.version, 4)
        self.assertEqual(mock_sleep.call_count, 2)

    def test_explicit_idempotency_key_is_preserved(self) -> None:
        seen_key: str | None = None

        def handler(request: httpx.Request) -> httpx.Response:
            nonlocal seen_key
            seen_key = request.headers.get("Idempotency-Key")
            return httpx.Response(202, json=make_workspace(status="creating"))

        with Kibotos("kb_test", transport=httpx.MockTransport(handler)) as client:
            client.workspaces.create(template="python-3.12", idempotency_key="custom-idem-key-123")

        self.assertEqual(seen_key, "custom-idem-key-123")

    def test_rate_limit_honors_retry_after_header(self) -> None:
        attempts = 0

        def handler(request: httpx.Request) -> httpx.Response:
            nonlocal attempts
            attempts += 1
            if attempts == 1:
                return httpx.Response(
                    429,
                    headers={"Retry-After": "1.25", "Request-Id": "req_rl"},
                    json=make_error(
                        status=429,
                        code="rate_limited",
                        message="Slow down",
                        retryable=True,
                        request_id="req_rl",
                    ),
                )
            return httpx.Response(200, json=make_workspace())

        with patch("kibotos._transport.time.sleep") as mock_sleep, Kibotos(
            "kb_test",
            max_retries=2,
            transport=httpx.MockTransport(handler),
        ) as client:
            wks = client.workspaces.get("wks_01")

        self.assertEqual(wks.id, "wks_01")
        mock_sleep.assert_called_once_with(1.25)

    def test_parse_retry_after_http_date(self) -> None:
        future = datetime.now(timezone.utc) + timedelta(seconds=10)
        header = format_datetime(future, usegmt=True)
        delay = parse_retry_after(header)
        self.assertIsNotNone(delay)
        assert delay is not None
        self.assertGreaterEqual(delay, 5.0)
        self.assertLessEqual(delay, 12.0)

    def test_retryable_409_operation_in_progress_retries(self) -> None:
        attempts = 0

        def handler(request: httpx.Request) -> httpx.Response:
            nonlocal attempts
            attempts += 1
            if attempts == 1:
                return httpx.Response(
                    409,
                    json=make_error(
                        status=409,
                        code="operation_in_progress",
                        message="Another operation is running",
                        retryable=True,
                    ),
                )
            return httpx.Response(202, json=make_workspace(status="stopping"))

        with (
            patch("kibotos._transport.time.sleep"),
            Kibotos("kb_test", max_retries=2, transport=httpx.MockTransport(handler)) as client,
        ):
            wks = client.workspaces.stop("wks_01")

        self.assertEqual(attempts, 2)
        self.assertEqual(wks.status, "stopping")

    def test_non_retryable_error_does_not_retry(self) -> None:
        attempts = 0

        def handler(request: httpx.Request) -> httpx.Response:
            nonlocal attempts
            attempts += 1
            return httpx.Response(
                409,
                json=make_error(
                    status=409,
                    code="invalid_state",
                    message="Workspace is already stopped",
                    retryable=False,
                    request_id="req_conflict",
                    details={"current_status": "stopped"},
                ),
            )

        with (
            Kibotos("kb_test", max_retries=3, transport=httpx.MockTransport(handler)) as client,
            self.assertRaises(ConflictError) as ctx,
        ):
            client.workspaces.stop("wks_01")

        self.assertEqual(attempts, 1)
        err = ctx.exception
        self.assertEqual(err.status, 409)
        self.assertEqual(err.code, "invalid_state")
        self.assertEqual(err.request_id, "req_conflict")
        self.assertFalse(err.retryable)
        self.assertEqual(err.details, {"current_status": "stopped"})
        self.assertIn("req_conflict", str(err))

    def test_error_hierarchy_mapping(self) -> None:
        cases = [
            (401, "unauthenticated", False, AuthenticationError),
            (403, "quota_exceeded", False, PermissionDeniedError),
            (404, "workspace_not_found", False, NotFoundError),
            (408, "wait_timeout", True, WaitTimeoutError),
            (409, "invalid_state", False, ConflictError),
            (409, "unexpected_status", False, UnexpectedStatusError),
            (429, "rate_limited", True, RateLimitError),
            (500, "internal_error", True, APIError),
        ]
        for status, code, retryable, expected_cls in cases:
            with self.subTest(status=status, code=code):
                transport = httpx.MockTransport(
                    lambda req, s=status, c=code, r=retryable: httpx.Response(
                        s,
                        headers={"Retry-After": "3"} if s == 429 else {},
                        json=make_error(status=s, code=c, retryable=r, request_id="req_map"),
                    )
                )
                with (
                    Kibotos("kb_test", max_retries=0, transport=transport) as client,
                    self.assertRaises(expected_cls) as ctx,
                ):
                    client.workspaces.get("wks_01")
                err = ctx.exception
                self.assertIsInstance(err, KibotosError)
                self.assertIsInstance(err, APIError)
                self.assertEqual(err.status, status)
                self.assertEqual(err.code, code)
                self.assertEqual(err.request_id, "req_map")
                if isinstance(err, RateLimitError):
                    self.assertEqual(err.retry_after, 3.0)

    def test_network_error_retries_then_raises_connection_error(self) -> None:
        attempts = 0

        def handler(request: httpx.Request) -> httpx.Response:
            nonlocal attempts
            attempts += 1
            raise httpx.ConnectError("connection refused", request=request)

        with (
            patch("kibotos._transport.time.sleep") as mock_sleep,
            Kibotos("kb_test", max_retries=2, transport=httpx.MockTransport(handler)) as client,
            self.assertRaises(APIConnectionError) as ctx,
        ):
            client.zones.list()

        self.assertEqual(attempts, 3)
        self.assertEqual(mock_sleep.call_count, 2)
        self.assertIsInstance(ctx.exception.original_error, httpx.ConnectError)


def _api(status: int, code: str, **kw: object) -> APIError:
    return APIError("m", status=status, code=code, **kw)  # type: ignore[arg-type]


class TestPredicates(unittest.TestCase):
    def test_predicate_table(self) -> None:
        cases: list[tuple[str, APIError, bool]] = [
            ("is_not_found", _api(404, "x"), True),
            ("is_not_found", _api(400, "file_not_found"), True),
            ("is_not_found", _api(409, "invalid_state"), False),
            ("is_unauthenticated", _api(401, "x"), True),
            ("is_unauthenticated", _api(400, "unauthenticated"), True),
            ("is_unauthenticated", _api(403, "x"), False),
            ("is_rate_limited", _api(429, "x"), True),
            ("is_rate_limited", _api(400, "rate_limited"), True),
            ("is_rate_limited", _api(500, "x"), False),
            ("is_wait_timeout", _api(408, "x"), True),
            ("is_wait_timeout", _api(400, "wait_timeout"), True),
            ("is_wait_timeout", _api(409, "x"), False),
            ("is_unexpected_status", _api(409, "unexpected_status"), True),
            ("is_unexpected_status", _api(409, "x"), False),
            ("is_retryable", _api(503, "x", retryable=True), True),
            ("is_retryable", _api(503, "x"), False),
            ("is_storage_full", _api(507, "x"), True),
            ("is_storage_full", _api(400, "storage_full"), True),
            ("is_storage_full", _api(400, "x"), False),
            ("is_capability_unavailable", _api(501, "x"), True),
            ("is_capability_unavailable", _api(400, "capability_unavailable"), True),
            ("is_capability_unavailable", _api(400, "x"), False),
            ("is_template_unavailable", _api(409, "template_unavailable"), True),
            ("is_template_unavailable", _api(409, "pack_unavailable"), False),
            ("is_pack_unavailable", _api(409, "pack_unavailable"), True),
            ("is_pack_unavailable", _api(409, "x"), False),
            ("is_resource_in_use", _api(409, "resource_in_use"), True),
            ("is_resource_in_use", _api(409, "x"), False),
            ("is_invalid_state", _api(409, "invalid_state"), True),
            ("is_invalid_state", _api(409, "x"), False),
            ("is_resource_exhausted", _api(409, "resource_exhausted"), True),
            ("is_resource_exhausted", _api(409, "x"), False),
            ("is_operation_in_progress", _api(409, "operation_in_progress"), True),
            ("is_operation_in_progress", _api(409, "x"), False),
            ("is_capacity_unavailable", _api(503, "capacity_unavailable"), True),
            ("is_capacity_unavailable", _api(503, "x"), False),
            ("is_permission_denied", _api(403, "x"), True),
            ("is_permission_denied", _api(400, "permission_denied"), True),
            ("is_permission_denied", _api(401, "x"), False),
            ("is_conflict", _api(409, "x"), True),
            ("is_conflict", _api(400, "x"), False),
        ]
        for name, err, want in cases:
            fn = getattr(kerrors, name)
            with self.subTest(name=name, status=err.status, code=err.code):
                self.assertIs(fn(err), want)
                self.assertFalse(fn(ValueError("nope")))
                self.assertFalse(fn(None))

    def test_predicates_walk_cause_chain_and_are_cycle_safe(self) -> None:
        inner = _api(409, "invalid_state", details={"volume": {"id": "v", "status": "lost"}})
        try:
            try:
                raise inner
            except APIError as exc:
                raise RuntimeError("wrapped") from exc
        except RuntimeError as wrapped:
            self.assertTrue(kerrors.is_invalid_state(wrapped))
            self.assertTrue(kerrors.has_error_code(wrapped, "x", "invalid_state"))
            self.assertFalse(kerrors.has_error_code(wrapped, "x"))
            snap = resource_from_error(wrapped)
            assert snap is not None
            self.assertEqual((snap.kind, snap.id), ("volume", "v"))

        a, b = RuntimeError("a"), RuntimeError("b")
        a.__cause__, b.__cause__ = b, a
        self.assertFalse(kerrors.is_conflict(a))
        self.assertIsNone(resource_from_error(a))
        # Chain deeper than the walk cap is not followed.
        head: BaseException = _api(409, "x")
        for _ in range(100):
            wrapper = RuntimeError("w")
            wrapper.__cause__ = head
            head = wrapper
        self.assertFalse(kerrors.is_conflict(head))

    def test_resource_from_error_none_without_details(self) -> None:
        self.assertIsNone(resource_from_error(_api(404, "x")))
        self.assertIsNone(resource_from_error(None))

    def test_wait_timeout_is_wait_timeout_even_with_odd_code(self) -> None:
        err = WaitTimeoutError("m", status=200, code="odd")
        self.assertTrue(kerrors.is_wait_timeout(err))


if __name__ == "__main__":
    unittest.main()
