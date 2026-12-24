from __future__ import annotations

import datetime

import pytest

from kibotos import (
    APIConnectionError,
    AuthenticationError,
    ConflictError,
    KibotosError,
    ServiceTarget,
)

from ..fake import (
    DESKTOP,
    FILESYSTEM,
    PROCESS,
    SESSIONS,
    Fake,
    NoAnswer,
    Reply,
    Request,
    Stream,
    attached,
    exited,
    failure,
    file_failure,
    output,
    rpc_failure,
)
from ..fake import workspace as data
from .tools import client_for, together, workspace_for

STAT = f"{FILESYSTEM}/Stat"
ENTRY = Reply(200, {"entry": {"path": "/a", "name": "a", "type": "ENTRY_TYPE_FILE"}})
EXPIRED = Reply(401, rpc_failure("unauthenticated", "session_expired"))


def expiry(seconds: float) -> str:
    now = datetime.datetime.now(datetime.UTC)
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
    session = await workspace.session.credential()
    assert session.credential == "secret-1"
    for value in (error.value, session, workspace, workspace.session, [session]):
        assert "secret" not in f"{value} {value!r}"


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
    fake.always("POST", STAT, ENTRY)
    fake.on("POST", "/v1/workspaces/wks_1/stop", Reply(202, data(status="stopping")))
    workspace = workspace_for(fake)
    await workspace.files.stat("/a")
    await workspace.stop(wait=False)
    await workspace.files.stat("/a")
    assert [request.json for request in fake.received(SESSIONS)] == [{}, {}]


# Sessions the user sees

RESTARTED = [
    Reply(409, failure("conflict")),
    # A workspace that is available could only refuse because of the generation.
    Reply(409, failure("invalid_state", details={"current_status": "available"})),
]


def bearers(fake: Fake, path: str) -> list[str]:
    return [r.headers["authorization"].removeprefix("Bearer ") for r in fake.received(path)]


async def test_the_workspace_uses_its_own_session(fake: Fake) -> None:
    fake.always("POST", STAT, ENTRY)
    workspace = workspace_for(fake)
    assert workspace.session is workspace.session
    assert workspace.files is workspace.session.files
    assert workspace.desktop is workspace.session.desktop
    assert fake.sessions == 0
    await workspace.files.stat("/a")
    await workspace.session.files.stat("/a")
    assert (await workspace.session.credential()).credential == "secret-1"
    assert fake.sessions == 1


async def test_an_opened_session_is_independent(fake: Fake) -> None:
    fake.always("POST", STAT, ENTRY)
    fake.always("POST", f"{PROCESS}/Start", Stream([attached(), output("x", 0), exited()]))
    workspace = workspace_for(fake)
    session = await workspace.open_session()
    assert fake.sessions == 1
    assert session is not workspace.session
    assert (await session.exec(["true"])).stdout == "x"
    assert (await workspace.exec(["true"])).stdout == "x"
    await workspace.session.files.stat("/a")
    await session.files.stat("/a")
    await (await workspace.open_session()).files.stat("/a")
    assert bearers(fake, f"{PROCESS}/Start") == ["secret-1", "secret-2"]
    assert bearers(fake, STAT) == ["secret-2", "secret-1", "secret-3"]


async def test_opening_a_session_fails_at_once(fake: Fake) -> None:
    fake.on("POST", SESSIONS, Reply(409, failure("invalid_state")))
    with pytest.raises(ConflictError) as error:
        await workspace_for(fake).open_session()
    assert error.value.code == "invalid_state"


@pytest.mark.parametrize("answer", RESTARTED)
async def test_a_restart_ends_an_opened_session_only(fake: Fake, answer: Reply) -> None:
    fake.always("POST", STAT, ENTRY)
    workspace = workspace_for(fake)
    session = await workspace.open_session()
    await session.files.stat("/a")
    await workspace.files.stat("/a")

    fake.generation = 2
    fake.rpc(STAT, EXPIRED)
    await workspace.files.stat("/a")
    assert (await workspace.session.credential()).generation == 2

    for _ in range(2):
        fake.rpc(STAT, EXPIRED)
        fake.on("POST", SESSIONS, answer)
        with pytest.raises(ConflictError, match="open_session") as error:
            await session.files.stat("/a")
        assert error.value.code == "workspace_restarted"
        assert fake.received(SESSIONS)[-1].json == {"expected_generation": 1}
    # The one for a port belongs to the same execution.
    fake.on("POST", SESSIONS, answer)
    with pytest.raises(ConflictError) as error:
        await session.credential({"tcp_port": 80})
    assert error.value.code == "workspace_restarted"


async def test_an_opened_session_of_a_stopped_workspace(fake: Fake) -> None:
    session = await workspace_for(fake).open_session()
    fake.rpc(STAT, EXPIRED)
    stopped = failure("invalid_state", details={"current_status": "stopped"})
    fake.on("POST", SESSIONS, Reply(409, stopped))
    with pytest.raises(ConflictError) as error:
        await session.files.stat("/a")
    assert error.value.code == "invalid_state"


async def test_an_opened_session_is_renewed(fake: Fake, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr("kibotos._session._SHORTEST_USE", 0.0)
    fake.expires_at = expiry(0)
    fake.always("POST", STAT, ENTRY)
    session = await workspace_for(fake).open_session()
    fake.expires_at = expiry(3600)
    await session.files.stat("/a")
    fake.rpc(STAT, EXPIRED)
    await session.files.stat("/a")
    renewal = {"expected_generation": 1}
    assert [request.json for request in fake.received(SESSIONS)] == [{}, renewal, renewal]
    assert bearers(fake, STAT) == ["secret-2", "secret-2", "secret-3"]


async def test_renew(fake: Fake) -> None:
    fake.always("POST", STAT, ENTRY)
    workspace = workspace_for(fake)
    for session in (workspace.session, await workspace.open_session()):
        before = await session.credential()
        after = await session.renew()
        assert after.credential != before.credential
        assert await session.credential() == after
        await session.files.stat("/a")
        assert bearers(fake, STAT)[-1] == after.credential


async def test_what_a_credential_says(fake: Fake) -> None:
    session = await workspace_for(fake).open_session()
    credential = await session.credential()
    assert (credential.id, credential.workspace_id) == ("ses_1", "wks_1")
    assert (credential.endpoint, credential.credential) == (fake.url, "secret-1")
    assert (credential.generation, credential.scopes) == (1, ["files:read"])
    assert credential.expires_at == datetime.datetime(2099, 1, 1, tzinfo=datetime.UTC)
    assert session.workspace_id == "wks_1"


async def test_a_credential_for_connections_names_the_service(fake: Fake) -> None:
    session = workspace_for(fake).session
    first = await session.credential({"tcp_port": 80})
    assert await session.credential(ServiceTarget(tcp_port=80, tcp_family="ipv4")) is first
    assert await session.renew({"tcp_port": 80}) is not first
    await session.credential({"tcp_port": 80, "tcp_family": "ipv6"})
    await session.credential({"unix_path": "/run/kibotos/services/a.sock"})
    ipv4 = {"service_targets": [{"tcp_family": "ipv4", "tcp_port": 80}]}
    assert [request.json for request in fake.received(SESSIONS)] == [
        ipv4,
        ipv4,
        {"service_targets": [{"tcp_family": "ipv6", "tcp_port": 80}]},
        {"service_targets": [{"unix_path": "/run/kibotos/services/a.sock"}]},
    ]
    for wrong in ({}, {"tcp_port": 0}, {"tcp_port": 80, "unix_path": "/a"}, {"unix_path": "a"}):
        with pytest.raises(ValueError):
            await session.credential(wrong)


async def test_the_generated_clients(fake: Fake) -> None:
    fake.rpc(STAT, EXPIRED, ENTRY)
    fake.rpc(f"{DESKTOP}/Screenshot", Reply(200, {"width": 3}))
    fake.rpc(f"{PROCESS}/Start", Stream([attached(), exited(4)]))
    session = await workspace_for(fake).open_session()
    answer = await session.rpc.filesystem.stat({"path": "/a"})
    assert answer.get("entry", {}).get("path") == "/a"
    assert fake.sessions == 2
    assert (await session.rpc.desktop.screenshot({})).get("width") == 3
    events = [e async for e in session.rpc.processes.start({"argv": ["false"], "pipe": {}})]
    assert events[-1].get("exited", {}).get("exitCode") == 4


# Requests of the user


async def test_an_own_request(fake: Fake) -> None:
    fake.on("PUT", "/v1/new", Reply(418, b"teapot", {"x-answer": "1"}))
    session = workspace_for(fake).session
    response = await session.request(
        "PUT", "/v1/new", params={"a": "b"}, headers={"X-Extra": "1"}, json={"c": 1}
    )
    assert (response.status_code, response.content) == (418, b"teapot")
    assert response.headers["x-answer"] == "1"
    request = fake.received("/v1/new", "PUT")[0]
    assert (request.query, request.json) == ({"a": ["b"]}, {"c": 1})
    assert request.headers["authorization"] == "Bearer secret-1"
    assert request.headers["x-extra"] == "1"


@pytest.mark.parametrize(
    "refusal",
    [
        Reply(401),
        Reply(403, file_failure("permission_denied", "session_revoked")),
        Reply(403, rpc_failure("permission_denied", "session_revoked")),
    ],
)
async def test_an_own_request_that_is_refused(fake: Fake, refusal: Reply) -> None:
    fake.on("POST", "/v1/new", refusal, Reply(200, b"yes"))
    session = workspace_for(fake).session
    assert (await session.request("POST", "/v1/new", content=b"a")).content == b"yes"
    assert [r.body for r in fake.received("/v1/new")] == [b"a", b"a"]
    assert bearers(fake, "/v1/new") == ["secret-1", "secret-2"]


async def test_an_own_request_does_not_leave_the_workspace(fake: Fake) -> None:
    session = workspace_for(fake).session
    for path in ("http://elsewhere.example/", "elsewhere", "@elsewhere.example/", ""):
        with pytest.raises(ValueError, match="path"):
            await session.request("GET", path)
    # This one is a path. The server of the test drops the second slash.
    fake.on("GET", "/elsewhere.example/a", Reply(200))
    assert (await session.request("GET", "//elsewhere.example/a")).status_code == 200
    fake.on("GET", "/v1/moved", Reply(307, b"", {"location": f"{fake.url}/elsewhere"}))
    assert (await session.request("GET", "/v1/moved")).status_code == 307
    assert not fake.received("/elsewhere", "GET")


async def test_an_own_request_is_only_repeated_when_that_is_harmless(fake: Fake) -> None:
    def no_answer(_: Request) -> Reply:
        raise NoAnswer

    fake.on("GET", "/v1/new", no_answer, Reply(200, b"yes"))
    fake.on("POST", "/v1/new", no_answer)
    session = workspace_for(fake).session
    assert (await session.request("GET", "/v1/new")).content == b"yes"
    with pytest.raises(APIConnectionError):
        await session.request("POST", "/v1/new")
