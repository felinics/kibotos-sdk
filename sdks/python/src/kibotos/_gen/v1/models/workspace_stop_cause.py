from typing import Literal

WorkspaceStopCause = Literal[
    "execution_lost",
    "expired",
    "guest_reset",
    "guest_shutdown",
    "host_isolated",
    "host_memory_exhausted",
    "machine_exited",
    "requested",
]

WORKSPACE_STOP_CAUSE_VALUES: set[WorkspaceStopCause] = {
    "execution_lost",
    "expired",
    "guest_reset",
    "guest_shutdown",
    "host_isolated",
    "host_memory_exhausted",
    "machine_exited",
    "requested",
}


def check_workspace_stop_cause(value: str) -> WorkspaceStopCause:
    if value in WORKSPACE_STOP_CAUSE_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {WORKSPACE_STOP_CAUSE_VALUES!r}"
    )
