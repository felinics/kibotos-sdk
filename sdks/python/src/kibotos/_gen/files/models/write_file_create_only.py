from typing import Literal

WriteFileCreateOnly = Literal["", "0", "1", "false", "true"]

WRITE_FILE_CREATE_ONLY_VALUES: set[WriteFileCreateOnly] = {
    "",
    "0",
    "1",
    "false",
    "true",
}


def check_write_file_create_only(value: str) -> WriteFileCreateOnly:
    if value in WRITE_FILE_CREATE_ONLY_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {WRITE_FILE_CREATE_ONLY_VALUES!r}"
    )
