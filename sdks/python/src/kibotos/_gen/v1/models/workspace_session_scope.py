from typing import Literal

WorkspaceSessionScope = Literal[
    "desktop:control",
    "files:read",
    "files:write",
    "processes:execute",
    "services:connect",
]

WORKSPACE_SESSION_SCOPE_VALUES: set[WorkspaceSessionScope] = {
    "desktop:control",
    "files:read",
    "files:write",
    "processes:execute",
    "services:connect",
}


def check_workspace_session_scope(value: str) -> WorkspaceSessionScope:
    if value in WORKSPACE_SESSION_SCOPE_VALUES:
        return value
    raise TypeError(
        f"Unexpected value {value!r}. Expected one of {WORKSPACE_SESSION_SCOPE_VALUES!r}"
    )
