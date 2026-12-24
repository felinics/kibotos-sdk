"""The code in the documentation has to fit the SDK: mypy checks every block of it."""

from __future__ import annotations

import re
import subprocess
import sys
import textwrap
from pathlib import Path

import pytest

ROOT = Path(__file__).parents[2]
EXAMPLES = ROOT.parents[1] / "examples" / "python"
PAGES = [ROOT / "README.md", *sorted((ROOT / "docs").glob("*.mdx"))]

# What a page may use without introducing it.
PRELUDE = """\
from kibotos import Kibotos, Workspace

def _any_client() -> Kibotos: ...
def _any_workspace() -> Workspace: ...
"""
KNOWN = {
    "client": "client = _any_client()",
    "workspace": "workspace = _any_workspace()",
    "volume": "volume = client.volumes.get('')",
    "template": "template = client.templates.get('')",
    "egress": "egress = client.egresses.get('')",
    "files": "files = workspace.files",
    "session": "session = workspace.session",
}
BLOCK = re.compile(r"^```python\n(.*?)^```$", re.DOTALL | re.MULTILINE)


def blocks(page: Path) -> list[str]:
    return BLOCK.findall(page.read_text(encoding="utf-8"))


def module(code: str) -> str:
    """One block as a module: its imports, then the rest in a function."""
    lines = [PRELUDE, "def block() -> None:"]
    lines += [textwrap.indent(line, "    ") for line in KNOWN.values()]
    # In a function of its own, so that a block can give a name another type.
    lines += ["    def example() -> None:", textwrap.indent(code, "        ")]
    if "async def main" in code or code.startswith("import sys\n\nfrom kibotos import Kibotos\n"):
        return code  # A complete program.
    return "\n".join(lines) + "\n"


def test_every_page_has_code() -> None:
    assert len(PAGES) == 10
    for page in PAGES:
        assert blocks(page), page.name


def test_the_code_type_checks(tmp_path: Path) -> None:
    pytest.importorskip("mypy")
    if not EXAMPLES.is_dir():
        pytest.skip("the examples are not here")
    for page in PAGES:
        for number, code in enumerate(blocks(page), start=1):
            name = re.sub(r"\W", "_", page.stem)
            (tmp_path / f"{name}_{number}.py").write_text(module(code), encoding="utf-8")
    for example in EXAMPLES.glob("*.py"):
        (tmp_path / f"example_{example.name}").write_text(example.read_text(encoding="utf-8"))
    config = tmp_path / "mypy.ini"
    config.write_text(
        "[mypy]\nstrict = True\nwarn_unreachable = True\ndisable_error_code = empty-body\n"
        "[mypy-kibotos._gen.*]\nignore_errors = True\n"
    )
    result = subprocess.run(
        [sys.executable, "-m", "mypy", "--config-file", str(config), str(tmp_path)],
        capture_output=True,
        text=True,
        check=False,
    )
    assert result.returncode == 0, result.stdout + result.stderr
