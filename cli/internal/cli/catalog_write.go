package cli

import (
	"context"
	"fmt"
	"maps"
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

// templateTagPattern is the server's rule for template and Pack tag names.
var templateTagPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

func validateTemplateTag(s string) error {
	if !templateTagPattern.MatchString(s) {
		return fmt.Errorf("tag must be 1 to 63 lowercase letters, digits, '.', '_' or '-', starting with a letter or digit")
	}
	return nil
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

// catalogItem is a template or a Pack in the commands that change either.
type catalogItem struct {
	ID              string
	DisplayName     string
	DefaultRevision string
	Tags            map[string]string
	Zones           []string

	template *kibotos.Template
	pack     *kibotos.Pack
}

func templateItem(t *kibotos.Template) *catalogItem {
	item := &catalogItem{ID: t.ID, DisplayName: t.DisplayName, DefaultRevision: deref(t.DefaultRevision), Tags: t.Tags, Zones: t.Zones, template: t}
	if zone := deref(t.Zone); len(item.Zones) == 0 && zone != "" {
		item.Zones = []string{zone}
	}
	return item
}

func packItem(p *kibotos.Pack) *catalogItem {
	return &catalogItem{ID: p.ID, DisplayName: p.DisplayName, DefaultRevision: p.DefaultRevision, Tags: p.Tags, Zones: p.Zones, pack: p}
}

// catalogKind is what differs between templates and Packs in the commands that
// change either.
type catalogKind struct {
	build     kibotos.BuildKind
	command   string // the command group
	noun      string // in a sentence
	title     string // in a label
	exampleID string

	// list returns those that belong to the organization.
	exampleImage   string // for the help of build
	list           func(context.Context, *kibotos.Client) ([]*catalogItem, []string, error)
	get            func(context.Context, *kibotos.Client, string) (*catalogItem, error)
	delete         func(ctx context.Context, c *kibotos.Client, id string, opts ...kibotos.RequestOption) error
	deleteRevision func(ctx context.Context, c *kibotos.Client, id, revision string, opts ...kibotos.RequestOption) error
	deleteTag      func(ctx context.Context, c *kibotos.Client, id, tag, expected string, opts ...kibotos.RequestOption) error
}

var templateKind = &catalogKind{
	build: kibotos.BuildKindTemplate, command: "template", noun: "template", title: "Template", exampleID: "tpl_123", exampleImage: "docker.io/library/python:3.12",
	list: func(ctx context.Context, c *kibotos.Client) ([]*catalogItem, []string, error) {
		page, err := collectPages(c.Templates.Pages(ctx, kibotos.ListTemplatesRequest{Owner: kibotos.CatalogOwnerOrganization}))
		if err != nil {
			return nil, nil, err
		}
		items := make([]*catalogItem, len(page.Data))
		for i := range page.Data {
			items[i] = templateItem(&page.Data[i])
		}
		return items, page.UnavailableZones, nil
	},
	get: func(ctx context.Context, c *kibotos.Client, id string) (*catalogItem, error) {
		t, err := c.Templates.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		return templateItem(t), nil
	},
	delete: func(ctx context.Context, c *kibotos.Client, id string, opts ...kibotos.RequestOption) error {
		return c.Templates.Delete(ctx, id, opts...)
	},
	deleteRevision: func(ctx context.Context, c *kibotos.Client, id, revision string, opts ...kibotos.RequestOption) error {
		return c.Templates.DeleteRevision(ctx, id, revision, opts...)
	},
	deleteTag: func(ctx context.Context, c *kibotos.Client, id, tag, expected string, opts ...kibotos.RequestOption) error {
		return c.Templates.DeleteTag(ctx, id, tag, expected, opts...)
	},
}

var packKind = &catalogKind{
	build: kibotos.BuildKindPack, command: "pack", noun: "Pack", title: "Pack", exampleID: "pack_123", exampleImage: "ghcr.io/acme/tools:2",
	list: func(ctx context.Context, c *kibotos.Client) ([]*catalogItem, []string, error) {
		page, err := collectPages(c.Packs.Pages(ctx, kibotos.ListPacksRequest{}))
		if err != nil {
			return nil, nil, err
		}
		var items []*catalogItem
		for i := range page.Data {
			if page.Data[i].Owner == kibotos.CatalogOwnerOrganization {
				items = append(items, packItem(&page.Data[i]))
			}
		}
		return items, page.UnavailableZones, nil
	},
	get: func(ctx context.Context, c *kibotos.Client, id string) (*catalogItem, error) {
		p, err := c.Packs.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		return packItem(p), nil
	},
	delete: func(ctx context.Context, c *kibotos.Client, id string, opts ...kibotos.RequestOption) error {
		return c.Packs.Delete(ctx, id, opts...)
	},
	deleteRevision: func(ctx context.Context, c *kibotos.Client, id, revision string, opts ...kibotos.RequestOption) error {
		return c.Packs.DeleteRevision(ctx, id, revision, opts...)
	},
	deleteTag: func(ctx context.Context, c *kibotos.Client, id, tag, expected string, opts ...kibotos.RequestOption) error {
		return c.Packs.DeleteTag(ctx, id, tag, expected, opts...)
	},
}

// catalogOptionDescription summarizes a template or Pack in pickers.
func catalogOptionDescription(item *catalogItem) string {
	var parts []string
	if item.DefaultRevision != "" {
		parts = append(parts, "default "+item.DefaultRevision)
	}
	if len(item.Tags) > 0 {
		parts = append(parts, "tags: "+strings.Join(slices.Sorted(maps.Keys(item.Tags)), ", "))
	}
	if len(item.Zones) > 0 {
		parts = append(parts, strings.Join(item.Zones, ", "))
	}
	if len(parts) == 0 {
		return item.DisplayName
	}
	return strings.Join(parts, " · ")
}

// catalogTarget is what a command that changes a template or Pack works on.
// mode is "", "revision-delete", "tag-set" or "tag-delete". item is what was
// read for a picker, so that it need not be read again.
type catalogTarget struct {
	kind *catalogKind
	mode string
	item *catalogItem
}

// read returns the item with this ID, from a picker if there was one.
func (t *catalogTarget) read(ctx context.Context, client *kibotos.Client, id string) (*catalogItem, error) {
	if t.item == nil || t.item.ID != id {
		item, err := t.kind.get(ctx, client, id)
		if err != nil {
			return nil, err
		}
		t.item = item
	}
	return t.item, nil
}

// resolve checks the arguments and asks for those that are missing. labels
// names them: the ID and what follows it.
func (t *catalogTarget) resolve(a *App, cmd *cobra.Command, args []string, labels ...string) (*kibotos.Client, []string, error) {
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
	args = slices.Clone(args)
	if len(args) == 0 {
		items, unavailable, err := t.kind.list(cmd.Context(), client)
		if err != nil {
			return nil, nil, err
		}
		a.warnUnavailableZones(t.kind.noun+"s", unavailable)
		if len(items) == 0 {
			return nil, nil, fmt.Errorf("no organization %ss available", t.kind.noun)
		}
		id, _, err := pickResource(a, "Select an organization "+t.kind.noun+":", t.kind.title, items, func(item *catalogItem) prompt.Option {
			return prompt.Option{Value: item.ID, Label: item.ID, Description: catalogOptionDescription(item)}
		})
		if err != nil {
			return nil, nil, err
		}
		args = append(args, id)
	}
	for _, label := range labels[len(args):] {
		value, err := t.ask(a, cmd.Context(), client, args, label)
		if err != nil {
			return nil, nil, err
		}
		args = append(args, value)
	}
	return client, args, nil
}

// ask asks for the revision or tag that follows args.
func (t *catalogTarget) ask(a *App, ctx context.Context, client *kibotos.Client, args []string, label string) (string, error) {
	if label == "Tag" && t.mode == "tag-set" {
		return a.prompter().Input("Tag", "", validateTemplateTag)
	}
	item, err := t.read(ctx, client, args[0])
	if err != nil {
		return "", err
	}
	if label == "Tag" {
		return a.pickTag(t.kind, item)
	}
	return t.pickRevision(a, ctx, client, item, args)
}

func (a *App) pickTag(kind *catalogKind, item *catalogItem) (string, error) {
	if len(item.Tags) == 0 {
		return "", &CLIError{ExitCode: ExitError, Code: "no_" + kind.command + "_tags", Message: fmt.Sprintf("%s %s has no tags", kind.noun, item.ID)}
	}
	id, _, err := pickResource(a, "Select a tag of "+item.ID+":", "Tag", slices.Sorted(maps.Keys(item.Tags)), func(tag string) prompt.Option {
		return prompt.Option{Value: tag, Label: tag, Description: "→ " + item.Tags[tag]}
	})
	return id, err
}

// pickRevision asks for a revision with the filter and preselection of the
// command. There is no list of the revisions of a Pack, so one that no tag
// points to has to be typed.
func (t *catalogTarget) pickRevision(a *App, ctx context.Context, client *kibotos.Client, item *catalogItem, args []string) (string, error) {
	const title = "Select a revision of %s:"
	if item.pack != nil {
		if t.mode == "revision-delete" {
			return a.prompter().Input("Revision", "", validateNonEmpty)
		}
		return a.pickPackRevision(item.ID, item.pack)
	}
	if t.mode == "tag-set" {
		return a.pickTemplateRevisionWith(ctx, client, item.template, func(r kibotos.TemplateRevision) bool {
			return r.Status == kibotos.TemplateRevisionStatusReady && r.SelectionState == "selectable"
		}, title, revisionPickOpts{preselect: item.Tags[args[1]]})
	}
	tagged := map[string]bool{}
	for _, revision := range item.Tags {
		tagged[revision] = true
	}
	none := &CLIError{ExitCode: ExitError, Code: "no_deletable_revisions", Message: fmt.Sprintf("every revision of %s is referenced by a tag", item.ID),
		Hint: "Move or delete tags first with `kibo template tag delete`."}
	return a.pickTemplateRevisionWith(ctx, client, item.template, func(r kibotos.TemplateRevision) bool {
		return !tagged[r.ID] && r.Status != kibotos.TemplateRevisionStatusDeleting
	}, title, revisionPickOpts{avoidDefault: true, none: none})
}

func checkDisplayName(s string) error {
	if utf8.RuneCountInString(s) > 63 {
		return fmt.Errorf("maximum length is 63 characters")
	}
	return checkOneLine(s)
}

func checkDescription(s string) error {
	if utf8.RuneCountInString(s) > 1024 {
		return fmt.Errorf("maximum length is 1024 characters")
	}
	return checkOneLine(s)
}

func checkOneLine(s string) error {
	if strings.ContainsAny(s, "\r\n") {
		return fmt.Errorf("must be a single line")
	}
	return validateNonEmpty(s)
}

func validateTagFlags(tags []string) error {
	for _, tag := range tags {
		if err := validateTemplateTag(tag); err != nil {
			return usageErrorWithHint("Pass a valid --tag or omit it.", "--tag: %v", err)
		}
	}
	return nil
}

func (a *App) newRegisterCmd(kind *catalogKind, revision bool) *cobra.Command {
	var body kibotos.CreateTemplateRequest // has every field of the other requests
	var image string
	noun, article := kind.noun, "an organization "+kind.noun
	group := "kibo " + kind.command
	cmd := &cobra.Command{Use: "register", Aliases: []string{"create"}, Short: "Register " + article + " and its first revision", Args: cobra.NoArgs,
		Long: "Register " + article + " from an image that is in the managed registry and already in the right format.\nUse `" + group + " build` to build one from a Containerfile or from any other image.",
		Example: "  " + group + " register\n  " + group + " register --image \"$REPOSITORY@$DIGEST\" --no-input --json\n  " +
			group + " register --display-name Base --description 'Build environment' --repository \"$REPOSITORY\" --digest \"$DIGEST\" --no-input --json"}
	f := cmd.Flags()
	if revision {
		cmd.Use = "register [" + kind.command + "_id]"
		cmd.Short = "Register a revision of " + article
		cmd.Long = "Register a revision of " + article + " from an image that is in the managed registry and already in the right format.\nUse `" + group + " revision build` to build one from a Containerfile or from any other image."
		cmd.Aliases = []string{"add", "create"}
		cmd.Args = cobra.MaximumNArgs(1)
		cmd.Example = "  " + group + " revision register\n  " + group + " revision register " + kind.exampleID + " --image \"$REPOSITORY@$DIGEST\" --no-input --json\n  " +
			group + " revision register " + kind.exampleID + " --repository \"$REPOSITORY\" --digest \"$DIGEST\" --no-input --json"
	} else {
		f.StringVarP(&body.Zone, "zone", "z", "", "Managed registry zone")
	}
	f.StringVar(&body.DisplayName, "display-name", "", kind.title+" display name (default: repository name)")
	f.StringVar(&body.Description, "description", "", kind.title+" description (default: display name)")
	if revision {
		f.Lookup("display-name").Usage = "New display name of the " + noun
		f.Lookup("description").Usage = "New description of the " + noun
	}
	f.StringVar(&image, "image", "", "Image as <repository>@sha256:<digest> (registry host and tag are ignored)")
	f.StringVar(&body.Repository, "repository", "", "Managed OCI repository")
	f.StringVar(&body.Digest, "digest", "", "Immutable sha256 manifest digest")
	if kind == templateKind {
		f.StringVar(&body.User, "user", "", "Default process user")
		f.StringVar(&body.Shell, "shell", "", "Default shell")
	}
	f.StringArrayVar(&body.Tags, "tag", nil, "Tag to assign to the revision (repeatable)")
	addTemplateWriteFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := validateNonEmptyFlag(cmd, "zone", body.Zone); err != nil {
			return err
		}
		if err := validateTagFlags(body.Tags); err != nil {
			return err
		}
		if revision {
			for name, value := range map[string]string{"display-name": body.DisplayName, "description": body.Description} {
				if err := validateNonEmptyFlag(cmd, name, value); err != nil {
					return err
				}
			}
		}
		if revision && (utf8.RuneCountInString(body.DisplayName) > 63 || utf8.RuneCountInString(body.Description) > 1024) {
			return usageError("use at most 63 characters for --display-name and 1024 for --description")
		}
		if err := a.validateImageFlags(cmd, image, &body); err != nil {
			return err
		}
		if err := a.checkOrgFlag(); err != nil {
			return err
		}
		opts := templateWriteOptions(cmd)
		if revision {
			client, targets, err := (&catalogTarget{kind: kind}).resolve(a, cmd, args, kind.title+" ID")
			if err != nil {
				return err
			}
			if err := a.promptImage(&body); err != nil {
				return err
			}
			return a.registerRevision(cmd.Context(), client, kind, targets[0], body, opts)
		}
		if a.isInteractive() {
			if err := a.promptImage(&body); err != nil {
				return err
			}
		}
		if err := a.askNames(cmd, &body.DisplayName, &body.Description, path.Base(body.Repository)); err != nil {
			return err
		}
		client, _, err := a.requireClient()
		if err != nil {
			return err
		}
		if kind == packKind {
			result, err := client.Packs.Create(cmd.Context(), kibotos.CreatePackRequest{
				Zone: body.Zone, DisplayName: body.DisplayName, Description: body.Description,
				Repository: body.Repository, Digest: body.Digest, Tags: body.Tags,
			}, opts...)
			if err != nil {
				return err
			}
			return a.renderCatalogResource(result.PackID, result, []output.KV{{Key: "Pack", Value: result.PackID}, {Key: "Revision", Value: result.ID}, {Key: "Version", Value: result.Version}})
		}
		result, err := client.Templates.Create(cmd.Context(), body, opts...)
		if err != nil {
			return err
		}
		return a.renderCatalogResource(result.ID, viewTemplateWithRevision(*result), []output.KV{{Key: "Template", Value: result.ID}, {Key: "Revision", Value: result.Revision.ID}, {Key: "Tags", Value: output.FormatLabels(result.Tags)}})
	}
	return cmd
}

// askNames completes the display name and the description of something new.
func (a *App) askNames(cmd *cobra.Command, displayName, description *string, def string) (err error) {
	if *displayName, err = a.defaultedInput(cmd, "display-name", *displayName, "Display name", def, checkDisplayName); err != nil {
		return err
	}
	*description, err = a.defaultedInput(cmd, "description", *description, "Description", *displayName, checkDescription)
	return err
}

func (a *App) registerRevision(ctx context.Context, client *kibotos.Client, kind *catalogKind, id string, body kibotos.CreateTemplateRequest, opts []kibotos.RequestOption) error {
	if kind == packKind {
		result, err := client.Packs.CreateRevision(ctx, id, kibotos.CreatePackRevisionRequest{
			DisplayName: body.DisplayName, Description: body.Description,
			Repository: body.Repository, Digest: body.Digest, Tags: body.Tags,
		}, opts...)
		if err != nil {
			return err
		}
		return a.renderCatalogResource(result.ID, result, []output.KV{{Key: "Pack", Value: id}, {Key: "Revision", Value: result.ID}, {Key: "Version", Value: result.Version}})
	}
	result, err := client.Templates.CreateRevision(ctx, id, kibotos.CreateTemplateRevisionRequest{
		DisplayName: body.DisplayName, Description: body.Description,
		Repository: body.Repository, Digest: body.Digest, Tags: body.Tags, User: body.User, Shell: body.Shell,
	}, opts...)
	if err != nil {
		return err
	}
	return a.renderCatalogResource(result.ID, result, []output.KV{{Key: "Template", Value: id}, {Key: "Revision", Value: result.ID}, {Key: "Status", Value: string(result.Status)}})
}

// newCatalogDeleteCmd deletes the item itself, or its "revision" or "tag".
func (a *App) newCatalogDeleteCmd(kind *catalogKind, part string) *cobra.Command {
	var expected string
	labels := []string{kind.title + " ID"}
	cmd := &cobra.Command{Use: "delete [" + kind.command + "_id]", Short: "Delete an organization " + kind.noun}
	command := "kibo " + kind.command
	example := kind.exampleID
	switch part {
	case "revision":
		cmd.Use += " [revision_id]"
		cmd.Short += " revision"
		command += " revision"
		example += " r2"
		labels = append(labels, "Revision")
	case "tag":
		cmd.Use += " [tag]"
		cmd.Short += " tag"
		command += " tag"
		example += " stable --expected-revision r2"
		labels = append(labels, "Tag")
		cmd.Flags().StringVar(&expected, "expected-revision", "", "Current revision of the tag (required without a terminal)")
	}
	cmd.Example = "  " + command + " delete " + example + "\n  " + command + " delete " + example + " --yes --no-input --json"
	cmd.Args = cobra.MaximumNArgs(len(labels))
	addTemplateWriteFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if part == "tag" && strings.TrimSpace(expected) == "" && (!a.isInteractive() || cmd.Flags().Changed("expected-revision")) {
			return missingFlagError("--expected-revision", "Pass --expected-revision with the current tag revision from `kibo "+kind.command+" get`.")
		}
		if part == "tag" && len(args) > 1 {
			if err := validateTemplateTag(args[1]); err != nil {
				return usageErrorWithHint("Pass a valid tag.", "tag: %v", err)
			}
		}
		target := &catalogTarget{kind: kind, mode: part + "-delete"}
		client, targets, err := target.resolve(a, cmd, args, labels...)
		if err != nil {
			return err
		}
		what := kind.noun
		if part != "" {
			what = part
		}
		message := fmt.Sprintf("Delete %s %s?", what, strings.Join(targets, "/"))
		if part == "tag" {
			if expected == "" {
				item, err := target.read(cmd.Context(), client, targets[0])
				if err != nil {
					return err
				}
				current, ok := item.Tags[targets[1]]
				if !ok {
					return &CLIError{ExitCode: ExitError, Code: "tag_not_found", Message: fmt.Sprintf("%s %s has no tag %s", kind.noun, targets[0], targets[1])}
				}
				expected = current
			}
			message = fmt.Sprintf("Delete tag %s (→ %s) from %s %s?", targets[1], expected, kind.noun, targets[0])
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
		switch part {
		case "":
			err = kind.delete(ctx, client, targets[0], opts...)
			deleted = fmt.Sprintf("Deleted %s %s.", kind.noun, targets[0])
		case "revision":
			err = kind.deleteRevision(ctx, client, targets[0], targets[1], opts...)
			deleted = fmt.Sprintf("Deleted revision %s of %s %s.", targets[1], kind.noun, targets[0])
		case "tag":
			err = kind.deleteTag(ctx, client, targets[0], targets[1], expected, opts...)
			deleted = fmt.Sprintf("Deleted tag %s from %s %s.", targets[1], kind.noun, targets[0])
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

func (a *App) newTagSetCmd(kind *catalogKind) *cobra.Command {
	var expected string
	var absent bool
	set := "  kibo " + kind.command + " tag set"
	cmd := &cobra.Command{Use: "set [" + kind.command + "_id] [tag] [revision]", Short: "Assign a tag with a revision precondition", Args: cobra.MaximumNArgs(3),
		Example: set + "\n" + set + " " + kind.exampleID + " stable r3 --expected-revision r2 --no-input --json\n" + set + " " + kind.exampleID + " canary r3 --expect-absent --no-input --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateNonEmptyFlag(cmd, "expected-revision", expected); err != nil {
				return err
			}
			explicit := expected != "" || absent
			if (expected != "" && absent) || cmd.Flags().Changed("expect-absent") && !absent || !explicit && !a.isInteractive() {
				return usageErrorWithHint("Pass --expect-absent for a new tag or --expected-revision for an existing tag.", "exactly one tag precondition is required")
			}
			if len(args) > 1 {
				if err := validateTemplateTag(args[1]); err != nil {
					return usageErrorWithHint("Pass a valid tag.", "tag: %v", err)
				}
			}
			target := &catalogTarget{kind: kind, mode: "tag-set"}
			client, targets, err := target.resolve(a, cmd, args, kind.title+" ID", "Tag", "Revision")
			if err != nil {
				return err
			}
			if !explicit {
				// Derive the precondition from the current tags.
				item, err := target.read(cmd.Context(), client, targets[0])
				if err != nil {
					return err
				}
				p := a.printer()
				if current, ok := item.Tags[targets[1]]; ok {
					if current == targets[2] {
						p.Statusf("Tag %s already points to %s.", targets[1], targets[2])
						return nil
					}
					expected = current
					p.Statusf("Tag %s currently points to %s; moving it to %s.", targets[1], current, targets[2])
				} else {
					absent = true
					p.Statusf("Tag %s is new.", targets[1])
				}
			}
			opts := templateWriteOptions(cmd)
			var result kibotos.TemplateTag
			if kind == packKind {
				body := kibotos.SetPackTagRequest{Revision: targets[2], ExpectedRevision: expected, ExpectAbsent: absent}
				tag, err := client.Packs.SetTag(cmd.Context(), targets[0], targets[1], body, opts...)
				if err != nil {
					return err
				}
				result = kibotos.TemplateTag(*tag)
			} else {
				body := kibotos.SetTemplateTagRequest{Revision: targets[2], ExpectedRevision: expected, ExpectAbsent: absent}
				tag, err := client.Templates.SetTag(cmd.Context(), targets[0], targets[1], body, opts...)
				if err != nil {
					return err
				}
				result = *tag
			}
			return a.renderCatalogResource(result.Revision, result, []output.KV{{Key: "Tag", Value: result.Tag}, {Key: "Revision", Value: result.Revision}})
		},
	}
	cmd.Flags().StringVar(&expected, "expected-revision", "", "Require the tag to point to this revision (default in a terminal: read from the "+kind.noun+")")
	cmd.Flags().BoolVar(&absent, "expect-absent", false, "Require the tag to be absent")
	addTemplateWriteFlags(cmd)
	return cmd
}
