package cli

import (
	"fmt"
	"path"
	"regexp"
	"slices"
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

// parseImageReference splits "[registry/]repository[:tag]@sha256:<digest>" into
// the repository (registry host and tag removed) and the digest. A first path
// segment is a registry host when it contains "." or ":" or is "localhost", and
// only when the repository has more than one segment.
func parseImageReference(raw string) (repository, digest string, err error) {
	fail := func() (string, string, error) {
		return "", "", usageErrorWithHint("Use <repository>@sha256:<64 lowercase hex digits>, for example org/base@sha256:….", "invalid image reference %q", raw)
	}
	s := strings.TrimSpace(raw)
	at := strings.LastIndex(s, "@")
	if at < 0 || !imageDigest.MatchString(s[at+1:]) {
		return fail()
	}
	digest = s[at+1:]
	segs := strings.Split(s[:at], "/")
	if len(segs) > 1 && (strings.ContainsAny(segs[0], ".:") || segs[0] == "localhost") {
		segs = segs[1:]
	}
	last := len(segs) - 1
	if i := strings.LastIndex(segs[last], ":"); i >= 0 {
		segs[last] = segs[last][:i]
	}
	if slices.Contains(segs, "") || strings.ContainsAny(strings.Join(segs, ""), " \t") {
		return fail()
	}
	return strings.Join(segs, "/"), digest, nil
}

func validateTemplateTag(s string) error {
	if strings.TrimSpace(s) == "" {
		return fmt.Errorf("tag cannot be empty")
	}
	if strings.ContainsAny(s, " \t\r\n/") {
		return fmt.Errorf("tag cannot contain spaces or slashes")
	}
	return nil
}

// validateImageFlags checks --image, --repository and --digest before auth. In
// a terminal, missing parts are left for promptImage; otherwise they are errors.
func (a *App) validateImageFlags(cmd *cobra.Command, image string, body *kibotos.CreateTemplateRequest) error {
	f := cmd.Flags()
	if f.Changed("image") {
		if f.Changed("repository") || f.Changed("digest") {
			return usageErrorWithHint("Pass --image alone, or --repository with --digest.", "--image cannot be combined with --repository or --digest")
		}
		repo, digest, err := parseImageReference(image)
		if err != nil {
			return err
		}
		body.Repository, body.Digest = repo, digest
		return nil
	}
	if f.Changed("repository") {
		if err := validateNonEmpty(body.Repository); err != nil {
			return usageErrorWithHint("Pass a valid --repository value.", "--repository: %v", err)
		}
	}
	if f.Changed("digest") {
		if err := validateImageDigest(body.Digest); err != nil {
			return err
		}
	}
	switch {
	case a.isInteractive() || (body.Repository != "" && body.Digest != ""):
		return nil
	case body.Repository == "" && body.Digest == "":
		return missingFlagError("--image", "Pass --image <repository>@sha256:<digest>, or both --repository and --digest.")
	case body.Repository == "":
		return missingFlagError("--repository", "Pass --repository with the managed OCI repository, or use --image <repository>@sha256:<digest>.")
	default:
		return missingFlagError("--digest", "Pass --digest sha256: followed by 64 lowercase hexadecimal digits, or use --image <repository>@sha256:<digest>.")
	}
}

// promptImage asks for whatever validateImageFlags left unset.
func (a *App) promptImage(body *kibotos.CreateTemplateRequest) error {
	var err error
	switch {
	case body.Repository != "" && body.Digest != "":
	case body.Repository == "" && body.Digest == "":
		var image string
		image, err = a.prompter().Input("Image (repository@sha256:digest)", "", func(s string) error {
			_, _, e := parseImageReference(s)
			return e
		})
		if err == nil {
			body.Repository, body.Digest, err = parseImageReference(image)
		}
	case body.Repository == "":
		body.Repository, err = a.prompter().Input("Repository", "", validateNonEmpty)
	default:
		body.Digest, err = a.prompter().Input("Digest (sha256:…)", "", validateImageDigest)
	}
	return err
}

// defaultedInput returns an explicit flag value after checking it. When the flag
// is absent it asks in a terminal and otherwise uses def, so scripts need no flag.
func (a *App) defaultedInput(cmd *cobra.Command, flag, value, label, def string, check func(string) error) (string, error) {
	if value == "" && !cmd.Flags().Changed(flag) {
		if a.isInteractive() {
			return a.prompter().Input(label, def, check)
		}
		value = def
	}
	if err := check(value); err != nil {
		return "", usageErrorWithHint("Pass a valid --"+flag+" value.", "--%s: %v", flag, err)
	}
	return value, nil
}

// templateOptionDescription summarizes a template in pickers.
func templateOptionDescription(t kibotos.Template) string {
	var parts []string
	if t.DefaultRevision != "" {
		parts = append(parts, "default "+t.DefaultRevision)
	}
	if len(t.Tags) > 0 {
		tags := make([]string, 0, len(t.Tags))
		for tag := range t.Tags {
			tags = append(tags, tag)
		}
		slices.Sort(tags)
		parts = append(parts, "tags: "+strings.Join(tags, ", "))
	}
	if len(t.Zones) > 0 {
		parts = append(parts, strings.Join(t.Zones, ", "))
	} else if t.Zone != nil && *t.Zone != "" {
		parts = append(parts, *t.Zone)
	}
	if len(parts) == 0 {
		return t.DisplayName
	}
	return strings.Join(parts, " · ")
}

// templateTargetOpts tunes templateWriteTargetWith. mode is "", "revision-delete",
// "tag-set" or "tag-delete". tpl receives the template read for a picker so the
// caller can reuse it.
type templateTargetOpts struct {
	avoidDefault bool
	mode         string
	tpl          *kibotos.Template
}

func (a *App) templateWriteTarget(cmd *cobra.Command, args []string, labels ...string) (*kibotos.Client, []string, error) {
	return a.templateWriteTargetFor(cmd, args, false, labels...)
}

// templateWriteTargetFor is templateWriteTarget with control over the revision
// picker: avoidDefault keeps the template's default revision from being
// preselected, for destructive commands.
func (a *App) templateWriteTargetFor(cmd *cobra.Command, args []string, avoidDefault bool, labels ...string) (*kibotos.Client, []string, error) {
	return a.templateWriteTargetWith(cmd, args, &templateTargetOpts{avoidDefault: avoidDefault}, labels...)
}

func (a *App) templateWriteTargetWith(cmd *cobra.Command, args []string, o *templateTargetOpts, labels ...string) (*kibotos.Client, []string, error) {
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
			return prompt.Option{Value: t.ID, Label: t.ID, Description: templateOptionDescription(t)}
		})
		if err != nil {
			return nil, nil, err
		}
		args = append(args, id)
	}
	getTemplate := func() (*kibotos.Template, error) {
		if o.tpl == nil || o.tpl.ID != args[0] {
			tpl, err := client.Templates.Get(cmd.Context(), args[0])
			if err != nil {
				return nil, err
			}
			o.tpl = tpl
		}
		return o.tpl, nil
	}
	for _, label := range labels[len(args):] {
		var value string
		switch {
		case label == "Revision":
			tpl, err := getTemplate()
			if err != nil {
				return nil, nil, err
			}
			value, err = a.pickWriteRevision(cmd, client, tpl, args, o)
			if err != nil {
				return nil, nil, err
			}
		case label == "Tag" && o.mode == "tag-delete":
			tpl, err := getTemplate()
			if err != nil {
				return nil, nil, err
			}
			value, err = pickTemplateTag(a, tpl)
			if err != nil {
				return nil, nil, err
			}
		case label == "Tag" && o.mode == "tag-set":
			value, err = a.prompter().Input("Tag", "", validateTemplateTag)
			if err != nil {
				return nil, nil, err
			}
		default:
			value, err = a.prompter().Input(label, "", validateNonEmpty)
			if err != nil {
				return nil, nil, err
			}
		}
		args = append(args, value)
	}
	return client, args, nil
}

func pickTemplateTag(a *App, tpl *kibotos.Template) (string, error) {
	if len(tpl.Tags) == 0 {
		return "", &CLIError{ExitCode: ExitError, Code: "no_template_tags", Message: fmt.Sprintf("template %s has no tags", tpl.ID)}
	}
	tags := make([]string, 0, len(tpl.Tags))
	for tag := range tpl.Tags {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	id, _, err := pickResource(a, "Select a tag of "+tpl.ID+":", "Tag", tags, func(tag string) prompt.Option {
		return prompt.Option{Value: tag, Label: tag, Description: "→ " + tpl.Tags[tag]}
	})
	return id, err
}

// pickWriteRevision asks for a revision with the filter and preselection of the
// command in o.mode.
func (a *App) pickWriteRevision(cmd *cobra.Command, client *kibotos.Client, tpl *kibotos.Template, args []string, o *templateTargetOpts) (string, error) {
	const title = "Select a revision of %s:"
	switch o.mode {
	case "revision-delete":
		tagged := map[string]bool{}
		for _, rev := range tpl.Tags {
			tagged[rev] = true
		}
		none := &CLIError{ExitCode: ExitError, Code: "no_deletable_revisions", Message: fmt.Sprintf("every revision of %s is referenced by a tag", tpl.ID),
			Hint: "Move or delete tags first with `kibo template tag delete`."}
		return a.pickTemplateRevisionWith(cmd.Context(), client, tpl, func(r kibotos.TemplateRevision) bool {
			return !tagged[r.ID] && r.Status != kibotos.TemplateRevisionStatusDeleting
		}, title, revisionPickOpts{avoidDefault: true, none: none})
	case "tag-set":
		return a.pickTemplateRevisionWith(cmd.Context(), client, tpl, func(r kibotos.TemplateRevision) bool {
			return r.Status == kibotos.TemplateRevisionStatusReady && r.SelectionState == "selectable"
		}, title, revisionPickOpts{preselect: tpl.Tags[args[1]]})
	}
	return a.pickTemplateRevisionFor(cmd.Context(), client, tpl, nil, title, o.avoidDefault)
}

func (a *App) newTemplateRegisterCmd(revision bool) *cobra.Command {
	var body kibotos.CreateTemplateRequest
	var image string
	cmd := &cobra.Command{Use: "register", Aliases: []string{"create"}, Short: "Register an organization template and its first revision", Args: cobra.NoArgs,
		Example: "  kibo template register\n  kibo template register --image \"$REPOSITORY@$DIGEST\" --no-input --json\n  kibo template register --display-name Base --description 'Build environment' --repository \"$REPOSITORY\" --digest \"$DIGEST\" --no-input --json"}
	f := cmd.Flags()
	if revision {
		cmd.Use = "register [template_id]"
		cmd.Short = "Register a revision of an organization template"
		cmd.Aliases = []string{"add", "create"}
		cmd.Args = cobra.MaximumNArgs(1)
		cmd.Example = "  kibo template revision register\n  kibo template revision register tpl_123 --image \"$REPOSITORY@$DIGEST\" --no-input --json\n  kibo template revision register tpl_123 --repository \"$REPOSITORY\" --digest \"$DIGEST\" --no-input --json"
	} else {
		f.StringVarP(&body.Zone, "zone", "z", "", "Managed registry zone")
	}
	f.StringVar(&body.DisplayName, "display-name", "", "Template display name (default: repository name)")
	f.StringVar(&body.Description, "description", "", "Template description (default: display name)")
	f.StringVar(&image, "image", "", "Image as <repository>@sha256:<digest> (registry host and tag are ignored)")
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
		if revision && (utf8.RuneCountInString(body.DisplayName) > 63 || utf8.RuneCountInString(body.Description) > 1024) {
			return usageError("use at most 63 characters for --display-name and 1024 for --description")
		}
		if err := a.validateImageFlags(cmd, image, &body); err != nil {
			return err
		}
		opts := templateWriteOptions(cmd)
		if revision {
			client, targets, err := a.templateWriteTarget(cmd, args, "Template ID")
			if err != nil {
				return err
			}
			if err := a.promptImage(&body); err != nil {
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
		if a.isInteractive() {
			if err := a.promptImage(&body); err != nil {
				return err
			}
		}
		var err error
		body.DisplayName, err = a.defaultedInput(cmd, "display-name", body.DisplayName, "Display name", path.Base(body.Repository), nameCheck)
		if err != nil {
			return err
		}
		body.Description, err = a.defaultedInput(cmd, "description", body.Description, "Description", body.DisplayName, descriptionCheck)
		if err != nil {
			return err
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
		cmd.Flags().StringVar(&expected, "expected-revision", "", "Current revision of the tag (required without a terminal)")
	}
	cmd.Example = "  " + command + " delete " + example + "\n  " + command + " delete " + example + " --yes --no-input --json"
	cmd.Args = cobra.MaximumNArgs(len(labels))
	addTemplateWriteFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if kind == "tag" && strings.TrimSpace(expected) == "" && (!a.isInteractive() || cmd.Flags().Changed("expected-revision")) {
			return missingFlagError("--expected-revision", "Pass --expected-revision with the current tag revision from `kibo template get`.")
		}
		o := &templateTargetOpts{avoidDefault: kind == "revision"}
		switch kind {
		case "revision":
			o.mode = "revision-delete"
		case "tag":
			o.mode = "tag-delete"
		}
		client, targets, err := a.templateWriteTargetWith(cmd, args, o, labels...)
		if err != nil {
			return err
		}
		message := fmt.Sprintf("Delete %s %s?", kind, strings.Join(targets, "/"))
		if kind == "tag" {
			if expected == "" {
				tpl := o.tpl
				if tpl == nil || tpl.ID != targets[0] {
					if tpl, err = client.Templates.Get(cmd.Context(), targets[0]); err != nil {
						return err
					}
				}
				current, ok := tpl.Tags[targets[1]]
				if !ok {
					return &CLIError{ExitCode: ExitError, Code: "tag_not_found", Message: fmt.Sprintf("template %s has no tag %s", targets[0], targets[1])}
				}
				expected = current
			}
			message = fmt.Sprintf("Delete tag %s (→ %s) from template %s?", targets[1], expected, targets[0])
		}
		ok, err := a.confirmDestructive(message)
		if err != nil {
			return err
		}
		if !ok {
			return prompt.ErrCancelled
		}
		ctx, opts := cmd.Context(), templateWriteOptions(cmd)
		var deleted string
		switch kind {
		case "template":
			err = client.Templates.Delete(ctx, targets[0], opts...)
			deleted = "Deleted template " + targets[0] + "."
		case "revision":
			err = client.Templates.DeleteRevision(ctx, targets[0], targets[1], opts...)
			deleted = fmt.Sprintf("Deleted revision %s of template %s.", targets[1], targets[0])
		case "tag":
			err = client.Templates.DeleteTag(ctx, targets[0], targets[1], expected, opts...)
			deleted = fmt.Sprintf("Deleted tag %s from template %s.", targets[1], targets[0])
		}
		if err != nil {
			return err
		}
		id := targets[len(targets)-1]
		p := a.printer()
		if p.IsJSON() {
			return p.JSON(map[string]any{"deleted": true, "id": id})
		}
		if p.IsQuiet() {
			return p.ID(id)
		}
		_, err = fmt.Fprintln(p.Out, deleted)
		return err
	}
	return cmd
}

func (a *App) newTemplateTagSetCmd() *cobra.Command {
	var expected string
	var absent bool
	cmd := &cobra.Command{Use: "set [template_id] [tag] [revision]", Short: "Assign a tag with a revision precondition", Args: cobra.MaximumNArgs(3),
		Example: "  kibo template tag set\n  kibo template tag set tpl_123 stable r3 --expected-revision r2 --no-input --json\n  kibo template tag set tpl_123 canary r3 --expect-absent --no-input --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateNonEmptyFlag(cmd, "expected-revision", expected); err != nil {
				return err
			}
			explicit := expected != "" || absent
			if (expected != "" && absent) || cmd.Flags().Changed("expect-absent") && !absent || !explicit && !a.isInteractive() {
				return usageErrorWithHint("Pass --expect-absent for a new tag or --expected-revision for an existing tag.", "exactly one tag precondition is required")
			}
			if len(args) > 1 && strings.TrimSpace(args[1]) != "" {
				if err := validateTemplateTag(args[1]); err != nil {
					return usageErrorWithHint("Pass a valid tag.", "tag: %v", err)
				}
			}
			o := &templateTargetOpts{mode: "tag-set"}
			client, targets, err := a.templateWriteTargetWith(cmd, args, o, "Template ID", "Tag", "Revision")
			if err != nil {
				return err
			}
			if !explicit {
				// Derive the precondition from a fresh read of the template.
				tpl := o.tpl
				if tpl == nil || tpl.ID != targets[0] {
					if tpl, err = client.Templates.Get(cmd.Context(), targets[0]); err != nil {
						return err
					}
				}
				p := a.printer()
				if current, ok := tpl.Tags[targets[1]]; ok {
					expected = current
					p.Statusf("Tag %s currently points to %s; moving it to %s.", targets[1], current, targets[2])
				} else {
					absent = true
					p.Statusf("Tag %s is new.", targets[1])
				}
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
	cmd.Flags().StringVar(&expected, "expected-revision", "", "Require the tag to point to this revision (default in a terminal: read from the template)")
	cmd.Flags().BoolVar(&absent, "expect-absent", false, "Require the tag to be absent")
	addTemplateWriteFlags(cmd)
	return cmd
}
