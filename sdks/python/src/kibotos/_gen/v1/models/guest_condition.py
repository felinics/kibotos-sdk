from typing import Literal

GuestCondition = Literal["responding", "unresponsive"]

GUEST_CONDITION_VALUES: set[GuestCondition] = {
    "responding",
    "unresponsive",
}


def check_guest_condition(value: str) -> GuestCondition:
    if value in GUEST_CONDITION_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {GUEST_CONDITION_VALUES!r}"
    )
