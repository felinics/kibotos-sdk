from typing import Literal

LoopbackAddressFamily = Literal["ipv4", "ipv6"]

LOOPBACK_ADDRESS_FAMILY_VALUES: set[LoopbackAddressFamily] = {
    "ipv4",
    "ipv6",
}


def check_loopback_address_family(value: str) -> LoopbackAddressFamily:
    if value in LOOPBACK_ADDRESS_FAMILY_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {LOOPBACK_ADDRESS_FAMILY_VALUES!r}"
    )
