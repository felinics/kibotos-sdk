package cli

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/config"
	"github.com/felinics/kibotos-sdk/cli/internal/output"
)

const (
	desktopCapability    = "desktop.v1"
	defaultDesktopPackID = "kibotos-desktop-env"

	// desktopSocket is where every workspace with a desktop serves it.
	desktopSocket       = "/run/kibotos/services/desktop/vnc.sock"
	desktopProbeTimeout = 5 * time.Second
)

func hasDesktopCapability(ws *kibotos.Workspace) bool {
	return workspaceDesktopPackID(ws) != ""
}

func workspaceDesktopPackID(ws *kibotos.Workspace) string {
	for _, pack := range ws.Packs {
		if slices.Contains(pack.ProvidedCapabilities, desktopCapability) ||
			(len(pack.ProvidedCapabilities) == 0 && pack.ID == defaultDesktopPackID) {
			return pack.ID
		}
	}
	return ""
}

// awaitsDesktopRestart reports whether an available workspace was started before
// its desktop Pack was attached. The API lists the Packs of the next start, so
// only the workspace itself can tell. Any other failure says nothing about the
// Pack, such as a desktop that is still starting, and is left to the browser.
func awaitsDesktopRestart(ctx context.Context, ws *kibotos.Workspace) bool {
	ctx, cancel := context.WithTimeout(ctx, desktopProbeTimeout)
	defer cancel()
	conn, err := ws.DialContext(ctx, "unix", desktopSocket)
	if err != nil {
		return kibotos.HasCode(err, "not_found")
	}
	_ = conn.Close()
	return false
}

func resolveDesktopPackID(ctx context.Context, client *kibotos.Client, zone string) (string, error) {
	page, err := collectPages(client.Packs.Pages(ctx, kibotos.ListPacksRequest{Zone: zone}))
	if err != nil {
		return "", err
	}
	var firstMatch string
	for _, pack := range page.Data {
		if !slices.Contains(pack.ProvidedCapabilities, desktopCapability) {
			continue
		}
		if pack.ID == defaultDesktopPackID {
			return pack.ID, nil
		}
		if firstMatch == "" {
			firstMatch = pack.ID
		}
	}
	if firstMatch != "" {
		return firstMatch, nil
	}
	message := "No Pack provides desktop.v1"
	if zone != "" {
		message += fmt.Sprintf(" in zone %q", zone)
	}
	return "", &CLIError{
		ExitCode: ExitError,
		Code:     "desktop_pack_unavailable",
		Message:  message,
		Hint:     "Run `kibo pack list` to inspect available Packs.",
	}
}

func buildDesktopURL(consoleURL, wsID, orgID string) string {
	base := strings.TrimSpace(consoleURL)
	if end := strings.IndexAny(base, "?#"); end >= 0 {
		base = base[:end]
	}
	base = strings.TrimRight(base, "/")
	if base == "" {
		base = config.DefaultConsoleURL
	}
	desktopURL := base + "/desktop/" + wsID
	if strings.TrimSpace(orgID) != "" {
		desktopURL += "?org=" + url.QueryEscape(orgID)
	}
	return desktopURL
}

func resolveConsoleURL(override string, res config.Resolved) string {
	if override != "" {
		return override
	}
	return res.ConsoleURL
}

func validateDesktopConsoleURL(cmd *cobra.Command, raw string) error {
	if !cmd.Flags().Changed("console-url") {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return usageError("--console-url must be a valid HTTP or HTTPS URL")
	}
	return nil
}

func (a *App) newDesktopCmd() *cobra.Command {
	var (
		noOpen      bool
		startFlag   bool
		restartFlag bool
		consoleURL  string
		wait        bool
		noWait      bool
		waitTimeout string
	)
	cmd := &cobra.Command{
		Use:   "desktop [workspace]",
		Short: "Enable a workspace's remote desktop and open it in your browser",
		Long: "Enable a workspace's remote desktop and open it in your browser.\n" +
			"With an API key, --org only names the Console organization in the desktop link when the key's organization is unknown.",
		Example: `  kibo desktop
  kibo desktop wks_123 --start --restart --no-input --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateDesktopConsoleURL(cmd, consoleURL); err != nil {
				return err
			}
			// Restart still waits for the workspace to stop even with --no-wait.
			shouldWait, waitDur, err := resolveRestartWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			ref := strings.TrimSpace(firstArg(args))
			if ref == "" && !a.isInteractive() {
				return missingWorkspaceRef()
			}

			client, res, err := a.requireClientForConsoleLink()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			wsID, ws, err := a.pickSessionWorkspace(ctx, client, ref, desktopSession.pickerTitle)
			if err != nil {
				return err
			}
			ws, err = workspaceState(ctx, client, wsID, ws, true)
			if err != nil {
				return err
			}
			if ws, err = a.awaitSessionWorkspace(ctx, client, ws, desktopSession, waitDur); err != nil {
				return err
			}

			packID := workspaceDesktopPackID(ws)
			alreadyEnabled := packID != ""
			var nextPacks []kibotos.PackRef
			if !alreadyEnabled {
				packID, err = resolveDesktopPackID(ctx, client, ws.Zone)
				if err != nil {
					return err
				}
				nextPacks = boundPackSelectors(ws)
				if packIndex(nextPacks, packID) < 0 {
					if len(nextPacks) >= 4 {
						return packLimitError()
					}
					nextPacks = append(nextPacks, kibotos.PackRef{ID: packID})
				}
			}

			// The Pack takes effect on a start: this run attaches it, or an earlier
			// one did and left the workspace running.
			restartRequired := ws.Status == kibotos.WorkspaceStatusAvailable && (!alreadyEnabled || awaitsDesktopRestart(ctx, ws))

			// Ask once, before changing Pack bindings, so cancelling leaves the
			// workspace untouched. --yes never answers this question.
			label := workspaceLabel(ws)
			var start, restart bool
			switch {
			case ws.Status == kibotos.WorkspaceStatusStopped && startFlag:
				start = true
			case ws.Status == kibotos.WorkspaceStatusStopped && a.isInteractive():
				message := fmt.Sprintf("Workspace %s is stopped. Start it to open the desktop?", label)
				if !alreadyEnabled {
					message = fmt.Sprintf("Workspace %s is stopped. Attach the desktop Pack %s and start it?", label, packID)
				}
				if err := a.confirmTransition(message, false); err != nil {
					return err
				}
				start = true
			case restartRequired && restartFlag:
				restart = true
			case restartRequired && a.isInteractive():
				message := fmt.Sprintf("Attach the desktop Pack %s to %s and restart it? Running processes will stop.", packID, label)
				if alreadyEnabled {
					message = fmt.Sprintf("Restart %s to turn on its desktop? Running processes will stop.", label)
				}
				if err := a.confirmTransition(message, false); err != nil {
					return err
				}
				restart = true
			}
			if !alreadyEnabled {
				if err := ws.SetPacks(ctx, nextPacks); err != nil {
					return err
				}
			}

			p := a.printer()
			switch {
			case restartRequired && restart:
				ws, err = a.restartWorkspaceAndWait(ctx, client, ws, restartOptions{Applied: true, Wait: shouldWait, Timeout: waitDur})
				if err != nil {
					return err
				}
				restartRequired = false
			case ws.Status == kibotos.WorkspaceStatusStopped && start:
				started, err := a.startWorkspace(ctx, client, ws, nil, shouldWait, waitDur)
				if err != nil {
					if !alreadyEnabled {
						return a.transitionFailure(ctx, client, err, ws, "start", true)
					}
					return err
				}
				ws = started
			}

			desktopURL := buildDesktopURL(resolveConsoleURL(consoleURL, res), wsID, res.OrganizationID)
			if a.shouldOpenBrowser(noOpen) && !restartRequired && ws.Status == kibotos.WorkspaceStatusAvailable {
				a.launchBrowser(p, desktopURL, "desktop URL")
			}
			// Warnings go to stderr, so they stay visible under -q and --json.
			if restartRequired {
				p.Warnf("Desktop Pack attached; it takes effect after a restart. Run `kibo desktop %s --restart` to restart the workspace.", wsID)
			}
			if ws.Status == kibotos.WorkspaceStatusStopped {
				p.Warnf("Workspace %s is stopped; run `kibo desktop %s --start` to start it.", wsID, wsID)
			}
			if p.IsJSON() {
				return p.JSON(desktopResult{
					WorkspaceID:     wsID,
					Status:          ws.Status,
					DesktopEnabled:  true,
					PackID:          packID,
					RestartRequired: restartRequired,
					URL:             desktopURL,
				})
			}
			if p.IsQuiet() {
				return p.ID(desktopURL)
			}
			return p.Details([]output.KV{
				{Key: "Workspace", Value: wsID},
				{Key: "Status", Value: p.FormatStatus(string(ws.Status))},
				{Key: "Desktop Pack", Value: packID},
				{Key: "Desktop URL", Value: p.Link(desktopURL)},
			})
		},
	}

	f := cmd.Flags()
	f.BoolVar(&noOpen, "no-open", false, "Do not open the desktop URL in your browser")
	f.BoolVar(&startFlag, "start", false, "Start the workspace if it is stopped")
	f.BoolVar(&restartFlag, "restart", false, "Restart a running workspace if its desktop needs it")
	f.StringVar(&consoleURL, "console-url", "", "Override Kibotos console URL used for desktop links")
	addWaitFlags(cmd, &wait, &noWait, &waitTimeout, "the workspace reaches available")
	a.addDesktopActions(cmd)
	return cmd
}

type desktopResult struct {
	WorkspaceID     string                  `json:"workspace_id"`
	Status          kibotos.WorkspaceStatus `json:"status"`
	DesktopEnabled  bool                    `json:"desktop_enabled"`
	PackID          string                  `json:"pack_id"`
	RestartRequired bool                    `json:"restart_required"`
	URL             string                  `json:"url"`
}
