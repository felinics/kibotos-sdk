from typing import Literal

BuildFailureCode = Literal[
    "build_failed",
    "build_timeout",
    "capacity_unavailable",
    "image_invalid",
    "platform_error",
    "quota_exceeded",
    "registration_rejected",
    "source_invalid",
    "source_timeout",
]

BUILD_FAILURE_CODE_VALUES: set[BuildFailureCode] = {
    "build_failed",
    "build_timeout",
    "capacity_unavailable",
    "image_invalid",
    "platform_error",
    "quota_exceeded",
    "registration_rejected",
    "source_invalid",
    "source_timeout",
}


def check_build_failure_code(value: str) -> BuildFailureCode:
    if value in BUILD_FAILURE_CODE_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {BUILD_FAILURE_CODE_VALUES!r}"
    )
