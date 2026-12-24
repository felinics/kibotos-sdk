# Written by scripts/sync.py from _async/test_files.py. DO NOT EDIT.
from __future__ import annotations

import hashlib
import io
import pathlib
from collections.abc import Iterator

import pytest

from kibotos import ConflictError, Files, KibotosError, NotFoundError

from ..deployment import RUN, Deployment
from .tools import new_client


def directory(files: Files, name: str) -> str:
    """A new directory in the home directory. What is in it cannot disturb other tests."""
    path = f"{RUN}-{name}-{type(files).__name__}"
    return (files.make_dir(path)).path


def test_content(shared: Deployment) -> None:
    with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        path = f"{directory(files, 'content')}/é ?#%.txt"
        written = files.write(path, "héllo\n", mode=0o640)
        assert (written.path, written.size_bytes) == (path, 7)
        assert written.sha256 == hashlib.sha256("héllo\n".encode()).hexdigest()
        assert files.read(path) == "héllo\n".encode()
        assert files.read_text(path) == "héllo\n"
        assert files.read(path, offset=3, length=3) == b"llo"
        assert files.read(path, offset=100) == b""
        with pytest.raises(ConflictError):
            files.write(path, b"", create_only=True)
        entry = files.stat(path)
        assert (entry.type, entry.size_bytes, entry.mode & 0o777) == ("file", 7, 0o640)
        files.write(path, b"")
        assert files.read(path) == b""


def test_open(shared: Deployment) -> None:
    with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        path = f"{directory(files, 'open')}/file"
        files.write(path, b"0123456789")
        with files.open(path, offset=2, length=5) as file:
            assert file.size == 10
            assert file.etag
            assert b"".join([chunk for chunk in file]) == b"23456"
        with files.open(path) as whole:
            assert whole.etag == file.etag
            assert whole.read() == b"0123456789"
        unused = files.open(path)
        unused.close()
        with pytest.raises(NotFoundError):
            with files.open(f"{path}-none"):
                pass


def test_paths_relative_to_the_home_directory(shared: Deployment) -> None:
    with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        absolute = directory(files, "relative")
        relative = absolute.rpartition("/")[2]
        assert absolute != relative
        written = files.write(f"{relative}/a", "x")
        assert written.path == f"{absolute}/a"
        assert files.read_text(f"{relative}/a") == "x"
        assert [entry.path for entry in files.list(relative)] == [f"{absolute}/a"]


def test_directories(shared: Deployment) -> None:
    with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        root = directory(files, "directories")
        made = files.make_dir(f"{root}/one", mode=0o700)
        assert (made.type, made.mode & 0o777) == ("directory", 0o700)
        files.write(f"{root}/one/a", "a")
        files.write(f"{root}/b", "b")
        assert [entry.name for entry in files.list(root)] == ["b", "one"]
        deep = files.list(root, depth=2)
        assert {entry.path for entry in deep} == {f"{root}/b", f"{root}/one", f"{root}/one/a"}
        moved = files.move(f"{root}/b", f"{root}/one/b")
        assert moved.path == f"{root}/one/b"
        assert not files.exists(f"{root}/b")
        assert files.exists(f"{root}/one/b")
        files.remove(f"{root}/one/b")
        assert [entry.name for entry in files.list(f"{root}/one")] == ["a"]
        with pytest.raises(NotFoundError):
            files.remove(f"{root}/one/b")


def test_users(shared: Deployment) -> None:
    with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        path = f"/root/{RUN}"
        files.write(path, "secret", mode="0600", user="root")
        assert files.read_text(path, user="root") == "secret"
        assert (files.stat(path, user="root")).uid == 0
        with pytest.raises(KibotosError):
            files.read(path)


def test_large_files(shared: Deployment, tmp_path: pathlib.Path) -> None:
    with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        root = directory(files, "large")
        content = bytes(range(256)) * 12_345
        source, target = tmp_path / "source", tmp_path / "target"
        source.write_bytes(content)
        result = files.upload(source, f"{root}/file", mode=0o600)
        assert (result.size_bytes, result.sha256) == (
            len(content),
            hashlib.sha256(content).hexdigest(),
        )
        files.download(f"{root}/file", target)
        assert target.read_bytes() == content
        files.upload(io.BytesIO(content), f"{root}/stream")
        assert files.read(f"{root}/stream") == content

        def pieces() -> Iterator[bytes]:
            for start in range(0, len(content), 100_000):
                yield content[start : start + 100_000]

        files.upload(pieces(), f"{root}/pieces", create_only=True, user="root")
        assert files.read(f"{root}/pieces", user="root") == content


def test_watch(shared: Deployment) -> None:
    with new_client() as client:
        files = client.workspaces.ref(shared.workspace.id).files
        root = directory(files, "watch")
        with files.watch(root) as events:
            files.write(f"{root}/new", "x")
            seen = []
            for event in events:
                seen.append(event.type)
                if event.path == f"{root}/new" and event.entry is not None:
                    assert event.entry.type == "file"
                    break
            files.remove(f"{root}/new")
            for event in events:
                if event.type == "remove":
                    break
        assert seen
        watch = files.watch(root)
        watch.close()
