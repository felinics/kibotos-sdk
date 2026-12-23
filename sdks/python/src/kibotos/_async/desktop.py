"""The desktop of a workspace."""

from __future__ import annotations

from collections.abc import Iterable, Mapping
from typing import Any, overload

from .._desktop import (
    DesktopAction,
    KeyName,
    MouseButton,
    Screenshot,
    ScrollDirection,
    actions_request,
    at,
    parse_screenshot,
    scroll_requests,
    seconds_needed,
    text_requests,
    wait_requests,
)
from .._gen import rpc
from .session import AsyncDataPlane, AsyncRPC


class AsyncDesktop:
    """The screen, mouse and keyboard of a workspace that has a desktop: ``workspace.desktop``.

    Positions count pixels from the top left corner. Without a position an action happens where the
    pointer is.
    """

    def __init__(self, plane: AsyncDataPlane) -> None:
        self._plane = plane

    async def screenshot(self) -> Screenshot:
        """Takes a picture of the screen, in PNG format."""
        return parse_screenshot(await self._client(repeat=True).screenshot({}))

    async def click(
        self,
        x: int | None = None,
        y: int | None = None,
        *,
        button: MouseButton = "left",
        count: int = 1,
    ) -> None:
        """Clicks with a mouse button."""
        await self._perform({"type": "click", **at(x, y), "button": button, "count": count})

    async def double_click(
        self, x: int | None = None, y: int | None = None, *, button: MouseButton = "left"
    ) -> None:
        """Clicks twice in a row."""
        await self.click(x, y, button=button, count=2)

    async def move(self, x: int, y: int) -> None:
        """Moves the pointer."""
        await self._perform({"type": "move", "x": x, "y": y})

    async def drag(
        self, from_x: int, from_y: int, to_x: int, to_y: int, *, button: MouseButton = "left"
    ) -> None:
        """Moves the pointer from one position to another with a button held down."""
        await self._perform(
            {"type": "mouse_down", "x": from_x, "y": from_y, "button": button},
            {"type": "move", "x": to_x, "y": to_y},
            {"type": "mouse_up", "button": button},
        )

    async def scroll(
        self,
        direction: ScrollDirection,
        amount: int = 3,
        *,
        x: int | None = None,
        y: int | None = None,
    ) -> None:
        """Turns the mouse wheel by a number of notches."""
        action = {"type": "scroll", "direction": direction, **at(x, y)}
        for actions in scroll_requests(action, amount):
            await self._perform(*actions)

    async def type(self, text: str) -> None:
        """Types text of any length.

        The desktop types one character after the other, so a long text takes time: 4096 characters
        about a minute. It is sent in several requests, and when one of them fails, what was typed
        before stays. Pasting is faster: ``write_clipboard`` and then ``press("ctrl", "v")``.
        """
        for actions in text_requests(text):
            await self._perform(*actions)

    async def press(self, *keys: KeyName | str) -> None:
        """Presses a key, or up to 8 together: ``press("ctrl", "c")``.

        A key is a character or one of these names, in which case does not matter: ``shift``,
        ``ctrl``, ``alt``, ``super``, ``enter``, ``tab``, ``escape``, ``backspace``, ``delete``,
        ``insert``, ``space``, ``home``, ``end``, ``pageup``, ``pagedown``, ``up``, ``down``,
        ``left``, ``right`` and ``f1`` to ``f12``.
        """
        await self._perform({"type": "press", "keys": list(keys)})

    async def write_clipboard(self, text: str) -> None:
        """Puts text on the clipboard, at most 65536 bytes in UTF-8."""
        await self._perform({"type": "write_clipboard", "text": text})

    async def wait(self, seconds: float) -> None:
        """Waits in the workspace. It is of use between other actions in ``perform``."""
        for actions in wait_requests(seconds):
            await self._perform(*actions)

    # Two signatures, because mypy cannot match a list of literals with a union of the two.
    @overload
    async def perform(self, actions: Iterable[DesktopAction]) -> None: ...

    @overload
    async def perform(self, actions: Iterable[Mapping[str, Any]]) -> None: ...

    async def perform(self, actions: Iterable[DesktopAction] | Iterable[Mapping[str, Any]]) -> None:
        """Carries out several actions in one request, in order.

        Keys and buttons that are still held at the end are released. One request has at most 64
        actions and takes at most 20 seconds, where each character to type counts as 0.03 seconds.
        Other limits per action are 1024 bytes of text, 3 clicks, 16 notches, 8 keys and a wait of
        2 seconds, and all waits together have 10. Beyond that this raises ``ValueError`` and does
        nothing.
        """
        await self._perform(*actions)

    async def _perform(self, *actions: Mapping[str, Any]) -> None:
        request = actions_request(actions)
        client = self._client(repeat=False, work=seconds_needed(request))
        await client.perform_actions(request)

    def _client(self, *, repeat: bool, work: float = 0) -> rpc.AsyncDesktopServiceClient:
        return rpc.AsyncDesktopServiceClient(AsyncRPC(self._plane, repeat=repeat, work=work))
