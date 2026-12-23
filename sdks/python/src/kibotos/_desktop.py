"""Input for the desktop of a workspace. No I/O."""

from __future__ import annotations

import base64
from collections.abc import Iterable, Mapping
from dataclasses import dataclass, field
from typing import Any, Final, Literal, Required, TypeAlias, TypedDict

from ._connect import protocol_error
from ._gen import rpc

MouseButton: TypeAlias = Literal["left", "middle", "right"]
ScrollDirection: TypeAlias = Literal["up", "down", "left", "right"]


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
    keys: list[str]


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
        message["count"] = fields.pop("count", 1)
    elif kind == "scroll":
        message["direction"] = f"SCROLL_DIRECTION_{fields.pop('direction').upper()}"
        message["amount"] = fields.pop("amount", 3)
    elif kind == "press":
        message["keys"] = (
            [fields.pop("keys")] if isinstance(fields["keys"], str) else list(fields.pop("keys"))
        )
    elif kind in ("type", "write_clipboard"):
        message["text"] = fields.pop("text")
    elif kind == "wait":
        message["durationMs"] = round(fields.pop("seconds") * 1000)
    if fields:
        raise ValueError(f"the action {kind!r} does not have {', '.join(map(repr, fields))}")
    return {_NAMES[kind]: message}


def actions_request(actions: Iterable[Mapping[str, Any]]) -> rpc.PerformActionsRequest:
    return {"actions": [encode_action(action) for action in actions]}


def at(x: int | None, y: int | None) -> dict[str, int]:
    position = {"x": x, "y": y}
    return {name: value for name, value in position.items() if value is not None}


def parse_screenshot(raw: rpc.ScreenshotResponse) -> Screenshot:
    image = base64.b64decode(raw.get("image", ""))
    if not image:
        raise protocol_error("a screenshot without an image")
    return Screenshot(image, raw.get("width", 0), raw.get("height", 0))
