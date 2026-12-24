from typing import Literal

CatalogOwner = Literal["organization", "platform"]

CATALOG_OWNER_VALUES: set[CatalogOwner] = {
    "organization",
    "platform",
}


def check_catalog_owner(value: str) -> CatalogOwner:
    if value in CATALOG_OWNER_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {CATALOG_OWNER_VALUES!r}"
    )
