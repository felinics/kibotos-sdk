from __future__ import annotations

import base64

import pytest

from kibotos import (
    APIConnectionError,
    AsyncProcess,
    CommandError,
    ConflictError,
    KibotosError,
    NotFoundError,
    RateLimitError,
)

from ..fake import (
    PROCESS,
    SESSIONS,
    Fake,
    NoAnswer,
    Reply,
    Request,
    Stream,
    attached,
    exited,
    output,
    rpc_failure,
)
from .tools import together, workspace_for

START, ATTACH = f"{PROCESS}/Start", f"{PROCESS}/Attach"
INPUT, CLOSE = f"{PROCESS}/SendInput", f"{PROCESS}/CloseStdin"
SIGNAL = f"{PROCESS}/SendSignal"
ID = "00000000000000aa"


def no_answer(_: Request) -> Reply:
    raise NoAnswer


async def test_exec_returns_the_output(fake: Fake) -> None:
    fake.rpc(
        START,
        Stream(
            [
                attached(),
                output("he", 0),
                {"heartbeat": {}},
                {"somethingNew": {"a": 1}},
                output("oh", 0, "stderr"),
                output("llo", 2),
                exited(3, unknown=1),
            ]
        ),
    )
    result = await workspace_for(fake).exec(
        ["sh", "-c", "x"], cwd="app", env={"A": "1"}, user="root", timeout=1.5
    )
    assert (result.exit_code, result.stdout, result.stderr) == (3, "hello", "oh")
    assert (result.signal, result.termination_reason, result.truncated) == (None, "exited", False)
    assert result.stdout_bytes == b"hello"
    assert fake.received(START)[0].message == {
        "argv": ["sh", "-c", "x"],
        "workingDirectory": "app",
        "environment": {"A": "1"},
        "user": "root",
        "timeoutMillis": "1500",
        "pipe": {"stdin": False},
    }
    assert fake.received(START)[0].headers["authorization"] == "Bearer secret-1"


async def test_a_process_that_was_ended_has_no_exit_code(fake: Fake) -> None:
    reason = "PROCESS_TERMINATION_REASON_TIMED_OUT"
    end = {"exited": {"exitCode": -1, "signal": 9, "terminationReason": reason}}
    fake.rpc(START, Stream([attached(), output("x", 0), end]), Stream([attached(), end]))
    workspace = workspace_for(fake)
    result = await workspace.exec(["sleep", "9"], timeout=1)
    assert (result.exit_code, result.signal, result.termination_reason) == (None, 9, "timed_out")
    with pytest.raises(CommandError, match="'sleep' timed_out") as error:
        await workspace.exec(["sleep", "9"], timeout=1, check=True)
    assert error.value.result.signal == 9


async def test_check(fake: Fake) -> None:
    fake.rpc(START, Stream([attached(), output("bad\n", 0, "stderr"), exited(2)]))
    with pytest.raises(CommandError, match="'make' exited with 2: bad") as error:
        await workspace_for(fake).exec(["make"], check=True)
    assert error.value.argv == ["make"]


async def test_exec_drops_output_beyond_the_limit(fake: Fake) -> None:
    fake.rpc(START, Stream([attached(), output("abc", 0), output("def", 3), exited()]))
    result = await workspace_for(fake).exec(["yes"], max_output=4)
    assert (result.stdout, result.truncated) == ("abcd", True)


async def test_exec_sends_the_input_while_it_reads(fake: Fake) -> None:
    data = b"x" * 100_000
    fake.always("POST", INPUT, lambda request: Reply(200, {}))
    fake.rpc(CLOSE, Reply(200, {}))

    def until_closed() -> None:
        while not fake.received(CLOSE):
            pass

    fake.rpc(START, Stream([attached(), until_closed, exited()]))
    await workspace_for(fake).exec(["cat"], stdin=data)
    parts = [base64.b64decode(request.json["data"]) for request in fake.received(INPUT)]
    assert b"".join(parts) == data
    assert max(map(len, parts)) == 65536
    writers = [request.json["writer"] for request in fake.received(INPUT)]
    assert [writer["offset"] for writer in writers] == ["0", "65536"]
    assert len({writer["id"] for writer in writers}) == 1
    assert fake.received(CLOSE)[0].json == {"execId": ID}


async def test_exec_ignores_that_the_process_does_not_read_its_input(fake: Fake) -> None:
    def until_input() -> None:
        while not fake.received(INPUT):
            pass

    fake.rpc(
        INPUT, Reply(400, rpc_failure("failed_precondition", "conflict", stage="using_process"))
    )
    fake.rpc(START, Stream([attached(), until_input, exited()]))
    result = await workspace_for(fake).exec(["true"], stdin="unread")
    assert result.exit_code == 0


async def test_exec_ends_the_process_when_the_input_cannot_be_sent(fake: Fake) -> None:
    def until_killed() -> None:
        while not fake.received(SIGNAL):
            pass

    fake.rpc(INPUT, Reply(403, rpc_failure("permission_denied", "permission_denied")))
    fake.rpc(SIGNAL, Reply(200, {}))
    fake.rpc(START, Stream([attached(), until_killed, exited()]))
    with pytest.raises(KibotosError, match="permission_denied"):
        await workspace_for(fake).exec(["cat"], stdin="data")
    assert fake.received(SIGNAL)[0].json["signal"] == "PROCESS_SIGNAL_SIGKILL"


async def test_a_broken_stream_goes_on_where_it_stopped(fake: Fake) -> None:
    fake.rpc(START, Stream([attached(), output("one", 0), output("err", 0, "stderr")], end=None))
    fake.rpc(
        ATTACH,
        no_answer,
        Stream(
            [
                attached({"stdout": 6, "stderr": 3}, starts={"stdout": 3}),
                # A part of it was received before.
                output("etwo", 2),
            ],
            end=None,
        ),
        Stream([attached({"stdout": 6, "stderr": 3}), exited()]),
    )
    result = await workspace_for(fake).exec(["work"])
    assert (result.stdout, result.stderr, result.truncated) == ("onetwo", "err", False)
    resumed = [request.message for request in fake.received(ATTACH)]
    assert resumed[0] == {
        "execId": ID,
        "resumeFrom": [
            {"channel": "OUTPUT_STREAM_STDOUT", "offset": "3"},
            {"channel": "OUTPUT_STREAM_STDERR", "offset": "3"},
        ],
    }
    assert resumed[1] == resumed[0]
    assert resumed[2]["resumeFrom"][0]["offset"] == "6"
    assert len(fake.received(START)) == 1


async def test_output_that_is_not_kept_any_more_is_reported(fake: Fake) -> None:
    fake.rpc(START, Stream([attached(), output("one", 0)], end=None))
    fake.rpc(
        ATTACH,
        Stream([attached({"stdout": 9}, starts={"stdout": 6}), output("six", 6), exited()]),
    )
    result = await workspace_for(fake).exec(["work"])
    assert (result.stdout, result.truncated) == ("onesix", True)


async def test_a_reader_that_fell_behind_comes_back(fake: Fake) -> None:
    behind = rpc_failure("resource_exhausted", "resource_exhausted", stage="streaming_process")
    fake.rpc(START, Stream([attached(), output("one", 0)], end={"error": behind}))
    fake.rpc(ATTACH, Stream([attached({"stdout": 3}), exited()]))
    assert (await workspace_for(fake).exec(["work"])).stdout == "one"


async def test_a_restart_of_the_workspace_ends_the_process(fake: Fake) -> None:
    def restart() -> None:
        fake.generation = 2

    revoked = rpc_failure("permission_denied", "session_revoked")
    fake.rpc(START, Stream([attached(), restart], end={"error": revoked}))
    fake.rpc(
        ATTACH,
        Reply(403, revoked),
        Reply(404, rpc_failure("not_found", "not_found")),
    )
    fake.rpc(SIGNAL, Reply(404, rpc_failure("not_found", "not_found")))
    with pytest.raises(ConflictError, match="was restarted") as error:
        await workspace_for(fake).exec(["work"])
    assert error.value.code == "workspace_restarted"


async def test_a_start_is_not_repeated_when_its_outcome_is_unknown(fake: Fake) -> None:
    fake.rpc(START, no_answer)
    with pytest.raises(APIConnectionError) as error:
        await workspace_for(fake).spawn(["work"])
    assert error.value.sent
    assert len(fake.received(START)) == 1


async def test_a_start_is_repeated_when_nothing_happened(fake: Fake) -> None:
    expired = rpc_failure("unauthenticated", "session_expired")
    many = rpc_failure("resource_exhausted", "resource_exhausted", retryable=True)
    fake.rpc(
        START,
        Stream([], end={"error": expired}),
        Reply(429, many),
        Stream([attached(), exited()]),
    )
    await workspace_for(fake).exec(["work"])
    used = [request.headers["authorization"] for request in fake.received(START)]
    assert used == ["Bearer secret-1", "Bearer secret-2", "Bearer secret-2"]


async def test_too_many_processes(fake: Fake) -> None:
    many = rpc_failure("resource_exhausted", "resource_exhausted")
    fake.rpc(START, Stream([], end={"error": many}))
    with pytest.raises(RateLimitError):
        await workspace_for(fake).exec(["work"])


async def test_spawn_and_read(fake: Fake) -> None:
    fake.rpc(START, Stream([attached(), output("a", 0), output("b", 1), exited()]))
    process = await workspace_for(fake).spawn(["work"], stdin=True)
    assert (process.id, process.pid) == (ID, 7)
    chunks = [chunk async for chunk in process.output]
    assert [(c.stream, c.data, c.text, c.offset) for c in chunks] == [
        ("stdout", b"a", "a", 0),
        ("stdout", b"b", "b", 1),
    ]
    assert process.offsets == {"stdout": 2, "stderr": 0}
    result = await process.wait()
    assert (result.exit_code, result.stdout) == (0, "")
    assert [chunk async for chunk in process.output] == []


async def test_reading_and_waiting_at_the_same_time(fake: Fake) -> None:
    parts = [output("x" * 1000, 1000 * i) for i in range(200)]
    fake.rpc(START, Stream([attached(), *parts, exited()]))
    process = await workspace_for(fake).spawn(["work"])

    async def read() -> int:
        return sum([len(chunk.data) async for chunk in process.output])

    size, result = await together(read, process.wait)
    assert size == 200_000
    assert result.exit_code == 0


async def test_a_terminal(fake: Fake) -> None:
    fake.rpc(START, Stream([attached({"pty": 0}), output("$ ", 0, "pty"), exited()]))
    fake.rpc(f"{PROCESS}/Resize", Reply(200, {}))
    fake.rpc(SIGNAL, Reply(200, {}), Reply(200, {}))
    process = await workspace_for(fake).spawn(["bash"], pty={"rows": 24, "columns": 80})
    await process.resize(30, 100)
    await process.terminate()
    await process.kill()
    assert (await process.wait()).stdout == "$ "
    assert fake.received(START)[0].message["pty"] == {"rows": 24, "columns": 80}
    assert fake.received(f"{PROCESS}/Resize")[0].json == {"execId": ID, "rows": 30, "columns": 100}
    signals = [request.json["signal"] for request in fake.received(SIGNAL)]
    assert signals == ["PROCESS_SIGNAL_SIGTERM", "PROCESS_SIGNAL_SIGKILL"]


async def spawned(fake: Fake, **more: object) -> AsyncProcess:
    fake.rpc(START, Stream([attached(**more), exited()]))  # type: ignore[arg-type]
    return await workspace_for(fake, max_retries=1).spawn(["cat"], stdin=True)


async def test_input_is_sent_again_with_the_same_position(fake: Fake) -> None:
    process = await spawned(fake)
    fake.rpc(INPUT, Reply(200, {"writerOffset": "2"}), no_answer, Reply(200, {"writerOffset": "4"}))
    await process.write("ab")
    await process.write("cd")
    first, broken, again = (request.json for request in fake.received(INPUT))
    assert broken == again
    assert (first["writer"]["offset"], again["writer"]["offset"]) == ("0", "2")
    assert first["writer"]["id"] == again["writer"]["id"]


async def test_much_input_is_sent_in_parts(fake: Fake) -> None:
    process = await spawned(fake)
    fake.rpc(INPUT, *[Reply(200, {})] * 4)
    await process.write(b"x" * 150_000)
    await process.write("y")
    sent = [request.json for request in fake.received(INPUT)]
    assert [len(base64.b64decode(part["data"])) for part in sent] == [65536, 65536, 18928, 1]
    assert [part["writer"]["offset"] for part in sent] == ["0", "65536", "131072", "150000"]


async def test_input_after_a_failure_does_not_rely_on_what_was_written(fake: Fake) -> None:
    process = await spawned(fake)
    fake.rpc(INPUT, no_answer, no_answer, Reply(200, {"writerOffset": "2"}))
    with pytest.raises(APIConnectionError):
        await process.write("ab")
    await process.write("cd")
    lost, _, new = (request.json["writer"] for request in fake.received(INPUT))
    assert new["offset"] == "0"
    assert new["id"] != lost["id"]


async def test_input_with_positions_that_count_everything(fake: Fake) -> None:
    process = await spawned(fake, writers=False, inputOffset="0")
    fake.rpc(INPUT, no_answer, Reply(200, {"inputOffset": "2"}), Reply(200, {"inputOffset": "3"}))
    await process.write("ab")
    await process.write("c")
    assert [request.json["inputOffset"] for request in fake.received(INPUT)] == ["0", "0", "2"]


async def test_input_without_positions_is_sent_once(fake: Fake) -> None:
    process = await spawned(fake, writers=False)
    fake.rpc(INPUT, no_answer)
    with pytest.raises(APIConnectionError):
        await process.write("ab")
    assert set(fake.received(INPUT)[0].json) == {"execId", "data"}


async def test_attach(fake: Fake) -> None:
    fake.rpc(f"{PROCESS}/Lookup", Reply(200, {"execId": ID}))
    fake.rpc(
        ATTACH,
        Stream([attached({"stdout": 5}, inputOffset="3"), output("new", 5), exited()]),
        Stream([attached({"stdout": 5}, starts={"stdout": 1}), output("old", 1), exited()]),
    )
    workspace = workspace_for(fake)
    process = await workspace.attach(7)
    assert (await process.wait()).stdout == "new"
    process = await workspace.attach(ID, resume={"stdout": 1})
    assert (await process.wait()).stdout == "old"
    first, second = (request.message for request in fake.received(ATTACH))
    assert first == {"execId": ID}
    assert second["resumeFrom"] == [{"channel": "OUTPUT_STREAM_STDOUT", "offset": "1"}]


async def test_attach_to_an_unknown_process(fake: Fake) -> None:
    fake.rpc(ATTACH, Stream([], end={"error": rpc_failure("not_found", "not_found")}))
    with pytest.raises(NotFoundError):
        await workspace_for(fake).attach(ID)


async def test_detach(fake: Fake) -> None:
    fake.rpc(START, Stream([attached(), output("a", 0), output("b", 1), exited()]))
    process = await workspace_for(fake).spawn(["work"])
    await process.detach()
    assert [chunk async for chunk in process.output] == []
    with pytest.raises(KibotosError, match="detached"):
        await process.wait()


@pytest.mark.parametrize(
    ("arguments", "error"),
    [
        ({"argv": "ls -l"}, TypeError),
        ({"argv": []}, ValueError),
        ({"argv": ["ls"], "timeout": 0}, ValueError),
        ({"argv": ["ls"], "stdin": 5}, TypeError),
    ],
)
async def test_wrong_arguments(fake: Fake, arguments: dict, error: type[Exception]) -> None:  # type: ignore[type-arg]
    with pytest.raises(error):
        await workspace_for(fake).exec(**arguments)
    assert not fake.received(SESSIONS)


async def test_unknown_signal(fake: Fake) -> None:
    process = await spawned(fake)
    with pytest.raises(ValueError, match="only SIGTERM and SIGKILL"):
        await process.signal("SIGHUP")
