from typing import Literal

NetworkMode = Literal["deny_all", "public_internet"]

NETWORK_MODE_VALUES: set[NetworkMode] = {
    "deny_all",
    "public_internet",
}


def check_network_mode(value: str) -> NetworkMode:
    if value in NETWORK_MODE_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {NETWORK_MODE_VALUES!r}"
    )
