from __future__ import annotations

import os
import pathlib
import sys
from collections.abc import Iterator

import pytest

from . import deployment
from .deployment import CONTROL_URL, Deployment


def pytest_collection_modifyitems(items: list[pytest.Item]) -> None:
    here = pathlib.Path(__file__).parent
    ours = [item for item in items if here in item.path.parents]
    missing = [name for name in ("KIBOTOS_API_URL", "KIBOTOS_API_KEY") if not os.environ.get(name)]
    for item in ours:
        if missing:
            item.add_marker(pytest.mark.skip(reason=f"{' and '.join(missing)} not set"))
        elif item.get_closest_marker("fault_injection") and CONTROL_URL is None:
            item.add_marker(pytest.mark.skip(reason="only the conformance server injects faults"))


@pytest.fixture(scope="session", autouse=True)
def _methods() -> None:
    deployment.watch_methods()


@pytest.fixture(scope="session")
def shared() -> Iterator[Deployment]:
    """What the tests have in common. Everything of this run is deleted in the end."""
    result = Deployment()
    print(f"[e2e] {deployment.RUN} on {result.client.base_url}", file=sys.stderr)
    try:
        yield result
    finally:
        left = deployment.clean_up(result.client)
        result.client.close()
    assert not left, "something could not be deleted"
