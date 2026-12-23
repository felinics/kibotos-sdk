from typing import Literal

ShadowsocksMethod = Literal[
    "2022-blake3-aes-128-gcm",
    "2022-blake3-aes-256-gcm",
    "2022-blake3-chacha20-poly1305",
]

SHADOWSOCKS_METHOD_VALUES: set[ShadowsocksMethod] = {
    "2022-blake3-aes-128-gcm",
    "2022-blake3-aes-256-gcm",
    "2022-blake3-chacha20-poly1305",
}


def check_shadowsocks_method(value: str) -> ShadowsocksMethod:
    if value in SHADOWSOCKS_METHOD_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {SHADOWSOCKS_METHOD_VALUES!r}"
    )
