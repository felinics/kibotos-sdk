package cli

import (
	"fmt"
	"strings"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

// hasBoolFlag reports whether cmd defines a boolean flag with this name.
func hasBoolFlag(cmd *cobra.Command, name string) bool {
	if cmd == nil {
		return false
	}
	f := cmd.Flag(name)
	return f != nil && f.Value.Type() == "bool"
}

// usesFiles reports whether cmd reads or writes the files of a workspace.
func usesFiles(cmd *cobra.Command) bool {
	return cmd != nil && (cmd.Name() == "cp" || cmd.HasParent() && cmd.Parent().Name() == "files")
}

// usesWorkspaceData reports whether cmd works inside a running workspace.
func usesWorkspaceData(cmd *cobra.Command) bool {
	if cmd == nil {
		return false
	}
	switch cmd.Name() {
	case "exec", "shell", "tunnel":
		return true
	}
	return usesFiles(cmd) || strings.Contains(cmd.CommandPath(), " desktop ")
}

// commandResourceKind guesses what the failing command targets.
func commandResourceKind(cmd *cobra.Command, res *kibotos.ResourceSnapshot) string {
	if res != nil && res.Kind != "" {
		return string(res.Kind)
	}
	if cmd != nil {
		for _, w := range strings.Fields(cmd.CommandPath()) {
			switch w {
			case "volume", "vol":
				return "volume"
			case "build", "template", "pack":
				return w
			}
		}
	}
	return "workspace"
}

type notFoundInfo struct{ noun, nouns, list string }

var notFoundNouns = map[string]notFoundInfo{
	"workspace":         {"workspace", "workspaces", "kibo workspace list"},
	"volume":            {"volume", "volumes", "kibo volume list"},
	"exposure":          {"exposure", "exposures", "kibo exposure list <workspace>"},
	"template":          {"template", "templates", "kibo template list"},
	"template_revision": {"template revision", "template revisions", "kibo template revision list <template>"},
	"revision":          {"template revision", "template revisions", "kibo template revision list <template>"},
	"pack":              {"pack", "packs", "kibo pack list"},
	"pack_revision":     {"pack revision", "pack revisions", "kibo pack get <pack>"},
	"build":             {"build", "builds", "kibo build list"},
	"egress":            {"egress policy", "egress policies", "kibo egress list"},
	"egress_policy":     {"egress policy", "egress policies", "kibo egress list"},
	"resolver":          {"resolver", "resolvers", "kibo resolver list"},
	"file":              {"file", "files", "kibo files ls <workspace> <dir>"},
}

func detailString(d jsonErrorDetail, key string) string {
	s, _ := d.Details[key].(string)
	return s
}

// hintFor returns the next-step hint for an error code, or "" when none applies.
func hintFor(code string, d jsonErrorDetail, res *kibotos.ResourceSnapshot, hc hintContext) string {
	switch code {
	case "unexpected_status":
		if res != nil {
			if h := failedResourceHint(res, hc); h != "" {
				return h
			}
		}
	case "unauthenticated":
		return unauthenticatedHint(hc)
	case "storage_full":
		return "Free disk space inside the workspace or resize its root disk or attached volume."
	case "capability_unavailable":
		return "This capability is not enabled in the target zone; check zone support or choose another zone."
	case "template_unavailable":
		return "The template or revision is unavailable in this zone; check available templates with `kibo template list`."
	case "pack_unavailable":
		return "A selected Pack is unavailable in this zone; check available Packs with `kibo pack list`."
	case "rate_limited":
		return "Kibotos is rate limiting requests. Wait a few seconds before retrying, and avoid running many kibo commands in parallel."
	case "capacity_unavailable":
		return capacityHint(d, hc)
	case "zone_draining":
		if zone := detailString(d, "zone"); zone != "" {
			return fmt.Sprintf("Zone %s is not accepting new resources. Choose another zone with `--zone` (see `kibo zone list`).", zone)
		}
		return "The zone is not accepting new resources. Choose another zone with `--zone` (see `kibo zone list`)."
	case "resource_exhausted":
		if !d.Retryable {
			return "The request exceeds a Kibotos resource limit. Request fewer resources, or delete workspaces and volumes you no longer need."
		}
	case "invalid_state":
		status := detailString(d, "current_status")
		switch {
		case hasBoolFlag(hc.Cmd, "restart") && status == "available":
			return "The workspace is running. Re-run with `--restart` to stop it, apply the change, and start it again."
		case hasBoolFlag(hc.Cmd, "start") && status == "stopped" && !usesWorkspaceData(hc.Cmd):
			return "The workspace is stopped. Re-run with `--start` to start it first."
		case usesWorkspaceData(hc.Cmd) && status == "stopped":
			return "The workspace is stopped. Start it with `kibo ws start <workspace>`, then try again."
		}
		kind := commandResourceKind(hc.Cmd, res)
		if kind == "template" || kind == "pack" {
			switch path := hc.Cmd.CommandPath(); {
			case strings.HasSuffix(path, "revision delete"):
				return fmt.Sprintf("Move or delete the tags that point to it with `kibo %s tag set` or `kibo %s tag delete`, and delete the workspaces that use it.", kind, kind)
			case strings.HasSuffix(path, "delete"):
				return fmt.Sprintf("Delete its other tags and revisions first, with `kibo %s tag delete` and `kibo %s revision delete`.", kind, kind)
			}
			return ""
		}
		if kind == "build" {
			return fmt.Sprintf("The build is %s and cannot be changed any more. See `kibo build get <id>`.", status)
		}
		if status == "" {
			status = "not in a state that allows this operation"
		}
		return fmt.Sprintf("The %s is %s. Check it with `kibo %s get <id>` and retry once it allows this operation.", kind, status, kind)
	case "invalid_request":
		if hc.Cmd != nil && hc.Cmd.Name() == "press" {
			return "A character is its own key name. The other keys are " + keyNames + "."
		}
		if hc.Cmd == nil || hc.Cmd.Name() != "register" {
			break
		}
		if commandResourceKind(hc.Cmd, res) == "pack" {
			return "Check that the image exists in the managed registry of the zone and has the " + packLabels + "."
		}
		return "Check that the image exists in the managed registry of the zone, and that it runs as an ordinary user, not root. Set USER in the image, or pass --user."
	case "operation_in_progress":
		if commandResourceKind(hc.Cmd, res) == "volume" {
			return "Another change is still running. Wait for it with `kibo volume wait <id> --status available,failed`, then retry."
		}
		return "Another change is still running. Wait for it with `kibo workspace wait <id> --status available,stopped,failed`, then retry."
	case "already_exists":
		if hasBoolFlag(hc.Cmd, "create-only") && hc.Cmd.Flag("create-only").Changed {
			return "Omit `--create-only` to replace the existing file."
		}
	case "not_found":
		if _, inWorkspace := d.Details["stage"]; inWorkspace && usesFiles(hc.Cmd) {
			return "Look for the path with `kibo files ls <workspace> <dir>`."
		}
	case "resource_in_use":
		switch kind := commandResourceKind(hc.Cmd, res); kind {
		case "template", "pack":
			return fmt.Sprintf("Move or delete the tags that point to it with `kibo %s tag set` or `kibo %s tag delete`, and delete the workspaces that use it.", kind, kind)
		}
		return "A workspace network policy still references this resource. Remove the reference first (see `kibo workspace network <workspace>`)."
	case "expired_token":
		return "The login code expired before it was approved. Run `kibo login` again and approve it promptly."
	case "access_denied":
		return "The login request was denied. Run `kibo login` again, or use `kibo login --api-key <key>` on headless machines."
	}
	if strings.HasSuffix(code, "_not_found") {
		if info, ok := notFoundNouns[strings.TrimSuffix(code, "_not_found")]; ok {
			return fmt.Sprintf("No %s matches that ID or name. Run `%s` to see available %s.", info.noun, info.list, info.nouns)
		}
	}
	if d.Retryable {
		return retryableHint
	}
	return ""
}

// packLabels tells what makes an image a Pack.
const packLabels = "labels app.kibotos.pack.schema=v1, app.kibotos.pack.mount=NAME and app.kibotos.pack.path=bin"

const retryableHint = "This error is retryable. Retry the command in a few seconds."

func failedResourceHint(res *kibotos.ResourceSnapshot, hc hintContext) string {
	if res.Kind == kibotos.ResourceKindVolume {
		return fmt.Sprintf("Inspect it with `kibo volume get %s`, or delete it with `kibo volume delete %s`.", res.ID, res.ID)
	}
	retryable := res.Failure != nil && res.Failure.Retryable
	if !retryable {
		return fmt.Sprintf("Inspect it with `kibo ws get %s`, or delete it with `kibo ws delete %s`.", res.ID, res.ID)
	}
	if res.Failure.Code == "resource_exhausted" || res.Failure.Code == "capacity_unavailable" {
		return fmt.Sprintf("Zone %s is out of capacity. Retry with `kibo ws start %s` later, %s, or delete it with `kibo ws delete %s`.", res.Zone, res.ID, anotherZone(hc), res.ID)
	}
	return fmt.Sprintf("Retry with `kibo ws start %s`, or delete it with `kibo ws delete %s`.", res.ID, res.ID)
}

// anotherZone suggests moving to another zone, naming `--zone` when the
// command has that flag.
func anotherZone(hc hintContext) string {
	if hc.Cmd != nil && hc.Cmd.Flag("zone") != nil {
		return "create it in another zone with `--zone` (see `kibo zone list`)"
	}
	return "recreate it in another zone (see `kibo zone list`)"
}

// capacityHint covers a synchronous capacity_unavailable. It names the zone
// from the error details, or from an explicit --zone flag.
func capacityHint(d jsonErrorDetail, hc hintContext) string {
	zone := detailString(d, "zone")
	if zone == "" && hc.Cmd != nil {
		if f := hc.Cmd.Flag("zone"); f != nil && f.Changed {
			zone = f.Value.String()
		}
	}
	lead := "The zone is out of capacity."
	if zone != "" {
		lead = fmt.Sprintf("Zone %s is out of capacity.", zone)
	}
	return fmt.Sprintf("%s Retry later, or %s.", lead, anotherZone(hc))
}

// failedWaitWarning renders the warning for a wait that explicitly targeted
// failed, using the same next-step hint as the error renderer.
func failedWaitWarning(res *kibotos.ResourceSnapshot, hc hintContext) string {
	reason := "no failure details were reported"
	if f := res.Failure; f != nil {
		switch {
		case f.Message != "" && f.Code != "":
			reason = fmt.Sprintf("%s (%s)", f.Message, f.Code)
		case f.Message != "":
			reason = f.Message
		case f.Code != "":
			reason = f.Code
		}
	}
	return fmt.Sprintf("%s %s failed: %s. %s", res.Kind, res.ID, reason, failedResourceHint(res, hc))
}

func unauthenticatedHint(hc hintContext) string {
	if hc.Cmd != nil && hc.Cmd.Name() == "login" {
		if f := hc.Cmd.Flag("api-key"); f != nil && f.Changed {
			return "Kibotos rejected this API key. Check that it is complete and not revoked, or run `kibo login` without `--api-key` to sign in in the browser."
		}
	}
	switch {
	case strings.HasPrefix(hc.AuthSource, "env:"):
		return fmt.Sprintf("Kibotos rejected the API key in %s. Replace or unset it, then retry.", strings.TrimPrefix(hc.AuthSource, "env:"))
	case hc.AuthSource == "flag":
		return "Kibotos rejected the key passed with `--api-key`. Check it, or omit `--api-key` to use your saved profile."
	}
	return "Run `kibo login` or set KIBOTOS_API_KEY to authenticate."
}
