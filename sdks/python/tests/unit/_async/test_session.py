from __future__ import annotations

import datetime

import pytest

from kibotos import AuthenticationError, ConflictError, KibotosError

from ..fake import FILESYSTEM, SESSIONS, Fake, Reply, Request, failure, file_failure, rpc_failure
from .tools import client_for, together, workspace_for

STAT = f"{FILESYSTEM}/Stat"
ENTRY = Reply(200, {"entry": {"path": "/a", "name": "a", "type": "ENTRY_TYPE_FILE"}})
EXPIRED = Reply(401, rpc_failure("unauthenticated", "session_expired"))


def expiry(seconds: float) -> str:
    now = datetime.datetime.now(datetime.timezone.utc)
    return (now + datetime.timedelta(seconds=seconds)).isoformat()


async def test_calls_at_the_same_time_share_one_session(fake: Fake) -> None:
    workspace = workspace_for(fake)
    fake.rpc(STAT, *[ENTRY] * 8)
    await together(*[lambda: workspace.files.stat("/a")] * 8)
    assert fake.sessions == 1
    assert fake.received(SESSIONS)[0].json == {}


async def test_calls_at_the_same_time_replace_a_refused_session_once(fake: Fake) -> None:
    workspace = workspace_for(fake)

    def answer(request: Request) -> Reply:
        return EXPIRED if request.headers["authorization"] == "Bearer secret-1" else ENTRY

    fake.always("POST", STAT, answer)
    await together(*[lambda: workspace.files.stat("/a")] * 8)
    assert fake.sessions == 2


async def test_a_session_is_renewed_before_it_expires(
    fake: Fake, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr("kibotos._session._SHORTEST_USE", 0.0)
    fake.expires_at = expiry(0)
    fake.always("POST", STAT, ENTRY)
    workspace = workspace_for(fake)
    await workspace.files.stat("/a")
    fake.expires_at = expiry(3600)
    await workspace.files.stat("/a")
    await workspace.files.stat("/a")
    first, renewal = fake.received(SESSIONS)
    assert renewal.json == {"expected_generation": 1}
    assert first.headers["idempotency-key"] != renewal.headers["idempotency-key"]


async def test_a_renewal_after_a_restart_begins_anew(
    fake: Fake, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr("kibotos._session._SHORTEST_USE", 0.0)
    fake.expires_at = expiry(0)
    fake.always("POST", STAT, ENTRY)
    workspace = workspace_for(fake)
    await workspace.files.stat("/a")
    fake.on("POST", SESSIONS, Reply(409, failure("conflict")))
    await workspace.files.stat("/a")
    assert [request.json for request in fake.received(SESSIONS)] == [
        {},
        {"expected_generation": 1},
        {},
    ]


async def test_a_clock_that_is_wrong_does_not_cause_a_session_for_every_call(fake: Fake) -> None:
    fake.expires_at = expiry(-86400)
    fake.always("POST", STAT, ENTRY)
    workspace = workspace_for(fake)
    await workspace.files.stat("/a")
    await workspace.files.stat("/a")
    assert fake.sessions == 1


async def test_a_session_is_replaced_once_per_call(fake: Fake) -> None:
    fake.rpc(STAT, EXPIRED, EXPIRED)
    with pytest.raises(AuthenticationError) as error:
        await workspace_for(fake).files.stat("/a")
    assert error.value.reason == "session_expired"
    assert fake.sessions == 2


async def test_a_file_transfer_replaces_a_refused_session(fake: Fake) -> None:
    fake.on(
        "GET",
        "/v1/files",
        Reply(403, file_failure("permission_denied", "session_revoked")),
        Reply(200, b"hi", {"etag": '"1"'}),
    )
    assert await workspace_for(fake).files.read("/a") == b"hi"
    assert fake.sessions == 2


async def test_a_workspace_that_is_not_running(fake: Fake) -> None:
    fake.on("POST", SESSIONS, Reply(409, failure("invalid_state")))
    with pytest.raises(ConflictError) as error:
        await workspace_for(fake).files.stat("/a")
    assert error.value.code == "invalid_state"


async def test_the_credential_does_not_show_up_in_errors(fake: Fake) -> None:
    fake.rpc(STAT, Reply(500, rpc_failure("internal", "internal")))
    workspace = workspace_for(fake, max_retries=0)
    with pytest.raises(KibotosError) as error:
        await workspace.files.stat("/a")
    session = await workspace._plane.session()
    assert session.credential == "secret-1"
    for text in (str(error.value), repr(error.value), repr(session), repr(workspace)):
        assert "secret" not in text


async def test_the_credential_needs_tls(fake: Fake) -> None:
    client = client_for(fake)
    workspace = client.workspaces.ref("wks_1")
    # As if the API itself had been reached with TLS.
    workspace._plane.insecure = False
    with pytest.raises(KibotosError, match="without TLS"):
        await workspace.files.stat("/a")


async def test_a_redirect_is_not_followed(fake: Fake) -> None:
    fake.on("GET", "/v1/files", Reply(307, b"", {"location": f"{fake.url}/elsewhere"}))
    with pytest.raises(KibotosError, match="307"):
        await workspace_for(fake).files.read("/a")
    assert not fake.received("/elsewhere", "GET")


async def test_starting_and_stopping_ends_the_sessions(fake: Fake) -> None:
    from ..fake import workspace as data

    fake.always("POST", STAT, ENTRY)
    fake.on("POST", "/v1/workspaces/wks_1/stop", Reply(202, data(status="stopping")))
    workspace = workspace_for(fake)
    await workspace.files.stat("/a")
    await workspace.stop(wait=False)
    await workspace.files.stat("/a")
    assert [request.json for request in fake.received(SESSIONS)] == [{}, {}]
