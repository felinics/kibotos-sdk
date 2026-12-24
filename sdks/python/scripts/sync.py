"""Writes the blocking SDK, src/kibotos/_sync, from the asynchronous one, src/kibotos/_async.

The tests in a directory _async are converted in the same way.

    uv run scripts/sync.py            write the files
    uv run scripts/sync.py --check    fail when they are out of date

Only the files in BY_HAND exist twice, because threads and event loops have too little in common.
"""

from __future__ import annotations

import pathlib
import re
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
PLACES = [ROOT / "src/kibotos", ROOT / "tests/unit", ROOT / "tests/e2e"]
BY_HAND = {"_io.py", "service.py", "tools.py"}

WORDS = {
    r"async (def|with|for)\b": r"\1",
    r"\bawait ": "",
    r"\banext\(": "next(",
    r"\baiter_(bytes|raw)\b": r"iter_\1",
    r"\baread\b": "read",
    r"\baclose\b": "close",
    r"__a(enter|exit|iter|next)__": r"__\1__",
    r"\bStopAsyncIteration\b": "StopIteration",
    r"\b(_?)Async(?=[A-Z])": r"\1",
    r"\b_async\b": "_sync",
    r" for asyncio\b": "",
}


def argument(text: str, start: int) -> int:
    """The position of the bracket that closes the one before start."""
    depth = 1
    for position in range(start, len(text)):
        depth += {"(": 1, "[": 1, ")": -1, "]": -1}.get(text[position], 0)
        if depth == 0:
            return position
    raise SystemExit(f"unbalanced brackets after {text[start - 20 : start]!r}")


def unwrap(text: str, opening: str, *, first: bool = False) -> str:
    """Replaces Name[X] or Name(X) with X, or with what stands before the first comma."""
    while match := re.search(rf"\b{re.escape(opening)}", text):
        end = argument(text, match.end())
        inner = text[match.end() : end]
        if first:
            inner = inner.split(",")[0]
        text = text[: match.start()] + inner + text[end + 1 :]
    return text


def convert(name: str, text: str) -> str:
    text = unwrap(text, "Awaitable[")
    text = unwrap(text, "Opening[", first=True)
    text = unwrap(text, "Opening(")
    for pattern, replacement in WORDS.items():
        text = re.sub(pattern, replacement, text)
    return f"# Written by scripts/sync.py from _async/{name}. DO NOT EDIT.\n{text}"


def generate(source: pathlib.Path, target: pathlib.Path) -> None:
    for path in sorted(source.rglob("*.py")):
        name = path.relative_to(source)
        if name.name in BY_HAND:
            continue
        output = target / name
        output.parent.mkdir(parents=True, exist_ok=True)
        output.write_text(convert(name.as_posix(), path.read_text("utf-8")), "utf-8")
    settings = ["--config", str(ROOT / "pyproject.toml"), "--quiet"]
    # Imports that only asynchronous code needs go, and what became shorter fits on one line.
    subprocess.run(["ruff", "check", *settings, "--fix", "--select", "F401,I", target], check=True)
    subprocess.run(["ruff", "format", *settings, target], check=True)


def contents(directory: pathlib.Path) -> dict[str, str]:
    return {
        path.relative_to(directory).as_posix(): path.read_text("utf-8")
        for path in directory.rglob("*.py")
        if path.name not in BY_HAND
    }


def main() -> None:
    check = sys.argv[1:] == ["--check"]
    for place in PLACES:
        source, target = place / "_async", place / "_sync"
        if not check:
            generate(source, target)
            continue
        with tempfile.TemporaryDirectory() as directory:
            fresh = pathlib.Path(directory, place.relative_to(ROOT), "_sync")
            generate(source, fresh)
            if contents(fresh) != contents(target):
                raise SystemExit(f"{target} is out of date, run scripts/sync.py")


if __name__ == "__main__":
    main()
