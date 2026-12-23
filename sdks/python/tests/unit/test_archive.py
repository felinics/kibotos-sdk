from __future__ import annotations

import io
import os
import pathlib
import sys
import tarfile

import pytest

from kibotos import KibotosError
from kibotos._archive import Ignore, directory_archive


def names(directory: pathlib.Path, **options: str) -> list[str]:
    content = b"".join(directory_archive(directory, **options))
    with tarfile.open(fileobj=io.BytesIO(content)) as archive:
        return archive.getnames()


def fill(directory: pathlib.Path, *files: str) -> None:
    for name in files:
        path = directory / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(name)


def test_content(tmp_path: pathlib.Path) -> None:
    (tmp_path / "big").write_bytes(b"x" * 2_500_000)
    (tmp_path / "empty").touch()
    (tmp_path / "run").write_text("#!")
    (tmp_path / "run").chmod(0o755)
    (tmp_path / "link").symlink_to("run")
    fill(tmp_path, "é" * 60 + "/" + "a" * 120)
    content = b"".join(directory_archive(tmp_path))
    with tarfile.open(fileobj=io.BytesIO(content)) as archive:
        members = {member.name: member for member in archive.getmembers()}
        big = archive.extractfile("big")
        assert big is not None
        assert big.read() == b"x" * 2_500_000
    assert list(members) == ["big", "empty", "link", "run", "é" * 60, "é" * 60 + "/" + "a" * 120]
    assert members["run"].mode & 0o111
    assert members["link"].linkname == "run"
    assert members["big"].uid == 0
    assert members["big"].uname == ""


def test_ignored_files(tmp_path: pathlib.Path) -> None:
    fill(tmp_path, "Containerfile", "a.py", "a.pyc", "lib/b.pyc", "node_modules/x/y", "docs/a.md")
    fill(tmp_path, "docs/README.md", "deep/node_modules/z")
    (tmp_path / ".dockerignore").write_text(
        "# comment\n**/*.pyc\n/node_modules\n\ndocs/*\n!docs/README.md\nContainerfile\n"
    )
    assert names(tmp_path) == [
        ".dockerignore",
        "Containerfile",
        "a.py",
        "deep",
        "deep/node_modules",
        "deep/node_modules/z",
        "docs",
        "docs/README.md",
        "lib",
    ]


def test_the_containerfile_is_always_sent(tmp_path: pathlib.Path) -> None:
    fill(tmp_path, "build/prod.Containerfile", "build/other", "a")
    (tmp_path / ".dockerignore").write_text("*\n")
    sent = names(tmp_path, containerfile="build/prod.Containerfile")
    assert sent == [".dockerignore", "build/prod.Containerfile"]


@pytest.mark.parametrize(
    ("pattern", "matching", "other"),
    [
        ("*.log", ["a.log"], ["d/a.log", "a.logs"]),
        ("**/a", ["a", "d/a", "d/e/a/b"], ["ba"]),
        ("a/**", ["a/b", "a/b/c"], ["ab"]),
        ("a?c", ["abc"], ["a/c", "ac"]),
        ("a[0-9]", ["a1", "a1/x"], ["ab"]),
        ("./a/", ["a", "a/b"], ["b"]),
        (r"\*", ["*"], ["a"]),
        ("a.b", ["a.b"], ["axb"]),
    ],
)
def test_patterns(pattern: str, matching: list[str], other: list[str]) -> None:
    ignored = Ignore([pattern])
    assert [name for name in matching + other if ignored.matches(name)] == matching


@pytest.mark.skipif(sys.platform == "win32", reason="Windows has no named pipes in directories")
def test_what_is_not_a_file_is_left_out(tmp_path: pathlib.Path) -> None:
    os.mkfifo(tmp_path / "pipe")
    assert names(tmp_path) == []


def test_a_file_that_gets_shorter(tmp_path: pathlib.Path) -> None:
    (tmp_path / "a").write_bytes(b"x" * 100)
    parts = directory_archive(tmp_path)
    next(parts)
    (tmp_path / "a").write_bytes(b"")
    with pytest.raises(KibotosError, match="was changed while it was read"):
        list(parts)


def test_not_a_directory(tmp_path: pathlib.Path) -> None:
    fill(tmp_path, "a")
    with pytest.raises(NotADirectoryError):
        directory_archive(tmp_path / "a")
