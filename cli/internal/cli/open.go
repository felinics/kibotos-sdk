package cli

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
)

const otherPortValue = "other"

func (a *App) newOpenCmd() *cobra.Command {
	var ttl string
	var noOpen bool
	cmd := &cobra.Command{
		Use:     "open [workspace] [port]",
		Short:   "Expose a workspace port over HTTPS and open or print its URL",
		Example: "  kibo open\n  kibo open wks_123 8080 --ttl 30m --no-input --json",
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var params kibotos.CreateExposureParams
			ref, port, err := parseWorkspacePortArgs(args)
			if err != nil {
				return err
			}
			params.Port = port
			if cmd.Flags().Changed("ttl") {
				params.TTLSeconds, err = parseExposureTTLSeconds(ttl)
				if err != nil {
					return err
				}
			}
			if err := a.requireWorkspaceAndPort("open", ref, port, true, missingPortError("kibo open wks_123 8080")); err != nil {
				return err
			}
			ctx := cmd.Context()
			client, id, ws, err := a.resolveCommandWorkspace(withStartHint(ctx), ref, isAvailableWorkspace, "no available workspaces found", "Select an available workspace:")
			if err != nil {
				return err
			}
			// Exposures outlive a stop, so check the state before reusing or creating one.
			if ws == nil {
				if ws, err = client.Workspaces.Get(ctx, id); err != nil {
					return err
				}
			}
			if ws.Status != kibotos.WorkspaceStatusAvailable {
				return &CLIError{
					ExitCode: ExitError,
					Code:     "invalid_state",
					Message:  fmt.Sprintf("workspace %s must be available to open a port (status: %s)", id, ws.Status),
					Hint:     fmt.Sprintf("Start it with `kibo ws start %s`.", id),
				}
			}
			now := time.Now()
			var items []kibotos.Exposure
			for item, err := range client.Exposures.Iter(ctx, id, nil) {
				if err != nil {
					return err
				}
				items = append(items, item)
			}
			var exposure *kibotos.Exposure
			if params.Port == 0 {
				params.Port, exposure, err = a.pickExposurePort(items, now)
				if err != nil {
					return err
				}
			}
			if exposure == nil {
				exposure = findActiveExposure(items, params.Port, now)
			}
			p := a.printer()
			if exposure != nil {
				if cmd.Flags().Changed("ttl") {
					p.Warnf("Reusing exposure %s for port %d (%s); --ttl applies only to new exposures. Run `kibo exp create %s %d --ttl %s` for a new URL.",
						exposure.ID, exposure.Port, exposureExpiry(*exposure, now), id, exposure.Port, ttl)
				}
			} else {
				exposure, err = client.Exposures.Create(ctx, id, params)
				if err != nil {
					return err
				}
			}
			if p.IsJSON() {
				return p.JSON(exposure)
			}
			if _, err := fmt.Fprintln(p.Out, exposure.URL); err != nil {
				return err
			}
			if a.shouldOpenBrowser(noOpen) {
				a.launchBrowser(p, exposure.URL, "exposure URL")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&ttl, "ttl", "", "New exposure lifetime (e.g. 1h, 30m, 3600; API default: 3600s)")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "Print the URL without launching a browser")
	return cmd
}

// activeExposure reports whether the exposure is active and not yet expired.
func activeExposure(e kibotos.Exposure, now time.Time) bool {
	return e.Status == kibotos.ExposureStatusActive && (e.ExpiresAt.IsZero() || e.ExpiresAt.After(now))
}

func findActiveExposure(items []kibotos.Exposure, port int, now time.Time) *kibotos.Exposure {
	for i := range items {
		if items[i].Port == port && activeExposure(items[i], now) {
			return &items[i]
		}
	}
	return nil
}

// exposureExpiry renders "expires <time>" in local time: the clock time for
// today and the date plus clock time otherwise.
func exposureExpiry(e kibotos.Exposure, now time.Time) string {
	if e.ExpiresAt.IsZero() {
		return "no expiry"
	}
	local, today := e.ExpiresAt.Local(), now.Local()
	layout := "2006-01-02 15:04 MST"
	if local.Year() == today.Year() && local.YearDay() == today.YearDay() {
		layout = "15:04 MST"
	}
	return "expires " + local.Format(layout)
}

// pickExposurePort asks which port to open. With active exposures it offers
// them (sorted by port) plus "Other port…" and returns the chosen exposure;
// otherwise it asks only for a port. A nil exposure means a new one is needed
// unless an active exposure already exists for the returned port.
func (a *App) pickExposurePort(items []kibotos.Exposure, now time.Time) (int, *kibotos.Exposure, error) {
	var active []kibotos.Exposure
	for _, e := range items {
		if activeExposure(e, now) {
			active = append(active, e)
		}
	}
	if len(active) > 0 {
		slices.SortStableFunc(active, func(x, y kibotos.Exposure) int { return x.Port - y.Port })
		opts := make([]prompt.Option, 0, len(active)+1)
		byID := make(map[string]kibotos.Exposure, len(active))
		for _, e := range active {
			byID[e.ID] = e
			opts = append(opts, prompt.Option{
				Value:       e.ID,
				Label:       strconv.Itoa(e.Port),
				Description: fmt.Sprintf("active · %s · %s", e.URL, exposureExpiry(e, now)),
			})
		}
		opts = append(opts, prompt.Option{Value: otherPortValue, Label: "Other port…", Description: "Create a new HTTPS URL"})
		choice, err := a.prompter().Select("Select a port to open:", "Port", opts, 0)
		if err != nil {
			return 0, nil, err
		}
		if choice.Value != otherPortValue {
			e := byID[choice.Value]
			return e.Port, &e, nil
		}
	}
	raw, err := a.prompter().Input("Port (1-65535)", "8080", validatePort)
	if err != nil {
		return 0, nil, err
	}
	port, _ := strconv.Atoi(raw)
	return port, nil, nil
}

// shouldOpenBrowser reports whether to launch a browser: an interactive
// terminal, human output (not JSON or -q), and no --no-open.
func (a *App) shouldOpenBrowser(noOpen bool) bool {
	return !noOpen && a.isInteractive()
}

// launchBrowser opens url and warns, naming noun, when the browser cannot start.
func (a *App) launchBrowser(p *output.Printer, url, noun string) {
	if err := a.openBrowser(url); err != nil {
		p.Warnf("Could not open the %s in your browser: %v", noun, err)
	}
}
