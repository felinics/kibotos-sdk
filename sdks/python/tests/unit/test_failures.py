"""What the errors say, and how long the SDK waits."""

from __future__ import annotations

import inspect
import json
from collections.abc import Callable
from typing import Any

import pytest

from kibotos import APIConnectionError, Kibotos, UnexpectedStatusError, Workspace
from kibotos._desktop import actions_request, seconds_needed
from kibotos._failures import api_error
from kibotos._process import Resume


def answer(details: dict[str, Any] | None) -> UnexpectedStatusError:
    error = {"code": "unexpected_status", "message": "It reached an unexpected state."}
    body = json.dumps({"error": {**error, "details": details}}).encode()
    found = api_error(409, {}, body)
    assert isinstance(found, UnexpectedStatusError)
    return found


@pytest.mark.parametrize(
    ("kind", "status", "failure", "message"),
    [
        (
            "workspace",
            "failed",
            {"code": "capacity_unavailable", "message": "The zone has no capacity."},
            "The workspace x_1 ended as failed: The zone has no capacity (capacity_unavailable)",
        ),
        (
            "volume",
            "lost",
            {"code": "volume_lost", "message": "The data is gone"},
            "The volume x_1 ended as lost: The data is gone (volume_lost)",
        ),
        (
            "build",
            "failed",
            {"code": "build_failed", "message": ""},
            "The build x_1 ended as failed: build_failed",
        ),
        ("build", "canceled", None, "The build x_1 ended as canceled"),
    ],
)
def test_an_error_says_why(
    kind: str, status: str, failure: dict[str, str] | None, message: str
) -> None:
    error = answer({kind: {"id": "x_1", "status": status, "failure": failure}})
    assert error.message == message


@pytest.mark.parametrize("details", [None, {}, {"workspace": "x"}, {"workspace": {"id": "x_1"}}])
def test_without_the_resource_the_server_speaks(details: dict[str, Any] | None) -> None:
    assert answer(details).message == "It reached an unexpected state."


def test_a_broken_stream_has_two_minutes(monkeypatch: pytest.MonkeyPatch) -> None:
    now = 1000.0
    monkeypatch.setattr("kibotos._process.time.monotonic", lambda: now)
    resume, broken = Resume(), APIConnectionError("broken")
    assert resume.delay(broken) is not None
    now += 119
    assert resume.delay(broken) is not None
    now += 2
    assert resume.delay(broken) is None
    resume.progress()
    assert resume.delay(broken) is not None


def test_the_time_for_input() -> None:
    def seconds(*actions: dict[str, Any]) -> float:
        return seconds_needed(actions_request(actions))

    assert seconds({"type": "press", "keys": ["enter"]}) == 0
    ascii_text = [{"type": "type", "text": "a" * 1024}] * 4
    assert seconds(*ascii_text) == pytest.approx(4096 * 0.03)
    # Characters count, not bytes.
    assert seconds({"type": "type", "text": "漢字"}) == pytest.approx(0.06)
    waits = [{"type": "wait", "seconds": 2}, {"type": "wait", "seconds": 0.5}]
    assert seconds(*waits, *ascii_text) == pytest.approx(2.5 + 4096 * 0.03)


def test_waits_have_five_minutes() -> None:
    client = Kibotos(api_key="kb_x")
    methods: list[tuple[Callable[..., Any], str]] = [
        (client.workspaces.create, "wait_timeout"),
        (Workspace.start, "wait_timeout"),
        (Workspace.stop, "wait_timeout"),
        (Workspace.wait, "timeout"),
        (client.volumes.wait, "timeout"),
    ]
    for method, name in methods:
        assert inspect.signature(method).parameters[name].default == 300
    client.close()
