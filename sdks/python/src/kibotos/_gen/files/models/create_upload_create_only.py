from typing import Literal

CreateUploadCreateOnly = Literal["", "0", "1", "false", "true"]

CREATE_UPLOAD_CREATE_ONLY_VALUES: set[CreateUploadCreateOnly] = {
    "",
    "0",
    "1",
    "false",
    "true",
}


def check_create_upload_create_only(value: str) -> CreateUploadCreateOnly:
    if value in CREATE_UPLOAD_CREATE_ONLY_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {CREATE_UPLOAD_CREATE_ONLY_VALUES!r}"
    )
