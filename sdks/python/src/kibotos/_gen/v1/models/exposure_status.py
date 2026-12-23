from typing import Literal

ExposureStatus = Literal["active", "revoked"]

EXPOSURE_STATUS_VALUES: set[ExposureStatus] = {
    "active",
    "revoked",
}


def check_exposure_status(value: str) -> ExposureStatus:
    if value in EXPOSURE_STATUS_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {EXPOSURE_STATUS_VALUES!r}"
    )
