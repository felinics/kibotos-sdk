#!/usr/bin/env bash
# Runs the e2e suite against the conformance server and checks that a flag of
# kibo leads to every parameter of contracts/. Arguments go to go test.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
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

cd "$root/cli"
go build -race -o "$work/kibo" ./cmd/kibo
export KIBOTOS_E2E_BINARY="$work/kibo"
go test -tags e2e -count=1 -timeout 10m "$@" ./e2e

# What no flag of kibo leads to: what the SDK does by itself or replaces with
# another request, extra directories, and the parts of a new workspace that have
# commands of their own.
allow=getOpenAPIJSON,getOpenAPIYAML
allow+=,cancelUpload,getUploadOffset,FilesystemService/WatchDir,ProcessService/Lookup,createWorkspaceSession.expected_generation
allow+=,attachWorkspaceVolume,detachWorkspaceVolume,createWorkspace.volumes.delete_with_workspace
allow+=,createWorkspace.network,createWorkspace.directories,setWorkspaceDirectories
"$work/conformance" report --url "$KIBOTOS_CONTROL_URL" --require-all --allow "$allow"
