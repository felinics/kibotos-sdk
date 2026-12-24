from __future__ import annotations

import time
from typing import Any

import httpx2
import pytest

from kibotos import (
    APIConnectionError,
    APIError,
    AsyncKibotos,
    AuthenticationError,
    CapabilityUnavailableError,
    ConflictError,
    NotFoundError,
    PermissionDeniedError,
    RateLimitError,
    StorageFullError,
)
from kibotos.api import volumes, zones
from kibotos.models import CreateVolumeRequest

from ..fake import FILESYSTEM, Fake, NoAnswer, Reply, Request, failure, workspace
from .tools import client_for

WORKSPACES = "/v1/workspaces"
ZONES = Reply(200, {"data": [], "next_page_token": None})


def no_answer(_: Request) -> Reply:
    raise NoAnswer


@pytest.mark.parametrize("suffix", ["", "/", "/v1", "/v1/"])
async def test_the_base_url_may_lack_the_version(fake: Fake, suffix: str) -> None:
    fake.on("GET", "/v1/zones", ZONES)
    client = AsyncKibotos(api_key="kb_test", base_url=fake.url + suffix)
    assert client.base_url == f"{fake.url}/v1"
    await client.zones.list()


async def test_settings_from_the_environment(fake: Fake, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("KIBOTOS_API_KEY", " kb_env ")
    monkeypatch.setenv("KIBOTOS_API_URL", fake.url)
    fake.on("GET", "/v1/zones", ZONES)
    async with AsyncKibotos() as client:
        await client.zones.list()
        assert "kb_env" not in repr(client)
    assert fake.requests[0].headers["authorization"] == "Bearer kb_env"
    monkeypatch.delenv("KIBOTOS_API_KEY")
    with pytest.raises(ValueError, match="KIBOTOS_API_KEY"):
        AsyncKibotos()


async def test_the_argument_wins_over_the_environment(
    fake: Fake, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setenv("KIBOTOS_API_KEY", "kb_env")
    monkeypatch.setenv("KIBOTOS_API_URL", "https://variable.example/v1")
    assert AsyncKibotos().base_url == "https://variable.example/v1"
    fake.on("GET", "/v1/zones", ZONES, ZONES)
    client = AsyncKibotos(base_url=fake.url)
    assert client.base_url == f"{fake.url}/v1"
    await client.zones.list()
    # The operations of kibotos.api go to the same address.
    await client.call(zones.list_zones)
    monkeypatch.delenv("KIBOTOS_API_URL")
    assert AsyncKibotos().base_url == "https://api.kibo.to/v1"


async def test_calling_an_operation(fake: Fake) -> None:
    volume: dict[str, Any] = {
        "id": "vol_1",
        "name": None,
        "zone": "nrt-1",
        "status": "creating",
        "size_gib": 10,
        "labels": {},
        "attached_workspace_id": None,
        "failure": None,
        "created_at": "2026-01-01T00:00:00Z",
        "updated_at": "2026-01-01T00:00:00Z",
    }
    busy = Reply(503, failure("unavailable", retryable=True))
    fake.on("POST", "/v1/volumes", busy, Reply(202, volume), Reply(202, volume))
    fake.on("GET", "/v1/volumes/vol_1", Reply(404, failure("volume_not_found")))
    fake.on("DELETE", "/v1/volumes/vol_1", Reply(202, volume))
    client = client_for(fake, headers={"X-Extra": "1"})
    body = CreateVolumeRequest(size_gib=10, zone="nrt-1")
    created = await client.call(volumes.create_volume, body=body)
    assert (created.id, created.zone) == ("vol_1", "nrt-1")
    await client.call(volumes.create_volume, body=body, idempotency_key="mine")
    keys = [request.headers["idempotency-key"] for request in fake.requests]
    assert keys[0] == keys[1] != keys[2] == "mine"
    assert fake.requests[0].headers["x-extra"] == "1"
    assert fake.requests[0].json == {"size_gib": 10, "zone": "nrt-1"}
    with pytest.raises(NotFoundError) as error:
        await client.call(volumes.get_volume, "vol_1")
    assert error.value.code == "volume_not_found"
    await client.call(volumes.delete_volume, "vol_1")
    assert "idempotency-key" not in fake.requests[-1].headers


async def test_headers(fake: Fake) -> None:
    fake.on("GET", "/v1/zones", ZONES)
    fake.rpc(f"{FILESYSTEM}/Remove", Reply(200, {}))
    client = client_for(fake, organization="org_1", headers={"X-Extra": "1"})
    await client.zones.list()
    await client.workspaces.ref("wks_1").files.remove("/a")
    listing, session, removal = fake.requests
    for request in (listing, session):
        assert request.headers["x-kibotos-organization"] == "org_1"
        assert request.headers["x-extra"] == "1"
        assert request.headers["authorization"] == "Bearer kb_test"
    assert not {"x-kibotos-organization", "x-extra"} & set(removal.headers)
    assert removal.headers["authorization"] == "Bearer secret-1"
    assert all(r.headers["user-agent"].startswith("kibotos-python/") for r in fake.requests)


async def test_every_attempt_has_the_same_key(fake: Fake) -> None:
    fake.on(
        "POST",
        WORKSPACES,
        no_answer,
        Reply(503, failure("unavailable", retryable=True)),
        Reply(202, workspace(status="creating")),
        Reply(202, workspace(status="creating")),
    )
    client = client_for(fake)
    await client.workspaces.create("python-3.12", wait=False)
    await client.workspaces.create("python-3.12", wait=False, idempotency_key="mine")
    keys = [request.headers["idempotency-key"] for request in fake.requests]
    assert keys[0] == keys[1] == keys[2]
    assert keys[3] == "mine"


async def test_retries_end(fake: Fake) -> None:
    fake.on("GET", "/v1/zones", *[Reply(503, failure("unavailable", retryable=True))] * 3)
    with pytest.raises(APIError) as error:
        await client_for(fake, max_retries=2).zones.list()
    assert (error.value.status, error.value.retryable) == (503, True)
    assert len(fake.requests) == 3


@pytest.mark.parametrize("status", [429, 503])
async def test_retry_after(fake: Fake, status: int) -> None:
    busy = Reply(status, failure("unavailable", retryable=True), {"retry-after": "0.3"})
    fake.on("GET", "/v1/zones", busy, ZONES)
    start = time.monotonic()
    await client_for(fake).zones.list()
    assert time.monotonic() - start >= 0.3


@pytest.mark.parametrize(
    ("status", "code", "kind"),
    [
        (400, "invalid_request", APIError),
        (401, "unauthenticated", AuthenticationError),
        (403, "quota_exceeded", PermissionDeniedError),
        (404, "workspace_not_found", NotFoundError),
        (409, "invalid_state", ConflictError),
        (429, "rate_limited", RateLimitError),
        (501, "capability_unavailable", CapabilityUnavailableError),
        (507, "storage_full", StorageFullError),
    ],
)
async def test_errors(fake: Fake, status: int, code: str, kind: type[APIError]) -> None:
    fake.on("GET", f"{WORKSPACES}/wks_1", Reply(status, failure(code, details={"a": 1})))
    with pytest.raises(kind) as error:
        await client_for(fake).workspaces.get("wks_1")
    assert type(error.value) is kind
    assert (error.value.status, error.value.code) == (status, code)
    assert (error.value.request_id, error.value.details) == ("req_1", {"a": 1})
    assert str(error.value) == f"[{status} {code}] it is {code} (request_id=req_1)"


async def test_an_error_that_is_not_from_the_api(fake: Fake) -> None:
    fake.on("GET", "/v1/zones", Reply(502, b"<html>", {"request-id": "req_9"}), ZONES)
    await client_for(fake).zones.list()
    fake.on("GET", "/v1/zones", Reply(403, b"<html>", {"request-id": "req_9"}))
    with pytest.raises(PermissionDeniedError, match="HTTP 403 Forbidden") as error:
        await client_for(fake).zones.list()
    assert (error.value.code, error.value.request_id) == ("http_error", "req_9")


@pytest.mark.parametrize("body", [b"<html>", b"[]", b'{"data": 5}', b"{}"])
async def test_an_answer_that_cannot_be_understood(fake: Fake, body: bytes) -> None:
    fake.on("GET", "/v1/zones", Reply(200, body))
    with pytest.raises(APIError) as error:
        await client_for(fake).zones.list()
    assert error.value.code == "invalid_response"


async def test_a_redirect_is_not_followed(fake: Fake) -> None:
    fake.on("GET", "/v1/zones", Reply(302, b"", {"location": f"{fake.url}/elsewhere"}))
    with pytest.raises(APIError, match="302"):
        await client_for(fake).zones.list()


async def test_no_connection() -> None:
    client = AsyncKibotos(api_key="kb_test", base_url="http://127.0.0.1:1", max_retries=0)
    with pytest.raises(APIConnectionError, match="Connection failed") as error:
        await client.zones.list()
    assert not error.value.sent
    assert isinstance(error.value.__cause__, httpx2.ConnectError)


async def test_the_time_limit(fake: Fake) -> None:
    def slow(_: Request) -> Reply:
        time.sleep(0.5)
        return ZONES

    fake.on("GET", "/v1/zones", slow)
    with pytest.raises(APIConnectionError, match=r"timed out after 0\.1 seconds") as error:
        await client_for(fake, timeout=0.1, max_retries=0).zones.list()
    assert error.value.timed_out


async def test_an_own_http_client(fake: Fake) -> None:
    fake.on("GET", "/v1/zones", ZONES, ZONES)
    async with httpx2.AsyncClient(headers={"X-Mine": "1"}) as own:
        async with client_for(fake, http_client=own) as client:
            await client.zones.list()
        async with client_for(fake, http_client=own) as client:
            await client.zones.list()
    assert fake.requests[0].headers["x-mine"] == "1"


@pytest.mark.parametrize("id", ["", ".", ".."])
async def test_an_id_cannot_change_the_path(fake: Fake, id: str) -> None:
    with pytest.raises(ValueError, match="ID"):
        await client_for(fake).workspaces.get(id)
    assert not fake.requests


async def test_an_id_is_quoted(fake: Fake) -> None:
    fake.on("GET", f"{WORKSPACES}/a/../b?c", Reply(404, failure("workspace_not_found")))
    with pytest.raises(NotFoundError):
        await client_for(fake).workspaces.get("a/../b?c")
