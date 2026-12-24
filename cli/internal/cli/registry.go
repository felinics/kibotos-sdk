package cli

import (
	"errors"
	"strings"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func validateRepository(name string) error {
	if strings.ContainsAny(name, ":@ ") {
		return errors.New("pass the name without registry, tag or digest")
	}
	return validateNonEmpty(name)
}

func (a *App) newRegistryCmd() *cobra.Command {
	root := &cobra.Command{Use: "registry", Short: "Access the managed OCI registry"}
	var body kibotos.CreateRegistryCredentialRequest
	var lifetime string
	cmd := &cobra.Command{
		Use: "credential [repository]", Aliases: []string{"credentials", "cred"}, Short: "Issue a short-lived credential to push one image repository",
		Long:    "Issue a short-lived credential to push one image repository. The repository is a name of your choice,\nwithout prefix, tag or digest, for example images/runner. Images have to be in the right format already;\n`kibo template build` and `kibo pack build` take any image and need no credential.",
		Example: "  kibo registry credential images/runner\n  kibo registry credential images/runner -z global-1 --lifetime 10m --no-input --json",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				if err := validateRepository(args[0]); err != nil {
					return usageErrorWithHint("Pass a name such as images/runner.", "repository: %v", err)
				}
				body.Repository = args[0]
			} else if !a.isInteractive() {
				return usageErrorWithHint("Pass the repository to push to, for example `kibo registry credential images/runner`.", "repository is required")
			}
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
			if body.Repository == "" {
				var err error
				if body.Repository, err = a.prompter().Input("Repository", "", validateRepository); err != nil {
					return err
				}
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
				{Key: "Repository Prefix", Value: cred.RepositoryPrefix}, {Key: "Repository", Value: cred.Repository}, {Key: "Username", Value: cred.Username},
				{Key: "Password", Value: cred.Password}, {Key: "Expires At", Value: output.FormatTime(cred.ExpiresAt)},
			})
			if err == nil {
				path := strings.Trim(cred.RepositoryPrefix, "/") + "/" + cred.Repository
				p.Hintf("Push to %s/%s, then run `kibo template register --image %s@sha256:…`.", cred.Registry, path, path)
			}
			return err
		},
	}
	cmd.Flags().StringVarP(&body.Zone, "zone", "z", "", "Registry zone ID")
	cmd.Flags().StringVar(&lifetime, "lifetime", "", "Credential lifetime, 1m to 1h (for example 15m; server default 1h)")
	root.AddCommand(cmd)
	return root
}
