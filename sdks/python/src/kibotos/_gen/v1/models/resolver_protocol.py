from typing import Literal

ResolverProtocol = Literal["https", "tcp", "tls", "udp"]

RESOLVER_PROTOCOL_VALUES: set[ResolverProtocol] = {
    "https",
    "tcp",
    "tls",
    "udp",
}


def check_resolver_protocol(value: str) -> ResolverProtocol:
    if value in RESOLVER_PROTOCOL_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {RESOLVER_PROTOCOL_VALUES!r}"
    )
