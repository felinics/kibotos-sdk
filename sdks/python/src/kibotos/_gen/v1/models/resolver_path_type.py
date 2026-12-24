from typing import Literal

ResolverPathType = Literal["direct", "egress"]

RESOLVER_PATH_TYPE_VALUES: set[ResolverPathType] = {
    "direct",
    "egress",
}


def check_resolver_path_type(value: str) -> ResolverPathType:
    if value in RESOLVER_PATH_TYPE_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {RESOLVER_PATH_TYPE_VALUES!r}"
    )
