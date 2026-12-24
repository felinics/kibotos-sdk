from typing import Literal

BuildStatus = Literal[
    "awaiting_source",
    "building",
    "canceled",
    "failed",
    "preparing",
    "publishing",
    "registering",
    "succeeded",
]

BUILD_STATUS_VALUES: set[BuildStatus] = {
    "awaiting_source",
    "building",
    "canceled",
    "failed",
    "preparing",
    "publishing",
    "registering",
    "succeeded",
}


def check_build_status(value: str) -> BuildStatus:
    if value in BUILD_STATUS_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {BUILD_STATUS_VALUES!r}"
    )
