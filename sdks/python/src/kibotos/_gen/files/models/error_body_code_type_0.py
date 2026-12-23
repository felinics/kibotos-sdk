from typing import Literal

ErrorBodyCodeType0 = Literal[
    "aborted",
    "already_exists",
    "canceled",
    "data_loss",
    "deadline_exceeded",
    "failed_precondition",
    "internal",
    "invalid_argument",
    "not_found",
    "out_of_range",
    "permission_denied",
    "resource_exhausted",
    "unauthenticated",
    "unavailable",
    "unimplemented",
    "unknown",
]

ERROR_BODY_CODE_TYPE_0_VALUES: set[ErrorBodyCodeType0] = {
    "aborted",
    "already_exists",
    "canceled",
    "data_loss",
    "deadline_exceeded",
    "failed_precondition",
    "internal",
    "invalid_argument",
    "not_found",
    "out_of_range",
    "permission_denied",
    "resource_exhausted",
    "unauthenticated",
    "unavailable",
    "unimplemented",
    "unknown",
}


def check_error_body_code_type_0(value: str) -> ErrorBodyCodeType0:
    if value in ERROR_BODY_CODE_TYPE_0_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {ERROR_BODY_CODE_TYPE_0_VALUES!r}"
    )
