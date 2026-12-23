from typing import Literal

GuestAccountUnavailableReason = Literal[
    "lookup_failed", "no_home", "not_found", "privileged"
]

GUEST_ACCOUNT_UNAVAILABLE_REASON_VALUES: set[GuestAccountUnavailableReason] = {
    "lookup_failed",
    "no_home",
    "not_found",
    "privileged",
}


def check_guest_account_unavailable_reason(value: str) -> GuestAccountUnavailableReason:
    if value in GUEST_ACCOUNT_UNAVAILABLE_REASON_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {GUEST_ACCOUNT_UNAVAILABLE_REASON_VALUES!r}"
    )
