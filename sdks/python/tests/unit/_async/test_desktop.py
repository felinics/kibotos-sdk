from __future__ import annotations

import time
from typing import Any

import pytest

from kibotos import APIConnectionError, CapabilityUnavailableError, KibotosError

from ..fake import DESKTOP, Fake, NoAnswer, Reply, Request, b64, rpc_failure
from .tools import workspace_for

PERFORM, SCREENSHOT = f"{DESKTOP}/PerformActions", f"{DESKTOP}/Screenshot"


def no_answer(_: Request) -> Reply:
    raise NoAnswer


async def test_screenshot(fake: Fake) -> None:
    picture = Reply(200, {"image": b64(b"PNG"), "width": 800, "height": 600})
    fake.rpc(SCREENSHOT, no_answer, picture, Reply(200, {}))
    desktop = workspace_for(fake).desktop
    shot = await desktop.screenshot()
    assert (shot.image, shot.width, shot.height) == (b"PNG", 800, 600)
    with pytest.raises(KibotosError, match="without an image"):
        await desktop.screenshot()


async def test_actions(fake: Fake) -> None:
    fake.always("POST", PERFORM, Reply(200, {}))
    desktop = workspace_for(fake).desktop

    def sent() -> Any:
        return fake.requests[-1].json["actions"]

    await desktop.click(3, 4)
    left = "POINTER_BUTTON_LEFT"
    position = {"x": 3, "y": 4}
    assert sent() == [{"clickPointer": {"position": position, "button": left, "count": 1}}]
    await desktop.double_click(button="right")
    assert sent() == [{"clickPointer": {"button": "POINTER_BUTTON_RIGHT", "count": 2}}]
    await desktop.move(3, 4)
    assert sent() == [{"movePointer": {"position": position}}]
    await desktop.drag(3, 4, 5, 6)
    assert sent() == [
        {"pressPointer": {"position": position, "button": left}},
        {"movePointer": {"position": {"x": 5, "y": 6}}},
        {"releasePointer": {"button": left}},
    ]
    await desktop.scroll("down", 2, x=3, y=4)
    down = {"position": position, "direction": "SCROLL_DIRECTION_DOWN", "amount": 2}
    assert sent() == [{"scrollPointer": down}]
    await desktop.type("echo hello")
    assert sent() == [{"typeText": {"text": "echo hello"}}]
    await desktop.press("ctrl", "c")
    assert sent() == [{"pressKeys": {"keys": ["ctrl", "c"]}}]
    await desktop.write_clipboard("text")
    assert sent() == [{"writeClipboard": {"text": "text"}}]
    await desktop.wait(0.25)
    assert sent() == [{"wait": {"durationMs": 250}}]
    await desktop.perform([{"type": "click", "x": 0, "y": 0}, {"type": "wait", "seconds": 1}])
    assert [next(iter(action)) for action in sent()] == ["clickPointer", "wait"]
    assert sent()[0]["clickPointer"]["position"] == {"x": 0, "y": 0}


@pytest.mark.parametrize(
    ("action", "problem"),
    [
        ({"type": "jump"}, "unknown desktop action 'jump'"),
        ({"type": "click", "x": 1}, "needs both x and y"),
        ({"type": "move"}, "needs both x and y"),
        ({"type": "type", "text": "a", "speed": 1}, "does not have 'speed'"),
        ({"type": "type", "text": "é" * 513}, "the bytes of a typed text must be from 1 to 1024"),
        ({"type": "type", "text": ""}, "the bytes of a typed text"),
        ({"type": "click", "count": 4}, "the count of a click must be from 1 to 3, got 4"),
        ({"type": "scroll", "direction": "up", "amount": 17}, "from 1 to 16"),
        ({"type": "press", "keys": []}, "the number of keys pressed together"),
        ({"type": "press", "keys": ["a"] * 9}, "from 1 to 8"),
        ({"type": "write_clipboard", "text": "x" * 65537}, "from 0 to 65536"),
        ({"type": "wait", "seconds": 2.001}, "from 1 to 2000"),
    ],
)
async def test_wrong_actions(fake: Fake, action: dict[str, Any], problem: str) -> None:
    with pytest.raises(ValueError, match=problem):
        await workspace_for(fake).desktop.perform([action])
    assert not fake.requests


@pytest.mark.parametrize(
    ("actions", "problem"),
    [
        ([], "the number of actions in one request must be from 1 to 64, got 0"),
        ([{"type": "press", "keys": "a"}] * 65, "from 1 to 64, got 65"),
        ([{"type": "type", "text": "x" * 334}] * 2, r"at most 20 seconds, .* got 20\.04\."),
        ([{"type": "wait", "seconds": 2}] * 6, "at most 10000 milliseconds, got 12000"),
    ],
)
async def test_too_much_at_once(fake: Fake, actions: list[Any], problem: str) -> None:
    with pytest.raises(ValueError, match=problem):
        await workspace_for(fake).desktop.perform(actions)
    assert not fake.requests


async def test_long_input_is_split(fake: Fake) -> None:
    fake.always("POST", PERFORM, Reply(200, {}))
    desktop = workspace_for(fake).desktop

    def sent(name: str, field: str) -> list[list[Any]]:
        requests = [request.json["actions"] for request in fake.received(PERFORM)]
        fake.requests.clear()
        return [[action[name][field] for action in actions] for actions in requests]

    for text, lengths in {
        "a" * 4096: [[666]] * 6 + [[100]],
        "aé漢🙂" * 200: [[410, 256], [134]],
        "🙂" * 667: [[256, 256, 154], [1]],
    }.items():
        await desktop.type(text)
        requests = sent("typeText", "text")
        assert "".join(part for parts in requests for part in parts) == text
        assert [[len(part) for part in parts] for parts in requests] == lengths
        for parts in requests:
            assert all(len(part.encode()) <= 1024 for part in parts)
            assert sum(len(part) for part in parts) * 0.03 <= 20
    await desktop.scroll("up", 40, x=1, y=2)
    assert sent("scrollPointer", "amount") == [[16, 16, 8]]
    await desktop.scroll("up", 16 * 65)
    assert [len(parts) for parts in sent("scrollPointer", "amount")] == [64, 1]
    await desktop.wait(11.5)
    assert sent("wait", "durationMs") == [[2000] * 5, [1500]]
    await desktop.type("")
    await desktop.wait(0)
    assert not fake.requests
    with pytest.raises(ValueError, match="at least 1"):
        await desktop.scroll("up", 0)
    with pytest.raises(ValueError, match="must not be negative"):
        await desktop.wait(-1)


async def test_typing_and_waiting_have_more_time(fake: Fake) -> None:
    def slow(_: Request) -> Reply:
        time.sleep(0.4)
        return Reply(200, {})

    fake.always("POST", PERFORM, slow)
    desktop = workspace_for(fake, timeout=0.1).desktop
    await desktop.type("a" * 600)
    await desktop.wait(1)
    assert len(fake.received(PERFORM)) == 2
    with pytest.raises(APIConnectionError, match=r"after 0\.1 seconds") as error:
        await desktop.press("enter")
    assert error.value.timed_out
    with pytest.raises(APIConnectionError, match=r"after 0\.13 seconds"):
        await desktop.type("a")


async def test_actions_are_not_repeated(fake: Fake) -> None:
    fake.rpc(PERFORM, no_answer)
    with pytest.raises(APIConnectionError):
        await workspace_for(fake).desktop.press("enter")


async def test_a_text_that_fails_halfway_is_not_typed_again(fake: Fake) -> None:
    timed_out = Reply(503, rpc_failure("unavailable", "unavailable", retryable=True))
    fake.rpc(PERFORM, Reply(200, {}), timed_out)
    with pytest.raises(KibotosError, match="503"):
        await workspace_for(fake).desktop.type("a" * 4096)
    assert len(fake.received(PERFORM)) == 2


async def test_a_workspace_without_a_desktop(fake: Fake) -> None:
    fake.rpc(SCREENSHOT, Reply(404, rpc_failure("unimplemented", "unsupported")))
    with pytest.raises(CapabilityUnavailableError):
        await workspace_for(fake).desktop.screenshot()
