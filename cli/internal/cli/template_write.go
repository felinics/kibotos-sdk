package cli

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

var imageDigest = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

func validateImageDigest(value string) error {
	if !imageDigest.MatchString(value) {
		return usageErrorWithHint("Pass --digest sha256: followed by 64 lowercase hexadecimal digits.", "invalid OCI manifest digest")
	}
	return nil
}

// The API can deduplicate retries of the same template mutation across CLI invocations.
func addTemplateWriteFlags(cmd *cobra.Command) {
	cmd.Flags().String("idempotency-key", "", "Reuse this key when retrying the same mutation")
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		key, _ := cmd.Flags().GetString("idempotency-key")
		return validateNonEmptyFlag(cmd, "idempotency-key", key)
	}
}

func templateWriteOptions(cmd *cobra.Command) []kibotos.RequestOption {
	key, _ := cmd.Flags().GetString("idempotency-key")
	if key == "" {
		return nil
	}
	return []kibotos.RequestOption{kibotos.WithIdempotencyKey(key)}
}

func (a *App) requiredInput(cmd *cobra.Command, flag, value, label string, check func(string) error) (string, error) {
	if value == "" && !cmd.Flags().Changed(flag) {
		if a.isInteractive() {
			return a.prompter().Input(label, "", check)
		}
		return "", missingFlagError("--"+flag, "Pass --"+flag+" to supply the "+strings.ToLower(label)+".")
	}
	if err := check(value); err != nil {
		return "", usageErrorWithHint("Pass a valid --"+flag+" value.", "--%s: %v", flag, err)
	}
	return value, nil
}

func (a *App) templateWriteTarget(cmd *cobra.Command, args []string, labels ...string) (*kibotos.Client, []string, error) {
	for i, arg := range args {
		if strings.TrimSpace(arg) == "" {
			return nil, nil, usageErrorWithHint("Pass a nonempty "+labels[i]+".", "%s cannot be empty", labels[i])
		}
	}
	if len(args) < len(labels) && !a.isInteractive() {
		return nil, nil, usageErrorWithHint("Use "+cmd.UseLine()+".", "%s is required", labels[len(args)])
	}
	client, _, err := a.requireClient()
	if err != nil {
		return nil, nil, err
	}
	if len(args) == 0 {
		page, err := collectAllTemplates(cmd.Context(), client, &kibotos.TemplateListParams{Owner: kibotos.TemplateOwnerOrganization})
		if err != nil {
			return nil, nil, err
		}
		if len(page.Data) == 0 {
			return nil, nil, fmt.Errorf("no organization templates available")
		}
		id, _, err := pickResource(a, "Select an organization template:", "Template", page.Data, func(t kibotos.Template) prompt.Option {
			return prompt.Option{Value: t.ID, Label: t.ID, Description: t.DisplayName}
		})
		if err != nil {
			return nil, nil, err
		}
		args = append(args, id)
	}
	for _, label := range labels[len(args):] {
		var value string
		if label == "Revision" && cmd.Name() == "delete" {
			tpl, err := client.Templates.Get(cmd.Context(), args[0])
			if err != nil {
				return nil, nil, err
			}
			value, err = a.pickTemplateRevision(cmd.Context(), client, tpl, nil, "Select a revision of %s:")
			if err != nil {
				return nil, nil, err
			}
		} else if label == "Revision" {
			page, err := collectAllTemplateRevisions(cmd.Context(), client, args[0])
			if err != nil {
				return nil, nil, err
			}
			if len(page.Data) == 0 {
				return nil, nil, fmt.Errorf("template %s has no revisions", args[0])
			}
			value, _, err = pickResource(a, "Select a revision:", "Revision", page.Data, func(r kibotos.TemplateRevision) prompt.Option {
				return prompt.Option{Value: r.ID, Label: r.ID, Description: r.Status}
			})
			if err != nil {
				return nil, nil, err
			}
		} else {
			value, err = a.prompter().Input(label, "", validateNonEmpty)
			if err != nil {
				return nil, nil, err
			}
		}
		args = append(args, value)
	}
	return client, args, nil
}

func (a *App) newTemplateRegisterCmd(revision bool) *cobra.Command {
	var body kibotos.CreateTemplateRequest
	cmd := &cobra.Command{Use: "register", Aliases: []string{"create"}, Short: "Register an organization template and its first revision", Args: cobra.NoArgs,
		Example: "  kibo template register\n  kibo template register --display-name Base --description 'Build environment' --repository \"$REPOSITORY\" --digest \"$DIGEST\" --no-input --json"}
	f := cmd.Flags()
	if revision {
		cmd.Use = "register [template_id]"
		cmd.Short = "Register a revision of an organization template"
		cmd.Aliases = []string{"add", "create"}
		cmd.Args = cobra.MaximumNArgs(1)
		cmd.Example = "  kibo template revision register\n  kibo template revision register tpl_123 --repository \"$REPOSITORY\" --digest \"$DIGEST\" --no-input --json"
	} else {
		f.StringVarP(&body.Zone, "zone", "z", "", "Managed registry zone")
	}
	f.StringVar(&body.DisplayName, "display-name", "", "Template display name (required for new templates)")
	f.StringVar(&body.Description, "description", "", "Template description (required for new templates)")
	f.StringVar(&body.Repository, "repository", "", "Managed OCI repository")
	f.StringVar(&body.Digest, "digest", "", "Immutable sha256 manifest digest")
	f.StringVar(&body.User, "user", "", "Default process user")
	f.StringVar(&body.Shell, "shell", "", "Default shell")
	f.StringArrayVar(&body.Tags, "tag", nil, "Tag to assign to the revision (repeatable)")
	addTemplateWriteFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := validateNonEmptyFlag(cmd, "zone", body.Zone); err != nil {
			return err
		}
		for _, tag := range body.Tags {
			if strings.TrimSpace(tag) == "" {
				return usageErrorWithHint("Pass a nonempty --tag or omit it.", "empty template tag")
			}
		}
		nameCheck := func(s string) error {
			if utf8.RuneCountInString(s) > 63 {
				return fmt.Errorf("maximum length is 63 characters")
			}
			return validateNonEmpty(s)
		}
		descriptionCheck := func(s string) error {
			if utf8.RuneCountInString(s) > 1024 {
				return fmt.Errorf("maximum length is 1024 characters")
			}
			return validateNonEmpty(s)
		}
		var err error
		if revision {
			if utf8.RuneCountInString(body.DisplayName) > 63 || utf8.RuneCountInString(body.Description) > 1024 {
				return usageError("use at most 63 characters for --display-name and 1024 for --description")
			}
		} else {
			body.DisplayName, err = a.requiredInput(cmd, "display-name", body.DisplayName, "Display name", nameCheck)
			if err != nil {
				return err
			}
			body.Description, err = a.requiredInput(cmd, "description", body.Description, "Description", descriptionCheck)
			if err != nil {
				return err
			}
		}
		body.Repository, err = a.requiredInput(cmd, "repository", body.Repository, "Repository", validateNonEmpty)
		if err != nil {
			return err
		}
		body.Digest, err = a.requiredInput(cmd, "digest", body.Digest, "Image digest", validateImageDigest)
		if err != nil {
			return err
		}
		opts := templateWriteOptions(cmd)
		if revision {
			client, targets, err := a.templateWriteTarget(cmd, args, "Template ID")
			if err != nil {
				return err
			}
			r := kibotos.CreateTemplateRevisionRequest{Repository: body.Repository, Digest: body.Digest, Tags: body.Tags, User: body.User, Shell: body.Shell}
			if f.Changed("display-name") {
				r.DisplayName = &body.DisplayName
			}
			if f.Changed("description") {
				r.Description = &body.Description
			}
			result, err := client.Templates.CreateRevision(cmd.Context(), targets[0], r, opts...)
			if err != nil {
				return err
			}
			return a.renderCatalogResource(result.ID, result, []output.KV{{Key: "Template", Value: targets[0]}, {Key: "Revision", Value: result.ID}, {Key: "Status", Value: result.Status}})
		}
		client, _, err := a.requireClient()
		if err != nil {
			return err
		}
		result, err := client.Templates.Create(cmd.Context(), body, opts...)
		if err != nil {
			return err
		}
		return a.renderCatalogResource(result.ID, result, []output.KV{{Key: "Template", Value: result.ID}, {Key: "Revision", Value: result.Revision.ID}, {Key: "Tags", Value: output.FormatLabels(result.Tags)}})
	}
	return cmd
}

func (a *App) newTemplateDeleteCmd(kind string) *cobra.Command {
	var expected string
	labels := []string{"Template ID"}
	cmd := &cobra.Command{Use: "delete [template_id]", Short: "Delete an organization template " + kind}
	command := "kibo template"
	example := "tpl_123"
	switch kind {
	case "template":
		cmd.Short = "Delete an organization template"
	case "revision":
		cmd.Use += " [revision_id]"
		command += " revision"
		example += " r2"
		labels = append(labels, "Revision")
	case "tag":
		cmd.Use += " [tag]"
		command += " tag"
		example += " stable --expected-revision r2"
		labels = append(labels, "Tag")
		cmd.Flags().StringVar(&expected, "expected-revision", "", "Required current revision of the tag")
	}
	cmd.Example = "  " + command + " delete " + example + "\n  " + command + " delete " + example + " --yes --no-input --json"
	cmd.Args = cobra.MaximumNArgs(len(labels))
	addTemplateWriteFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if kind == "tag" && strings.TrimSpace(expected) == "" {
			return missingFlagError("--expected-revision", "Pass --expected-revision with the current tag revision from `kibo template get`.")
		}
		client, targets, err := a.templateWriteTarget(cmd, args, labels...)
		if err != nil {
			return err
		}
		ok, err := a.confirmDestructive(fmt.Sprintf("Delete %s %s?", kind, strings.Join(targets, "/")))
		if err != nil {
			return err
		}
		if !ok {
			return prompt.ErrCancelled
		}
		ctx, opts := cmd.Context(), templateWriteOptions(cmd)
		switch kind {
		case "template":
			err = client.Templates.Delete(ctx, targets[0], opts...)
		case "revision":
			err = client.Templates.DeleteRevision(ctx, targets[0], targets[1], opts...)
		case "tag":
			err = client.Templates.DeleteTag(ctx, targets[0], targets[1], expected, opts...)
		}
		if err != nil {
			return err
		}
		id := targets[len(targets)-1]
		p := a.printer()
		if p.IsJSON() {
			return p.JSON(map[string]any{"deleted": true, "id": id})
		}
		return p.ID(id)
	}
	return cmd
}

func (a *App) newTemplateTagSetCmd() *cobra.Command {
	var expected string
	var absent bool
	cmd := &cobra.Command{Use: "set [template_id] [tag] [revision]", Short: "Assign a tag with a revision precondition", Args: cobra.MaximumNArgs(3),
		Example: "  kibo template tag set --expect-absent\n  kibo template tag set tpl_123 stable r3 --expected-revision r2 --no-input --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateNonEmptyFlag(cmd, "expected-revision", expected); err != nil {
				return err
			}
			if (expected != "") == absent || cmd.Flags().Changed("expect-absent") && !absent {
				return usageErrorWithHint("Pass --expect-absent for a new tag or --expected-revision for an existing tag.", "exactly one tag precondition is required")
			}
			client, targets, err := a.templateWriteTarget(cmd, args, "Template ID", "Tag", "Revision")
			if err != nil {
				return err
			}
			body := kibotos.SetTemplateTagRequest{Revision: targets[2], ExpectedRevision: expected}
			if absent {
				body.ExpectAbsent = &absent
			}
			result, err := client.Templates.SetTag(cmd.Context(), targets[0], targets[1], body, templateWriteOptions(cmd)...)
			if err != nil {
				return err
			}
			return a.renderCatalogResource(result.Revision, result, []output.KV{{Key: "Tag", Value: result.Tag}, {Key: "Revision", Value: result.Revision}})
		},
	}
	cmd.Flags().StringVar(&expected, "expected-revision", "", "Require the tag to point to this revision")
	cmd.Flags().BoolVar(&absent, "expect-absent", false, "Require the tag to be absent")
	addTemplateWriteFlags(cmd)
	return cmd
}
