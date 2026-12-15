package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

// maxWorkspacePacks is the API's per-workspace Pack limit.
const maxWorkspacePacks = 4

// packLatestTag is the tag a bare Pack ID follows.
const packLatestTag = "latest"

func (a *App) newWorkspacePacksCmd() *cobra.Command {
	root := &cobra.Command{Use: "packs", Aliases: []string{"pack"}, Short: "Manage a workspace's Pack bindings"}
	root.AddCommand(a.newWorkspacePacksSetCmd(), a.newWorkspacePackChangeCmd(true), a.newWorkspacePackChangeCmd(false))
	return root
}

func (a *App) newWorkspacePacksSetCmd() *cobra.Command {
	var clear, restart, wait, noWait bool
	var waitTimeout string
	cmd := &cobra.Command{
		Use:     "set [workspace] [pack_selector...]",
		Short:   "Replace Packs using ID, ID:tag or ID@revision",
		Example: "  kibo ws packs set\n  kibo ws packs set wks_123 node-22 --restart --no-input --json\n  kibo ws packs set wks_123 --clear --no-input",
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			workspaceRef := firstArg(args)
			packs, err := parsePackSelectors(args[min(len(args), 1):])
			if err != nil {
				return err
			}
			if clear && len(packs) > 0 {
				return usageError("--clear cannot be combined with Pack selectors")
			}
			shouldWait, timeout, err := resolveRestartWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			if !a.isInteractive() {
				if strings.TrimSpace(workspaceRef) == "" {
					return missingWorkspaceRef()
				}
				if len(packs) == 0 && !clear {
					return usageErrorWithHint("Pass Pack selectors, or --clear to remove every Pack.", "Pack selectors are required")
				}
			}
			ctx := cmd.Context()
			client, id, picked, err := a.resolveCommandWorkspace(ctx, workspaceRef, nil, "", "")
			if err != nil {
				return err
			}
			guided := len(packs) == 0 && !clear
			ws, err := workspaceState(ctx, client, id, picked, guided || restart || a.isInteractive())
			if err != nil {
				return err
			}
			loaded := picked != nil || guided || restart || a.isInteractive()
			if guided {
				if packs, _, err = a.promptPackSelectors(ctx, client, ws); err != nil {
					return err
				}
			}
			if loaded && samePackSelectors(boundPackSelectors(ws), packs) {
				_, _ = fmt.Fprintf(a.stderr, "Packs unchanged on %s.\n", resourceLabel(ws.ID, ws.Name))
				return a.renderWorkspace(ws)
			}
			// A running workspace folds the clear into its one transition question.
			if len(packs) == 0 && !(a.willTransition(ws, restart) && !restart) {
				ok, err := a.confirmDestructive(fmt.Sprintf("Clear all Packs on %s?", resourceLabel(id, ws.Name)))
				if err != nil {
					return err
				}
				if !ok {
					return prompt.ErrCancelled
				}
			}
			return a.setWorkspacePacks(ctx, client, ws, packs, restart, shouldWait, timeout)
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "Remove every Pack (required without a terminal when no selectors are given)")
	addPackRestartFlags(cmd, &restart, &wait, &noWait, &waitTimeout)
	return cmd
}

// promptPackSelectors lists the Packs the workspace's zone offers, then asks for
// the whole list with the current one as the default. The bool is false when
// the answer leaves the list unchanged.
func (a *App) promptPackSelectors(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace) ([]kibotos.WorkspacePackSelectorInput, bool, error) {
	page, err := collectAllPacks(ctx, client, &kibotos.PackListParams{Zone: ws.Zone})
	if err != nil {
		return nil, false, err
	}
	labels := make([]string, 0, len(page.Data))
	for _, item := range page.Data {
		label := item.ID
		if len(item.Tags) > 0 {
			tags := slices.Sorted(maps.Keys(item.Tags))
			label += " (tags: " + strings.Join(tags, ", ") + ")"
		}
		labels = append(labels, label)
	}
	list := "none"
	if len(labels) > 0 {
		list = strings.Join(labels, ", ")
	}
	if _, err := fmt.Fprintf(a.stderr, "Available Packs in %s: %s\n", output.EmptyDash(ws.Zone), list); err != nil {
		return nil, false, err
	}
	current := boundPackSelectors(ws)
	fields := make([]string, len(current))
	for i, selector := range current {
		fields[i] = formatPackSelector(selector)
	}
	raw, err := a.prompter().Input("Pack selectors (ID, ID:tag or ID@revision; none to clear)", strings.Join(fields, " "), func(raw string) error {
		if strings.EqualFold(strings.TrimSpace(raw), "none") {
			return nil
		}
		return validatePackCSV(raw)
	})
	if err != nil {
		return nil, false, err
	}
	next := []kibotos.WorkspacePackSelectorInput{}
	if !strings.EqualFold(strings.TrimSpace(raw), "none") {
		if next, err = parsePackSelectors(splitPackCSV(raw)); err != nil {
			return nil, false, err
		}
	}
	return next, !samePackSelectors(current, next), nil
}

// formatPackSelector writes a selector the way the user types it. A bare ID
// already follows latest, so the latest tag is left out.
func formatPackSelector(s kibotos.WorkspacePackSelectorInput) string {
	switch {
	case s.Tag != "" && s.Tag != packLatestTag:
		return s.ID + ":" + s.Tag
	case s.Revision != "":
		return s.ID + "@" + s.Revision
	}
	return s.ID
}

// samePackSelectors compares the lists as sets. A bare ID equals the same ID
// with the latest tag; revision pins compare exactly.
func samePackSelectors(a, b []kibotos.WorkspacePackSelectorInput) bool {
	if len(a) != len(b) {
		return false
	}
	normalize := func(list []kibotos.WorkspacePackSelectorInput) []string {
		keys := make([]string, len(list))
		for i, s := range list {
			if s.Tag == packLatestTag {
				s.Tag = ""
			}
			keys[i] = formatPackSelector(s)
		}
		slices.Sort(keys)
		return keys
	}
	return slices.Equal(normalize(a), normalize(b))
}

func (a *App) newWorkspacePackChangeCmd(add bool) *cobra.Command {
	var restart, wait, noWait bool
	var waitTimeout string
	name, short := "remove", "Remove a Pack from a workspace"
	var filter func(kibotos.Workspace) bool
	empty, title := "no workspaces with bound Packs found", "Select a workspace with bound Packs:"
	if add {
		name, short = "add", "Add a Pack to a workspace"
		empty, title = "no workspaces with room for another Pack found", ""
		filter = func(w kibotos.Workspace) bool { return len(w.Packs) < maxWorkspacePacks }
	} else {
		filter = func(w kibotos.Workspace) bool { return len(w.Packs) > 0 }
	}

	cmd := &cobra.Command{
		Use:     name + " [workspace] [pack_id]",
		Short:   short,
		Example: fmt.Sprintf("  kibo ws pack %[1]s\n  kibo ws pack %[1]s wks_123 node-22 --restart --no-input --json", name),
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			packID := ""
			if len(args) == 2 {
				packID = strings.TrimSpace(args[1])
				if packID == "" {
					return missingPackRef()
				}
			}
			var selection kibotos.WorkspacePackSelectorInput
			if packID != "" {
				parsed, err := parsePackSelectors([]string{packID})
				if err != nil {
					return err
				}
				selection = parsed[0]
				if !add && selection.ID != packID {
					return usageError("pass a bare Pack ID to remove it")
				}
			}
			if !a.isInteractive() {
				if strings.TrimSpace(firstArg(args)) == "" {
					return missingWorkspaceRef()
				}
				if packID == "" {
					return missingPackRef()
				}
			}
			shouldWait, timeout, err := resolveRestartWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			client, id, ws, err := a.resolveCommandWorkspace(ctx, firstArg(args), filter, empty, title)
			if err != nil {
				return err
			}
			ws, err = client.Workspaces.Get(ctx, id)
			if err != nil {
				return err
			}
			packs := boundPackSelectors(ws)
			if packID == "" {
				if add {
					if len(packs) >= maxWorkspacePacks {
						return packFullError(ws)
					}
					bound := func(p kibotos.Pack) bool { return packIndex(packs, p.ID) >= 0 }
					packID, _, err = a.resolvePack(ctx, client, "", ws.Zone, "Select a Pack to add:", bound)
					if errors.Is(err, errAllPacksExcluded) {
						err = &CLIError{ExitCode: ExitError, Code: "no_matching_pack",
							Message: fmt.Sprintf("every Pack available in %s is already bound to %s", output.EmptyDash(ws.Zone), resourceLabel(ws.ID, ws.Name))}
					}
				} else {
					packID, err = a.pickBoundPack(ws)
				}
				if err != nil {
					return err
				}
			}
			if selection.ID == "" {
				selection.ID = packID
			}
			index := packIndex(packs, selection.ID)
			if add {
				if index >= 0 {
					if selection.ID != packID && selection != packs[index] {
						return usageErrorWithHint("Use ws packs set to replace the ordered list.", "Pack %s already has another selector", selection.ID)
					}
					return a.renderWorkspace(ws)
				}
				if len(packs) >= maxWorkspacePacks {
					return packFullError(ws)
				}
				packs = append(packs, selection)
			} else {
				if index < 0 {
					return a.renderWorkspace(ws)
				}
				packs = slices.Delete(packs, index, index+1)
			}
			return a.setWorkspacePacks(ctx, client, ws, packs, restart, shouldWait, timeout)
		},
	}
	addPackRestartFlags(cmd, &restart, &wait, &noWait, &waitTimeout)
	return cmd
}

func (a *App) pickBoundPack(ws *kibotos.Workspace) (string, error) {
	if len(ws.Packs) == 0 {
		return "", &CLIError{ExitCode: ExitError, Code: "no_matching_pack", Message: "workspace has no bound Packs"}
	}
	selectors := boundPackSelectors(ws)
	options := make([]prompt.Option, 0, len(selectors))
	for i, selector := range selectors {
		label := formatPackSelector(selector)
		// A pin already shows its revision; a tag shows what it resolves to.
		if bound := ws.Packs[i]; bound.Tag != nil && bound.Revision != "" {
			label += " (" + bound.Revision + ")"
		}
		options = append(options, prompt.Option{Value: selector.ID, Label: label})
	}
	choice, err := a.prompter().Select("Select a bound Pack to remove:", "Pack", options, 0)
	return choice.Value, err
}

func boundPackSelectors(ws *kibotos.Workspace) []kibotos.WorkspacePackSelectorInput {
	packs := make([]kibotos.WorkspacePackSelectorInput, 0, len(ws.Packs))
	for _, pack := range ws.Packs {
		selector := kibotos.WorkspacePackSelectorInput{ID: pack.ID}
		if pack.Tag != nil {
			selector.Tag = *pack.Tag
		} else {
			selector.Revision = pack.Revision
		}
		packs = append(packs, selector)
	}
	return packs
}

func packLimitError() error {
	return usageErrorWithHint("Select up to four unique Pack IDs.", "a workspace can bind at most four Packs")
}

// packFullError reports a workspace that cannot take another Pack.
func packFullError(ws *kibotos.Workspace) error {
	return usageErrorWithHint(fmt.Sprintf("Remove one first with `kibo ws pack remove %s`.", ws.ID), "a workspace can bind at most four Packs")
}

func packIndex(packs []kibotos.WorkspacePackSelectorInput, id string) int {
	return slices.IndexFunc(packs, func(s kibotos.WorkspacePackSelectorInput) bool { return s.ID == id })
}

func parsePackSelectors(values []string) ([]kibotos.WorkspacePackSelectorInput, error) {
	if len(values) > maxWorkspacePacks {
		return nil, packLimitError()
	}
	var packs []kibotos.WorkspacePackSelectorInput
	for _, value := range values {
		id := value
		selector := kibotos.WorkspacePackSelectorInput{}
		if i := strings.IndexAny(value, ":@"); i >= 0 {
			id = value[:i]
			suffix := value[i+1:]
			if suffix == "" || strings.ContainsAny(suffix, ":@") {
				return nil, usageErrorWithHint("Use ID, ID:tag, or ID@revision.", "invalid Pack selector %q", value)
			}
			if value[i] == ':' {
				selector.Tag = suffix
			} else {
				selector.Revision = suffix
			}
		}
		if id == "" || strings.ContainsAny(value, " \t\r\n") || packIndex(packs, id) >= 0 {
			return nil, usageErrorWithHint("Pass each Pack ID once, optionally followed by :tag or @revision.", "Pack IDs must be nonempty and unique")
		}
		selector.ID = id
		packs = append(packs, selector)
	}
	return packs, nil
}

func addPackRestartFlags(cmd *cobra.Command, restart, wait, noWait *bool, waitTimeout *string) {
	cmd.Flags().BoolVar(restart, "restart", false, "Restart the running workspace so Pack changes take effect now")
	addWaitFlags(cmd, wait, noWait, waitTimeout, "the restarted workspace reaches available")
}

func (a *App) setWorkspacePacks(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, packs []kibotos.WorkspacePackSelectorInput, restart, shouldWait bool, timeout time.Duration) error {
	running := a.willTransition(ws, restart)
	if running && !restart {
		question := fmt.Sprintf("Workspace %s is running. Save the Pack changes and restart it now?", resourceLabel(ws.ID, ws.Name))
		if len(packs) == 0 {
			question = fmt.Sprintf("Workspace %s is running. Clear all Packs and restart it now?", resourceLabel(ws.ID, ws.Name))
		}
		if err := a.confirmTransition(question, len(packs) == 0); err != nil {
			return err
		}
	}
	updated, err := client.Workspaces.SetPackSelectors(ctx, ws.ID, packs)
	if err != nil {
		return err
	}
	if running {
		if _, err := a.stopWorkspaceAndWait(ctx, client, updated, false, timeout); err != nil {
			return a.transitionFailure(ctx, client, err, ws, "stop", true)
		}
		if updated, err = a.startWorkspace(ctx, client, ws, nil, shouldWait, timeout); err != nil {
			return a.transitionFailure(ctx, client, err, ws, "start", true)
		}
	}
	return a.renderWorkspace(updated)
}
