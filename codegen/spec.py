# /// script
# requires-python = ">=3.12"
# dependencies = ["pyyaml==6.0.3"]
# ///
"""Prepare an OpenAPI contract for one generator.

The files below contracts/ are copies of the published contracts and are never
edited here. What a generator cannot digest is adjusted in its input only:

    uv run codegen/spec.py IN.yaml OUT.json [--skip-tag TAG] [--open-enums] [--drop-const] [--plain-requests]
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


# An empty object of these types says something else than no object.
EMPTY_IS_A_VALUE = {SCHEMAS + "EgressTLSInput"}


def plain_requests(spec: dict) -> dict:
    """Make what a program fills in pleasant to write in Go.

    An optional property of a request becomes a plain value that is left out
    when it is zero, instead of a pointer. A choice between a string and an
    object that says more becomes the object. Responses stay as they are: there
    a missing value has to stay different from an empty one.
    """
    schemas = spec["components"]["schemas"]

    def refs(node, found: set[str]) -> set[str]:
        if isinstance(node, dict):
            name = str(node.get("$ref", "")).removeprefix(SCHEMAS)
            if name in schemas and name not in found:
                found.add(name)
                refs(schemas[name], found)
            for value in node.values():
                refs(value, found)
        elif isinstance(node, list):
            for value in node:
                refs(value, found)
        return found

    def without_null(schema: dict) -> dict:
        if isinstance(schema.get("type"), list):
            types = [name for name in schema["type"] if name != "null"]
            return {**schema, "type": types[0] if len(types) == 1 else types}
        if "anyOf" in schema:
            kept = [option for option in schema["anyOf"] if option != {"type": "null"}]
            if len(kept) == 1:
                return {**{key: value for key, value in schema.items() if key != "anyOf"}, **kept[0]}
        return schema

    bodies = [
        operation["requestBody"]
        for item in spec["paths"].values()
        for operation in item.values()
        if isinstance(operation, dict) and "requestBody" in operation
    ]
    for name in refs(bodies, set()):
        schema = schemas[name]
        for option in schema.get("oneOf", []):
            if option.get("type") == "object":
                schema = schemas[name] = {**option, "description": schema.get("description", option.get("description", ""))}
        required = schema.get("required", [])
        for key, value in schema.get("properties", {}).items():
            optional = key not in required
            if optional or value.get("writeOnly"):
                plain = without_null(value) if optional else value
                if plain.get("$ref") in EMPTY_IS_A_VALUE:
                    continue
                schema["properties"][key] = {**plain, "x-go-type-skip-optional-pointer": True, "x-omitempty": False, "x-omitzero": optional}
    return spec


def field_docs(spec: dict) -> dict:
    """Drop the name of the field that starts some descriptions: the generator puts it there itself."""

    def visit(node: dict) -> dict:
        for key, value in node.get("properties", {}).items():
            word, _, rest = value.get("description", "").partition(" ")
            if rest and word.lower() == key.replace("_", ""):
                node["properties"][key] = {**value, "description": rest}
        return node

    return walk(spec, visit)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("source", type=pathlib.Path)
    parser.add_argument("target", type=pathlib.Path)
    parser.add_argument("--skip-tag", action="append", default=[])
    parser.add_argument("--open-enums", action="store_true")
    parser.add_argument("--drop-const", action="store_true")
    parser.add_argument("--plain-requests", action="store_true")
    options = parser.parse_args()

    spec = yaml.load(options.source.read_text(encoding="utf-8"), Loader)
    for tag in options.skip_tag:
        spec = skip_tag(spec, tag)
    if options.drop_const:
        spec = drop_const(spec)
    if options.open_enums:
        spec = open_enums(spec)
    if options.plain_requests:
        spec = field_docs(plain_requests(spec))
    options.target.parent.mkdir(parents=True, exist_ok=True)
    options.target.write_text(json.dumps(spec, indent=1, ensure_ascii=False) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
