from typing import Literal

GuestMemoryCondition = Literal["normal", "saturated"]

GUEST_MEMORY_CONDITION_VALUES: set[GuestMemoryCondition] = {
    "normal",
    "saturated",
}


def check_guest_memory_condition(value: str) -> GuestMemoryCondition:
    if value in GUEST_MEMORY_CONDITION_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {GUEST_MEMORY_CONDITION_VALUES!r}"
    )
