from __future__ import annotations

from collections.abc import Iterator

import pytest

from .fake import Fake


@pytest.fixture
def fake() -> Iterator[Fake]:
    with Fake() as server:
        yield server
    server.verify()
