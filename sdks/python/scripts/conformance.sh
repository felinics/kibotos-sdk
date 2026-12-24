#!/usr/bin/env bash
# Runs tests/e2e against the conformance server and checks that the tests reach
# every operation of contracts/, with every parameter. More arguments go to pytest.
#
#   uv run scripts/conformance.sh
#   PYTHON=/path/to/python scripts/conformance.sh -k files
set -euo pipefail

sdk=$(cd "$(dirname "$0")/.." && pwd)
server=$sdk/../../conformance
work=$(mktemp -d)
go -C "$server" build -o "$work/conformance" .
mkfifo "$work/stdin"
(cd "$server" && exec "$work/conformance" --ready-file "$work/ready.json" --exit-on-stdin-close) \
  <"$work/stdin" >"$work/log" 2>&1 &
exec 3>"$work/stdin" # The server ends when this is closed.
trap 'exec 3>&-; wait; rm -rf "$work"' EXIT
for _ in $(seq 100); do
  [ -s "$work/ready.json" ] && break
  sleep 0.1
done
[ -s "$work/ready.json" ] || { cat "$work/log" >&2; exit 1; }

field() { sed -n "s/.*\"$1\": *\"\([^\"]*\)\".*/\1/p" "$work/ready.json"; }
KIBOTOS_API_URL=$(field api_url)
KIBOTOS_API_KEY=$(field api_key)
KIBOTOS_CONTROL_URL=$(field control_url)
export KIBOTOS_API_URL KIBOTOS_API_KEY KIBOTOS_CONTROL_URL

cd "$sdk"
status=0
"${PYTHON:-python}" -m pytest tests/e2e "$@" || status=$?
# No SDK offers these. The first two return the contract itself, the others detach every volume.
allow=getOpenAPIJSON,getOpenAPIYAML,attachWorkspaceVolume,detachWorkspaceVolume
# "volumes" does what "volume" does, and "drain_seconds" has no effect.
allow+=,createWorkspace.volume,createWorkspace.network.drain_seconds
allow+=,setWorkspaceNetwork.drain_seconds,replaceEgress.drain_seconds
"$work/conformance" report --url "$KIBOTOS_CONTROL_URL" --require-all --allow "$allow" || status=$?
exit "$status"
