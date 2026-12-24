from typing import Literal

WorkspaceStopDurability = Literal["confirmed", "unconfirmed"]

WORKSPACE_STOP_DURABILITY_VALUES: set[WorkspaceStopDurability] = {
    "confirmed",
    "unconfirmed",
}


def check_workspace_stop_durability(value: str) -> WorkspaceStopDurability:
    if value in WORKSPACE_STOP_DURABILITY_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {WORKSPACE_STOP_DURABILITY_VALUES!r}"
    )
