# Written by scripts/sync.py from _async/desktop.py. DO NOT EDIT.
"""The desktop of a workspace."""

from __future__ import annotations

from collections.abc import Iterable, Mapping
from typing import Any

from .._desktop import (
    DesktopAction,
    MouseButton,
    Screenshot,
    ScrollDirection,
    actions_request,
    at,
    parse_screenshot,
)
from .._gen import rpc
from .session import RPC, DataPlane


class Desktop:
    """The screen, mouse and keyboard of a workspace that has a desktop: ``workspace.desktop``.

    Positions count pixels from the top left corner. Without a position an action happens where the
    pointer is.
    """

    def __init__(self, plane: DataPlane) -> None:
        self._plane = plane

    def screenshot(self) -> Screenshot:
        """Takes a picture of the screen, in PNG format."""
        return parse_screenshot(self._client(repeat=True).screenshot({}))

    def click(
        self,
        x: int | None = None,
        y: int | None = None,
        *,
        button: MouseButton = "left",
        count: int = 1,
    ) -> None:
        """Clicks with a mouse button."""
        self._perform({"type": "click", **at(x, y), "button": button, "count": count})

    def double_click(
        self, x: int | None = None, y: int | None = None, *, button: MouseButton = "left"
    ) -> None:
        """Clicks twice in a row."""
        self.click(x, y, button=button, count=2)

    def move(self, x: int, y: int) -> None:
        """Moves the pointer."""
        self._perform({"type": "move", "x": x, "y": y})

    def drag(
        self, from_x: int, from_y: int, to_x: int, to_y: int, *, button: MouseButton = "left"
    ) -> None:
        """Moves the pointer from one position to another with a button held down."""
        self._perform(
            {"type": "mouse_down", "x": from_x, "y": from_y, "button": button},
            {"type": "move", "x": to_x, "y": to_y},
            {"type": "mouse_up", "button": button},
        )

    def scroll(
        self,
        direction: ScrollDirection,
        amount: int = 3,
        *,
        x: int | None = None,
        y: int | None = None,
    ) -> None:
        """Turns the mouse wheel by a number of notches."""
        self._perform({"type": "scroll", "direction": direction, "amount": amount, **at(x, y)})

    def type(self, text: str) -> None:
        """Types text. For long text use ``write_clipboard`` and paste it."""
        self._perform({"type": "type", "text": text})

    def press(self, *keys: str) -> None:
        """Presses a key, or several together: ``press("ctrl", "c")``.

        A key is a character, or a name such as ``enter``, ``tab``, ``escape``, ``backspace``,
        ``delete``, ``up``, ``pagedown``, ``f1``, ``ctrl``, ``alt``, ``shift`` or ``super``.
        """
        self._perform({"type": "press", "keys": list(keys)})

    def write_clipboard(self, text: str) -> None:
        """Puts text on the clipboard."""
        self._perform({"type": "write_clipboard", "text": text})

    def wait(self, seconds: float) -> None:
        """Waits in the workspace. It is of use between other actions in ``perform``."""
        self._perform({"type": "wait", "seconds": seconds})

    def perform(self, actions: Iterable[DesktopAction | Mapping[str, Any]]) -> None:
        """Carries out several actions in one request, in order.

        Keys and buttons that are still held at the end are released.
        """
        self._perform(*actions)

    def _perform(self, *actions: Mapping[str, Any]) -> None:
        self._client(repeat=False).perform_actions(actions_request(actions))

    def _client(self, *, repeat: bool) -> rpc.DesktopServiceClient:
        return rpc.DesktopServiceClient(RPC(self._plane, repeat=repeat))
