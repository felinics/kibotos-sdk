# Written by scripts/sync.py from _async/test_processes.py. DO NOT EDIT.
from __future__ import annotations

import pytest

from kibotos import CommandError, ConflictError, KibotosError, NotFoundError, Process

from ..deployment import RUN, Deployment
from .tools import new_client, pause


def test_exec(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        script = "echo out; echo err >&2; pwd; echo $GREETING; exit 3"
        result = workspace.exec(["sh", "-c", script], cwd="/tmp", env={"GREETING": "hé"})
        assert (result.stdout, result.stderr) == ("out\n/tmp\nhé\n", "err\n")
        assert (result.exit_code, result.signal, result.truncated) == (3, None, False)
        assert result.termination_reason == "exited"
        assert (workspace.exec(["id", "-u"], user="root")).stdout == "0\n"
        with pytest.raises(CommandError) as error:
            workspace.exec(["false"], check=True)
        assert error.value.result.exit_code == 1


def test_a_relative_directory(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        name = f"{RUN}-cwd"
        if not workspace.files.exists(name):
            workspace.files.make_dir(name)
        home = (workspace.exec(["sh", "-c", "cd; pwd"])).stdout.strip()
        assert (workspace.exec(["pwd"], cwd=name)).stdout == f"{home}/{name}\n"


def test_exec_with_input(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        assert (workspace.exec(["cat"], stdin="hello")).stdout == "hello"
        data = bytes(range(256)) * 1000
        assert (workspace.exec(["cat"], stdin=data)).stdout_bytes == data
        assert (workspace.exec(["true"], stdin=data)).exit_code == 0


def test_exec_with_limits(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        result = workspace.exec(["sleep", "60"], timeout=0.5)
        assert (result.exit_code, result.termination_reason) == (None, "timed_out")
        result = workspace.exec(["seq", "1", "10000"], max_output=10)
        assert (result.stdout, result.truncated) == ("1\n2\n3\n4\n5\n", True)


def test_a_program_that_does_not_exist(shared: Deployment) -> None:
    with new_client() as client:
        with pytest.raises(KibotosError):
            client.workspaces.ref(shared.workspace.id).exec([f"/{RUN}"])


def test_spawn(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        process = workspace.spawn(["cat"], stdin=True)
        assert process.id
        assert process.pid > 0
        process.write("one\n")
        process.write(b"x" * 200_000)
        process.close_stdin()
        received = b"".join([chunk.data for chunk in process.output])
        assert received == b"one\n" + b"x" * 200_000
        assert process.offsets["stdout"] == 200_004
        assert (process.wait()).exit_code == 0


def test_signals(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        for end, number in (
            (Process.terminate, 15),
            (Process.kill, 9),
            (lambda process: process.signal("SIGTERM"), 15),
        ):
            process = workspace.spawn(["sleep", "60"])
            end(process)
            result = process.wait()
            assert (result.exit_code, result.signal) == (None, number)


def test_a_terminal(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        process = workspace.spawn(["sh"], pty={"rows": 24, "columns": 80})
        output = process.output

        def read_until(text: str) -> None:
            seen = ""
            for chunk in output:
                assert chunk.stream == "pty"
                seen += chunk.text
                if text in seen:
                    return
            raise AssertionError(f"{text!r} is not in {seen!r}")

        process.write("stty size\n")
        read_until("24 80")
        process.resize(30, 100)
        process.write("stty size\n")
        read_until("30 100")
        process.write("exit 4\n")
        assert (process.wait()).exit_code == 4


def test_attach(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        script = "echo one; sleep 1; echo two; sleep 1; echo three"
        process = workspace.spawn(["sh", "-c", script])
        for chunk in process.output:
            assert chunk.text == "one\n"
            break
        offsets = process.offsets
        process.detach()
        pause(1.2)
        again = workspace.attach(process.id, resume=offsets)
        assert again.pid == process.pid
        result = again.wait()
        assert (result.stdout, result.exit_code) == ("two\nthree\n", 0)

        process = workspace.spawn(["sleep", "60"])
        other = workspace.attach(process.pid)
        assert other.id == process.id
        other.kill()
        assert (other.wait()).signal == 9
        with pytest.raises(ConflictError):
            process.wait()
        with pytest.raises(NotFoundError):
            workspace.attach("00000000000000000000000000000000")
