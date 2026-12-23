from __future__ import annotations

import pytest

from kibotos import AsyncProcess, CommandError, ConflictError, KibotosError, NotFoundError

from ..deployment import RUN, Deployment
from .tools import new_client, pause


async def test_exec(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        script = "echo out; echo err >&2; pwd; echo $GREETING; exit 3"
        result = await workspace.exec(["sh", "-c", script], cwd="/tmp", env={"GREETING": "hé"})
        assert (result.stdout, result.stderr) == ("out\n/tmp\nhé\n", "err\n")
        assert (result.exit_code, result.signal, result.truncated) == (3, None, False)
        assert result.termination_reason == "exited"
        assert (await workspace.exec(["id", "-u"], user="root")).stdout == "0\n"
        with pytest.raises(CommandError) as error:
            await workspace.exec(["false"], check=True)
        assert error.value.result.exit_code == 1


async def test_a_relative_directory(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        name = f"{RUN}-cwd"
        if not await workspace.files.exists(name):
            await workspace.files.make_dir(name)
        home = (await workspace.exec(["sh", "-c", "cd; pwd"])).stdout.strip()
        assert (await workspace.exec(["pwd"], cwd=name)).stdout == f"{home}/{name}\n"


async def test_exec_with_input(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        assert (await workspace.exec(["cat"], stdin="hello")).stdout == "hello"
        data = bytes(range(256)) * 1000
        assert (await workspace.exec(["cat"], stdin=data)).stdout_bytes == data
        assert (await workspace.exec(["true"], stdin=data)).exit_code == 0


async def test_exec_with_limits(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        result = await workspace.exec(["sleep", "60"], timeout=0.5)
        assert (result.exit_code, result.termination_reason) == (None, "timed_out")
        result = await workspace.exec(["seq", "1", "10000"], max_output=10)
        assert (result.stdout, result.truncated) == ("1\n2\n3\n4\n5\n", True)


async def test_a_program_that_does_not_exist(shared: Deployment) -> None:
    async with new_client() as client:
        with pytest.raises(KibotosError):
            await client.workspaces.ref(shared.workspace.id).exec([f"/{RUN}"])


async def test_spawn(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        process = await workspace.spawn(["cat"], stdin=True)
        assert process.id
        assert process.pid > 0
        await process.write("one\n")
        await process.write(b"x" * 200_000)
        await process.close_stdin()
        received = b"".join([chunk.data async for chunk in process.output])
        assert received == b"one\n" + b"x" * 200_000
        assert process.offsets["stdout"] == 200_004
        assert (await process.wait()).exit_code == 0


async def test_signals(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        for end, number in (
            (AsyncProcess.terminate, 15),
            (AsyncProcess.kill, 9),
            (lambda process: process.signal("SIGTERM"), 15),
        ):
            process = await workspace.spawn(["sleep", "60"])
            await end(process)
            result = await process.wait()
            assert (result.exit_code, result.signal) == (None, number)


async def test_a_terminal(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        process = await workspace.spawn(["sh"], pty={"rows": 24, "columns": 80})
        output = process.output

        async def read_until(text: str) -> None:
            seen = ""
            async for chunk in output:
                assert chunk.stream == "pty"
                seen += chunk.text
                if text in seen:
                    return
            raise AssertionError(f"{text!r} is not in {seen!r}")

        await process.write("stty size\n")
        await read_until("24 80")
        await process.resize(30, 100)
        await process.write("stty size\n")
        await read_until("30 100")
        await process.write("exit 4\n")
        assert (await process.wait()).exit_code == 4


async def test_attach(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.workspace.id)
        script = "echo one; sleep 1; echo two; sleep 1; echo three"
        process = await workspace.spawn(["sh", "-c", script])
        async for chunk in process.output:
            assert chunk.text == "one\n"
            break
        offsets = process.offsets
        await process.detach()
        await pause(1.2)
        again = await workspace.attach(process.id, resume=offsets)
        assert again.pid == process.pid
        result = await again.wait()
        assert (result.stdout, result.exit_code) == ("two\nthree\n", 0)

        process = await workspace.spawn(["sleep", "60"])
        other = await workspace.attach(process.pid)
        assert other.id == process.id
        await other.kill()
        assert (await other.wait()).signal == 9
        with pytest.raises(ConflictError):
            await process.wait()
        with pytest.raises(NotFoundError):
            await workspace.attach("00000000000000000000000000000000")
