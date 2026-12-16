package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/auth"
	"github.com/felinics/kibotos-sdk/cli/internal/config"
	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
)

type loginResult struct {
	Profile          string                     `json:"profile"`
	AuthMethod       string                     `json:"auth_method"`
	AuthType         string                     `json:"auth_type,omitempty"`
	APIURL           string                     `json:"api_url"`
	ConsoleURL       string                     `json:"console_url,omitempty"`
	OrganizationID   string                     `json:"organization_id,omitempty"`
	OrganizationName string                     `json:"organization_name,omitempty"`
	Organizations    []auth.OrganizationSummary `json:"organizations,omitempty"`
	UserID           string                     `json:"user_id,omitempty"`
	UserEmail        string                     `json:"user_email,omitempty"`
	SessionID        string                     `json:"session_id,omitempty"`
	KeyID            string                     `json:"key_id,omitempty"`
	TokenMasked      string                     `json:"token_masked,omitempty"`
	APIKeyMasked     string                     `json:"api_key_masked,omitempty"`
	Verified         bool                       `json:"verified"`
}

func (a *App) newLoginCmd() *cobra.Command {
	var (
		consoleURL string
		deviceName string
		noBrowser  bool
		skipVerify bool
	)

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate kibo with your Kibotos account",
		Long: "Authenticate the kibo CLI using the interactive browser Device Authorization Flow (user session),\n" +
			"or non-interactively by passing --api-key kb_... for CI and headless environments.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			p := a.printer()

			cfg, res, err := a.loadAndResolve(consoleURL)
			if err != nil {
				return err
			}

			profileName := res.ProfileName
			if err := config.ValidateProfileName(profileName); err != nil {
				return usageError("%v", err)
			}

			// Non-interactive API key login when --api-key is explicitly passed on the CLI.
			if cmd.Flags().Changed("api-key") {
				key := strings.TrimSpace(a.flagAPIKey)
				if key == "" {
					return usageError("--api-key cannot be empty")
				}
				if strings.TrimSpace(a.flagOrg) != "" {
					return usageErrorWithHint(
						"Remove --org; an API key is fixed to one organization.",
						"%s", "--org applies only to signed-in user sessions; API keys are fixed to one organization",
					)
				}
				normalizedAPIURL, err := kibotos.NormalizeBaseURL(res.APIURL)
				if err != nil {
					return usageError("%v", err)
				}

				verified := false
				if !skipVerify {
					clientOpts := []kibotos.ClientOption{
						kibotos.WithBaseURL(normalizedAPIURL),
						kibotos.WithUserAgent(a.userAgent()),
					}
					if a.httpClient != nil {
						clientOpts = append(clientOpts, kibotos.WithHTTPClient(a.httpClient))
					}
					client, err := kibotos.NewClient(key, clientOpts...)
					if err != nil {
						return usageError("%v", err)
					}
					if _, err := client.Zones.List(ctx, &kibotos.ZoneListParams{Limit: 1}); err != nil {
						return err
					}
					verified = true
				}

				if cfg.Profiles == nil {
					cfg.Profiles = make(map[string]*config.Profile)
				}
				cfg.Profiles[profileName] = &config.Profile{
					APIKey:     key,
					APIURL:     normalizedAPIURL,
					ConsoleURL: res.ConsoleURL,
				}
				cfg.CurrentProfile = profileName

				if err := a.store.Save(cfg); err != nil {
					return err
				}

				masked := config.MaskAPIKey(key)
				result := loginResult{
					Profile:      profileName,
					AuthMethod:   "api_key",
					AuthType:     "api_key",
					APIURL:       normalizedAPIURL,
					ConsoleURL:   res.ConsoleURL,
					TokenMasked:  masked,
					APIKeyMasked: masked,
					Verified:     verified,
				}
				if p.IsJSON() {
					return p.JSON(result)
				}
				if p.IsQuiet() {
					return p.ID(result.Profile)
				}
				return p.Details([]output.KV{
					{Key: "Status", Value: "Authenticated"},
					{Key: "Profile", Value: result.Profile},
					{Key: "Method", Value: result.AuthMethod},
					{Key: "API URL", Value: result.APIURL},
					{Key: "API Key", Value: result.APIKeyMasked},
					{Key: "Verified", Value: fmt.Sprintf("%t", result.Verified)},
				})
			}

			// Default interactive Device Authorization Flow (issues a user session token kbs_...).
			if cmd.Flags().Changed("device-name") {
				deviceName, err = validateResourceName(deviceName, true)
				if err != nil {
					return err
				}
			}
			if strings.TrimSpace(deviceName) == "" {
				if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
					deviceName = strings.TrimSpace(host)
				}
			}

			devClient, err := auth.NewDeviceClient(res.ConsoleURL, a.httpClient, a.userAgent())
			if err != nil {
				return usageError("%v", err)
			}
			if a.pollIntervalOverride > 0 {
				devClient.PollIntervalOverride = a.pollIntervalOverride
			}

			start, err := devClient.Start(ctx, deviceName)
			if err != nil {
				return err
			}

			// The verification lines are required to complete sign-in, so they are
			// written in every mode, including -q and --json.
			_, _ = fmt.Fprintf(a.stderr, "To sign in to Kibotos, open this URL in your browser:\n  %s\nVerification code: %s\n",
				p.LinkErr(start.VerificationURLComplete), start.UserCode)

			if !noBrowser && start.VerificationURLComplete != "" {
				if err := a.openBrowser(start.VerificationURLComplete); err != nil {
					p.Statusf("Could not open browser automatically (%v). Open the URL above manually.", err)
				}
			}

			stopSpin := p.StartSpinner("Waiting for authorization in browser...")
			tok, err := devClient.Poll(ctx, start)
			if err != nil {
				stopSpin("Browser authorization failed", false)
				return err
			}
			stopSpin("Authorized in browser", true)

			effectiveAPIURL := res.APIURL
			if !cmd.Flags().Changed("api-url") && strings.TrimSpace(tok.APIURL) != "" {
				effectiveAPIURL = strings.TrimSpace(tok.APIURL)
			}
			normalizedAPIURL, err := kibotos.NormalizeBaseURL(effectiveAPIURL)
			if err != nil {
				return usageError("%v", err)
			}

			cred, authType := tok.EffectiveCredential()
			selectedOrgID := tok.OrganizationID
			selectedOrgName := tok.OrganizationName

			if authType == "user_session" && len(tok.Organizations) > 0 {
				// A suspended server default is never saved: use the first eligible organization.
				for _, o := range tok.Organizations {
					if o.ID == selectedOrgID && strings.EqualFold(strings.TrimSpace(o.Status), "suspended") {
						if eligible := eligibleOrganizations(tok.Organizations); len(eligible) > 0 {
							selectedOrgID, selectedOrgName = eligible[0].ID, eligible[0].DisplayName
						}
						break
					}
				}
				preferredID := selectedOrgID
				if old := cfg.Profiles[profileName]; old != nil && old.OrganizationID != "" {
					for _, o := range eligibleOrganizations(tok.Organizations) {
						if o.ID == old.OrganizationID {
							preferredID = old.OrganizationID
							break
						}
					}
				}
				fallback := formatOrg(selectedOrgName, selectedOrgID)
				if ref := strings.TrimSpace(a.flagOrg); ref != "" {
					if org, ok := selectLoginOrganization(tok.Organizations, ref, preferredID); ok {
						selectedOrgID, selectedOrgName = org.ID, org.DisplayName
					} else if m, cands := matchOrganizations(eligibleOrganizations(tok.Organizations), ref); m == nil && len(cands) > 1 {
						p.Warnf("Organization name %q matches several organizations; using %s. Pass the organization ID, or switch with `kibo org use`.", ref, fallback)
					} else {
						p.Warnf("Organization %q is not available to this account; using %s. Switch with `kibo org use`.", ref, fallback)
					}
				} else if eligible := eligibleOrganizations(tok.Organizations); len(eligible) > 1 && a.isInteractive() {
					opts := make([]prompt.Option, 0, len(eligible))
					defaultIdx := 0
					for i, o := range eligible {
						if o.ID == preferredID {
							defaultIdx = i
						}
						opts = append(opts, orgOption(o, ""))
					}
					pick, pickErr := a.prompter().Select("Select default organization:", "Organization", opts, defaultIdx)
					if pickErr != nil {
						p.Warnf("Organization selection cancelled; using %s. Switch with `kibo org use`.", fallback)
					} else {
						for _, o := range eligible {
							if o.ID == pick.Value {
								selectedOrgID, selectedOrgName = o.ID, o.DisplayName
								break
							}
						}
					}
				} else if org, ok := selectLoginOrganization(tok.Organizations, "", preferredID); ok {
					selectedOrgID, selectedOrgName = org.ID, org.DisplayName
				}
			}

			if cfg.Profiles == nil {
				cfg.Profiles = make(map[string]*config.Profile)
			}
			prof := &config.Profile{
				APIURL:           normalizedAPIURL,
				ConsoleURL:       devClient.ConsoleURL,
				OrganizationID:   selectedOrgID,
				OrganizationName: selectedOrgName,
				UserID:           tok.UserID,
				UserName:         tok.UserName,
				UserEmail:        tok.UserEmail,
			}
			if authType == "user_session" {
				prof.AccessToken = cred
				prof.SessionID = tok.SessionID
			} else {
				prof.APIKey = cred
				prof.KeyID = tok.KeyID
			}
			cfg.Profiles[profileName] = prof
			cfg.CurrentProfile = profileName

			if err := a.store.Save(cfg); err != nil {
				return err
			}

			masked := config.MaskAPIKey(cred)
			result := loginResult{
				Profile:          profileName,
				AuthMethod:       "device_flow",
				AuthType:         authType,
				APIURL:           normalizedAPIURL,
				ConsoleURL:       devClient.ConsoleURL,
				OrganizationID:   selectedOrgID,
				OrganizationName: selectedOrgName,
				Organizations:    tok.Organizations,
				UserID:           tok.UserID,
				UserEmail:        tok.UserEmail,
				SessionID:        tok.SessionID,
				KeyID:            tok.KeyID,
				TokenMasked:      masked,
				APIKeyMasked:     masked,
				Verified:         true,
			}
			if p.IsJSON() {
				return p.JSON(result)
			}
			if p.IsQuiet() {
				return p.ID(result.Profile)
			}
			items := []output.KV{
				{Key: "Status", Value: "Authenticated"},
				{Key: "Profile", Value: result.Profile},
				{Key: "Auth Type", Value: result.AuthType},
				{Key: "User", Value: output.EmptyDash(result.UserEmail)},
				{Key: "Organization", Value: formatOrg(result.OrganizationName, result.OrganizationID)},
				{Key: "API URL", Value: result.APIURL},
			}
			if result.SessionID != "" {
				items = append(items, output.KV{Key: "Session ID", Value: result.SessionID})
				items = append(items, output.KV{Key: "Token", Value: result.TokenMasked})
			} else {
				items = append(items, output.KV{Key: "Key ID", Value: output.EmptyDash(result.KeyID)})
				items = append(items, output.KV{Key: "API Key", Value: result.APIKeyMasked})
			}
			if err := p.Details(items); err != nil {
				return err
			}
			if len(tok.Organizations) > 1 {
				p.Hintf("Switch organizations anytime with: kibo org use")
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&consoleURL, "console-url", "", "Kibotos Console URL for device authorization")
	f.StringVar(&deviceName, "device-name", "", "Device label shown during browser approval (defaults to hostname)")
	f.BoolVar(&noBrowser, "no-browser", false, "Do not attempt to open the verification URL in a browser")
	f.BoolVar(&skipVerify, "skip-verify", false, "Skip live API key verification when using --api-key")

	return cmd
}

type logoutResult struct {
	Profile            string `json:"profile"`
	Removed            bool   `json:"removed"`
	CredentialsRemoved bool   `json:"credentials_removed"`
	// SessionRevoked is null when no server-side revoke was attempted.
	SessionRevoked *bool  `json:"session_revoked"`
	RevokeError    string `json:"revoke_error,omitempty"`
}

func (a *App) newLogoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Sign out and remove saved credentials for a profile",
		Long: "Revoke the saved user session on the server and remove the saved credentials from a profile.\n" +
			"The profile itself, its URLs and its organization are kept, and the active profile does not change.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p := a.printer()
			cfg, res, err := a.loadAndResolve("")
			if err != nil {
				return err
			}

			profileName := res.ProfileName
			prof, existed := cfg.Profiles[profileName]
			if prof == nil {
				existed = false
			}
			hadSession := existed && strings.TrimSpace(prof.AccessToken) != ""
			hadAPIKey := existed && strings.TrimSpace(prof.APIKey) != ""
			credentialsRemoved := hadSession || hadAPIKey

			var sessionRevoked *bool
			revokeErr, revokeReason := "", ""
			if hadSession {
				ok := false
				devClient, cErr := auth.NewDeviceClient(res.ConsoleURL, a.httpClient, a.userAgent())
				if cErr == nil {
					cErr = devClient.LogoutSession(cmd.Context(), prof.AccessToken)
				}
				if cErr == nil {
					ok = true
				} else {
					revokeErr = cErr.Error()
					revokeReason = revokeErr
					// The device-authorization wording would read as a login problem.
					var devErr *auth.DeviceAuthError
					if errors.As(cErr, &devErr) && devErr.Message != "" {
						revokeReason = devErr.Message
					}
				}
				sessionRevoked = &ok
			}
			if existed {
				prof.AccessToken = ""
				prof.SessionID = ""
				prof.APIKey = ""
				prof.KeyID = ""
				prof.UserID = ""
				prof.UserName = ""
				prof.UserEmail = ""
				if err := a.store.Save(cfg); err != nil {
					return err
				}
			}

			if revokeErr != "" {
				p.Warnf("Kibotos could not revoke the session on the server: %s. Local credentials were removed; revoke the session in Account → Sessions if it is still listed.", revokeReason)
			}
			if hadAPIKey && !hadSession {
				p.Statusf("The API key itself remains valid; revoke it in the Kibotos Console if you no longer need it.")
			}
			if strings.HasPrefix(res.AuthSource, "env:") {
				p.Warnf("%s is still set, so kibo keeps authenticating with it.", strings.TrimPrefix(res.AuthSource, "env:"))
			}

			result := logoutResult{
				Profile:            profileName,
				Removed:            existed,
				CredentialsRemoved: credentialsRemoved,
				SessionRevoked:     sessionRevoked,
				RevokeError:        revokeErr,
			}
			if p.IsJSON() {
				return p.JSON(result)
			}
			if credentialsRemoved {
				_, _ = fmt.Fprintf(p.Out, "Logged out of profile %q.\n", profileName)
			} else {
				_, _ = fmt.Fprintf(p.Out, "Profile %q has no saved credentials.\n", profileName)
			}
			return nil
		},
	}
}

type whoamiResult struct {
	Authenticated      bool   `json:"authenticated"`
	Profile            string `json:"profile"`
	ProfileSource      string `json:"profile_source,omitempty"`
	profileSourceVar   string
	orgSourceVar       string
	AuthType           string         `json:"auth_type,omitempty"`
	AuthSource         string         `json:"auth_source"`
	APIURL             string         `json:"api_url"`
	ConsoleURL         string         `json:"console_url,omitempty"`
	OrganizationID     string         `json:"organization_id,omitempty"`
	OrganizationName   string         `json:"organization_name,omitempty"`
	OrganizationSource string         `json:"organization_source,omitempty"`
	UserID             string         `json:"user_id,omitempty"`
	UserEmail          string         `json:"user_email,omitempty"`
	SessionID          string         `json:"session_id,omitempty"`
	KeyID              string         `json:"key_id,omitempty"`
	TokenMasked        string         `json:"token_masked,omitempty"`
	APIKeyMasked       string         `json:"api_key_masked,omitempty"`
	Offline            bool           `json:"offline"`
	Zones              []kibotos.Zone `json:"zones,omitempty"`
}

func (a *App) newWhoamiCmd() *cobra.Command {
	var offline bool

	cmd := &cobra.Command{
		Use:   "whoami",
		Short: "Show active Kibotos authentication, profile, and API connectivity",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			p := a.printer()

			cfg, res, err := a.loadAndResolve("")
			if err != nil {
				return err
			}
			if err := a.checkOrgOverride(cfg, &res); err != nil {
				return err
			}
			cred := res.Credential()
			if cred == "" {
				return unauthenticatedError(
					"not authenticated: no Kibotos session or API key configured",
					"Run `kibo login` to sign in interactively, or set KIBOTOS_API_KEY.",
				)
			}

			normalizedAPIURL, err := kibotos.NormalizeBaseURL(res.APIURL)
			if err != nil {
				return usageError("%v", err)
			}

			masked := config.MaskAPIKey(cred)
			result := whoamiResult{
				Authenticated:      true,
				Profile:            res.ProfileName,
				ProfileSource:      res.ProfileSource,
				profileSourceVar:   res.ProfileSourceVar,
				orgSourceVar:       res.OrgSourceVar,
				AuthType:           res.AuthType,
				AuthSource:         res.AuthSource,
				APIURL:             normalizedAPIURL,
				ConsoleURL:         res.ConsoleURL,
				OrganizationID:     res.OrganizationID,
				OrganizationName:   res.OrganizationName,
				OrganizationSource: res.OrgSource,
				UserID:             res.UserID,
				UserEmail:          res.UserEmail,
				SessionID:          res.SessionID,
				KeyID:              res.KeyID,
				TokenMasked:        masked,
				APIKeyMasked:       masked,
				Offline:            offline,
			}

			if !offline {
				client, err := a.newClientFromResolved(res)
				if err != nil {
					return err
				}
				var zones []kibotos.Zone
				for z, err := range client.Zones.Iter(ctx, nil) {
					if err != nil {
						return err
					}
					zones = append(zones, z)
				}
				result.Zones = zones
			}

			if p.IsJSON() {
				return p.JSON(result)
			}

			if p.IsQuiet() {
				return p.ID(result.Profile)
			}

			profileValue := result.Profile
			if result.ProfileSource == "env" {
				profileValue += " (from " + orDefaultRef(result.profileSourceVar, "KIBO_PROFILE") + ")"
			}
			orgValue := formatOrg(result.OrganizationName, result.OrganizationID)
			if result.OrganizationSource == "env" {
				orgValue += " (from " + orDefaultRef(result.orgSourceVar, "KIBO_ORG") + ")"
			}
			items := []output.KV{
				{Key: "Profile", Value: profileValue},
				{Key: "Auth Type", Value: output.EmptyDash(result.AuthType)},
				{Key: "Auth Source", Value: result.AuthSource},
				{Key: "Organization", Value: orgValue},
				{Key: "User", Value: output.EmptyDash(result.UserEmail)},
			}
			if result.SessionID != "" {
				items = append(items, output.KV{Key: "Session ID", Value: result.SessionID})
				items = append(items, output.KV{Key: "Token", Value: result.TokenMasked})
			} else {
				items = append(items, output.KV{Key: "Key ID", Value: output.EmptyDash(result.KeyID)})
				items = append(items, output.KV{Key: "API Key", Value: result.APIKeyMasked})
			}
			items = append(items, output.KV{Key: "API URL", Value: result.APIURL})
			if offline {
				items = append(items, output.KV{Key: "Live Check", Value: "skipped (--offline)"})
			} else {
				defaultZone := "-"
				for _, z := range result.Zones {
					if z.Default {
						defaultZone = z.ID
						break
					}
				}
				items = append(items, output.KV{
					Key:   "Zones",
					Value: fmt.Sprintf("%d accessible (default: %s)", len(result.Zones), defaultZone),
				})
			}
			return p.Details(items)
		},
	}

	cmd.Flags().BoolVar(&offline, "offline", false, "Skip live API connectivity check")
	return cmd
}

type profileEntry struct {
	Name             string `json:"name"`
	Active           bool   `json:"active"`
	AuthType         string `json:"auth_type,omitempty"`
	OrganizationID   string `json:"organization_id,omitempty"`
	OrganizationName string `json:"organization_name,omitempty"`
	UserEmail        string `json:"user_email,omitempty"`
	APIURL           string `json:"api_url,omitempty"`
	SessionID        string `json:"session_id,omitempty"`
	KeyID            string `json:"key_id,omitempty"`
	TokenMasked      string `json:"token_masked,omitempty"`
	APIKeyMasked     string `json:"api_key_masked,omitempty"`
}

type profileListResult struct {
	CurrentProfile         string         `json:"current_profile"`
	EffectiveProfile       string         `json:"effective_profile"`
	EffectiveProfileSource string         `json:"effective_profile_source"`
	Profiles               []profileEntry `json:"profiles"`
}

func (a *App) newProfileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "profile",
		Aliases: []string{"profiles"},
		Short:   "Manage named kibo authentication profiles",
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List saved authentication profiles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p := a.printer()
			cfg, res, err := a.loadAndResolve("")
			if err != nil {
				return err
			}
			active := res.ProfileName
			names := cfg.SortedProfileNames()
			entries := make([]profileEntry, 0, len(names))
			for _, name := range names {
				prof := cfg.Profiles[name]
				cred := prof.APIKey
				authType := "api_key"
				if strings.TrimSpace(prof.AccessToken) != "" {
					cred = prof.AccessToken
					authType = "user_session"
				}
				masked := config.MaskAPIKey(cred)
				entries = append(entries, profileEntry{
					Name:             name,
					Active:           name == active,
					AuthType:         authType,
					OrganizationID:   prof.OrganizationID,
					OrganizationName: prof.OrganizationName,
					UserEmail:        prof.UserEmail,
					APIURL:           prof.APIURL,
					SessionID:        prof.SessionID,
					KeyID:            prof.KeyID,
					TokenMasked:      masked,
					APIKeyMasked:     masked,
				})
			}

			if p.IsJSON() {
				return p.JSON(profileListResult{
					CurrentProfile:         cfg.CurrentProfile,
					EffectiveProfile:       res.ProfileName,
					EffectiveProfileSource: res.ProfileSource,
					Profiles:               entries,
				})
			}
			if p.IsQuiet() {
				return p.IDs(names)
			}
			if len(entries) == 0 {
				_, _ = fmt.Fprintln(p.Out, "No profiles configured. Run `kibo login` to sign in.")
				return nil
			}
			rows := make([][]string, 0, len(entries))
			for _, e := range entries {
				marker := ""
				if e.Active {
					marker = "*"
				}
				rows = append(rows, []string{
					marker,
					e.Name,
					e.AuthType,
					formatOrg(e.OrganizationName, e.OrganizationID),
					output.EmptyDash(e.UserEmail),
					output.EmptyDash(e.APIURL),
					output.EmptyDash(e.TokenMasked),
				})
			}
			return p.Table([]string{"ACTIVE", "NAME", "AUTH", "ORGANIZATION", "USER", "API URL", "CREDENTIAL"}, rows)
		},
	}

	useCmd := &cobra.Command{
		Use:   "use [name]",
		Short: "Switch the active profile",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p := a.printer()
			cfg, err := a.store.Load()
			if err != nil {
				return err
			}
			ref := ""
			if len(args) > 0 {
				ref = args[0]
			}
			name, err := a.resolveProfileName(cfg, ref, "Select active profile:", true)
			if err != nil {
				return err
			}
			if err := config.ValidateProfileName(name); err != nil {
				return usageError("%v", err)
			}
			if _, ok := cfg.Profiles[name]; !ok {
				return &CLIError{
					ExitCode: ExitError,
					Code:     "profile_not_found",
					Message:  fmt.Sprintf("profile %q does not exist", name),
					Hint:     "Run `kibo profile list` to see available profiles, or `kibo login --profile " + name + "` to create it.",
				}
			}
			alreadyUsing := len(cfg.Profiles) == 1 && cfg.ActiveProfileName() == name
			if !alreadyUsing {
				cfg.CurrentProfile = name
				if err := a.store.Save(cfg); err != nil {
					return err
				}
			}
			for _, key := range []string{"KIBO_PROFILE", "KIBOTOS_PROFILE"} {
				if v := strings.TrimSpace(a.envLookup(key)); v != "" {
					if v != name {
						p.Warnf("%s=%s overrides the active profile in this shell.", key, v)
					}
					break
				}
			}
			if p.IsJSON() {
				return p.JSON(map[string]any{
					"current_profile": name,
				})
			}
			if p.IsQuiet() {
				return p.ID(name)
			}
			if alreadyUsing {
				_, _ = fmt.Fprintf(p.Out, "Already using profile %q.\n", name)
				return nil
			}
			_, _ = fmt.Fprintf(p.Out, "Active profile set to %q.\n", name)
			return nil
		},
	}

	deleteCmd := &cobra.Command{
		Use:   "delete [name]",
		Short: "Delete a saved profile",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p := a.printer()
			cfg, err := a.store.Load()
			if err != nil {
				return err
			}
			ref := ""
			if len(args) > 0 {
				ref = args[0]
			}
			name, err := a.resolveProfileName(cfg, ref, "Select a profile to delete:", false)
			if err != nil {
				return err
			}
			if err := config.ValidateProfileName(name); err != nil {
				return usageError("%v", err)
			}
			if _, ok := cfg.Profiles[name]; !ok {
				return &CLIError{
					ExitCode: ExitError,
					Code:     "profile_not_found",
					Message:  fmt.Sprintf("profile %q does not exist", name),
				}
			}
			ok, err := a.confirmDestructive(fmt.Sprintf("Delete profile %q?", name))
			if err != nil {
				return err
			}
			if !ok {
				return prompt.ErrCancelled
			}
			wasActive := cfg.ActiveProfileName() == name
			delete(cfg.Profiles, name)
			if wasActive {
				names := cfg.SortedProfileNames()
				if len(names) > 0 {
					cfg.CurrentProfile = names[0]
				} else {
					cfg.CurrentProfile = ""
				}
			}
			if err := a.store.Save(cfg); err != nil {
				return err
			}
			// Announced in every mode: the active profile changed as a side effect.
			if wasActive {
				if cfg.CurrentProfile != "" {
					_, _ = fmt.Fprintf(a.stderr, "Active profile is now %q.\n", cfg.CurrentProfile)
				} else {
					_, _ = fmt.Fprintln(a.stderr, "No profiles remain. Run `kibo login` to sign in.")
				}
			}
			if p.IsJSON() {
				return p.JSON(map[string]any{
					"deleted":         name,
					"current_profile": cfg.CurrentProfile,
				})
			}
			if p.IsQuiet() {
				return p.ID(name)
			}
			_, _ = fmt.Fprintf(p.Out, "Deleted profile %q.\n", name)
			return nil
		},
	}

	cmd.AddCommand(listCmd, useCmd, deleteCmd)
	return cmd
}

func formatOrg(name, id string) string {
	switch {
	case name != "" && id != "":
		return fmt.Sprintf("%s (%s)", name, id)
	case name != "":
		return name
	case id != "":
		return id
	default:
		return "-"
	}
}
