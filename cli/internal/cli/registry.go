package cli

import (
	"errors"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func (a *App) newRegistryCmd() *cobra.Command {
	root := &cobra.Command{Use: "registry", Short: "Access the managed OCI registry"}
	var body kibotos.CreateRegistryCredentialRequest
	var lifetime string
	cmd := &cobra.Command{
		Use: "credential", Aliases: []string{"credentials", "cred"}, Short: "Issue a short-lived registry push credential",
		Example: "  kibo registry credential\n  kibo registry credential -z global-1 --lifetime 10m --no-input --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateNonEmptyFlag(cmd, "zone", body.Zone); err != nil {
				return err
			}
			if cmd.Flags().Changed("lifetime") {
				secs, err := parseDurationSeconds(lifetime, "lifetime")
				if err == nil && (secs < 60 || secs > 3600) {
					err = usageError("--lifetime must be between 1m and 1h (got %q)", lifetime)
				}
				if err != nil {
					var ce *CLIError
					if errors.As(err, &ce) && ce.Hint == "" {
						ce.Hint = "Pass --lifetime between 1m and 1h, for example --lifetime 15m."
					}
					return err
				}
				body.LifetimeSeconds = secs
			}
			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			cred, err := client.Registry.CreateCredential(cmd.Context(), body)
			if err != nil {
				return err
			}
			p := a.printer()
			if p.IsJSON() {
				return p.JSON(cred)
			}
			if p.IsQuiet() {
				return p.ID(cred.Password)
			}
			p.Statusf("Login with: docker login %s --username %s --password-stdin", cred.Registry, cred.Username)
			err = p.Details([]output.KV{
				{Key: "Zone", Value: cred.Zone}, {Key: "Registry", Value: cred.Registry},
				{Key: "Repository Prefix", Value: cred.RepositoryPrefix}, {Key: "Username", Value: cred.Username},
				{Key: "Password", Value: cred.Password}, {Key: "Expires At", Value: output.FormatTime(cred.ExpiresAt)},
			})
			if err == nil {
				p.Hintf("Push to %s/%s<name>, then run `kibo template register --image %s<name>@sha256:…`.", cred.Registry, cred.RepositoryPrefix, cred.RepositoryPrefix)
			}
			return err
		},
	}
	cmd.Flags().StringVarP(&body.Zone, "zone", "z", "", "Registry zone ID")
	cmd.Flags().StringVar(&lifetime, "lifetime", "", "Credential lifetime, 1m to 1h (for example 15m; server default 1h)")
	root.AddCommand(cmd)
	return root
}
