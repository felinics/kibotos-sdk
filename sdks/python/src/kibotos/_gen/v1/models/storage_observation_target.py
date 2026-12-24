from typing import Literal

StorageObservationTarget = Literal["volume", "writable_layer"]

STORAGE_OBSERVATION_TARGET_VALUES: set[StorageObservationTarget] = {
    "volume",
    "writable_layer",
}


def check_storage_observation_target(value: str) -> StorageObservationTarget:
    if value in STORAGE_OBSERVATION_TARGET_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {STORAGE_OBSERVATION_TARGET_VALUES!r}"
    )
