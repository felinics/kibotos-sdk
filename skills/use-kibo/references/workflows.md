# Kibotos Agent Workflows & Troubleshooting

Concrete recipes for driving Kibotos via `kibo`. Use explicit inputs for automation. Human operators can omit essential values in a terminal to use the guided flows.

## Workflow 1: Ephemeral Sandbox with HTTPS Preview

Provision a fast workspace with an auto-stop timeout, expose a web app port, and clean up afterwards:

```bash
# 1. Verify auth and check default zone
kibo whoami --json

# 2. Pick a ready template
kibo template list --json

# 3. Create workspace (waits until available by default; -q prints just the ID)
WS_ID=$(kibo workspace create \
  --template kibotos-coding \
  --name preview-sandbox \
  --timeout 30m --timeout-action stop \
  --label task=preview \
  -q)

# 4. Reuse or create a port 8080 exposure over HTTPS
kibo open "$WS_ID" 8080 --ttl 30m --no-input --json

# 5. Revoke exposure and delete workspace when finished (confirm with user first)
kibo exposure revoke "$WS_ID" 8080 --json
kibo workspace delete "$WS_ID" --json
```

## Workflow 2: Stateful Workspace with a Persistent Volume

Keep datasets, caches, or build artifacts across workspace lifecycles:

```bash
# 1. Create a 50 GiB volume in nrt-1 (waits until available by default)
VOL_ID=$(kibo volume create \
  --size 50Gi \
  --name project-cache \
  --zone nrt-1 \
  --label project=alpha \
  -q)

# 2. Create a workspace in the SAME zone mounting that volume at /data
WS_ID=$(kibo workspace create \
  --template kibotos-coding \
  --zone nrt-1 \
  --name alpha-worker \
  --volume "$VOL_ID" \
  --mount /data \
  -q)

# 3. Later, stop the workspace and grow the volume to 100 GiB
kibo workspace stop "$WS_ID" --json
kibo volume resize "$VOL_ID" --size 100Gi --json

# 4. Detach the volume before deleting it or moving it to another workspace
# (an attached volume cannot be deleted: volume_attached)
kibo workspace volume detach "$WS_ID" "$VOL_ID" --json
```

## Workflow 3: Air-Gapped / Restricted Network Execution

Run untrusted code with outbound internet disabled, or toggle outbound access dynamically:

```bash
# Start with no outbound internet
WS_ID=$(kibo workspace create \
  --template kibotos-coding \
  --name isolated-eval \
  --network deny_all \
  -q)

# Temporarily enable internet to fetch dependencies (waits until applied by default)
kibo workspace network "$WS_ID" --mode public_internet --json

# Lock back down
kibo workspace network "$WS_ID" --mode deny_all --json
```

## Workflow 4: Managing Multiple Environments / Profiles

```bash
# Sign in to separate profiles
kibo login --profile prod
kibo login --profile staging --console-url https://staging-console.kibo.to

# Inspect and switch profiles
kibo profile list --json
kibo profile use staging --json

# Override profile for a single command without changing active profile
kibo workspace list --profile prod --json
```

## Workflow 5. Run a job and copy its output

Use an available workspace. The script sends every path and the exact remote argv.

```bash
kibo cp ./src "$WS_ID:project" --no-input --json
kibo exec "$WS_ID" --workdir project --stream --timeout 900 --no-input --json -- python3 -u main.py
kibo cp "$WS_ID:project/output.log" ./output.log --no-input --json
kibo ws metrics "$WS_ID" --no-input --json
```

`kibo cp` copies files and directories. Check the remote process status before downloading its artifacts. A command has no time limit unless you pass `--timeout`. Use a local file for JSON download metadata. For a service that needs a local connection, start the tunnel in a separate process, read its JSON startup line, and cancel it when finished. The local listener defaults to `127.0.0.1:<port>`; without `--listen` it falls back to a free port when that one is busy or cannot be bound, so read the `listen` field instead of assuming the port.

```bash
kibo tunnel "$WS_ID" 8080 --listen 127.0.0.1:18080 --no-input --json
```

## Workflow 6. Prepare the next workspace start

Use `--restart` for a single change that needs to take effect immediately. For several changes, stop and start once around the full batch. Check the workspace zone and volumes before replacing bindings.

```bash
kibo ws stop "$WS_ID" --no-input --json
kibo ws resize "$WS_ID" --memory 4Gi --no-input --json
kibo ws volume set "$WS_ID" "$VOL_ID:/data" --no-input --json
kibo pack list --zone nrt-1 --no-input --json
kibo ws pack add "$WS_ID" node-22 --no-input --json
kibo ws start "$WS_ID" --no-input --json
```

## Workflow 7. Bind a SOCKS5 egress and custom DNS

Create the resources, capture their canonical IDs, and apply the complete outbound policy to the workspace. The resolver in this example routes through the egress.

```bash
EGRESS_ID=$(kibo egress create --address proxy.example.com:1080 --name proxy \
  --password-env PROXY_PASSWORD --udp-enabled --no-input -q)
RESOLVER_ID=$(kibo resolver create --upstream 10.0.0.53:53 --no-input -q)
kibo ws network "$WS_ID" --mode public_internet \
  --egress "$EGRESS_ID=10.0.0.0/8" --resolver "$RESOLVER_ID=$EGRESS_ID" --no-input --json
```

## Workflow 8. Open a Kibotos workspace in the browser

For a new workspace, create it with the Desktop Pack and use its ID to get the Dashboard URL.

```bash
WS_ID=$(kibo ws create -t kibotos-coding --desktop --no-input -q)
DESKTOP_URL=$(kibo desktop "$WS_ID" --no-input -q)
```

For an existing workspace, request a start or restart if the user wants Desktop activated now.

```bash
kibo desktop "$WS_ID" --start --restart --no-input --json
```

Use the `url` field when the workspace is available and `restart_required` is false. If the command attached the Pack while the workspace was running and you deferred the restart, stop and start the workspace when ready. For direct browser launch from a terminal, use `kibo desktop "$WS_ID"` in a terminal (add `--no-open` to skip the browser). A stopped workspace needs `--start` in automation; `--yes` never starts it.

## Workflow 9. Build and promote an organization template

Use a Kibotos key with `templates:write` and `templates:read`. Build the first revision from a directory with a Containerfile, or from an image with `--image`. Kibotos runs the build; the log goes to stderr.

```bash
TEMPLATE_ID=$(kibo template build ./tools --zone nrt-1 --display-name Tools \
  --description 'Build environment' --tag stable --no-input -q)
```

For the next version, build a revision with a tag of its own and check it before the promotion.

```bash
current=$(kibo template get "$TEMPLATE_ID" --no-input --json | jq -er .tags.stable)
next=$(kibo template revision build "$TEMPLATE_ID" ./tools --tag candidate --no-input -q)
kibo template revision get "$TEMPLATE_ID" "$next" --no-input --json |
  jq '{selection_state, selection_reason, delivery_state, delivery_reason}'
```

A build can take several minutes. To avoid a long-running command, start it, keep its ID, and check it later:

```bash
BUILD_ID=$(kibo template revision build "$TEMPLATE_ID" ./tools --no-wait --no-input -q)
kibo build get "$BUILD_ID" --no-input --json | jq '{status, result, failure}'
kibo build logs "$BUILD_ID" --no-input | tail -n 50
kibo build cancel "$BUILD_ID" --no-input --json
```

After checking the new revision is selectable and ready for delivery, promote it with the observed precondition. A conflict requires checking the current binding. For a new tag, supply `--expect-absent`. A workspace can select the template by tag and independently follow or pin its Packs.

```bash
kibo template tag set "$TEMPLATE_ID" stable "$next" --expected-revision "$current" --no-input --json
kibo ws create --template "$TEMPLATE_ID" --template-tag stable \
  --pack node-22:latest --pack kibotos-desktop-env --no-input --json
kibo template tag delete "$TEMPLATE_ID" candidate --expected-revision "$next" --yes --no-input --json
```

## Workflow 10. Route traffic through WireGuard or Shadowsocks

Create the egress in the workspace zone. For WireGuard, supply the peer's public key and the environment variable containing the client private key. Inspect the derived public key when configuring the remote peer. Bind the egress to the intended destination range.

```bash
WG_ID=$(kibo egress create --zone "$ZONE" --protocol wireguard --endpoint vpn.example.com:51820 \
  --peer-public-key "$PEER_PUBLIC_KEY" --private-key-env WG_PRIVATE_KEY --tunnel-address 10.0.0.2 \
  --udp-enabled --icmp-enabled --no-input -q)
kibo egress get "$WG_ID" --no-input --json | jq -r .wireguard.public_key
kibo ws network use-egress "$WS_ID" "$WG_ID" 10.0.0.0/8 --no-input --json
```

For a Shadowsocks upstream, choose its configured 2022 method and use the matching password environment variable. To rotate credentials, update the egress and provide the new secret again; secrets are never returned, so scripts pass `--password-env`, `--shadowsocks-uri-env` or `--private-key-env`, while a terminal prompts with hidden input. Other settings merge with the current configuration. A new configuration cuts the connections that use the egress.

```bash
SS_ID=$(kibo egress create --zone "$ZONE" --protocol shadowsocks --address ss.example.com:443 \
  --method 2022-blake3-aes-256-gcm --password-env SS_PASSWORD --udp-enabled --no-input -q)
kibo ws network use-egress "$WS_ID" "$SS_ID" 10.0.0.0/8 --no-input --json
kibo egress update "$SS_ID" --protocol shadowsocks --address ss.example.com:443 \
  --method 2022-blake3-aes-256-gcm --password-env SS_NEW_PASSWORD --udp-enabled \
  --no-input --json
```

## Workflow 11. Inspect an unresponsive guest or a full filesystem

```bash
kibo ws list --zone "$ZONE" --guest-condition unresponsive --no-input --json
kibo ws get "$WS_ID" --no-input --json |
  jq '{last_stop, guest_observation, storage_observations, resources, volumes}'
```

Check the last stop cause, durability, and message. If the guest reported an observation, inspect its memory condition, kill count, default account availability, process limits, and tmpfs usage. Compare observation timestamps with the failing operation.

On `storage_full`, use `storage_observations[].target` and `volume_id` to identify the affected filesystem. Free space inside the workspace or increase the relevant disk. For `writable_layer`, choose a new total root size (for example `40Gi`, or MiB as a bare integer) above the existing size. For a volume, match the reported ID to the binding and inspect its size and status before growing it. The following commands apply to separate recovery cases. Allow a restart only when the user has authorized the interruption.

```bash
# Set the new total RootFS capacity on an offline workspace.
kibo ws resize "$WS_ID" --disk "${NEW_ROOT_MIB}Mi" --no-input --json

# Grow the affected volume when it is available.
kibo volume get "$VOL_ID" --no-input --json
kibo volume resize "$VOL_ID" --size "$NEW_VOLUME_SIZE" --no-input --json
```

## Troubleshooting & Recovery

| Symptom / Error | Cause | Fix |
| --- | --- | --- |
| Exit `2` with `ambiguous_name` | The same display name matches multiple resources | Use a canonical ID from `error.details.candidates` |
| Exit `2` with a usage hint | A required argument or flag is missing | Supply the indicated value and rerun |
| Exit `3` (`unauthenticated`) | Missing or revoked API key | Ask user to run `kibo login` or set `KIBOTOS_API_KEY` |
| `zone_mismatch` (`400`) | Volume is in a different zone than the workspace | Inspect `kibo volume get <vol_id> --json` and pass matching `--zone` |
| `template_unavailable_in_zone` (`400`) | Template is not replicated to the requested zone | Check `kibo template get <id> --json` `.zones` and pick a supported zone |
| `invalid_state` (`409`) | Operation requires another status (e.g. attach/detach volume while `available`) | Check `kibo workspace get <id> --json`, stop or start with `--wait` first |
| `operation_in_progress` (`409`, retryable) | Workspace/volume is mid-transition | Wait for current transition (`kibo workspace wait <id> --status available,stopped,failed`) then retry |
| `build_failed` | A step of the Containerfile failed | Read the end of the log (`kibo build logs <build>`), fix the step and build again |
| `image_invalid` after a template build | The image cannot be a template, as the message explains | Fix the image and build again |
| `image_invalid` after a Pack build | The image lacks the labels of a Pack | Add `LABEL app.kibotos.pack.schema=v1 app.kibotos.pack.mount=NAME app.kibotos.pack.path=bin` |
| `invalid_request` from `template register` | The image is not in the registry of the zone, or it runs as root | Push it to the zone. Set `USER` in the image or pass `--user` |
| `build_timeout` | The build took too long | Pass more `--builder-vcpus` or `--builder-memory`, or do less work in the build |
| `already_exists` from `kibo cp` or `kibo files put` | `--create-only` was set and the file exists | Choose another path, or drop `--create-only` if the user wants to overwrite |
| `volume_attached` (`409`) | Deleting a volume still bound (`workspace_id != null`) to a workspace | Stop the workspace, run `kibo workspace volume detach <ws_id> <vol_id>`, then delete the volume |
| `wait_timeout` (retryable, exit `1`) | Operation took longer than wait window; the change is still running | Do not recreate. Run the command in `error.hint`, for example `kibo workspace wait <id> --status available --wait-timeout 10m` (or `kibo volume wait`) |
| `wait_timeout` with a settled `error.resource.status` | The workspace is `available` or `stopped`, or the volume is `available`, and that is not the target | Do not wait again. Act as `error.hint` says: for example `kibo ws start` or `kibo ws stop` |
| `capacity_unavailable` (`503`, retryable) | The zone has no capacity for the request right now | Retry later, or use another zone (`kibo zone list`; pass `--zone` when the command has it) |
| `cancelled` (exit `1`) | The command was interrupted while waiting | The change continues in Kibotos. Check it with `kibo workspace get <id>` |
| `request_timeout` (retryable) | One request timed out, not a wait window | Check network connectivity and retry |
| `resource_in_use` (`409`) | A workspace network policy still references the resource | Remove the reference (`kibo workspace network <workspace>`), then retry |
| `resource_exhausted` inside `unexpected_status` (`error.resource.failure.code`) | The zone is out of capacity | Zone hint only when `failure.retryable` is true and `failure.code` is `resource_exhausted` or `capacity_unavailable`. With `--zone` on the command: ``Zone nrt-1 is out of capacity. Retry with `kibo ws start wks_123` later, create it in another zone with `--zone` (see `kibo zone list`), or delete it with `kibo ws delete wks_123`.`` Without it: ``Zone nrt-1 is out of capacity. Retry with `kibo ws start wks_123` later, recreate it in another zone (see `kibo zone list`), or delete it with `kibo ws delete wks_123`.`` Non-retryable failure: ``Inspect it with `kibo ws get wks_123`, or delete it with `kibo ws delete wks_123`.`` (zone and IDs are examples) |
| `resource_exhausted` (standalone, retryable) | Transient capacity or limit condition | Hint: `This error is retryable. Retry the command in a few seconds.` Advice (not emitted): if it persists, try another `--zone` |
| `resource_exhausted` (standalone, not retryable, `409`) | The request exceeds a Kibotos resource limit | Hint: `The request exceeds a Kibotos resource limit. Request fewer resources, or delete workspaces and volumes you no longer need.` |
| `unexpected_status` (`409`) | Resource transitioned to `failed` (or `lost` for volumes) during `--wait` | Read `error.resource.failure` from the JSON error. If `retryable` is true, `kibo ws start <id>`, or for `resource_exhausted` and `capacity_unavailable` failures recreate it in another zone; otherwise delete it. Or run `kibo workspace get <id> --json` (or `volume get`) and inspect `.status`, `.failure.code`, and `.failure.message` |
| Non-empty `unavailable_zones` in list | One or more zones were temporarily unreachable during fan-out | Inform the user which zones were unavailable; retry or query a specific `--zone`. Terminal pickers print `Some zones did not respond, so their <resources> are not listed: <zones>` on stderr |
