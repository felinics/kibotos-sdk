from __future__ import annotations

from ..deployment import Deployment
from .tools import new_client


async def test_desktop(shared: Deployment) -> None:
    async with new_client() as client:
        desktop = client.workspaces.ref(shared.desktop).desktop
        shot = await desktop.screenshot()
        assert shot.image.startswith(b"\x89PNG")
        assert shot.width > 100
        assert shot.height > 100
        await desktop.click(320, 180)
        await desktop.click(button="right", count=3)
        await desktop.double_click(10, 10)
        await desktop.move(50, 60)
        await desktop.drag(10, 10, 100, 100)
        await desktop.scroll("down")
        await desktop.scroll("up", 20, x=100, y=100)
        await desktop.type("echo hello")
        # More than one request takes. Longer texts are for the unit tests: a real desktop types
        # one character after the other.
        await desktop.type("漢字" * 750)
        await desktop.press("enter")
        await desktop.press("ctrl", "shift", "a")
        await desktop.write_clipboard("copied")
        await desktop.wait(0.1)
        await desktop.wait(2.5)
        await desktop.perform(
            [
                {"type": "mouse_down", "x": 5, "y": 5},
                {"type": "wait", "seconds": 0.01},
                {"type": "mouse_up"},
                {"type": "press", "keys": ["escape"]},
            ]
        )
