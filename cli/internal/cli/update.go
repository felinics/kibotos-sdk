package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/update"
)

type updateResult struct {
	Current   string `json:"current_version"`
	Latest    string `json:"latest_version"`
	Available bool   `json:"update_available"`
	Updated   bool   `json:"updated"`
}

func (a *App) newUpdateCmd() *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:     "update",
		Short:   "Update kibo to the latest stable release",
		Long:    "Check GitHub Releases for a newer stable kibo version. Verify the archive against SHA256SUMS before replacing the running executable. No Kibotos login is required.",
		Example: "  kibo update\n  kibo update --check\n  kibo update --check --no-input --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runUpdate(cmd.Context(), check)
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Check for an update without downloading or installing it")
	return cmd
}

func (a *App) runUpdate(ctx context.Context, check bool) error {
	a.claimUpdateCheck(true)
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	release, err := a.updater.Check(checkCtx, a.build.Version)
	if err != nil {
		return &CLIError{
			ExitCode: ExitError, Code: "update_check_failed", Message: err.Error(), Err: err,
			Hint: "Check access to GitHub Releases and retry with `kibo update --check`.",
		}
	}
	result := updateResult{Current: strings.TrimPrefix(a.build.Version, "v"), Latest: release.Version, Available: release.Available}
	p := a.printer()
	if !check && result.Available {
		p.Progressf("Updating kibo from v%s to v%s...", result.Current, result.Latest)
		exe, err := os.Executable()
		if err == nil {
			installCtx, stop := context.WithTimeout(ctx, 2*time.Minute)
			defer stop()
			err = a.updater.Install(installCtx, release, exe)
		}
		if err != nil {
			return &CLIError{
				ExitCode: ExitError, Code: "update_failed", Message: fmt.Sprintf("cannot update kibo: %v", err), Err: err,
				Hint: "Check the installation directory permissions or reinstall from https://github.com/felinics/kibotos-sdk/releases.",
			}
		}
		result.Updated = true
		result.Available = false
	}
	if p.IsJSON() {
		return p.JSON(result)
	}
	if p.IsQuiet() {
		if check || result.Updated {
			return p.ID(result.Latest)
		}
		return p.ID(result.Current)
	}
	switch {
	case result.Updated:
		_, err = fmt.Fprintf(a.stdout, "Updated kibo to v%s.\n", result.Latest)
	case result.Available:
		_, err = fmt.Fprintf(a.stdout, "kibo v%s is available (installed: v%s). Run `kibo update` to install it.\n", result.Latest, result.Current)
	default:
		_, err = fmt.Fprintf(a.stdout, "kibo v%s is up to date.\n", result.Current)
	}
	return err
}

func (a *App) claimUpdateCheck(manual bool) bool {
	path, err := a.store.Path()
	if err != nil {
		return manual
	}
	return update.ClaimCheck(filepath.Dir(path), manual)
}

// Run only after a successful interactive command that used the SDK.
// Never interfere with the primary command's output or exit status.
func (a *App) notifyUpdate(ctx context.Context) {
	if !a.usedAPIClient || !a.isInteractive() || ctx.Err() != nil ||
		isEnvTruthy(a.envLookup("KIBO_NO_UPDATE_CHECK")) || isEnvTruthy(a.envLookup("KIBOTOS_NO_UPDATE_CHECK")) ||
		!update.Stable(a.build.Version) || !a.claimUpdateCheck(false) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if r, err := a.updater.Check(ctx, a.build.Version); err == nil && r.Available {
		a.printer().Hintf("kibo v%s is available. Run `kibo update` to install it.", r.Version)
	}
}
