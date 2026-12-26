package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
)

func (a *App) newWorkspaceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "workspace",
		Aliases: []string{"ws", "workspaces"},
		Short:   "Create and manage Kibotos workspaces",
	}

	cmd.AddCommand(
		a.newWorkspaceListCmd(),
		a.newWorkspaceGetCmd(),
		a.newWorkspaceCreateCmd(),
		a.newDesktopCmd(),
		a.newWorkspaceUpdateCmd(),
		a.newWorkspaceDeleteCmd(),
		a.newWorkspaceStartCmd(),
		a.newWorkspaceStopCmd(),
		a.newWorkspaceRestartCmd(),
		a.newWorkspaceTimeoutCmd(),
		a.newWorkspaceNetworkCmd(),
		a.newWorkspaceVolumeCmd(),
		a.newWorkspacePacksCmd(),
		a.newWorkspaceResizeCmd(),
		a.newWorkspaceMetricsCmd(),
		a.newWorkspaceWaitCmd(),
	)
	return cmd
}

func (a *App) newWorkspaceListCmd() *cobra.Command {
	var (
		guestCondition string
		status         string
		zone           string
		labels         []string
		limit          int
		pageToken      string
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List workspaces",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("guest-condition") && guestCondition != "responding" && guestCondition != "unresponsive" {
				return usageErrorWithHint("Pass --guest-condition responding or unresponsive.", "invalid guest condition %q", guestCondition)
			}
			parsedLabels, err := parseLabels(labels)
			if err != nil {
				return err
			}
			parsedStatus, err := validateWorkspaceStatus(status)
			if err != nil {
				return err
			}
			if err := validateNonEmptyFlag(cmd, "zone", zone); err != nil {
				return err
			}
			if err := validatePageLimit(cmd, limit); err != nil {
				return err
			}

			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			p := a.printer()

			req := kibotos.ListWorkspacesRequest{
				Status: parsedStatus, GuestCondition: kibotos.GuestCondition(guestCondition),
				Zone:      strings.TrimSpace(zone),
				Labels:    parsedLabels,
				Limit:     limit,
				PageToken: pageToken,
			}

			page, err := readPages(cmd, client.Workspaces.Pages(ctx, req))
			if err != nil {
				return err
			}

			if p.IsJSON() {
				return p.JSON(viewPage(page, viewWorkspace))
			}
			if len(page.UnavailableZones) > 0 {
				p.Warnf("unavailable zones: %s", strings.Join(page.UnavailableZones, ", "))
			}
			if p.IsQuiet() {
				ids := make([]string, 0, len(page.Data))
				for _, ws := range page.Data {
					ids = append(ids, ws.ID)
				}
				return p.IDs(ids)
			}
			if len(page.Data) == 0 {
				_, _ = fmt.Fprintln(p.Out, "No workspaces found.")
				return nil
			}
			rows := make([][]string, 0, len(page.Data))
			for _, ws := range page.Data {
				volStr := "-"
				if volumes := ws.Volumes; len(volumes) > 0 {
					ids := make([]string, 0, len(volumes))
					for _, vol := range volumes {
						ids = append(ids, vol.ID)
					}
					volStr = strings.Join(ids, ", ")
				}
				timeoutStr := "-"
				if ws.Timeout != nil {
					timeoutStr = fmt.Sprintf("%s (%s)", output.FormatTime(ws.Timeout.ExpiresAt), ws.Timeout.Action)
				}
				tplStr := ws.Template.ID
				if ws.Template.Revision != "" {
					tplStr += "@" + ws.Template.Revision
				}
				rows = append(rows, []string{
					ws.ID,
					output.EmptyDash(deref(ws.Name)),
					ws.Zone,
					tplStr,
					p.FormatStatus(string(ws.Status)),
					string(ws.Network.Mode),
					volStr,
					timeoutStr,
				})
			}
			return p.Table([]string{"ID", "NAME", "ZONE", "TEMPLATE", "STATUS", "NETWORK", "VOLUME", "TIMEOUT"}, rows)
		},
	}

	f := cmd.Flags()
	f.StringVar(&guestCondition, "guest-condition", "", "Filter by guest condition (responding or unresponsive)")
	f.StringVarP(&status, "status", "s", "", "Filter by workspace status")
	f.StringVarP(&zone, "zone", "z", "", "Filter by zone ID")
	f.StringArrayVarP(&labels, "label", "l", nil, "Filter by label (key=value, repeatable)")
	f.IntVar(&limit, "limit", 0, "Maximum number of results per page (1-100)")
	f.StringVar(&pageToken, "page-token", "", "Opaque pagination token from a previous response")
	return cmd
}

func (a *App) newWorkspaceGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get [id-or-name]",
		Short: "Get details of a workspace",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			client, wsID, _, err := a.resolveCommandWorkspace(ctx, firstArg(args), nil, "", "Select a workspace to inspect:")
			if err != nil {
				return err
			}
			ws, err := client.Workspaces.Get(ctx, wsID)
			if err != nil {
				return err
			}
			return a.renderWorkspace(ws)
		},
	}
}

func (a *App) newWorkspaceCreateCmd() *cobra.Command {
	var (
		templateID, templateTag string
		revision                string
		name                    string
		zone                    string
		vcpus                   int
		memoryRaw               string
		diskRaw                 string
		networkMode             string
		volumeRefs              []string
		packIDs                 []string
		enableDesktop           bool
		noOpen                  bool
		consoleURL              string
		mountPath               string
		deleteWithWorkspace     bool
		timeoutRaw              string
		timeoutAction           string
		noTimeout               bool
		labels                  []string
		wait                    bool
		noWait                  bool
		waitTimeout             string
	)

	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new workspace",
		Example: `  kibo ws create
  kibo ws create -t kibotos-coding --desktop --no-input --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if err := validateDesktopConsoleURL(cmd, consoleURL); err != nil {
				return err
			}
			if err := validateNonEmptyFlag(cmd, "template", templateID); err != nil {
				return err
			}
			if err := validateNonEmptyFlag(cmd, "revision", revision); err != nil {
				return err
			}
			if err := validateNonEmptyFlag(cmd, "zone", zone); err != nil {
				return err
			}
			if err := validateNonEmptyFlag(cmd, "template-tag", templateTag); err != nil {
				return err
			}
			if cmd.Flags().Changed("template-tag") {
				if err := validateTemplateTag(templateTag); err != nil {
					return usageErrorWithHint("Pass a valid --template-tag.", "--template-tag: %v", err)
				}
			}
			tplID, tplRev, err := parseTemplateSpec(templateID, revision)
			if err != nil {
				return err
			}

			if templateTag != "" && tplRev != "" {
				return usageErrorWithHint("Select a template tag or a pinned revision.", "--template-tag conflicts with a template revision")
			}
			shouldWait, waitDur, err := resolveWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}

			// Validate all flags up front before making any network calls.
			var (
				memMiB  int
				diskMiB int
			)
			if cmd.Flags().Changed("name") {
				name, err = validateResourceName(name, true)
				if err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("vcpus") {
				if err := validateVCPUs(vcpus); err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("memory") {
				memMiB, err = parseWorkspaceMemoryMiB(memoryRaw)
				if err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("disk") {
				diskMiB, err = parseWorkspaceDiskMiB(diskRaw)
				if err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("network") {
				if _, err := parseNetworkMode(networkMode); err != nil {
					return err
				}
			}
			volumeInputs, legacyVolume, err := parseCreateVolumes(volumeRefs)
			if err != nil {
				return err
			}
			packs, err := parsePackSelectors(packIDs)
			if err != nil {
				return err
			}
			if legacyVolume == "" && (cmd.Flags().Changed("mount") || cmd.Flags().Changed("delete-with-workspace")) {
				return usageError("--mount and --delete-with-workspace require a single --volume without an embedded mount path")
			}
			if cmd.Flags().Changed("mount") {
				if err := validateMountPath(mountPath, "--mount"); err != nil {
					return err
				}
				mountPath = cleanMountPath(mountPath)
			}
			timeoutSpec, err := parseTimeoutFlags(cmd, timeoutRaw, timeoutAction, noTimeout)
			if err != nil {
				return err
			}
			parsedLabels, err := parseLabels(labels)
			if err != nil {
				return err
			}

			// Fast-fail missing required --template in non-interactive mode BEFORE auth/API calls.
			if tplID == "" && !a.isInteractive() {
				return missingFlagError("--template", "Pass --template <id>. Run `kibo template list --json` to see available templates.")
			}

			requireFn := a.requireClient
			if enableDesktop {
				// The desktop link names the organization with --org / KIBO_ORG, even for API keys.
				requireFn = a.requireClientForConsoleLink
			}
			client, res, err := requireFn()
			if err != nil {
				return err
			}

			// Resolve and check everything the request needs before the first question.
			var volumeSpec kibotos.VolumeMount
			if legacyVolume != "" {
				volID, _, err := a.resolveVolume(ctx, client, legacyVolume, nil, "", "")
				if err != nil {
					return err
				}
				volumeSpec = kibotos.VolumeMount{
					ID:                  volID,
					MountPath:           strings.TrimSpace(mountPath),
					DeleteWithWorkspace: deleteWithWorkspace,
				}
			}
			if enableDesktop {
				// Without --zone the Pack must come from the default zone, never across zones.
				packZone := strings.TrimSpace(zone)
				if packZone == "" {
					if packZone, err = defaultZoneID(ctx, client); err != nil {
						return err
					}
				}
				packID, err := resolveDesktopPackID(ctx, client, packZone)
				if err != nil {
					return err
				}
				if packIndex(packs, packID) < 0 {
					if len(packs) >= 4 {
						return packLimitError()
					}
					packs = append(packs, kibotos.PackRef{ID: packID})
				}
			}

			// Minimal interactive flow when --template was omitted in a TTY:
			// ask for the template, the size and an optional name; advanced options stay on flags.
			if tplID == "" {
				tpl, err := a.pickCreateTemplate(ctx, client, zone, templateTag)
				if err != nil {
					return err
				}
				tplID = tpl.ID

				if !cmd.Flags().Changed("vcpus") && !cmd.Flags().Changed("memory") && !cmd.Flags().Changed("disk") {
					resources, err := a.promptCreateResources()
					if err != nil {
						return err
					}
					vcpus, memMiB, diskMiB = resources.Vcpus, resources.MemoryMib, resources.DiskMib
				}

				if !cmd.Flags().Changed("name") {
					enteredName, err := a.prompter().Input("Name (optional)", "", func(v string) error {
						_, err := validateResourceName(v, true)
						return err
					})
					if err != nil {
						return err
					}
					name = enteredName
				}
			}

			params := kibotos.CreateWorkspaceRequest{
				Volumes: volumeInputs,
				Packs:   packs,
				Name:    strings.TrimSpace(name),
				Zone:    strings.TrimSpace(zone),
				Template: kibotos.TemplateRef{
					ID:       tplID,
					Revision: tplRev, Tag: templateTag,
				},
			}

			if vcpus > 0 || memMiB > 0 || diskMiB > 0 {
				params.Resources = kibotos.Resources{
					Vcpus:     vcpus,
					MemoryMib: memMiB,
					DiskMib:   diskMiB,
				}
			}

			if strings.TrimSpace(networkMode) != "" {
				mode, err := parseNetworkMode(networkMode)
				if err != nil {
					return err
				}
				params.Network = kibotos.NetworkPolicy{Mode: mode}
			}

			params.Volume = volumeSpec
			params.Timeout = timeoutSpec

			if len(parsedLabels) > 0 {
				params.Labels = parsedLabels
			}

			ws, err := client.Workspaces.Create(ctx, params, kibotos.WithoutWait())
			if err != nil {
				return err
			}

			p := a.printer()
			quietID := p.IsQuiet() && !p.IsJSON()
			if quietID {
				if err := p.ID(ws.ID); err != nil {
					return err
				}
			}
			if shouldWait && ws.Status != kibotos.WorkspaceStatusAvailable {
				ws, err = a.waitWorkspace(ctx, client, ws.ID, []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable}, waitDur)
				if err != nil {
					return err
				}
			}

			if !quietID {
				if err := a.renderWorkspace(ws); err != nil {
					return err
				}
			}
			if enableDesktop || hasDesktopCapability(ws) {
				desktopURL := buildDesktopURL(resolveConsoleURL(consoleURL, res), ws.ID, res.OrganizationID)
				if !p.IsJSON() && !p.IsQuiet() {
					if _, err := fmt.Fprintf(p.Out, "Desktop URL: %s\n", p.Link(desktopURL)); err != nil {
						return err
					}
				}
				if enableDesktop && a.shouldOpenBrowser(noOpen) && ws.Status == kibotos.WorkspaceStatusAvailable {
					a.launchBrowser(p, desktopURL, "desktop URL")
				}
			}
			if ws.Status == kibotos.WorkspaceStatusAvailable {
				p.Hintf("Expose a port with: kibo exp create %s 8080", ws.ID)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVarP(&templateID, "template", "t", "", "Template ID (supports template@revision; prompted interactively if omitted)")
	f.StringVar(&templateTag, "template-tag", "", "Select the revision assigned to this tag")
	f.StringVar(&revision, "revision", "", "Specific template revision ID")
	f.StringVarP(&name, "name", "n", "", "Human-readable workspace name")
	f.StringVarP(&zone, "zone", "z", "", "Target zone ID (defaults to organization default zone)")
	f.IntVar(&vcpus, "vcpus", 0, "Number of vCPUs (default 1)")
	f.StringVar(&memoryRaw, "memory", "", "Memory allocation (e.g. 4Gi, 4096; bare integer is MiB; default 1Gi)")
	f.StringVar(&diskRaw, "disk", "", "Root disk size (e.g. 20Gi, 20480; bare integer is MiB; default 10Gi)")
	f.StringVar(&networkMode, "network", "", "Outbound network mode: public_internet or deny_all")
	f.StringArrayVar(&volumeRefs, "volume", nil, "Volume ID and mount as vol_id:/path (repeatable), or one volume ID or name")
	f.StringArrayVar(&packIDs, "pack", nil, "Pack selector ID, ID:tag or ID@revision (repeatable, at most four)")
	f.BoolVar(&enableDesktop, "desktop", false, "Enable remote desktop (attaches the desktop.v1 Pack) and show the browser desktop URL (with an API key, --org only names the Console organization in the link when the key's organization is unknown)")
	f.BoolVar(&noOpen, "no-open", false, "Do not open the desktop URL in your browser (with --desktop)")
	f.StringVar(&consoleURL, "console-url", "", "Override Kibotos console URL used for desktop links")
	f.StringVar(&mountPath, "mount", "", "Mount path for the attached volume (e.g. /data)")
	f.BoolVar(&deleteWithWorkspace, "delete-with-workspace", false, "Delete the attached volume when this workspace is deleted")
	f.StringVar(&timeoutRaw, "timeout", "", "Time until the workspace expires (e.g. 1h, 30m, 3600; bare integer is seconds; default 1h, or less if the organization has a shorter limit)")
	f.StringVar(&timeoutAction, "timeout-action", "", "Action on timeout expiration: stop (default) or delete")
	f.BoolVar(&noTimeout, "no-timeout", false, "Disable automatic expiration so the workspace does not auto-stop")
	f.StringArrayVarP(&labels, "label", "l", nil, "Workspace label (key=value, repeatable)")
	addWaitFlags(cmd, &wait, &noWait, &waitTimeout, "the workspace reaches available")
	return cmd
}

func (a *App) newWorkspaceUpdateCmd() *cobra.Command {
	var (
		name        string
		clearName   bool
		labels      []string
		unsetLabels []string
	)

	cmd := &cobra.Command{
		Use:   "update [id-or-name]",
		Short: "Update a workspace's name or labels",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			nameChanged := cmd.Flags().Changed("name")
			if nameChanged && clearName {
				return usageError("--name and --clear-name cannot be used together")
			}
			if nameChanged {
				var err error
				name, err = validateResourceName(name, false)
				if err != nil {
					return err
				}
			}
			parsedLabels, err := parseUpdateLabels(labels, unsetLabels)
			if err != nil {
				return err
			}
			ref := firstArg(args)
			if !a.isInteractive() {
				if strings.TrimSpace(ref) == "" {
					return missingWorkspaceRef()
				}
				if !nameChanged && !clearName && len(parsedLabels) == 0 {
					return usageErrorWithHint("Pass --name <name>, --clear-name, --label key=value, or --unset-label key.", "specify at least one of --name, --clear-name, --label, or --unset-label")
				}
			}

			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			wsID, existing, err := a.resolveWorkspace(cmd.Context(), client, ref, nil, "no workspaces found", "Select a workspace to update:")
			if err != nil {
				return err
			}

			if !nameChanged && !clearName && len(parsedLabels) == 0 {
				existing, err = workspaceState(cmd.Context(), client, wsID, existing, true)
				if err != nil {
					return err
				}
				curName := deref(existing.Name)
				newName, err := a.prompter().Input("New workspace name", curName, func(v string) error {
					v = strings.TrimSpace(v)
					if v == "" {
						return errors.New("enter a name, or use --clear-name to remove it")
					}
					if v == curName {
						return fmt.Errorf("enter a name different from %q", curName)
					}
					_, err := validateResourceName(v, false)
					return err
				})
				if err != nil {
					return err
				}
				name = newName
				nameChanged = true
			}

			params := kibotos.UpdateWorkspaceRequest{
				Labels: parsedLabels,
			}
			if nameChanged {
				params.Name = kibotos.Some(name)
			} else if clearName {
				params.Name = kibotos.Null[string]()
			}

			ws := client.Workspaces.Ref(wsID)
			if err := ws.Update(cmd.Context(), params); err != nil {
				return err
			}
			return a.renderWorkspace(ws)
		},
	}

	f := cmd.Flags()
	f.StringVarP(&name, "name", "n", "", "Set workspace name")
	f.BoolVar(&clearName, "clear-name", false, "Clear the workspace name (set to null)")
	f.StringArrayVarP(&labels, "label", "l", nil, "Set a label (key=value, repeatable)")
	f.StringArrayVar(&unsetLabels, "unset-label", nil, "Remove a label by key (repeatable)")
	return cmd
}

func (a *App) newWorkspaceDeleteCmd() *cobra.Command {
	var (
		wait        bool
		noWait      bool
		waitTimeout string
	)

	cmd := &cobra.Command{
		Use:   "delete [id-or-name]",
		Short: "Delete a workspace",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			shouldWait, waitDur, err := resolveWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			client, wsID, picked, err := a.resolveCommandWorkspace(ctx, firstArg(args), deletableWorkspace, "", "Select a workspace to delete:")
			if err != nil {
				return err
			}

			// Look the workspace up only when a question will name it and its volumes.
			if a.isInteractive() && !a.flagYes {
				picked, err = workspaceState(ctx, client, wsID, picked, true)
				if err != nil {
					return err
				}
			}
			if picked == nil {
				picked = client.Workspaces.Ref(wsID)
			}
			ok, err := a.confirmDestructive(deleteWorkspacePrompt(picked))
			if err != nil {
				return err
			}
			if !ok {
				return prompt.ErrCancelled
			}

			ws := picked
			if err := ws.Delete(ctx); err != nil {
				return err
			}

			if shouldWait {
				p := a.printer()
				deletedID := ws.ID
				stopSpin := p.StartSpinner(fmt.Sprintf("Waiting for workspace %s to be deleted...", deletedID))
				ws, err = a.waitWorkspaceDeleted(ctx, client, ws, waitDur)
				if err != nil {
					stopSpin(fmt.Sprintf("Failed deleting workspace %s", deletedID), false)
					return err
				}
				stopSpin(fmt.Sprintf("Workspace %s deleted", deletedID), true)
			}
			return a.renderWorkspace(ws)
		},
	}

	addWaitFlags(cmd, &wait, &noWait, &waitTimeout, "workspace deletion completes")
	return cmd
}

// deletableWorkspace reports whether the API accepts a delete request.
func deletableWorkspace(w *kibotos.Workspace) bool {
	return w.Status != kibotos.WorkspaceStatusDeleting
}

// deleteWorkspacePrompt names the workspace and the volumes that go with it.
func deleteWorkspacePrompt(ws *kibotos.Workspace) string {
	label := workspaceLabel(ws)
	var owned []kibotos.WorkspaceVolume
	for _, v := range ws.Volumes {
		if v.DeleteWithWorkspace {
			owned = append(owned, v)
		}
	}
	switch len(owned) {
	case 0:
		return fmt.Sprintf("Delete workspace %s?", label)
	case 1:
		return fmt.Sprintf("Delete workspace %s and volume %s (%s)? The volume is set to delete with the workspace.", label, owned[0].ID, owned[0].MountPath)
	}
	ids := make([]string, len(owned))
	for i, v := range owned {
		ids[i] = v.ID
	}
	return fmt.Sprintf("Delete workspace %s and %d volumes set to delete with it (%s)?", label, len(owned), strings.Join(ids, ", "))
}

func (a *App) newWorkspaceStartCmd() *cobra.Command {
	var (
		timeoutRaw    string
		timeoutAction string
		noTimeout     bool
		wait          bool
		noWait        bool
		waitTimeout   string
	)

	cmd := &cobra.Command{
		Use:   "start [id-or-name]",
		Short: "Start a stopped or failed workspace",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			start, err := startOptions(cmd, timeoutRaw, timeoutAction, noTimeout)
			if err != nil {
				return err
			}
			shouldWait, waitDur, err := resolveWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}

			ctx := cmd.Context()
			client, wsID, _, err := a.resolveCommandWorkspace(
				ctx, firstArg(args),
				startableWorkspace,
				"no stopped or failed workspaces found to start",
				"Select a stopped or failed workspace to start:",
			)
			if err != nil {
				return err
			}

			ws := client.Workspaces.Ref(wsID)
			if err := ws.Start(ctx, append(start, kibotos.WithoutWait())...); err != nil {
				return err
			}

			if shouldWait && ws.Status != kibotos.WorkspaceStatusAvailable {
				ws, err = a.waitWorkspace(ctx, client, ws.ID, []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable}, waitDur)
				if err != nil {
					return err
				}
			}
			return a.renderWorkspace(ws)
		},
	}

	f := cmd.Flags()
	f.StringVar(&timeoutRaw, "timeout", "", "Time until the workspace expires (e.g. 1h, 30m, 3600; bare integer is seconds; default 1h, or less if the organization has a shorter limit)")
	f.StringVar(&timeoutAction, "timeout-action", "", "Action on timeout expiration: stop (default) or delete")
	f.BoolVar(&noTimeout, "no-timeout", false, "Disable automatic expiration so the workspace does not auto-stop")
	addWaitFlags(cmd, &wait, &noWait, &waitTimeout, "the workspace reaches available")
	return cmd
}

// startOptions turns the timeout flags of start and restart into options.
func startOptions(cmd *cobra.Command, timeoutRaw, timeoutAction string, noTimeout bool) ([]kibotos.RequestOption, error) {
	timeout, err := parseTimeoutFlags(cmd, timeoutRaw, timeoutAction, noTimeout)
	if err != nil || timeout == (kibotos.Timeout{}) {
		return nil, err
	}
	return []kibotos.RequestOption{kibotos.WithStartTimeout(timeout)}, nil
}

// startableWorkspace reports whether the API accepts a start request.
func startableWorkspace(w *kibotos.Workspace) bool {
	return w.Status == kibotos.WorkspaceStatusStopped || w.Status == kibotos.WorkspaceStatusFailed
}

func (a *App) newWorkspaceRestartCmd() *cobra.Command {
	var force, noTimeout, wait, noWait bool
	var timeoutRaw, timeoutAction, waitTimeout string
	cmd := &cobra.Command{
		Use:     "restart [id-or-name]",
		Short:   "Restart a workspace (stop and start)",
		Example: "  kibo ws restart\n  kibo ws restart wks_123 --timeout 1h --no-input --json",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			start, err := startOptions(cmd, timeoutRaw, timeoutAction, noTimeout)
			if err != nil {
				return err
			}
			shouldWait, timeout, err := resolveRestartWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			client, id, ws, err := a.resolveCommandWorkspace(ctx, firstArg(args), isAvailableWorkspace,
				"no available workspaces found to restart", "Select an available workspace to restart:")
			if err != nil {
				return err
			}
			ws, err = workspaceState(ctx, client, id, ws, true)
			if err != nil {
				return err
			}
			if startableWorkspace(ws) {
				// Nothing is running, so there is nothing to stop or force.
				a.printer().Progressf("Workspace %s is %s; starting it.", workspaceLabel(ws), ws.Status)
				ws, err = a.startWorkspace(ctx, client, ws, start, shouldWait, timeout)
				if err != nil {
					return err
				}
				return a.renderWorkspace(ws)
			}
			if force {
				ok, err := a.confirmDestructive(fmt.Sprintf("Force power-off workspace %s before starting it again?", workspaceLabel(ws)))
				if err != nil {
					return err
				}
				if !ok {
					return prompt.ErrCancelled
				}
			}
			ws, err = a.restartWorkspaceAndWait(ctx, client, ws, restartOptions{Start: start, Force: force, Wait: shouldWait, Timeout: timeout})
			if err != nil {
				return err
			}
			return a.renderWorkspace(ws)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&force, "force", false, "Force immediate power-off before starting again")
	f.StringVar(&timeoutRaw, "timeout", "", "Time until the workspace expires after starting (e.g. 1h, 30m, 3600; default 1h, or less if the organization has a shorter limit; a running workspace that never expires stays that way)")
	f.StringVar(&timeoutAction, "timeout-action", "", "Action on timeout expiration: stop (default) or delete")
	f.BoolVar(&noTimeout, "no-timeout", false, "Disable automatic expiration after starting")
	addWaitFlags(cmd, &wait, &noWait, &waitTimeout, "the workspace reaches available again")
	return cmd
}

// forceStoppableWorkspace reports whether a forced stop can still change the
// workspace: it is running, stuck stopping, or in an unknown or failed state.
func forceStoppableWorkspace(w *kibotos.Workspace) bool {
	switch w.Status {
	case kibotos.WorkspaceStatusAvailable, kibotos.WorkspaceStatusStopping, kibotos.WorkspaceStatusUnknown, kibotos.WorkspaceStatusFailed:
		return true
	}
	return false
}

func (a *App) newWorkspaceStopCmd() *cobra.Command {
	var (
		force       bool
		wait        bool
		noWait      bool
		waitTimeout string
	)

	cmd := &cobra.Command{
		Use:   "stop [id-or-name]",
		Short: "Stop an available workspace",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			shouldWait, waitDur, err := resolveWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}

			ctx := cmd.Context()
			filter, empty, title := isAvailableWorkspace,
				"no available workspaces found to stop", "Select a workspace to stop:"
			if force {
				filter, empty, title = forceStoppableWorkspace, "no workspaces found to force stop", "Select a workspace to force stop:"
			}
			client, wsID, picked, err := a.resolveCommandWorkspace(ctx, firstArg(args), filter, empty, title)
			if err != nil {
				return err
			}

			if force {
				// Look the workspace up only when the question will name it.
				if a.isInteractive() && !a.flagYes {
					picked, err = workspaceState(ctx, client, wsID, picked, true)
					if err != nil {
						return err
					}
				}
				targetLabel := wsID
				if picked != nil {
					targetLabel = workspaceLabel(picked)
				}
				ok, err := a.confirmDestructive(fmt.Sprintf("Force power-off workspace %s immediately?", targetLabel))
				if err != nil {
					return err
				}
				if !ok {
					return prompt.ErrCancelled
				}
			}

			stop := []kibotos.RequestOption{kibotos.WithoutWait()}
			if force {
				stop = append(stop, kibotos.WithForce())
			}
			ws := client.Workspaces.Ref(wsID)
			if err := ws.Stop(ctx, stop...); err != nil {
				return err
			}

			if shouldWait && ws.Status != kibotos.WorkspaceStatusStopped {
				ws, err = a.waitWorkspace(ctx, client, ws.ID, []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusStopped}, waitDur)
				if err != nil {
					return err
				}
			}
			return a.renderWorkspace(ws)
		},
	}

	f := cmd.Flags()
	f.BoolVar(&force, "force", false, "Force immediate power-off instead of graceful shutdown")
	addWaitFlags(cmd, &wait, &noWait, &waitTimeout, "the workspace reaches stopped")
	return cmd
}

func (a *App) newWorkspaceTimeoutCmd() *cobra.Command {
	var (
		timeoutRaw    string
		timeoutAction string
		noTimeout     bool
	)

	cmd := &cobra.Command{
		Use:   "timeout [workspace] [duration]",
		Short: "Set, extend, or disable a workspace's auto-timeout",
		Example: `  kibo ws timeout
  kibo ws timeout agent-sandbox 2h --timeout-action stop
  kibo ws timeout agent-sandbox --no-timeout`,
		Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 2 {
				if cmd.Flags().Changed("timeout") {
					return usageError("pass the duration as an argument or with --timeout, not both")
				}
				if err := cmd.Flags().Set("timeout", args[1]); err != nil {
					return err
				}
				timeoutRaw = args[1]
			}
			var spec kibotos.Timeout
			if noTimeout || cmd.Flags().Changed("timeout") {
				var err error
				if spec, err = parseTimeoutFlags(cmd, timeoutRaw, timeoutAction, noTimeout); err != nil {
					return err
				}
			}
			// A prompted duration takes the action given on its own.
			act, err := parseTimeoutAction(timeoutAction)
			if err != nil {
				return err
			}
			if spec == (kibotos.Timeout{}) && !a.isInteractive() {
				return missingFlagError("--timeout", "Pass a duration such as `kibo ws timeout <workspace> 2h`, or --no-timeout to disable expiration.")
			}

			ctx := cmd.Context()
			client, wsID, _, err := a.resolveCommandWorkspace(
				ctx, firstArg(args),
				isAvailableWorkspace,
				"no available workspaces found",
				"Select an available workspace to change its timeout:",
			)
			if err != nil {
				return err
			}

			if spec == (kibotos.Timeout{}) {
				durInput, err := a.prompter().Input("Timeout from now (e.g. 1h, 30m)", "1h", validateDurationInput)
				if err != nil {
					return err
				}
				seconds, err := parseDurationSeconds(durInput, "timeout")
				if err != nil {
					return err
				}
				spec = kibotos.Timeout{Seconds: seconds, Action: act}
			}

			ws := client.Workspaces.Ref(wsID)
			if err := ws.SetTimeout(ctx, spec); err != nil {
				return err
			}
			return a.renderWorkspace(ws)
		},
	}

	f := cmd.Flags()
	f.StringVar(&timeoutRaw, "timeout", "", "New timeout duration from now (e.g. 2h, 30m, 7200; bare integer is seconds)")
	f.StringVar(&timeoutAction, "timeout-action", "", "Action on timeout expiration: stop (default) or delete")
	f.BoolVar(&noTimeout, "no-timeout", false, "Disable automatic expiration so the workspace does not auto-stop")
	return cmd
}

func (a *App) newWorkspaceWaitCmd() *cobra.Command {
	var (
		statuses    []string
		waitTimeout string
	)

	cmd := &cobra.Command{
		Use:   "wait [id-or-name]",
		Short: "Wait until a workspace reaches a status (default available)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			parsed, err := parseWorkspaceStatuses(statuses)
			if err != nil {
				return err
			}
			waitDur, err := transitionTimeout(waitTimeout)
			if err != nil {
				return err
			}

			ctx := cmd.Context()
			client, wsID, _, err := a.resolveCommandWorkspace(ctx, firstArg(args), nil, "", "Select a workspace to wait on:")
			if err != nil {
				return err
			}

			ws, err := a.waitWorkspace(ctx, client, wsID, parsed, waitDur)
			if err != nil {
				return err
			}
			if ws.Status == kibotos.WorkspaceStatusFailed {
				if p := a.printer(); !p.IsJSON() && !p.IsQuiet() {
					p.Warnf("%s", failedWaitWarning(&kibotos.ResourceSnapshot{Kind: kibotos.ResourceKindWorkspace, ID: ws.ID, Status: string(ws.Status), Zone: ws.Zone, Failure: ws.Failure}, hintContext{Cmd: cmd}))
				}
			}
			return a.renderWorkspace(ws)
		},
	}

	f := cmd.Flags()
	f.StringSliceVarP(&statuses, "status", "s", []string{string(kibotos.WorkspaceStatusAvailable)}, "Target status(es), comma-separated or repeatable")
	f.StringVar(&waitTimeout, "wait-timeout", fmt.Sprintf("%ds", defaultWaitTimeoutSeconds), "Maximum duration to wait (e.g. 30s, 5m, 300)")
	return cmd
}

func (a *App) renderWorkspace(ws *kibotos.Workspace) error {
	p := a.printer()
	if p.IsJSON() {
		return p.JSON(viewWorkspace(ws))
	}
	if p.IsQuiet() {
		return p.ID(ws.ID)
	}
	tpl := ws.Template.ID
	if ws.Template.Revision != "" {
		tpl += "@" + ws.Template.Revision
	}
	resStr := fmt.Sprintf("%d vCPU / %d MiB RAM / %d MiB disk",
		ws.Resources.Vcpus, ws.Resources.MemoryMib, ws.Resources.DiskMib)
	applied := "pending start"
	if ws.Network.Applied != nil {
		applied = fmt.Sprint(*ws.Network.Applied)
	}
	netStr := fmt.Sprintf("%s (applied=%s)", ws.Network.Mode, applied)
	volumes := []string{}
	for _, vol := range ws.Volumes {
		volumes = append(volumes, fmt.Sprintf("%s at %s (delete_with_workspace=%t)",
			vol.ID, output.EmptyDash(vol.MountPath), vol.DeleteWithWorkspace))
	}
	packs := []string{}
	for _, pack := range ws.Packs {
		if pack.Tag != nil {
			packs = append(packs, fmt.Sprintf("%s:%s (%s)", pack.ID, *pack.Tag, pack.Revision))
		} else {
			packs = append(packs, pack.ID+"@"+pack.Revision)
		}
	}
	timeoutStr := "-"
	if ws.Timeout != nil {
		timeoutStr = fmt.Sprintf("%s (action=%s)", output.FormatTime(ws.Timeout.ExpiresAt), ws.Timeout.Action)
	}

	items := []output.KV{
		{Key: "ID", Value: ws.ID},
		{Key: "Name", Value: output.EmptyDash(deref(ws.Name))},
		{Key: "Zone", Value: ws.Zone},
		{Key: "Status", Value: p.FormatStatus(string(ws.Status))},
		{Key: "Template", Value: tpl},
		{Key: "Resources", Value: resStr},
		{Key: "Network", Value: netStr},
		{Key: "Volumes", Value: output.EmptyDash(strings.Join(volumes, ", "))},
		{Key: "Packs", Value: output.EmptyDash(strings.Join(packs, ", "))},
		{Key: "Timeout", Value: timeoutStr},
		{Key: "Labels", Value: output.FormatLabels(ws.Labels)},
		{Key: "Created At", Value: output.FormatTime(ws.CreatedAt)},
		{Key: "Updated At", Value: output.FormatTime(ws.UpdatedAt)},
	}
	if stop := ws.LastStop; stop != nil {
		items = append(items, output.KV{Key: "Last Stop", Value: fmt.Sprintf("cause=%s, durability=%s, message=%s", stop.Cause, optionalText(stop.Durability), optionalText(stop.Message))})
	}
	if len(ws.StorageObservations) > 0 {
		targets := make([]string, 0, len(ws.StorageObservations))
		for _, obs := range ws.StorageObservations {
			target := string(obs.Target)
			if obs.VolumeID != nil {
				target = "volume " + *obs.VolumeID
			}
			targets = append(targets, target)
		}
		items = append(items, output.KV{Key: "Storage Observations", Value: strings.Join(targets, ", ")})
	}
	if g := ws.GuestObservation; g != nil {
		items = append(items, output.KV{Key: "Guest Observation", Value: fmt.Sprintf("condition=%s, memory_condition=%s, memory_kill_count=%d", g.Condition, optionalText(g.MemoryCondition), g.MemoryKillCount)})
		if acct := g.DefaultAccount; acct != nil {
			items = append(items, output.KV{Key: "Default Account", Value: fmt.Sprintf("%s (available=%t)", acct.Name, acct.Available)})
		}
		if lim := g.ProcessLimits; lim != nil {
			items = append(items, output.KV{Key: "Process Limits", Value: fmt.Sprintf("guest_oom_kills=%d, managed_oom_kills=%d, managed_task_limit_hits=%d, session_task_limit_hits=%d", lim.GuestOOMKills, lim.ManagedOOMKills, lim.ManagedTaskLimitHits, lim.SessionTaskLimitHits)})
		}
		for _, fs := range g.Tmpfs {
			items = append(items, output.KV{Key: "Tmpfs", Value: fmt.Sprintf("%s (%d/%d bytes)", fs.Path, fs.UsedBytes, fs.SizeBytes)})
		}
	}
	if ws.Failure != nil {
		items = append(items, output.KV{
			Key:   "Failure",
			Value: fmt.Sprintf("%s: %s (retryable=%t)", ws.Failure.Code, ws.Failure.Message, ws.Failure.Retryable),
		})
	}
	return p.Details(items)
}

func (a *App) waitWorkspaceDeleted(ctx context.Context, client *kibotos.Client, initial *kibotos.Workspace, timeout time.Duration) (*kibotos.Workspace, error) {
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	a.activeWait = &waitTarget{Kind: kibotos.ResourceKindWorkspace, ID: initial.ID, Statuses: []string{"deleted"}}
	last := initial
	for {
		ws, err := client.Workspaces.Get(waitCtx, initial.ID)
		if err != nil {
			if kibotos.IsNotFound(err) {
				last.Status = "deleted"
				a.activeWait = nil
				return last, nil
			}
			return nil, a.pollTimeout(waitCtx, err, kibotos.ResourceKindWorkspace, initial.ID, "deleted", string(last.Status), timeout)
		}
		last = ws
		if ws.Status == kibotos.WorkspaceStatusFailed {
			msg := "workspace deletion failed"
			if ws.Failure != nil && ws.Failure.Message != "" {
				msg = fmt.Sprintf("workspace deletion failed (%s): %s", ws.Failure.Code, ws.Failure.Message)
			}
			return nil, &CLIError{ExitCode: ExitError, Code: "delete_failed", Message: msg}
		}
		if err := sleepWithContext(waitCtx, a.pollDelay()); err != nil {
			return nil, a.pollTimeout(waitCtx, err, kibotos.ResourceKindWorkspace, initial.ID, "deleted", string(last.Status), timeout)
		}
	}
}

func (a *App) waitWorkspaceNetworkApplied(ctx context.Context, client *kibotos.Client, id string, policy kibotos.WorkspaceNetwork, timeout time.Duration) (*kibotos.Workspace, error) {
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	a.activeWait = &waitTarget{Kind: kibotos.ResourceKindWorkspace, ID: id, Statuses: []string{"network_applied"}}
	last := ""
	for {
		if err := sleepWithContext(waitCtx, a.pollDelay()); err != nil {
			return nil, a.pollTimeout(waitCtx, err, kibotos.ResourceKindWorkspace, id, "network_applied", last, timeout)
		}
		ws, err := client.Workspaces.Get(waitCtx, id)
		if err != nil {
			return nil, a.pollTimeout(waitCtx, err, kibotos.ResourceKindWorkspace, id, "network_applied", last, timeout)
		}
		last = string(ws.Status)
		if networkApplied(ws) && sameNetworkPolicy(ws.Network, policy) {
			a.activeWait = nil
			return ws, nil
		}
		if ws.Status == kibotos.WorkspaceStatusFailed {
			msg := "workspace entered failed state while applying network policy"
			if ws.Failure != nil && ws.Failure.Message != "" {
				msg = fmt.Sprintf("workspace failed (%s): %s", ws.Failure.Code, ws.Failure.Message)
			}
			return nil, &CLIError{ExitCode: ExitError, Code: "network_apply_failed", Message: msg}
		}
	}
}

// defaultZoneID returns the zone marked default, or "" when none is.
func defaultZoneID(ctx context.Context, client *kibotos.Client) (string, error) {
	for z, err := range client.Zones.Iter(ctx, kibotos.ListZonesRequest{}) {
		if err != nil {
			return "", err
		}
		if z.Default {
			return z.ID, nil
		}
	}
	return "", nil
}

// createSizes are the vCPUs and memory that a guided create offers. The first one
// is what a workspace gets without --vcpus and --memory.
var createSizes = []kibotos.Resources{
	{Vcpus: 1, MemoryMib: 1024},
	{Vcpus: 2, MemoryMib: 2048},
	{Vcpus: 2, MemoryMib: 4096},
	{Vcpus: 4, MemoryMib: 8192},
	{Vcpus: 8, MemoryMib: 16384},
}

// defaultDiskMiB is the root disk of a workspace created without --disk.
const defaultDiskMiB = 10240

// promptCreateResources asks for the vCPUs and memory of a new workspace, then for its root disk.
func (a *App) promptCreateResources() (kibotos.Resources, error) {
	options := make([]prompt.Option, 0, len(createSizes)+1)
	for i, size := range createSizes {
		option := prompt.Option{Value: strconv.Itoa(i), Label: fmt.Sprintf("%d vCPU, %s memory", size.Vcpus, formatMiB(size.MemoryMib))}
		if i == 0 {
			option.Description = "default"
		}
		options = append(options, option)
	}
	options = append(options, prompt.Option{Value: "custom", Label: "Custom", Description: "enter vCPUs and memory"})
	choice, err := a.prompter().Select("Select vCPUs and memory:", "Resources", options, 0)
	if err != nil {
		return kibotos.Resources{}, err
	}
	size := createSizes[0]
	if i, err := strconv.Atoi(choice.Value); err == nil {
		size = createSizes[i]
	} else {
		if size.Vcpus, err = a.promptVCPUs(size.Vcpus); err != nil {
			return size, err
		}
		if size.MemoryMib, err = a.promptSize("Memory", size.MemoryMib, parseWorkspaceMemoryMiB); err != nil {
			return size, err
		}
	}
	size.DiskMib, err = a.promptSize("Root disk", defaultDiskMiB, parseWorkspaceDiskMiB)
	return size, err
}

// pickCreateTemplate asks for a template that can be created in the effective zone
// (zone, else the default zone). With tag set, a template must carry that tag.
func (a *App) pickCreateTemplate(ctx context.Context, client *kibotos.Client, zone, tag string) (*kibotos.Template, error) {
	zone = strings.TrimSpace(zone)
	if zone == "" {
		var err error
		if zone, err = defaultZoneID(ctx, client); err != nil {
			return nil, err
		}
	}
	page, err := collectPages(client.Templates.Pages(ctx, kibotos.ListTemplatesRequest{Zone: zone}))
	if err != nil {
		return nil, err
	}
	usable := make([]kibotos.Template, 0, len(page.Data))
	for _, t := range page.Data {
		if zone != "" && len(t.Zones) > 0 && !slices.Contains(t.Zones, zone) {
			continue
		}
		if (tag == "" && deref(t.DefaultRevision) == "") || (tag != "" && t.Tags[tag] == "") {
			continue
		}
		usable = append(usable, t)
	}
	title, list := "Select a template:", "kibo template list"
	if zone != "" {
		title, list = fmt.Sprintf("Select a template for zone %s:", zone), "kibo template list --zone "+zone
	}
	if len(usable) == 0 {
		return nil, &CLIError{
			ExitCode: ExitError,
			Code:     "no_templates",
			Message:  "no templates available",
			Hint:     fmt.Sprintf("Run `%s` to inspect templates, or pass --zone to choose another zone.", list),
		}
	}
	_, tpl, err := pickResource(a, title, "Template", usable, func(t kibotos.Template) prompt.Option {
		name := t.DisplayName
		if name == t.ID {
			name = ""
		}
		desc := "default " + deref(t.DefaultRevision)
		if tag != "" {
			desc = fmt.Sprintf("%s → %s", tag, t.Tags[tag])
		}
		if t.Owner != "" {
			desc += " · " + string(t.Owner)
		}
		return prompt.Option{Value: t.ID, Label: resourceLabel(t.ID, name), Description: desc}
	})
	return tpl, err
}
