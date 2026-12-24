from typing import Literal

BuildSourceType = Literal["archive", "image"]

BUILD_SOURCE_TYPE_VALUES: set[BuildSourceType] = {
    "archive",
    "image",
}


def check_build_source_type(value: str) -> BuildSourceType:
    if value in BUILD_SOURCE_TYPE_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {BUILD_SOURCE_TYPE_VALUES!r}"
    )
