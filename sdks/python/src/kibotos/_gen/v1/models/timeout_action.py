from typing import Literal

TimeoutAction = Literal["delete", "stop"]

TIMEOUT_ACTION_VALUES: set[TimeoutAction] = {
    "delete",
    "stop",
}


def check_timeout_action(value: str) -> TimeoutAction:
    if value in TIMEOUT_ACTION_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {TIMEOUT_ACTION_VALUES!r}"
    )
