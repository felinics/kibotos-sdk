package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
)

func (a *App) newTemplateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "template",
		Aliases: []string{"tpl", "templates"},
		Short:   "Manage Kibotos workspace templates and revisions",
	}

	revision := &cobra.Command{Use: "revision", Short: "Manage workspace template revisions"}
	revision.AddCommand(a.newTemplateRevisionGetCmd(), a.newTemplateRevisionListCmd(),
		a.newTemplateRegisterCmd(true), a.newTemplateDeleteCmd("revision"))
	tag := &cobra.Command{Use: "tag", Short: "Manage organization template tags"}
	tag.AddCommand(a.newTemplateTagSetCmd(), a.newTemplateDeleteCmd("tag"))
	cmd.AddCommand(
		a.newTemplateListCmd(),
		a.newTemplateGetCmd(),
		revision, tag, a.newTemplateRegisterCmd(false), a.newTemplateDeleteCmd("template"),
	)
	return cmd
}

func (a *App) newTemplateListCmd() *cobra.Command {
	var (
		owner     string
		zone      string
		limit     int
		pageToken string
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List available workspace templates",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			parsedOwner, err := parseTemplateOwner(owner)
			if err != nil {
				return err
			}
			if err := validateNonEmptyFlag(cmd, "zone", zone); err != nil {
				return err
			}
			if err := validatePageLimit(cmd, limit); err != nil {
				return err
			}

			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			p := a.printer()

			params := &kibotos.TemplateListParams{
				Owner:     parsedOwner,
				Zone:      strings.TrimSpace(zone),
				Limit:     limit,
				PageToken: pageToken,
			}

			var page *kibotos.MultiZonePage[kibotos.Template]
			if cmd.Flags().Changed("limit") || cmd.Flags().Changed("page-token") {
				page, err = client.Templates.List(ctx, params)
				if err != nil {
					return err
				}
			} else {
				page, err = collectAllTemplates(ctx, client, params)
				if err != nil {
					return err
				}
			}

			if p.IsJSON() {
				return p.JSON(page)
			}
			if len(page.UnavailableZones) > 0 {
				p.Warnf("unavailable zones: %s", strings.Join(page.UnavailableZones, ", "))
			}
			if p.IsQuiet() {
				ids := make([]string, 0, len(page.Data))
				for _, t := range page.Data {
					ids = append(ids, t.ID)
				}
				return p.IDs(ids)
			}
			if len(page.Data) == 0 {
				_, _ = fmt.Fprintln(p.Out, "No templates found.")
				return nil
			}
			rows := make([][]string, 0, len(page.Data))
			for _, t := range page.Data {
				rows = append(rows, []string{
					t.ID,
					string(t.Owner),
					output.EmptyDash(t.DisplayName),
					output.EmptyDash(t.DefaultRevision),
					output.EmptyDash(strings.Join(t.Zones, ",")), output.FormatLabels(t.Tags),
				})
			}
			return p.Table([]string{"ID", "OWNER", "NAME", "DEFAULT REVISION", "ZONES", "TAGS"}, rows)
		},
	}

	f := cmd.Flags()
	f.StringVar(&owner, "owner", "", "Filter by template owner (platform or organization)")
	f.StringVarP(&zone, "zone", "z", "", "Filter by zone ID")
	f.IntVar(&limit, "limit", 0, "Maximum number of results per page (1-100)")
	f.StringVar(&pageToken, "page-token", "", "Opaque pagination token from a previous response")
	return cmd
}

func (a *App) newTemplateGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get [id]",
		Short: "Get details of a workspace template",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, tplID, err := a.templateReadTarget(cmd, args)
			if err != nil {
				return err
			}
			ctx := cmd.Context()

			tpl, err := client.Templates.Get(ctx, tplID)
			if err != nil {
				return err
			}
			p := a.printer()
			if p.IsJSON() {
				return p.JSON(tpl)
			}
			if p.IsQuiet() {
				return p.ID(tpl.ID)
			}
			latest := "-"
			if tpl.LatestRevision != nil {
				latest = fmt.Sprintf("%s (%s)", tpl.LatestRevision.ID, tpl.LatestRevision.Status)
			}
			items := []output.KV{
				{Key: "ID", Value: tpl.ID},
				{Key: "Owner", Value: string(tpl.Owner)},
				{Key: "Display Name", Value: output.EmptyDash(tpl.DisplayName)},
				{Key: "Description", Value: output.EmptyDash(tpl.Description)},
				{Key: "Default Revision", Value: output.EmptyDash(tpl.DefaultRevision)},
				{Key: "Latest Revision", Value: latest},
				{Key: "Zones", Value: output.EmptyDash(strings.Join(tpl.Zones, ", "))},
				{Key: "Created At", Value: output.FormatTimePtr(tpl.CreatedAt)},
				{Key: "Updated At", Value: output.FormatTimePtr(tpl.UpdatedAt)},
				{Key: "Tags", Value: output.FormatLabels(tpl.Tags)},
			}
			if tpl.Zone != nil {
				items = append(items, output.KV{Key: "Zone", Value: *tpl.Zone})
			}
			return p.Details(items)
		},
	}
}

func (a *App) newTemplateRevisionListCmd() *cobra.Command {
	var (
		limit     int
		pageToken string
	)

	cmd := &cobra.Command{
		Use:   "list [template]",
		Short: "List revisions for a workspace template",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validatePageLimit(cmd, limit); err != nil {
				return err
			}

			if strings.TrimSpace(firstArg(args)) == "" && !a.isInteractive() {
				return usageErrorWithHint("Pass a template ID, for example `kibo template revision list tpl_123`.", "template ID is required")
			}
			client, tplID, err := a.templateReadTarget(cmd, args)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			p := a.printer()

			var page *kibotos.Page[kibotos.TemplateRevision]
			if cmd.Flags().Changed("limit") || cmd.Flags().Changed("page-token") {
				page, err = client.Templates.ListRevisions(ctx, tplID, &kibotos.TemplateRevisionListParams{
					Limit:     limit,
					PageToken: pageToken,
				})
				if err != nil {
					return err
				}
			} else {
				page, err = collectAllTemplateRevisions(ctx, client, tplID)
				if err != nil {
					return err
				}
			}

			if p.IsJSON() {
				return p.JSON(page)
			}
			if p.IsQuiet() {
				ids := make([]string, 0, len(page.Data))
				for _, rev := range page.Data {
					ids = append(ids, rev.ID)
				}
				return p.IDs(ids)
			}
			if len(page.Data) == 0 {
				_, _ = fmt.Fprintln(p.Out, "No template revisions found.")
				return nil
			}
			rows := make([][]string, 0, len(page.Data))
			for _, rev := range page.Data {
				sizeStr := "-"
				if rev.SizeMiB != nil {
					sizeStr = fmt.Sprintf("%d", *rev.SizeMiB)
				}
				rows = append(rows, []string{
					rev.ID,
					p.FormatStatus(rev.Status),
					sizeStr,
					output.EmptyDash(strings.Join(rev.Zones, ",")),
					output.FormatTimePtr(rev.ReadyAt), rev.SelectionState, optionalText(rev.SelectionReason), rev.DeliveryState, optionalText(rev.DeliveryReason),
				})
			}
			return p.Table([]string{"REVISION", "STATUS", "SIZE (MiB)", "ZONES", "READY AT", "SELECTION STATE", "SELECTION REASON", "DELIVERY STATE", "DELIVERY REASON"}, rows)
		},
	}

	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum number of results per page (1-100)")
	cmd.Flags().StringVar(&pageToken, "page-token", "", "Opaque pagination token from a previous response")
	return cmd
}

func (a *App) newTemplateRevisionGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "get [template] [revision]",
		Short:   "Get details of a specific template revision",
		Args:    cobra.MaximumNArgs(2),
		Example: "  kibo template revision get\n  kibo template revision get tpl_123 r2 --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, tplID, revID, err := a.templateRevisionTarget(cmd, args)
			if err != nil {
				return err
			}
			rev, err := client.Templates.GetRevision(cmd.Context(), tplID, revID)
			if err != nil {
				return err
			}
			p := a.printer()
			if p.IsJSON() {
				return p.JSON(rev)
			}
			if p.IsQuiet() {
				return p.ID(rev.ID)
			}
			sizeStr := "-"
			if rev.SizeMiB != nil {
				sizeStr = fmt.Sprintf("%d MiB", *rev.SizeMiB)
			}
			items := []output.KV{
				{Key: "ID", Value: rev.ID},
				{Key: "Template ID", Value: rev.TemplateID},
				{Key: "Status", Value: p.FormatStatus(rev.Status)},
				{Key: "Size", Value: sizeStr},
				{Key: "Selection State", Value: rev.SelectionState}, {Key: "Selection Reason", Value: optionalText(rev.SelectionReason)},
				{Key: "Delivery State", Value: rev.DeliveryState}, {Key: "Delivery Reason", Value: optionalText(rev.DeliveryReason)},
				{Key: "Zones", Value: output.EmptyDash(strings.Join(rev.Zones, ", "))},
				{Key: "Created At", Value: output.FormatTimePtr(rev.CreatedAt)},
				{Key: "Ready At", Value: output.FormatTimePtr(rev.ReadyAt)},
			}
			if rev.Failure != nil {
				items = append(items, output.KV{
					Key:   "Failure",
					Value: fmt.Sprintf("%s: %s (retryable=%t)", rev.Failure.Code, rev.Failure.Message, rev.Failure.Retryable),
				})
			}
			return p.Details(items)
		},
	}
}

func collectAllTemplates(ctx context.Context, client *kibotos.Client, base *kibotos.TemplateListParams) (*kibotos.MultiZonePage[kibotos.Template], error) {
	var p kibotos.TemplateListParams
	if base != nil {
		p = *base
	}
	all := []kibotos.Template{}
	unavailSeen := make(map[string]struct{})
	unavail := []string{}
	for {
		page, err := client.Templates.List(ctx, &p)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		for _, z := range page.UnavailableZones {
			if _, ok := unavailSeen[z]; !ok {
				unavailSeen[z] = struct{}{}
				unavail = append(unavail, z)
			}
		}
		next := page.Token()
		if next == "" || next == p.PageToken {
			break
		}
		p.PageToken = next
	}
	return &kibotos.MultiZonePage[kibotos.Template]{
		Data:             all,
		UnavailableZones: unavail,
	}, nil
}

func collectAllTemplateRevisions(ctx context.Context, client *kibotos.Client, templateID string) (*kibotos.Page[kibotos.TemplateRevision], error) {
	var p kibotos.TemplateRevisionListParams
	all := []kibotos.TemplateRevision{}
	for {
		page, err := client.Templates.ListRevisions(ctx, templateID, &p)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		next := page.Token()
		if next == "" || next == p.PageToken {
			break
		}
		p.PageToken = next
	}
	return &kibotos.Page[kibotos.TemplateRevision]{Data: all}, nil
}

func optionalText(value *string) string {
	if value == nil {
		return "-"
	}
	return output.EmptyDash(*value)
}

func (a *App) templateReadTarget(cmd *cobra.Command, args []string) (*kibotos.Client, string, error) {
	id := strings.TrimSpace(firstArg(args))
	if id == "" && !a.isInteractive() {
		return nil, "", usageErrorWithHint("Pass a template ID from `kibo template list`.", "template ID is required")
	}
	client, _, err := a.requireClient()
	if err != nil || id != "" {
		return client, id, err
	}
	tpl, err := a.resolveTemplate(cmd.Context(), client, "")
	if err != nil {
		return nil, "", err
	}
	return client, tpl.ID, nil
}

// templateRevisionTarget resolves the template and revision for `template
// revision get`. Missing parts are picked in a terminal; non-interactive calls
// fail before authentication.
func (a *App) templateRevisionTarget(cmd *cobra.Command, args []string) (*kibotos.Client, string, string, error) {
	tplID, revID := strings.TrimSpace(firstArg(args)), ""
	if len(args) > 1 {
		revID = strings.TrimSpace(args[1])
	}
	if (tplID == "" || revID == "") && !a.isInteractive() {
		return nil, "", "", usageErrorWithHint("Pass a template ID and revision ID, for example `kibo template revision get tpl_123 r2`.", "template ID and revision ID are required")
	}
	client, _, err := a.requireClient()
	if err != nil {
		return nil, "", "", err
	}
	if revID != "" && tplID != "" {
		return client, tplID, revID, nil
	}
	ctx := cmd.Context()
	var tpl *kibotos.Template
	if tplID == "" {
		tpl, err = a.resolveTemplate(ctx, client, "")
	} else {
		tpl, err = client.Templates.Get(ctx, tplID)
	}
	if err != nil {
		return nil, "", "", err
	}
	if revID == "" {
		revID, err = a.pickTemplateRevision(ctx, client, tpl, nil, "Select a revision of %s:")
		if err != nil {
			return nil, "", "", err
		}
	}
	return client, tpl.ID, revID, nil
}

// pickTemplateRevision lists a template's revisions and asks which one to use.
// The template's default revision is preselected. eligible, when set, hides
// revisions from the picker; title is a format taking the template ID.
func (a *App) pickTemplateRevision(ctx context.Context, client *kibotos.Client, tpl *kibotos.Template, eligible func(kibotos.TemplateRevision) bool, title string) (string, error) {
	return a.pickTemplateRevisionFor(ctx, client, tpl, eligible, title, false)
}

// pickTemplateRevisionFor is pickTemplateRevision; avoidDefault preselects the
// first non-default revision (index 0 when all are default) so Enter never
// lands on the default, for destructive commands.
func (a *App) pickTemplateRevisionFor(ctx context.Context, client *kibotos.Client, tpl *kibotos.Template, eligible func(kibotos.TemplateRevision) bool, title string, avoidDefault bool) (string, error) {
	return a.pickTemplateRevisionWith(ctx, client, tpl, eligible, title, revisionPickOpts{avoidDefault: avoidDefault})
}

// revisionPickOpts tunes pickTemplateRevisionWith. preselect, when it names an
// eligible revision, is highlighted ahead of the default. none replaces the
// generic error when eligible hides every revision of a non-empty list.
type revisionPickOpts struct {
	avoidDefault bool
	preselect    string
	none         error
}

func (a *App) pickTemplateRevisionWith(ctx context.Context, client *kibotos.Client, tpl *kibotos.Template, eligible func(kibotos.TemplateRevision) bool, title string, o revisionPickOpts) (string, error) {
	avoidDefault := o.avoidDefault
	page, err := collectAllTemplateRevisions(ctx, client, tpl.ID)
	if err != nil {
		return "", err
	}
	revisions := page.Data
	if eligible != nil {
		revisions = slices.DeleteFunc(slices.Clone(revisions), func(r kibotos.TemplateRevision) bool { return !eligible(r) })
	}
	if len(revisions) == 0 {
		if o.none != nil && len(page.Data) > 0 {
			return "", o.none
		}
		msg := fmt.Sprintf("template %s has no revisions", tpl.ID)
		if eligible != nil {
			msg = fmt.Sprintf("template %s has no matching revisions", tpl.ID)
		}
		return "", &CLIError{ExitCode: ExitError, Code: "no_template_revisions", Message: msg}
	}
	tagsByRevision := map[string][]string{}
	for tag, revID := range tpl.Tags {
		tagsByRevision[revID] = append(tagsByRevision[revID], tag)
	}
	opts := make([]prompt.Option, 0, len(revisions))
	def := 0
	for i, r := range revisions {
		parts := []string{r.Status, r.SelectionState}
		if r.ID == tpl.DefaultRevision {
			parts = append(parts, "default")
			if !avoidDefault {
				def = i
			}
		}
		if tags := tagsByRevision[r.ID]; len(tags) > 0 {
			slices.Sort(tags)
			parts = append(parts, "tags: "+strings.Join(tags, ", "))
		}
		opts = append(opts, prompt.Option{Value: r.ID, Label: r.ID, Description: strings.Join(parts, " · ")})
	}
	if avoidDefault {
		def = slices.IndexFunc(revisions, func(r kibotos.TemplateRevision) bool { return r.ID != tpl.DefaultRevision })
		def = max(def, 0)
	}
	if o.preselect != "" {
		if i := slices.IndexFunc(revisions, func(r kibotos.TemplateRevision) bool { return r.ID == o.preselect }); i >= 0 {
			def = i
		}
	}
	choice, err := a.prompter().Select(fmt.Sprintf(title, tpl.ID), "Revision", opts, def)
	if err != nil {
		return "", err
	}
	return choice.Value, nil
}
