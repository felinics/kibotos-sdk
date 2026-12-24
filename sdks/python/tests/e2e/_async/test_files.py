from __future__ import annotations

import hashlib
import io
import pathlib
from collections.abc import AsyncIterator

import pytest

from kibotos import AsyncFiles, ConflictError, KibotosError, NotFoundError

from ..deployment import RUN, Deployment
from .tools import new_client


async def directory(files: AsyncFiles, name: str) -> str:
    """A new directory in the home directory. What is in it cannot disturb other tests."""
    path = f"{RUN}-{name}-{type(files).__name__}"
    return (await files.make_dir(path)).path


async def test_content(shared: Deployment) -> None:
    async with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        path = f"{await directory(files, 'content')}/é ?#%.txt"
        written = await files.write(path, "héllo\n", mode=0o640)
        assert (written.path, written.size_bytes) == (path, 7)
        assert written.sha256 == hashlib.sha256("héllo\n".encode()).hexdigest()
        assert await files.read(path) == "héllo\n".encode()
        assert await files.read_text(path) == "héllo\n"
        assert await files.read(path, offset=3, length=3) == b"llo"
        assert await files.read(path, offset=100) == b""
        with pytest.raises(ConflictError):
            await files.write(path, b"", create_only=True)
        entry = await files.stat(path)
        assert (entry.type, entry.size_bytes, entry.mode & 0o777) == ("file", 7, 0o640)
        await files.write(path, b"")
        assert await files.read(path) == b""


async def test_open(shared: Deployment) -> None:
    async with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        path = f"{await directory(files, 'open')}/file"
        await files.write(path, b"0123456789")
        async with files.open(path, offset=2, length=5) as file:
            assert file.size == 10
            assert file.etag
            assert b"".join([chunk async for chunk in file]) == b"23456"
        async with files.open(path) as whole:
            assert whole.etag == file.etag
            assert await whole.read() == b"0123456789"
        unused = await files.open(path)
        await unused.close()
        with pytest.raises(NotFoundError):
            async with files.open(f"{path}-none"):
                pass


async def test_paths_relative_to_the_home_directory(shared: Deployment) -> None:
    async with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        absolute = await directory(files, "relative")
        relative = absolute.rpartition("/")[2]
        assert absolute != relative
        written = await files.write(f"{relative}/a", "x")
        assert written.path == f"{absolute}/a"
        assert await files.read_text(f"{relative}/a") == "x"
        assert [entry.path for entry in await files.list(relative)] == [f"{absolute}/a"]


async def test_directories(shared: Deployment) -> None:
    async with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        root = await directory(files, "directories")
        made = await files.make_dir(f"{root}/one", mode=0o700)
        assert (made.type, made.mode & 0o777) == ("directory", 0o700)
        await files.write(f"{root}/one/a", "a")
        await files.write(f"{root}/b", "b")
        assert [entry.name for entry in await files.list(root)] == ["b", "one"]
        deep = await files.list(root, depth=2)
        assert {entry.path for entry in deep} == {f"{root}/b", f"{root}/one", f"{root}/one/a"}
        moved = await files.move(f"{root}/b", f"{root}/one/b")
        assert moved.path == f"{root}/one/b"
        assert not await files.exists(f"{root}/b")
        assert await files.exists(f"{root}/one/b")
        await files.remove(f"{root}/one/b")
        assert [entry.name for entry in await files.list(f"{root}/one")] == ["a"]
        with pytest.raises(NotFoundError):
            await files.remove(f"{root}/one/b")


async def test_users(shared: Deployment) -> None:
    async with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        path = f"/root/{RUN}"
        await files.write(path, "secret", mode="0600", user="root")
        assert await files.read_text(path, user="root") == "secret"
        assert (await files.stat(path, user="root")).uid == 0
        with pytest.raises(KibotosError):
            await files.read(path)


async def test_large_files(shared: Deployment, tmp_path: pathlib.Path) -> None:
    async with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        root = await directory(files, "large")
        content = bytes(range(256)) * 12_345
        source, target = tmp_path / "source", tmp_path / "target"
        source.write_bytes(content)
        result = await files.upload(source, f"{root}/file", mode=0o600)
        assert (result.size_bytes, result.sha256) == (
            len(content),
            hashlib.sha256(content).hexdigest(),
        )
        await files.download(f"{root}/file", target)
        assert target.read_bytes() == content
        await files.upload(io.BytesIO(content), f"{root}/stream")
        assert await files.read(f"{root}/stream") == content

        async def pieces() -> AsyncIterator[bytes]:
            for start in range(0, len(content), 100_000):
                yield content[start : start + 100_000]

        await files.upload(pieces(), f"{root}/pieces", create_only=True, user="root")
        assert await files.read(f"{root}/pieces", user="root") == content


async def test_watch(shared: Deployment) -> None:
    async with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        root = await directory(files, "watch")
        async with files.watch(root) as events:
            await files.write(f"{root}/new", "x")
            seen = []
            async for event in events:
                seen.append(event.type)
                if event.path == f"{root}/new" and event.entry is not None:
                    assert event.entry.type == "file"
                    break
            await files.remove(f"{root}/new")
            async for event in events:
                if event.type == "remove":
                    break
        assert seen
        watch = await files.watch(root)
        await watch.close()
