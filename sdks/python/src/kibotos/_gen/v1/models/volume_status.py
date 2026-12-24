from typing import Literal

VolumeStatus = Literal[
    "attached",
    "available",
    "creating",
    "deleting",
    "failed",
    "lost",
    "resizing",
    "unknown",
]

VOLUME_STATUS_VALUES: set[VolumeStatus] = {
    "attached",
    "available",
    "creating",
    "deleting",
    "failed",
    "lost",
    "resizing",
    "unknown",
}


def check_volume_status(value: str) -> VolumeStatus:
    if value in VOLUME_STATUS_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {VOLUME_STATUS_VALUES!r}"
    )
