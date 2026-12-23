# /// script
# requires-python = ">=3.12"
# dependencies = ["pyyaml==6.0.3"]
# ///
"""Prepare an OpenAPI contract for one generator.

The files below contracts/ are copies of the published contracts and are never
edited here. What a generator cannot digest is adjusted in its input only:

    uv run codegen/spec.py IN.yaml OUT.json [--skip-tag TAG] [--open-enums] [--drop-const] [--absent-as-none]
"""

import argparse
import json
import pathlib

import yaml

SCHEMAS = "#/components/schemas/"


class Loader(yaml.CSafeLoader if hasattr(yaml, "CSafeLoader") else yaml.SafeLoader):
    """A loader that keeps timestamps in examples as the strings they are."""


Loader.yaml_implicit_resolvers = {
    first: [(tag, pattern) for tag, pattern in resolvers if tag != "tag:yaml.org,2002:timestamp"]
    for first, resolvers in Loader.yaml_implicit_resolvers.items()
}


def walk(node, visit):
    """Replace every value below node by visit(value), children first."""
    if isinstance(node, dict):
        return visit({key: walk(value, visit) for key, value in node.items()})
    if isinstance(node, list):
        return [walk(value, visit) for value in node]
    return node


def skip_tag(spec: dict, tag: str) -> dict:
    """Leave out the operations of one tag."""
    for path, item in list(spec["paths"].items()):
        kept = {key: value for key, value in item.items() if not (isinstance(value, dict) and tag in value.get("tags", []))}
        if any(isinstance(value, dict) and "responses" in value for value in kept.values()):
            spec["paths"][path] = kept
        else:
            del spec["paths"][path]
    return spec


def is_string_enum(schema) -> bool:
    return isinstance(schema, dict) and schema.get("type") == "string" and "enum" in schema


def open_enums(spec: dict) -> dict:
    """Let every string enum in a schema also hold a string it does not list.

    A server newer than the SDK may answer a value the SDK has not heard of. A
    generated client that refuses it would break programs that never look at
    that field.
    """
    schemas = spec.get("components", {}).get("schemas", {})
    named = {SCHEMAS + name for name, schema in schemas.items() if is_string_enum(schema)}

    def visit(node: dict) -> dict:
        if node.get("$ref") in named or is_string_enum(node):
            return {"anyOf": [node, {"type": "string"}]}
        return node

    for name, schema in schemas.items():
        if not is_string_enum(schema):
            schemas[name] = walk(schema, visit)
    return spec


def drop_const(spec: dict) -> dict:
    """Turn a constant integer into an integer; the caller sends the constant."""

    def visit(node: dict) -> dict:
        if node.get("type") == "integer" and "const" in node:
            return {key: value for key, value in node.items() if key != "const"}
        return node

    return walk(spec, visit)


def absent_as_none(spec: dict) -> dict:
    """Let an optional property be null instead, so that one value says "not there".

    Null and absent differ only in the body of a PATCH, where null clears the
    value. Such properties are left alone.
    """

    def nullable(schema: dict) -> bool:
        kind = schema.get("type")
        return (isinstance(kind, list) and "null" in kind) or any(
            option.get("type") == "null" for key in ("anyOf", "oneOf") for option in schema.get(key, []))

    def relax(schema: dict, patch: bool) -> dict:
        def visit(node: dict) -> dict:
            properties = node.get("properties")
            if not isinstance(properties, dict) or node.get("type") != "object":
                return node
            required = list(node.get("required", []))
            for name, value in properties.items():
                if name in required or (patch and nullable(value)):
                    continue
                required.append(name)
                if not nullable(value):
                    notes = {key: value[key] for key in ("description", "example") if key in value}
                    options = value["anyOf"] if "anyOf" in value else [value]
                    properties[name] = {"anyOf": [*options, {"type": "null"}], **notes}
            return {**node, "required": required}

        return walk(schema, visit)

    patched = {
        media["schema"]["$ref"].removeprefix(SCHEMAS)
        for item in spec["paths"].values()
        for media in item.get("patch", {}).get("requestBody", {}).get("content", {}).values()
        if "$ref" in media.get("schema", {})
    }
    schemas = spec["components"]["schemas"]
    for name in schemas:
        schemas[name] = relax(schemas[name], name in patched)
    return spec


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("source", type=pathlib.Path)
    parser.add_argument("target", type=pathlib.Path)
    parser.add_argument("--skip-tag", action="append", default=[])
    parser.add_argument("--open-enums", action="store_true")
    parser.add_argument("--drop-const", action="store_true")
    parser.add_argument("--absent-as-none", action="store_true")
    options = parser.parse_args()

    spec = yaml.load(options.source.read_text(encoding="utf-8"), Loader)
    for tag in options.skip_tag:
        spec = skip_tag(spec, tag)
    if options.drop_const:
        spec = drop_const(spec)
    if options.open_enums:
        spec = open_enums(spec)
    if options.absent_as_none:
        spec = absent_as_none(spec)
    options.target.parent.mkdir(parents=True, exist_ok=True)
    options.target.write_text(json.dumps(spec, indent=1, ensure_ascii=False) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
