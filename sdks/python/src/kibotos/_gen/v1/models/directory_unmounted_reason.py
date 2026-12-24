from typing import Literal

DirectoryUnmountedReason = Literal[
    "covered", "not_a_directory", "removed", "storage_full", "unknown"
]

DIRECTORY_UNMOUNTED_REASON_VALUES: set[DirectoryUnmountedReason] = {
    "covered",
    "not_a_directory",
    "removed",
    "storage_full",
    "unknown",
}


def check_directory_unmounted_reason(value: str) -> DirectoryUnmountedReason:
    if value in DIRECTORY_UNMOUNTED_REASON_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {DIRECTORY_UNMOUNTED_REASON_VALUES!r}"
    )
