from typing import Literal

TemplateRevisionStatus = Literal[
    "building", "deleting", "disabled", "failed", "pending", "publishing", "ready"
]

TEMPLATE_REVISION_STATUS_VALUES: set[TemplateRevisionStatus] = {
    "building",
    "deleting",
    "disabled",
    "failed",
    "pending",
    "publishing",
    "ready",
}


def check_template_revision_status(value: str) -> TemplateRevisionStatus:
    if value in TEMPLATE_REVISION_STATUS_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {TEMPLATE_REVISION_STATUS_VALUES!r}"
    )
