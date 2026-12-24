#!/usr/bin/env bash
# Runs the e2e suite against the conformance server and checks that the suite
# reaches every operation of contracts/ with every parameter, and every public
# method of the SDK.
set -euo pipefail

root=$(cd "$(dirname "$0")/../../.." && pwd)
work=$(mktemp -d)
mkfifo "$work/stdin"
go -C "$root/conformance" build -o "$work/conformance" .
(cd "$root/conformance" && exec "$work/conformance" --ready-file "$work/ready.json" --exit-on-stdin-close) <"$work/stdin" >/dev/null &
exec 3>"$work/stdin" # the server ends when this closes
trap 'exec 3>&-; wait; rm -rf "$work"' EXIT
for _ in $(seq 100); do [ -s "$work/ready.json" ] && break; sleep 0.1; done

field() { sed -n "s/.*\"$1\": *\"\([^\"]*\)\".*/\1/p" "$work/ready.json"; }
KIBOTOS_API_URL=$(field api_url) KIBOTOS_API_KEY=$(field api_key) KIBOTOS_CONTROL_URL=$(field control_url)
export KIBOTOS_API_URL KIBOTOS_API_KEY KIBOTOS_CONTROL_URL

cd "$root/sdks/go"
go test -race -tags e2e -count=1 -timeout 5m -coverpkg=. -coverprofile="$work/cover.out" "$@" ./e2e
failed=0
"$work/conformance" report --url "$KIBOTOS_CONTROL_URL" --require-all \
  --allow getOpenAPIJSON,getOpenAPIYAML,attachWorkspaceVolume,detachWorkspaceVolume || failed=1

# Public functions and methods that no test called.
missed=$(go tool cover -func="$work/cover.out" | awk '$2 ~ /^[A-Z]/ && $NF == "0.0%"')
if [ -n "$missed" ]; then
  echo "The suite does not call:" >&2
  echo "$missed" >&2
  failed=1
fi
exit $failed
