#!/usr/bin/env bash
# Generate the internal code of one SDK, or of the conformance server, from
# the files in contracts/.
#
#   codegen/generate.sh go|typescript|python|conformance
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

work=$(mktemp -d)
out=

# A failed run puts back what was there, so that nobody commits half of it.
finish() {
  status=$?
  if [ "$status" -ne 0 ] && [ -d "$work/previous" ]; then
    (cd "$work/previous" && find . -name .replaced) | while read -r mark; do
      dir=${mark%/.replaced}
      rm -rf "$dir" "$work/previous/$mark"
      mv "$work/previous/$dir" "$dir"
    done
  fi
  rm -rf "$work"
}
trap finish EXIT

# replace DIR moves a generated directory out of the way.
replace() {
  out=$1
  if [ -d "$out" ]; then
    mkdir -p "$work/previous/$(dirname "$out")"
    mv "$out" "$work/previous/$out"
    touch "$work/previous/$out/.replaced"
  fi
  mkdir -p "$out"
}

# The OpenAPI operations return the contract itself, which no SDK needs.
script() { uv run --quiet --script "$@"; }

case "${1:?usage: codegen/generate.sh go|typescript|python|conformance}" in
go)
  replace sdks/go/rpc
  replace sdks/go/internal/gen
  mkdir -p "$out"/{v1,files,service}
  generator=github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0
  script codegen/spec.py contracts/v1.yaml "$work/v1.json" --skip-tag OpenAPI --plain-requests
  script codegen/spec.py contracts/dataplane/openapi.yaml "$work/files.json"
  go run "$generator" -config codegen/oapi-codegen-v1.yaml "$work/v1.json"
  go run "$generator" -config codegen/oapi-codegen-files.yaml "$work/files.json"
  buf generate contracts/dataplane/descriptor.binpb --template codegen/buf.gen.go.yaml --exclude-path google
  script codegen/service.py contracts/dataplane/asyncapi.yaml --go "$out/service/service.gen.go"
  gofmt -w "$out" sdks/go/rpc
  ;;
typescript)
  replace sdks/typescript/src/gen
  script codegen/spec.py contracts/v1.yaml "$work/v1.json" --skip-tag OpenAPI
  script codegen/spec.py contracts/dataplane/openapi.yaml "$work/files.json"
  pnpm --dir sdks/typescript install --frozen-lockfile --silent
  (cd sdks/typescript && for api in v1 files; do
    pnpm exec openapi-ts --input "$work/$api.json" --output "src/gen/$api" --client @hey-api/client-fetch --silent
  done)
  buf generate contracts/dataplane/descriptor.binpb --template codegen/buf.gen.typescript.yaml
  script codegen/service.py contracts/dataplane/asyncapi.yaml --typescript "$out/service.ts"
  ;;
python)
  replace sdks/python/src/kibotos/_gen
  script codegen/spec.py contracts/v1.yaml "$work/v1.json" --skip-tag OpenAPI --open-enums --absent-as-none
  script codegen/spec.py contracts/dataplane/openapi.yaml "$work/files.json" --open-enums --drop-const
  for api in v1 files; do
    uv tool run --quiet --with ruff==0.15.22 openapi-python-client@0.30.0 generate --path "$work/$api.json" \
      --config codegen/openapi-python-client.yaml --custom-template-path codegen/python-templates --meta none --output-path "$out/$api" --fail-on-warning
  done
  script codegen/rpc_python.py contracts/dataplane/descriptor.binpb "$out/rpc.py"
  script codegen/service.py contracts/dataplane/asyncapi.yaml --python "$out/service.py"
  printf '"""Generated from the files in contracts/. Import from kibotos instead."""\n' >"$out/__init__.py"
  ;;
conformance)
  replace conformance/internal/gen
  mkdir -p "$out"/{v1,rpc}
  generator=github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0
  script codegen/spec.py contracts/v1.yaml "$work/v1.json" --skip-tag OpenAPI
  go run "$generator" -config codegen/oapi-codegen-conformance.yaml "$work/v1.json"
  buf generate contracts/dataplane/descriptor.binpb --template codegen/buf.gen.conformance.yaml --exclude-path google
  gofmt -w "$out"
  ;;
*)
  echo "unknown language: $1" >&2
  exit 2
  ;;
esac
