package cli

import (
	"github.com/felinics/kibotos-sdk/cli/internal/output"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func (a *App) newRegistryCmd() *cobra.Command {
	root := &cobra.Command{Use: "registry", Short: "Access the managed OCI registry"}
	var body kibotos.CreateRegistryCredentialRequest
	cmd := &cobra.Command{
		Use: "credential", Aliases: []string{"credentials", "cred"}, Short: "Issue a short-lived registry push credential",
		Example: "  kibo registry credential\n  kibo registry credential -z global-1 --lifetime-seconds 600 --no-input --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateNonEmptyFlag(cmd, "zone", body.Zone); err != nil {
				return err
			}
			if _, err := optionalIntFlag(cmd, "lifetime-seconds", body.LifetimeSeconds, 60, 3600); err != nil {
				return err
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
			return p.Details([]output.KV{
				{Key: "Zone", Value: cred.Zone}, {Key: "Registry", Value: cred.Registry},
				{Key: "Repository Prefix", Value: cred.RepositoryPrefix}, {Key: "Username", Value: cred.Username},
				{Key: "Password", Value: cred.Password}, {Key: "Expires At", Value: output.FormatTime(cred.ExpiresAt)},
			})
		},
	}
	cmd.Flags().StringVarP(&body.Zone, "zone", "z", "", "Registry zone ID")
	cmd.Flags().IntVar(&body.LifetimeSeconds, "lifetime-seconds", 0, "Credential lifetime in seconds (60–3600, server default 3600)")
	root.AddCommand(cmd)
	return root
}
