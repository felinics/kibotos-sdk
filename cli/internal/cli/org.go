package cli

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/auth"
	"github.com/felinics/kibotos-sdk/cli/internal/config"
	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
)

type orgListResult struct {
	CurrentOrganizationID string                     `json:"current_organization_id,omitempty"`
	Organizations         []auth.OrganizationSummary `json:"organizations"`
}

func (a *App) newOrgCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "org",
		Aliases: []string{"orgs", "organization", "organizations"},
		Short:   "List and switch Kibotos organizations for your signed-in CLI session",
	}

	cmd.AddCommand(
		a.newOrgListCmd(),
		a.newOrgUseCmd(),
	)
	return cmd
}

// organizationUsable reports whether an organization can be selected. A status
// this version does not know counts as usable.
func organizationUsable(o auth.OrganizationSummary) bool {
	switch strings.ToLower(strings.TrimSpace(o.Status)) {
	case "suspended", "provisioning", "deleted":
		return false
	}
	return true
}

// eligibleOrganizations drops organizations that cannot be selected.
func eligibleOrganizations(orgs []auth.OrganizationSummary) []auth.OrganizationSummary {
	out := make([]auth.OrganizationSummary, 0, len(orgs))
	for _, o := range orgs {
		if organizationUsable(o) {
			out = append(out, o)
		}
	}
	return out
}

// consoleSessionError turns a 401 from the Console API into an unauthenticated
// error (exit 3). Other errors pass through unchanged.
func consoleSessionError(err error) error {
	var de *auth.DeviceAuthError
	if errors.As(err, &de) && de.Status == http.StatusUnauthorized {
		return unauthenticatedError("Kibotos session expired or was revoked", "Run `kibo login` to sign in again.")
	}
	return err
}

// matchOrganizations resolves ref against orgs in order: ID, exact display name,
// then case-insensitive display name. It returns the single match, or the
// candidates when the first matching tier has several. Both are empty when
// nothing matches.
func matchOrganizations(orgs []auth.OrganizationSummary, ref string) (*auth.OrganizationSummary, []auth.OrganizationSummary) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}
	for i := range orgs {
		if orgs[i].ID == ref {
			m := orgs[i]
			return &m, nil
		}
	}
	var exact, folded []auth.OrganizationSummary
	for _, o := range orgs {
		switch {
		case o.DisplayName == ref:
			exact = append(exact, o)
		case o.DisplayName != "" && strings.EqualFold(o.DisplayName, ref):
			folded = append(folded, o)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = folded
	}
	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		m := matches[0]
		return &m, nil
	default:
		return nil, matches
	}
}

// selectLoginOrganization picks the organization to save at login without asking
// anything. With ref it matches an eligible organization; without ref it uses
// preferredID when eligible, or the only eligible organization. The bool is false
// when nothing could be chosen (the caller keeps the server default or asks).
func selectLoginOrganization(orgs []auth.OrganizationSummary, ref, preferredID string) (auth.OrganizationSummary, bool) {
	eligible := eligibleOrganizations(orgs)
	if strings.TrimSpace(ref) != "" {
		if m, _ := matchOrganizations(eligible, ref); m != nil {
			return *m, true
		}
		return auth.OrganizationSummary{}, false
	}
	for _, o := range eligible {
		if preferredID != "" && o.ID == preferredID {
			return o, true
		}
	}
	if len(eligible) == 1 {
		return eligible[0], true
	}
	return auth.OrganizationSummary{}, false
}

// requireOrgSession checks that the resolved credentials are a signed-in user session.
func requireOrgSession(res config.Resolved, apiKeyMessage string) error {
	if res.Credential() == "" {
		return unauthenticatedError("not signed in to Kibotos", "Run `kibo login` to sign in.")
	}
	if res.AuthType != "user_session" || res.AccessToken == "" {
		return usageErrorWithHint(
			"Run `kibo login` to sign in with your Kibotos account (API keys are fixed to a single organization).",
			"%s", apiKeyMessage,
		)
	}
	return nil
}

func orgOption(o auth.OrganizationSummary, current string) prompt.Option {
	desc := fmt.Sprintf("%s · %s · %s", o.Region, o.Role, o.Status)
	if o.ID == current {
		desc += " (active)"
	}
	return prompt.Option{
		Value:       o.ID,
		Label:       fmt.Sprintf("%s (%s)", o.DisplayName, o.ID),
		Description: desc,
	}
}

func (a *App) newOrgListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List organizations accessible to your signed-in account",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p := a.printer()
			_, res, err := a.loadAndResolve("")
			if err != nil {
				return err
			}
			if err := requireOrgSession(res, "organization listing requires a user CLI session"); err != nil {
				return err
			}

			devClient, err := auth.NewDeviceClient(res.ConsoleURL, a.httpClient, a.userAgent())
			if err != nil {
				return usageError("%v", err)
			}
			orgs, err := devClient.ListOrganizations(cmd.Context(), res.AccessToken)
			if err != nil {
				return consoleSessionError(err)
			}

			if p.IsJSON() {
				return p.JSON(orgListResult{
					CurrentOrganizationID: res.OrganizationID,
					Organizations:         orgs,
				})
			}
			if p.IsQuiet() {
				ids := make([]string, 0, len(orgs))
				for _, o := range orgs {
					ids = append(ids, o.ID)
				}
				return p.IDs(ids)
			}
			if len(orgs) == 0 {
				_, _ = fmt.Fprintln(p.Out, "No organizations found.")
				return nil
			}
			rows := make([][]string, 0, len(orgs))
			for _, o := range orgs {
				marker := ""
				if o.ID == res.OrganizationID {
					marker = "*"
				}
				rows = append(rows, []string{
					marker,
					o.ID,
					output.EmptyDash(o.DisplayName),
					output.EmptyDash(o.Region),
					output.EmptyDash(o.Role),
					p.FormatStatus(o.Status),
				})
			}
			return p.Table([]string{"ACTIVE", "ID", "NAME", "REGION", "ROLE", "STATUS"}, rows)
		},
	}
}

func (a *App) newOrgUseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "use [id-or-name]",
		Short: "Switch the active organization for the current profile",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p := a.printer()
			ref := ""
			if len(args) > 0 {
				ref = strings.TrimSpace(args[0])
			}
			if ref == "" && !a.isInteractive() {
				return usageErrorWithHint(
					"Pass an organization ID or name. Run `kibo org list --json` to see available organizations.",
					"organization ID or name is required",
				)
			}

			cfg, res, err := a.loadAndResolve("")
			if err != nil {
				return err
			}
			if err := requireOrgSession(res, "switching organizations requires a user CLI session"); err != nil {
				return err
			}
			prof := cfg.Profiles[res.ProfileName]
			if prof == nil {
				return usageError("profile %q is not saved in config; run `kibo login` first", res.ProfileName)
			}

			devClient, err := auth.NewDeviceClient(res.ConsoleURL, a.httpClient, a.userAgent())
			if err != nil {
				return usageError("%v", err)
			}
			orgs, err := devClient.ListOrganizations(cmd.Context(), res.AccessToken)
			if err != nil {
				return consoleSessionError(err)
			}
			if len(orgs) == 0 {
				return &CLIError{
					ExitCode: ExitError,
					Code:     "no_organization",
					Message:  "no organizations found for your account",
				}
			}

			var chosen *auth.OrganizationSummary
			alreadyUsing := false
			if ref == "" {
				eligible := eligibleOrganizations(orgs)
				switch len(eligible) {
				case 0:
					return &CLIError{
						ExitCode: ExitError,
						Code:     "no_organization",
						Message:  "no available organizations found for your account",
						Hint:     "Run `kibo org list` to see organization statuses.",
					}
				case 1:
					chosen = &eligible[0]
					alreadyUsing = chosen.ID == prof.OrganizationID
				default:
					opts := make([]prompt.Option, 0, len(eligible))
					defaultIdx := 0
					for i, o := range eligible {
						if o.ID == prof.OrganizationID {
							defaultIdx = i
						}
						opts = append(opts, orgOption(o, prof.OrganizationID))
					}
					pick, err := a.prompter().Select("Select active organization:", "Organization", opts, defaultIdx)
					if err != nil {
						return err
					}
					for i := range eligible {
						if eligible[i].ID == pick.Value {
							chosen = &eligible[i]
							break
						}
					}
				}
			} else {
				match, candidates := matchOrganizations(orgs, ref)
				switch {
				case match != nil:
					chosen = match
				case len(candidates) == 0:
					return &CLIError{
						ExitCode: ExitError,
						Code:     "organization_not_found",
						Message:  fmt.Sprintf("organization %q not found", ref),
						Hint:     "Run `kibo org list` to see accessible organizations.",
					}
				case a.isInteractive():
					opts := make([]prompt.Option, 0, len(candidates))
					for _, o := range candidates {
						opts = append(opts, orgOption(o, prof.OrganizationID))
					}
					pick, err := a.prompter().Select(fmt.Sprintf("Multiple organizations named %q:", ref), "Organization", opts, 0)
					if err != nil {
						return err
					}
					for i := range candidates {
						if candidates[i].ID == pick.Value {
							chosen = &candidates[i]
							break
						}
					}
				default:
					ids := make([]string, 0, len(candidates))
					for _, m := range candidates {
						ids = append(ids, m.ID)
					}
					return &CLIError{
						ExitCode: ExitUsage,
						Code:     "ambiguous_name",
						Message:  fmt.Sprintf("multiple organizations match %q: %s", ref, strings.Join(ids, ", ")),
						Hint:     "Pass the explicit organization ID (org_...) instead.",
						Details:  map[string]any{"candidates": ids},
					}
				}
			}
			if chosen == nil {
				return prompt.ErrCancelled
			}

			if !alreadyUsing {
				prof.OrganizationID = chosen.ID
				prof.OrganizationName = chosen.DisplayName
				if err := a.store.Save(cfg); err != nil {
					return err
				}
			}

			for _, key := range []string{"KIBO_ORG", "KIBOTOS_ORG"} {
				if v := strings.TrimSpace(a.envLookup(key)); v != "" {
					if v != chosen.ID {
						p.Warnf("%s=%s overrides the active organization in this shell.", key, v)
					}
					break
				}
			}
			if p.IsJSON() {
				return p.JSON(map[string]any{
					"profile":           res.ProfileName,
					"organization_id":   chosen.ID,
					"organization_name": chosen.DisplayName,
					"region":            chosen.Region,
				})
			}
			if p.IsQuiet() {
				return p.ID(chosen.ID)
			}
			if alreadyUsing {
				_, _ = fmt.Fprintf(p.Out, "Already using organization %s (%s).\n", chosen.DisplayName, chosen.ID)
				return nil
			}
			_, _ = fmt.Fprintf(p.Out, "Active organization set to %s (%s).\n", chosen.DisplayName, chosen.ID)
			return nil
		},
	}
}
