# Written by scripts/sync.py from _async/test_desktop.py. DO NOT EDIT.
from __future__ import annotations

from ..deployment import Deployment
from .tools import new_client


def test_desktop(shared: Deployment) -> None:
    with new_client() as client:
        desktop = client.workspaces.ref(shared.desktop).desktop
        shot = desktop.screenshot()
        assert shot.image.startswith(b"\x89PNG")
        assert shot.width > 100
        assert shot.height > 100
        desktop.click(320, 180)
        desktop.click(button="right", count=3)
        desktop.double_click(10, 10)
        desktop.move(50, 60)
        desktop.drag(10, 10, 100, 100)
        desktop.scroll("down")
        desktop.scroll("up", 20, x=100, y=100)
        desktop.type("echo hello")
        # More than one request takes. Longer texts are for the unit tests: a real desktop types
        # one character after the other.
        desktop.type("漢字" * 750)
        desktop.press("enter")
        desktop.press("ctrl", "shift", "a")
        desktop.write_clipboard("copied")
        desktop.wait(0.1)
        desktop.wait(2.5)
        desktop.perform(
            [
                {"type": "mouse_down", "x": 5, "y": 5},
                {"type": "wait", "seconds": 0.01},
                {"type": "mouse_up"},
                {"type": "press", "keys": ["escape"]},
            ]
        )
