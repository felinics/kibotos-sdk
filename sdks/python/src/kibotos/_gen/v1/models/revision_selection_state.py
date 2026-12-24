from typing import Literal

RevisionSelectionState = Literal["not_selectable", "selectable"]

REVISION_SELECTION_STATE_VALUES: set[RevisionSelectionState] = {
    "not_selectable",
    "selectable",
}


def check_revision_selection_state(value: str) -> RevisionSelectionState:
    if value in REVISION_SELECTION_STATE_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {REVISION_SELECTION_STATE_VALUES!r}"
    )
