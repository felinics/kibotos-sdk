from typing import Literal

ZoneStatus = Literal["available", "draining"]

ZONE_STATUS_VALUES: set[ZoneStatus] = {
    "available",
    "draining",
}


def check_zone_status(value: str) -> ZoneStatus:
    if value in ZONE_STATUS_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {ZONE_STATUS_VALUES!r}"
    )
