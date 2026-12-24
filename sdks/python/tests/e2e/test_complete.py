"""Runs last."""

from __future__ import annotations

import pytest

from .deployment import Deployment, missed_methods


def test_every_public_method_was_called(shared: Deployment, request: pytest.FixtureRequest) -> None:
    options = request.config.option
    if options.keyword or options.markexpr or any("::" in name for name in options.file_or_dir):
        pytest.skip("only a part of the tests was selected")
    assert missed_methods() == []
