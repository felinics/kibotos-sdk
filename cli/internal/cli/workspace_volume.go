package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

// volumeWorkspace lists the workspaces whose volume bindings may change: the
// API only accepts a stopped workspace, and a running one is stopped first.
func volumeWorkspace(w kibotos.Workspace) bool {
	return stoppedOrAvailableWorkspace(w) || w.Status == kibotos.WorkspaceStatusFailed
}

func volumeWorkspaceWithBindings(w kibotos.Workspace) bool {
	return volumeWorkspace(w) && len(workspaceVolumes(&w)) > 0
}

func (a *App) newWorkspaceVolumeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "volume",
		Aliases: []string{"volumes"},
		Short:   "Attach, detach or replace persistent volumes on a workspace",
	}
	cmd.AddCommand(a.newVolumeAttachCmd(), a.newVolumeDetachCmd(), a.newVolumeSetCmd())
	return cmd
}

func (a *App) newVolumeAttachCmd() *cobra.Command {
	var (
		mount               string
		deleteWithWorkspace bool
		restart, wait       bool
		noWait              bool
		waitTimeout         string
	)
	cmd := &cobra.Command{
		Use:     "attach [workspace] [volume]",
		Short:   "Attach a persistent volume to a workspace",
		Example: "  kibo ws volume attach\n  kibo ws volume attach wks_123 vol_123 --mount /data --restart --no-input --json",
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			volumeRef := ""
			if len(args) == 2 {
				volumeRef = args[1]
				if strings.TrimSpace(volumeRef) == "" {
					return missingVolumeRef()
				}
			}
			mountSet := cmd.Flags().Changed("mount")
			if mountSet {
				if err := validateMountPath(mount, "--mount"); err != nil {
					return err
				}
				mount = cleanMountPath(mount)
			}
			shouldWait, timeout, err := resolveRestartWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			opts := transitionOptions{Restart: restart, Wait: shouldWait, Timeout: timeout}
			if !a.isInteractive() {
				if strings.TrimSpace(firstArg(args)) == "" {
					return missingWorkspaceRef()
				}
				if volumeRef == "" {
					return missingVolumeRef()
				}
			}

			ctx := cmd.Context()
			client, id, picked, err := a.resolveCommandWorkspace(ctx, firstArg(args), volumeWorkspace,
				"no available, stopped, or failed workspaces found", "Select a workspace to attach a volume to:")
			if err != nil {
				return err
			}
			ws, err := workspaceState(ctx, client, id, picked, true)
			if err != nil {
				return err
			}
			bindings := workspaceVolumes(ws)
			if !mountSet && len(bindings) > 0 && !a.isInteractive() {
				return missingFlagError("--mount", fmt.Sprintf("Workspace %s already mounts %s. Pass --mount with another absolute path, for example --mount /cache.",
					resourceLabel(ws.ID, ws.Name), describeBindings(bindings)))
			}
			if mountSet {
				if clash, ok := bindingAtPath(bindings, mount); ok {
					return usageError("mount path %s is already used by %s", mount, clash.ID)
				}
			}

			var (
				volID string
				vol   *kibotos.Volume
			)
			if volumeRef == "" {
				volID, vol, err = a.resolveVolume(ctx, client, "", func(v kibotos.Volume) bool {
					return v.Status == kibotos.VolumeStatusAvailable && v.Zone == ws.Zone &&
						(v.WorkspaceID == nil || *v.WorkspaceID == "")
				}, fmt.Sprintf("no unattached available volumes found in zone %s", output.EmptyDash(ws.Zone)), "Select a volume to attach:")
			} else {
				// Eligibility explains an unusable volume better than a filtered miss.
				volID, vol, err = a.resolveVolume(ctx, client, volumeRef, nil, "", "")
			}
			if err != nil {
				return err
			}
			if existing, ok := findBinding(bindings, volID); ok {
				sameMount := !mountSet || mount == existing.MountPath
				sameFlag := !cmd.Flags().Changed("delete-with-workspace") || deleteWithWorkspace == existing.DeleteWithWorkspace
				if sameMount && sameFlag {
					return a.renderWorkspace(ws)
				}
				return usageErrorWithHint("Detach it first, or change its binding with `kibo ws volume set`.",
					"volume %s is already attached at %s", volID, existing.MountPath)
			}

			known := map[string]*kibotos.Volume{}
			if vol != nil {
				known[volID] = vol
			}
			input := kibotos.WorkspaceVolumeInput{ID: volID, MountPath: mount, DeleteWithWorkspace: deleteWithWorkspace}
			if err := a.checkVolumeEligibility(ctx, client, ws, []kibotos.WorkspaceVolumeInput{input}, known); err != nil {
				return err
			}

			if !mountSet && len(bindings) > 0 {
				name := ""
				if v := known[volID]; v != nil {
					name = v.Name
				}
				input.MountPath, err = a.promptMountPath(ws, name)
				if err != nil {
					return err
				}
			}
			var mutate func() (*kibotos.Workspace, error)
			if len(bindings) == 0 && input.MountPath == "" {
				// The first volume uses the API's default mount path.
				mutate = func() (*kibotos.Workspace, error) {
					return client.Workspaces.AttachVolume(ctx, ws.ID, kibotos.AttachVolumeParams{ID: volID, DeleteWithWorkspace: deleteWithWorkspace})
				}
			} else {
				next := append(volumeInputs(bindings), input)
				mutate = func() (*kibotos.Workspace, error) { return client.Workspaces.SetVolumes(ctx, ws.ID, next) }
			}
			updated, err := a.withStoppedWorkspace(ctx, client, ws, workspaceChange{Action: "update volumes"}, opts, mutate)
			if err != nil {
				return err
			}
			return a.renderWorkspace(updated)
		},
	}
	f := cmd.Flags()
	f.StringVar(&mount, "mount", "", "Absolute mount path inside the workspace (required when it already has a volume)")
	f.BoolVar(&deleteWithWorkspace, "delete-with-workspace", false, "Delete the volume when the workspace is deleted")
	addVolumeRestartFlags(cmd, &restart, &wait, &noWait, &waitTimeout)
	return cmd
}

func (a *App) newVolumeDetachCmd() *cobra.Command {
	var (
		all           bool
		restart, wait bool
		noWait        bool
		waitTimeout   string
	)
	cmd := &cobra.Command{
		Use:     "detach [workspace] [volume]",
		Short:   "Detach one volume, or every volume with --all",
		Example: "  kibo ws volume detach\n  kibo ws volume detach wks_123 vol_123 --restart --no-input --json\n  kibo ws volume detach wks_123 --all --no-input",
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			volumeRef := ""
			if len(args) == 2 {
				volumeRef = args[1]
				if strings.TrimSpace(volumeRef) == "" {
					return missingVolumeRef()
				}
			}
			if all && volumeRef != "" {
				return usageError("--all cannot be combined with a volume argument")
			}
			shouldWait, timeout, err := resolveRestartWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			opts := transitionOptions{Restart: restart, Wait: shouldWait, Timeout: timeout}
			if !a.isInteractive() {
				if strings.TrimSpace(firstArg(args)) == "" {
					return missingWorkspaceRef()
				}
				if volumeRef == "" && !all {
					return usageErrorWithHint("Pass a volume ID or name to detach one binding, or --all to detach every volume.", "volume ID or name is required")
				}
			}

			ctx := cmd.Context()
			client, id, picked, err := a.resolveCommandWorkspace(ctx, firstArg(args), volumeWorkspaceWithBindings,
				"no workspaces with attached volumes found", "Select a workspace to detach volumes from:")
			if err != nil {
				return err
			}
			// Detaching everything on a stopped workspace needs no read unless a question follows.
			needed := volumeRef != "" || !all || opts.Restart || a.isInteractive()
			ws, err := workspaceState(ctx, client, id, picked, needed)
			if err != nil {
				return err
			}
			loaded := picked != nil || needed
			bindings := workspaceVolumes(ws)
			if loaded && len(bindings) == 0 && volumeRef == "" {
				_, _ = fmt.Fprintf(a.stderr, "No volumes are attached to %s; nothing to detach.\n", resourceLabel(ws.ID, ws.Name))
				return a.renderWorkspace(ws)
			}

			if volumeRef != "" {
				binding, err := a.resolveBoundVolume(ctx, client, ws, volumeRef)
				if err != nil {
					return err
				}
				return a.detachOne(ctx, client, ws, binding, opts)
			}
			if !all {
				// Guided: one binding is confirmed, several are chosen from a list.
				if len(bindings) > 1 {
					options := make([]prompt.Option, 0, len(bindings)+1)
					for _, binding := range bindings {
						options = append(options, prompt.Option{Value: binding.ID, Label: fmt.Sprintf("%s at %s", binding.ID, binding.MountPath)})
					}
					options = append(options, prompt.Option{Label: "All volumes"})
					choice, err := a.prompter().Select("Select a volume to detach:", "Volume", options, 0)
					if err != nil {
						return err
					}
					if choice.Value != "" {
						binding, _ := findBinding(bindings, choice.Value)
						return a.detachOne(ctx, client, ws, binding, opts)
					}
				}
			}
			return a.detachAll(ctx, client, ws, loaded, opts)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "Detach every volume (required with a workspace and no volume when not prompting)")
	addVolumeRestartFlags(cmd, &restart, &wait, &noWait, &waitTimeout)
	return cmd
}

func (a *App) newVolumeSetCmd() *cobra.Command {
	var (
		clear         bool
		restart, wait bool
		noWait        bool
		waitTimeout   string
	)
	cmd := &cobra.Command{
		Use:     "set [workspace] [vol_id:/path...]",
		Short:   "Replace all volume bindings of a workspace",
		Example: "  kibo ws volume set\n  kibo ws volume set wks_123 vol_123:/data --restart --no-input --json\n  kibo ws volume set wks_123 --clear --no-input",
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// A first argument shaped like a binding is never a workspace.
			workspaceRef, rawBindings := firstArg(args), args[min(len(args), 1):]
			if len(args) > 0 && looksLikeVolumeBinding(args[0]) {
				workspaceRef, rawBindings = "", args
			}
			next, err := parseVolumeBindings(rawBindings)
			if err != nil {
				return err
			}
			if clear && len(next) > 0 {
				return usageError("--clear cannot be combined with volume bindings")
			}
			shouldWait, timeout, err := resolveRestartWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			opts := transitionOptions{Restart: restart, Wait: shouldWait, Timeout: timeout}
			if !a.isInteractive() {
				if strings.TrimSpace(workspaceRef) == "" {
					if len(rawBindings) > 0 {
						return usageErrorWithHint("Pass the workspace first, for example `kibo ws volume set wks_123 vol_1:/data`.",
							"workspace ID or name is required before volume bindings")
					}
					return missingWorkspaceRef()
				}
				if len(next) == 0 && !clear {
					return usageErrorWithHint("Pass vol_id:/path bindings, or --clear to detach every volume.", "volume bindings are required")
				}
			}

			ctx := cmd.Context()
			client, id, picked, err := a.resolveCommandWorkspace(ctx, workspaceRef, volumeWorkspaceWithBindings,
				"no workspaces with attached volumes found", "Select a workspace to set volume bindings on:")
			if err != nil {
				return err
			}
			guided := len(next) == 0 && !clear
			// New bindings are merged with the current ones, so they need the read.
			needed := len(next) > 0 || guided || opts.Restart || a.isInteractive()
			ws, err := workspaceState(ctx, client, id, picked, needed)
			if err != nil {
				return err
			}
			loaded := picked != nil || needed
			bindings := workspaceVolumes(ws)
			known := map[string]*kibotos.Volume{}
			if guided {
				if err := a.printAvailableVolumes(ctx, client, ws, known); err != nil {
					return err
				}
				var changed bool
				next, changed, err = a.promptVolumeBindings(ws)
				if err != nil {
					return err
				}
				if !changed {
					return a.renderWorkspace(ws)
				}
			}
			if len(next) == 0 {
				if loaded && len(bindings) == 0 {
					return a.renderWorkspace(ws)
				}
				return a.clearBindings(ctx, client, ws, opts)
			}
			merged := mergeVolumeBindings(bindings, next)
			if sameBindings(bindings, merged) {
				return a.renderWorkspace(ws)
			}
			if err := a.checkVolumeEligibility(ctx, client, ws, merged, known); err != nil {
				return err
			}
			updated, err := a.withStoppedWorkspace(ctx, client, ws, workspaceChange{Action: "update volumes"}, opts, func() (*kibotos.Workspace, error) {
				return client.Workspaces.SetVolumes(ctx, ws.ID, merged)
			})
			if err != nil {
				return err
			}
			return a.renderWorkspace(updated)
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "Detach every volume (required with a workspace and no bindings when not prompting)")
	addVolumeRestartFlags(cmd, &restart, &wait, &noWait, &waitTimeout)
	return cmd
}

// detachOne removes one binding. Removing the last one clears the workspace's
// volumes, so it asks (or, on a running workspace, joins the transition question).
func (a *App) detachOne(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, binding kibotos.WorkspaceVolume, opts transitionOptions) error {
	remaining := make([]kibotos.WorkspaceVolumeInput, 0, len(workspaceVolumes(ws)))
	for _, other := range workspaceVolumes(ws) {
		if other.ID != binding.ID {
			remaining = append(remaining, kibotos.WorkspaceVolumeInput(other))
		}
	}
	change := workspaceChange{Action: fmt.Sprintf("detach volume %s", binding.ID)}
	if len(remaining) == 0 {
		change.Clears = fmt.Sprintf("Detach the last volume from %s?", resourceLabel(ws.ID, ws.Name))
		if err := a.confirmVolumeRemoval(ws, opts.Restart, change.Clears); err != nil {
			return err
		}
	}
	updated, err := a.withStoppedWorkspace(ctx, client, ws, change, opts, func() (*kibotos.Workspace, error) {
		return client.Workspaces.SetVolumes(ctx, ws.ID, remaining)
	})
	if err != nil {
		return err
	}
	return a.renderWorkspace(updated)
}

// detachAll removes every binding with DELETE /volume. loaded is false when
// the workspace was not read, in which case the API enforces state.
func (a *App) detachAll(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, loaded bool, opts transitionOptions) error {
	question := fmt.Sprintf("Detach all volumes from %s?", resourceLabel(ws.ID, ws.Name))
	change := workspaceChange{Action: "detach all volumes", Clears: question}
	if only := workspaceVolumes(ws); loaded && len(only) == 1 {
		question = fmt.Sprintf("Detach volume %s from %s?", only[0].ID, resourceLabel(ws.ID, ws.Name))
		change = workspaceChange{Action: fmt.Sprintf("detach volume %s", only[0].ID), Clears: question}
	}
	if err := a.confirmVolumeRemoval(ws, opts.Restart, question); err != nil {
		return err
	}
	updated, err := a.withStoppedWorkspace(ctx, client, ws, change, opts, func() (*kibotos.Workspace, error) {
		return client.Workspaces.DetachVolume(ctx, ws.ID)
	})
	if err != nil {
		return err
	}
	return a.renderWorkspace(updated)
}

// clearBindings replaces the binding list with an empty one.
func (a *App) clearBindings(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, opts transitionOptions) error {
	question := fmt.Sprintf("Detach all volumes from %s?", resourceLabel(ws.ID, ws.Name))
	if err := a.confirmVolumeRemoval(ws, opts.Restart, question); err != nil {
		return err
	}
	updated, err := a.withStoppedWorkspace(ctx, client, ws, workspaceChange{Action: "detach all volumes", Clears: question}, opts, func() (*kibotos.Workspace, error) {
		return client.Workspaces.SetVolumes(ctx, ws.ID, []kibotos.WorkspaceVolumeInput{})
	})
	if err != nil {
		return err
	}
	return a.renderWorkspace(updated)
}

// looksLikeVolumeBinding reports whether arg has the vol_id:/path shape.
func looksLikeVolumeBinding(arg string) bool {
	return strings.Contains(arg, ":/")
}

// suggestMountPath proposes /<volume name> when the name works as one path
// segment, otherwise /data, /data-2 and so on, skipping paths already used.
func suggestMountPath(bindings []kibotos.WorkspaceVolume, volumeName string) string {
	taken := func(candidate string) bool {
		_, used := bindingAtPath(bindings, candidate)
		return used
	}
	if usableMountSegment(volumeName) && !taken("/"+volumeName) {
		return "/" + volumeName
	}
	if !taken("/data") {
		return "/data"
	}
	for n := 2; ; n++ {
		if candidate := fmt.Sprintf("/data-%d", n); !taken(candidate) {
			return candidate
		}
	}
}

func usableMountSegment(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return false
	}
	for _, r := range name {
		ascii := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !ascii && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return validateMountPath("/"+name, "mount path") == nil
}

// promptMountPath asks for the mount path of a volume added to a workspace that
// already has volumes, rejecting paths in use as the user types.
func (a *App) promptMountPath(ws *kibotos.Workspace, volumeName string) (string, error) {
	bindings := workspaceVolumes(ws)
	raw, err := a.prompter().Input("Mount path", suggestMountPath(bindings, volumeName), func(raw string) error {
		if err := validateMountPath(raw, "mount path"); err != nil {
			return err
		}
		if clash, used := bindingAtPath(bindings, cleanMountPath(raw)); used {
			return fmt.Errorf("%s is already used by %s; choose another path", cleanMountPath(raw), clash.ID)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return cleanMountPath(raw), nil
}

// resolveBoundVolume finds the binding that a volume ID or name refers to.
func (a *App) resolveBoundVolume(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, ref string) (kibotos.WorkspaceVolume, error) {
	ref = strings.TrimSpace(ref)
	bindings := workspaceVolumes(ws)
	if binding, ok := findBinding(bindings, ref); ok {
		return binding, nil
	}
	var candidates []kibotos.WorkspaceVolume
	if !strings.HasPrefix(ref, "vol_") {
		page, err := collectAllVolumes(ctx, client, nil)
		if err != nil {
			return kibotos.WorkspaceVolume{}, err
		}
		var exact, folded []kibotos.WorkspaceVolume
		for _, vol := range page.Data {
			binding, ok := findBinding(bindings, vol.ID)
			switch {
			case !ok || vol.Name == "":
			case vol.Name == ref:
				exact = append(exact, binding)
			case strings.EqualFold(vol.Name, ref):
				folded = append(folded, binding)
			}
		}
		candidates = exact
		if len(candidates) == 0 {
			candidates = folded
		}
	}
	switch len(candidates) {
	case 0:
		attached := "none"
		if len(bindings) > 0 {
			attached = describeBindings(bindings)
		}
		return kibotos.WorkspaceVolume{}, &CLIError{
			ExitCode: ExitError,
			Code:     "volume_not_attached",
			Message:  fmt.Sprintf("volume %s is not attached to workspace %s", ref, resourceLabel(ws.ID, ws.Name)),
			Hint:     fmt.Sprintf("Attached: %s. Run `kibo ws get %s` to see all bindings.", attached, ws.ID),
		}
	case 1:
		return candidates[0], nil
	}
	if a.isInteractive() {
		_, picked, err := pickResource(a, fmt.Sprintf("Multiple attached volumes named %q:", ref), "Volume", candidates, func(b kibotos.WorkspaceVolume) prompt.Option {
			return prompt.Option{Value: b.ID, Label: fmt.Sprintf("%s at %s", b.ID, b.MountPath)}
		})
		if err != nil {
			return kibotos.WorkspaceVolume{}, err
		}
		return *picked, nil
	}
	ids := make([]string, 0, len(candidates))
	for _, b := range candidates {
		ids = append(ids, b.ID)
	}
	return kibotos.WorkspaceVolume{}, &CLIError{
		ExitCode: ExitUsage,
		Code:     "ambiguous_name",
		Message:  fmt.Sprintf("multiple attached volumes match name %q: %s", ref, strings.Join(ids, ", ")),
		Hint:     "Pass the explicit volume ID (vol_...) instead.",
		Details:  map[string]any{"candidates": ids},
	}
}

// checkVolumeEligibility verifies, before anything is stopped, that every
// volume newly added to the workspace can be mounted. known caches volumes the
// caller already read; fetched volumes are added to it.
func (a *App) checkVolumeEligibility(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, bindings []kibotos.WorkspaceVolumeInput, known map[string]*kibotos.Volume) error {
	current := workspaceVolumes(ws)
	for _, binding := range bindings {
		if _, attached := findBinding(current, binding.ID); attached {
			continue
		}
		vol := known[binding.ID]
		if vol == nil {
			var err error
			if vol, err = client.Volumes.Get(ctx, binding.ID); err != nil {
				return err
			}
			if known != nil {
				known[binding.ID] = vol
			}
		}
		if err := volumeEligibility(ws, vol); err != nil {
			return err
		}
	}
	return nil
}

func volumeEligibility(ws *kibotos.Workspace, vol *kibotos.Volume) error {
	volume := "volume " + resourceLabel(vol.ID, vol.Name)
	fail := func(hint, format string, args ...any) error {
		return &CLIError{ExitCode: ExitError, Code: "volume_not_eligible", Message: fmt.Sprintf(format, args...), Hint: hint}
	}
	switch {
	case ws.Zone != "" && vol.Zone != "" && vol.Zone != ws.Zone:
		return fail(fmt.Sprintf("Run `kibo volume list --zone %s --attached false`.", ws.Zone),
			"%s is in zone %s, but workspace %s is in %s", volume, vol.Zone, resourceLabel(ws.ID, ws.Name), ws.Zone)
	case vol.WorkspaceID != nil && *vol.WorkspaceID != "" && *vol.WorkspaceID != ws.ID:
		return fail(fmt.Sprintf("Detach it first with `kibo ws volume detach %s %s`.", *vol.WorkspaceID, vol.ID),
			"%s is already attached to workspace %s", volume, *vol.WorkspaceID)
	case vol.Status != kibotos.VolumeStatusAvailable:
		return fail(fmt.Sprintf("Run `kibo volume wait %s --status available`.", vol.ID),
			"%s is %s; it must be available", volume, vol.Status)
	}
	return nil
}

// mergeVolumeBindings keeps delete_with_workspace for volumes that stay bound.
func mergeVolumeBindings(current []kibotos.WorkspaceVolume, next []kibotos.WorkspaceVolumeInput) []kibotos.WorkspaceVolumeInput {
	merged := make([]kibotos.WorkspaceVolumeInput, len(next))
	for i, binding := range next {
		if existing, ok := findBinding(current, binding.ID); ok {
			binding.DeleteWithWorkspace = binding.DeleteWithWorkspace || existing.DeleteWithWorkspace
		}
		merged[i] = binding
	}
	return merged
}

// promptVolumeBindings asks for the whole binding list, defaulting to the
// current one. The bool is false when the answer leaves the bindings unchanged.
func (a *App) promptVolumeBindings(ws *kibotos.Workspace) ([]kibotos.WorkspaceVolumeInput, bool, error) {
	current := workspaceVolumes(ws)
	fields := make([]string, len(current))
	for i, binding := range current {
		fields[i] = binding.ID + ":" + binding.MountPath
	}
	raw, err := a.prompter().Input("Volume bindings (vol_id:/path, space-separated; none to detach all)", strings.Join(fields, " "), func(raw string) error {
		if strings.EqualFold(strings.TrimSpace(raw), "none") {
			return nil
		}
		_, err := parseVolumeBindings(strings.Fields(raw))
		return err
	})
	if err != nil {
		return nil, false, err
	}
	var next []kibotos.WorkspaceVolumeInput
	if !strings.EqualFold(strings.TrimSpace(raw), "none") {
		if next, err = parseVolumeBindings(strings.Fields(raw)); err != nil {
			return nil, false, err
		}
	} else {
		next = []kibotos.WorkspaceVolumeInput{}
	}
	merged := mergeVolumeBindings(current, next)
	return merged, !sameBindings(current, merged), nil
}

// printAvailableVolumes lists the unbound volumes the workspace could use and
// caches every volume it reads for the eligibility check.
func (a *App) printAvailableVolumes(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, known map[string]*kibotos.Volume) error {
	page, err := collectAllVolumes(ctx, client, nil)
	if err != nil {
		return err
	}
	var labels []string
	for i := range page.Data {
		vol := &page.Data[i]
		known[vol.ID] = vol
		if vol.Status == kibotos.VolumeStatusAvailable && (ws.Zone == "" || vol.Zone == ws.Zone) &&
			(vol.WorkspaceID == nil || *vol.WorkspaceID == "") {
			labels = append(labels, resourceLabel(vol.ID, vol.Name))
		}
	}
	list := "none"
	if len(labels) > 0 {
		list = strings.Join(labels, ", ")
	}
	_, err = fmt.Fprintf(a.stderr, "Available volumes in %s: %s\n", output.EmptyDash(ws.Zone), list)
	return err
}

func findBinding(bindings []kibotos.WorkspaceVolume, id string) (kibotos.WorkspaceVolume, bool) {
	i := slices.IndexFunc(bindings, func(b kibotos.WorkspaceVolume) bool { return b.ID == id })
	if i < 0 {
		return kibotos.WorkspaceVolume{}, false
	}
	return bindings[i], true
}

func bindingAtPath(bindings []kibotos.WorkspaceVolume, mount string) (kibotos.WorkspaceVolume, bool) {
	i := slices.IndexFunc(bindings, func(b kibotos.WorkspaceVolume) bool { return b.MountPath == mount })
	if i < 0 {
		return kibotos.WorkspaceVolume{}, false
	}
	return bindings[i], true
}

func describeBindings(bindings []kibotos.WorkspaceVolume) string {
	parts := make([]string, len(bindings))
	for i, binding := range bindings {
		parts[i] = fmt.Sprintf("%s at %s", binding.ID, binding.MountPath)
	}
	return strings.Join(parts, ", ")
}

func volumeInputs(bindings []kibotos.WorkspaceVolume) []kibotos.WorkspaceVolumeInput {
	inputs := make([]kibotos.WorkspaceVolumeInput, len(bindings))
	for i, binding := range bindings {
		inputs[i] = kibotos.WorkspaceVolumeInput(binding)
	}
	return inputs
}

// sameBindings compares binding lists regardless of order.
func sameBindings(current []kibotos.WorkspaceVolume, next []kibotos.WorkspaceVolumeInput) bool {
	if len(current) != len(next) {
		return false
	}
	for _, binding := range next {
		existing, ok := findBinding(current, binding.ID)
		if !ok || existing.MountPath != binding.MountPath || existing.DeleteWithWorkspace != binding.DeleteWithWorkspace {
			return false
		}
	}
	return true
}

func addVolumeRestartFlags(cmd *cobra.Command, restart, wait, noWait *bool, waitTimeout *string) {
	cmd.Flags().BoolVar(restart, "restart", false, "If the workspace is running, stop it, update volumes, and start it again")
	addWaitFlags(cmd, wait, noWait, waitTimeout, "the restarted workspace reaches available")
}

func (a *App) confirmVolumeRemoval(ws *kibotos.Workspace, restart bool, question string) error {
	// withStoppedWorkspace asks about the removal when it also has to stop the workspace.
	if a.willTransition(ws, restart) {
		return nil
	}
	ok, err := a.confirmDestructive(question)
	if err != nil {
		return err
	}
	if !ok {
		return prompt.ErrCancelled
	}
	return nil
}
