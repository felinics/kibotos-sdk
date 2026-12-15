package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func (a *App) newWorkspacePacksCmd() *cobra.Command {
	root := &cobra.Command{Use: "packs", Aliases: []string{"pack"}, Short: "Manage a workspace's Pack bindings"}
	root.AddCommand(a.newWorkspacePacksSetCmd(), a.newWorkspacePackChangeCmd(true), a.newWorkspacePackChangeCmd(false))
	return root
}

func (a *App) newWorkspacePacksSetCmd() *cobra.Command {
	var restart, wait, noWait bool
	var waitTimeout string
	cmd := &cobra.Command{
		Use:     "set [workspace] [pack_selector...]",
		Short:   "Replace Packs using ID, ID:tag or ID@revision (omit to clear)",
		Example: "  kibo ws packs set\n  kibo ws packs set wks_123 node-22 --restart --no-input --json",
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			packs, err := parsePackSelectors(args[min(len(args), 1):])
			if err != nil {
				return err
			}
			shouldWait, timeout, err := resolveRestartWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			client, id, picked, err := a.resolveCommandWorkspace(ctx, firstArg(args), nil, "", "")
			if err != nil {
				return err
			}
			ws, err := workspaceState(ctx, client, id, picked, restart || a.isInteractive())
			if err != nil {
				return err
			}
			if len(args) == 0 {
				page, err := collectAllPacks(ctx, client, &kibotos.PackListParams{Zone: ws.Zone})
				if err != nil {
					return err
				}
				if len(page.Data) > 0 {
					ids := make([]string, 0, len(page.Data))
					for _, item := range page.Data {
						ids = append(ids, item.ID)
					}
					_, _ = fmt.Fprintln(a.stderr, "Available packs:", strings.Join(ids, ", "))
				}
				input, err := a.prompter().Input("Pack IDs (comma-separated, blank to clear)", "", validatePackCSV)
				if err != nil {
					return err
				}
				packs, err = parsePackSelectors(splitPackCSV(input))
				if err != nil {
					return err
				}
			}
			if isAvailableWorkspace(*ws) && (restart || a.isInteractive()) && slices.Equal(packs, boundPackSelectors(ws)) {
				return a.renderWorkspace(ws)
			}
			if len(packs) == 0 && (!isAvailableWorkspace(*ws) || restart) {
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
	addPackRestartFlags(cmd, &restart, &wait, &noWait, &waitTimeout)
	return cmd
}

func (a *App) newWorkspacePackChangeCmd(add bool) *cobra.Command {
	var restart, wait, noWait bool
	var waitTimeout string
	name, short := "remove", "Remove a Pack from a workspace"
	var filter func(kibotos.Workspace) bool
	empty, title := "no workspaces with bound Packs found", "Select a workspace with bound Packs:"
	if add {
		name, short = "add", "Add a Pack to a workspace"
		empty, title = "", ""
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
					packID, _, err = a.resolvePack(ctx, client, "", ws.Zone, "Select a Pack to add:")
				} else {
					packID, err = a.pickBoundPack(packs)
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
				if len(packs) >= 4 {
					return packLimitError()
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

func (a *App) pickBoundPack(packs []kibotos.WorkspacePackSelectorInput) (string, error) {
	if len(packs) == 0 {
		return "", &CLIError{ExitCode: ExitError, Code: "no_matching_pack", Message: "workspace has no bound Packs"}
	}
	options := make([]prompt.Option, 0, len(packs))
	for _, pack := range packs {
		options = append(options, prompt.Option{Value: pack.ID, Label: pack.ID})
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

func packIndex(packs []kibotos.WorkspacePackSelectorInput, id string) int {
	return slices.IndexFunc(packs, func(s kibotos.WorkspacePackSelectorInput) bool { return s.ID == id })
}

func parsePackSelectors(values []string) ([]kibotos.WorkspacePackSelectorInput, error) {
	if len(values) > 4 {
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
