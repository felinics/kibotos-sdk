"""Input for the desktop of a workspace. No I/O."""

from __future__ import annotations

import base64
from collections.abc import Iterable, Iterator, Mapping
from dataclasses import dataclass, field
from typing import Any, Final, Literal, Required, TypeAlias, TypedDict

from ._connect import protocol_error
from ._gen import rpc

MouseButton: TypeAlias = Literal["left", "middle", "right"]
ScrollDirection: TypeAlias = Literal["up", "down", "left", "right"]
KeyName: TypeAlias = Literal[
    "shift", "ctrl", "alt", "super",
    "enter", "tab", "escape", "backspace", "delete", "insert", "space",
    "home", "end", "pageup", "pagedown", "up", "down", "left", "right",
    "f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12",
]  # fmt: skip
"""The names of keys. A key that writes a character is named by that character."""

# What the desktop accepts in one request.
MAX_ACTIONS: Final = 64
MAX_KEYS: Final = 8
MAX_TEXT_BYTES: Final = 1024
MAX_CLIPBOARD_BYTES: Final = 65536
MAX_CLICKS: Final = 3
MAX_SCROLL: Final = 16
MAX_WAIT_MS: Final = 2000
MAX_ALL_WAITS_MS: Final = 10_000
# The platform ends a request after 30 seconds, whatever is left to do. The desktop types one
# character after the other. That takes at least 12 ms for each, and longer for those that are not
# on its keyboard.
MAX_SECONDS: Final = 20
SECONDS_PER_CHARACTER: Final = 0.03


@dataclass(frozen=True)
class Screenshot:
    """What the screen of a workspace showed."""

    image: bytes = field(repr=False)
    """A PNG image."""
    width: int
    height: int


class MoveAction(TypedDict):
    """Moves the pointer."""

    type: Literal["move"]
    x: int
    y: int


class ClickAction(TypedDict, total=False):
    """Clicks, where the pointer is or at a position."""

    type: Required[Literal["click"]]
    x: int
    y: int
    button: MouseButton
    count: int


class MouseButtonAction(TypedDict, total=False):
    """Holds a button down, or releases it."""

    type: Required[Literal["mouse_down", "mouse_up"]]
    x: int
    y: int
    button: MouseButton


class ScrollAction(TypedDict, total=False):
    """Turns the wheel by a number of notches."""

    type: Required[Literal["scroll"]]
    direction: Required[ScrollDirection]
    amount: int
    x: int
    y: int


class PressAction(TypedDict):
    """Presses keys together, such as ``["ctrl", "c"]``."""

    type: Literal["press"]
    keys: list[KeyName | str]


class TextAction(TypedDict):
    """Types text, or puts it on the clipboard."""

    type: Literal["type", "write_clipboard"]
    text: str


class WaitAction(TypedDict):
    """Gives applications time to react."""

    type: Literal["wait"]
    seconds: float


DesktopAction: TypeAlias = (
    MoveAction
    | ClickAction
    | MouseButtonAction
    | ScrollAction
    | PressAction
    | TextAction
    | WaitAction
)

_NAMES: Final = {
    "move": "movePointer",
    "click": "clickPointer",
    "mouse_down": "pressPointer",
    "mouse_up": "releasePointer",
    "scroll": "scrollPointer",
    "press": "pressKeys",
    "type": "typeText",
    "write_clipboard": "writeClipboard",
    "wait": "wait",
}


def _within(value: int, limit: int, what: str, *, least: int = 1) -> int:
    if not least <= value <= limit:
        raise ValueError(f"{what} must be from {least} to {limit}, got {value}")
    return value


def encode_action(action: Mapping[str, Any]) -> Any:
    fields = dict(action)
    kind = fields.pop("type", None)
    if kind not in _NAMES:
        raise ValueError(f"unknown desktop action {kind!r}")
    x, y = fields.pop("x", None), fields.pop("y", None)
    message: dict[str, Any] = {}
    if x is not None and y is not None:
        message["position"] = {"x": x, "y": y}
    elif x is not None or y is not None or kind == "move":
        raise ValueError(f"the action {kind!r} needs both x and y")
    if kind in ("click", "mouse_down", "mouse_up"):
        message["button"] = f"POINTER_BUTTON_{fields.pop('button', 'left').upper()}"
    if kind == "click":
        message["count"] = _within(fields.pop("count", 1), MAX_CLICKS, "the count of a click")
    elif kind == "scroll":
        message["direction"] = f"SCROLL_DIRECTION_{fields.pop('direction').upper()}"
        message["amount"] = _within(fields.pop("amount", 3), MAX_SCROLL, "the amount of a scroll")
    elif kind == "press":
        keys = fields.pop("keys")
        message["keys"] = [keys] if isinstance(keys, str) else list(keys)
        _within(len(message["keys"]), MAX_KEYS, "the number of keys pressed together")
    elif kind == "type":
        message["text"] = fields.pop("text")
        _within(len(message["text"].encode()), MAX_TEXT_BYTES, "the bytes of a typed text")
    elif kind == "write_clipboard":
        message["text"] = fields.pop("text")
        size = len(message["text"].encode())
        _within(size, MAX_CLIPBOARD_BYTES, "the bytes of the clipboard", least=0)
    elif kind == "wait":
        milliseconds = round(fields.pop("seconds") * 1000)
        message["durationMs"] = _within(milliseconds, MAX_WAIT_MS, "the milliseconds of a wait")
    if fields:
        raise ValueError(f"the action {kind!r} does not have {', '.join(map(repr, fields))}")
    return {_NAMES[kind]: message}


def actions_request(actions: Iterable[Mapping[str, Any]]) -> rpc.PerformActionsRequest:
    encoded = [encode_action(action) for action in actions]
    _within(len(encoded), MAX_ACTIONS, "the number of actions in one request")
    waits = sum(action["wait"]["durationMs"] for action in encoded if "wait" in action)
    if waits > MAX_ALL_WAITS_MS:
        raise ValueError(
            f"one request can wait at most {MAX_ALL_WAITS_MS} milliseconds, got {waits}"
        )
    request: rpc.PerformActionsRequest = {"actions": encoded}
    seconds = seconds_needed(request)
    if seconds > MAX_SECONDS:
        raise ValueError(
            f"one request can take at most {MAX_SECONDS} seconds, with {SECONDS_PER_CHARACTER} for "
            f"each character to type, got {seconds:g}. type() sends a long text in parts"
        )
    return request


def seconds_needed(request: rpc.PerformActionsRequest) -> float:
    """How long the desktop may take for a request, on top of what any request takes."""
    actions = request.get("actions", [])
    characters = sum(len(action.get("typeText", {}).get("text", "")) for action in actions)
    waits = sum(action.get("wait", {}).get("durationMs", 0) for action in actions)
    return characters * SECONDS_PER_CHARACTER + waits / 1000


# What does not fit into one action becomes several, and several requests if need be.


def text_requests(text: str) -> Iterator[list[Mapping[str, Any]]]:
    together = int(MAX_SECONDS / SECONDS_PER_CHARACTER)
    for start in range(0, len(text), together):
        parts = _text_parts(text[start : start + together])
        yield [{"type": "type", "text": part} for part in parts]


def _text_parts(text: str) -> Iterator[str]:
    start = size = 0
    for position, character in enumerate(text):
        width = len(character.encode())
        if size + width > MAX_TEXT_BYTES:
            yield text[start:position]
            start, size = position, 0
        size += width
    yield text[start:]


def scroll_requests(action: Mapping[str, Any], amount: int) -> Iterator[list[Mapping[str, Any]]]:
    if amount < 1:
        raise ValueError(f"the amount of a scroll must be at least 1, got {amount}")
    amounts = _parts(amount, MAX_SCROLL)
    return _requests([{**action, "amount": part} for part in amounts], MAX_ACTIONS)


def wait_requests(seconds: float) -> Iterator[list[Mapping[str, Any]]]:
    if seconds < 0:
        raise ValueError(f"the seconds of a wait must not be negative, got {seconds}")
    parts = _parts(round(seconds * 1000), MAX_WAIT_MS)
    return _requests(
        [{"type": "wait", "seconds": part / 1000} for part in parts],
        MAX_ALL_WAITS_MS // MAX_WAIT_MS,
    )


def _parts(total: int, limit: int) -> list[int]:
    return [min(limit, total - start) for start in range(0, total, limit)]


def _requests(actions: list[Mapping[str, Any]], together: int) -> Iterator[list[Mapping[str, Any]]]:
    for start in range(0, len(actions), together):
        yield actions[start : start + together]


def at(x: int | None, y: int | None) -> dict[str, int]:
    position = {"x": x, "y": y}
    return {name: value for name, value in position.items() if value is not None}


def parse_screenshot(raw: rpc.ScreenshotResponse) -> Screenshot:
    image = base64.b64decode(raw.get("image", ""))
    if not image:
        raise protocol_error("a screenshot without an image")
    return Screenshot(image, raw.get("width", 0), raw.get("height", 0))
