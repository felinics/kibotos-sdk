from typing import Literal

EgressProtocol = Literal["shadowsocks", "socks5", "wireguard"]

EGRESS_PROTOCOL_VALUES: set[EgressProtocol] = {
    "shadowsocks",
    "socks5",
    "wireguard",
}


def check_egress_protocol(value: str) -> EgressProtocol:
    if value in EGRESS_PROTOCOL_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {EGRESS_PROTOCOL_VALUES!r}"
    )
