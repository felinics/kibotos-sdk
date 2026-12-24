"""Packs a directory for a build, without temporary files."""

from __future__ import annotations

import contextlib
import os
import re
import stat
import tarfile
from collections.abc import Iterator
from typing import Final

from .errors import KibotosError

_CHUNK: Final = 1 << 20


def directory_archive(
    directory: str | os.PathLike[str], *, containerfile: str | None = None
) -> Iterator[bytes]:
    """A tar archive of a directory without what its ignore file excludes.

    That is the first that exists of ``<containerfile>.dockerignore``, ``.containerignore`` and
    ``.dockerignore``.
    """
    root = os.fspath(directory)
    if not os.path.isdir(root):
        raise NotADirectoryError(f"{root!r} is not a directory")
    return _archive(root, containerfile)


def _archive(root: str, containerfile: str | None) -> Iterator[bytes]:
    # The build needs these even where the patterns exclude them, as with Docker.
    needed = {"Containerfile", "Dockerfile", ".dockerignore"}
    ignore_files = [".containerignore", ".dockerignore"]
    if containerfile is not None:
        containerfile = os.path.normpath(containerfile).replace(os.sep, "/")
    else:
        found = (n for n in ("Containerfile", "Dockerfile") if os.path.isfile(f"{root}/{n}"))
        containerfile = next(found, None)
    if containerfile is not None:
        needed.add(containerfile)
        ignore_files.insert(0, f"{containerfile}.dockerignore")
    ignored = Ignore([])
    for ignore_file in ignore_files:
        with contextlib.suppress(FileNotFoundError, NotADirectoryError):
            ignored = Ignore.of(os.path.join(root, ignore_file))
            needed.add(ignore_file)
            break
    for name, path in _walk(root, "", ignored, needed):
        info = _describe(name, path)
        if info is None:
            continue
        yield info.tobuf(tarfile.PAX_FORMAT, "utf-8", "surrogateescape")
        if info.isreg():
            yield from _content(path, info.size)
    yield bytes(2 * tarfile.BLOCKSIZE)


def _walk(root: str, prefix: str, ignored: Ignore, needed: set[str]) -> Iterator[tuple[str, str]]:
    with os.scandir(os.path.join(root, prefix)) as listing:
        entries = sorted(listing, key=lambda entry: entry.name)
    for entry in entries:
        name = f"{prefix}{entry.name}"
        excluded = ignored.matches(name)
        is_directory = entry.is_dir(follow_symlinks=False)
        if not excluded or name in needed:
            yield name, entry.path
        if is_directory:
            inside = f"{name}/"
            if not excluded or ignored.has_exceptions or any(n.startswith(inside) for n in needed):
                yield from _walk(root, inside, ignored, needed)


def _describe(name: str, path: str) -> tarfile.TarInfo | None:
    status = os.lstat(path)
    info = tarfile.TarInfo(name)
    info.mtime = int(status.st_mtime)
    info.mode = stat.S_IMODE(status.st_mode)
    if os.name == "nt":
        # Windows does not know which files are programs.
        info.mode |= 0o111
    if stat.S_ISDIR(status.st_mode):
        info.type = tarfile.DIRTYPE
    elif stat.S_ISLNK(status.st_mode):
        info.type = tarfile.SYMTYPE
        info.linkname = os.readlink(path)
    elif stat.S_ISREG(status.st_mode):
        info.size = status.st_size
    else:
        return None
    return info


def _content(path: str, size: int) -> Iterator[bytes]:
    left = size
    with open(path, "rb") as file:
        while left:
            chunk = file.read(min(_CHUNK, left))
            if not chunk:
                raise KibotosError(f"{path} was changed while it was read")
            left -= len(chunk)
            yield chunk
    if size % tarfile.BLOCKSIZE:
        yield bytes(tarfile.BLOCKSIZE - size % tarfile.BLOCKSIZE)


class Ignore:
    """The patterns of an ignore file. The last one that matches decides."""

    def __init__(self, lines: list[str]) -> None:
        self._rules: list[tuple[re.Pattern[str], bool]] = []
        for line in lines:
            pattern = line.strip()
            if not pattern or line.startswith("#"):
                continue
            included = pattern.startswith("!")
            pattern = os.path.normpath(pattern[1:].strip() if included else pattern)
            pattern = pattern.replace(os.sep, "/").strip("/")
            if pattern != ".":
                self._rules.append((re.compile(_translate(pattern)), included))
        self.has_exceptions = any(included for _, included in self._rules)

    @classmethod
    def of(cls, path: str) -> Ignore:
        with open(path, encoding="utf-8-sig") as file:
            return cls(file.read().splitlines())

    def matches(self, name: str) -> bool:
        excluded = False
        for pattern, included in self._rules:
            if excluded == included and pattern.match(name):
                excluded = not included
        return excluded


def _translate(pattern: str) -> str:
    """A pattern as a regular expression that also matches everything below what it names."""
    result = ""
    position = 0
    while position < len(pattern):
        character = pattern[position]
        position += 1
        if character == "*":
            if pattern[position : position + 1] == "*":
                position += 1
                if pattern[position : position + 1] == "/":
                    position += 1
                    result += "(?:.*/)?"
                else:
                    result += ".*"
            else:
                result += "[^/]*"
        elif character == "?":
            result += "[^/]"
        elif character == "[" and "]" in pattern[position:]:
            end = pattern.index("]", position)
            result += f"[{pattern[position:end]}]"
            position = end + 1
        elif character == "\\" and position < len(pattern):
            result += re.escape(pattern[position])
            position += 1
        else:
            result += re.escape(character)
    return rf"{result}(?:/.*)?\Z"
