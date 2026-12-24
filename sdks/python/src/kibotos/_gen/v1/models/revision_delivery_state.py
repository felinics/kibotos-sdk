from typing import Literal

RevisionDeliveryState = Literal["not_ready", "ready", "unknown"]

REVISION_DELIVERY_STATE_VALUES: set[RevisionDeliveryState] = {
    "not_ready",
    "ready",
    "unknown",
}


def check_revision_delivery_state(value: str) -> RevisionDeliveryState:
    if value in REVISION_DELIVERY_STATE_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {REVISION_DELIVERY_STATE_VALUES!r}"
    )
