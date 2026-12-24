"""The messages and clients of what runs in a workspace: ``session.process_service`` and others.

A message is the JSON object that travels: a dict with names in lowerCamelCase, 64-bit integers as
strings and bytes as base64.
"""

from ._gen.rpc import *  # noqa: F403
