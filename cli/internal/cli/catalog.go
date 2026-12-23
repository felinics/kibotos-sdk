package cli

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func (a *App) newPackCmd() *cobra.Command {
	root := &cobra.Command{Use: "pack", Aliases: []string{"packs"}, Short: "Browse, build and manage workspace Packs"}
	root.AddCommand(
		newCatalogListCmd(a, "Packs", false, []string{"ID", "NAME", "VERSION", "ARCHITECTURE", "ZONES", "ARCHITECTURES", "TAGS"},
			func(ctx context.Context, c *kibotos.Client, o listOptions) pageSeq[kibotos.Pack] {
				return c.Packs.Pages(ctx, kibotos.ListPacksRequest{Zone: o.Zone, Limit: o.Limit, PageToken: o.PageToken})
			}, viewPlain, func(p kibotos.Pack) []string {
				return []string{p.ID, p.DisplayName, p.Version, p.Architecture, strings.Join(p.Zones, ", "), strings.Join(p.Architectures, ", "), output.FormatLabels(p.Tags)}
			}),
	)
	get := &cobra.Command{
		Use:   "get [pack_id]",
		Short: "Show a Pack",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref := firstArg(args)
			if ref == "" && !a.isInteractive() {
				return missingPackRef()
			}
			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			id, _, err := a.resolvePack(ctx, client, ref, "", "Select a Pack:", nil)
			if err != nil {
				return err
			}
			p, err := client.Packs.Get(ctx, id)
			if err != nil {
				return err
			}
			return a.renderCatalogResource(p.ID, p, []output.KV{
				{Key: "ID", Value: p.ID}, {Key: "Name", Value: p.DisplayName}, {Key: "Description", Value: p.Description},
				{Key: "Default Revision", Value: p.DefaultRevision}, {Key: "Version", Value: p.Version},
				{Key: "Tags", Value: output.FormatLabels(p.Tags)}, {Key: "Architectures", Value: strings.Join(p.Architectures, ", ")}, {Key: "Architecture", Value: p.Architecture}, {Key: "Capabilities", Value: strings.Join(p.ProvidedCapabilities, ", ")},
				{Key: "Requirements", Value: strings.Join(p.GuestRequirements, ", ")},
				{Key: "Zones", Value: strings.Join(p.Zones, ", ")}, {Key: "Published", Value: output.FormatTime(p.PublishedAt)},
			})
		},
	}
	revision := &cobra.Command{Use: "revision", Short: "Manage Pack revisions"}
	revision.AddCommand(a.newPackRevisionGetCmd(), a.newRegisterCmd(packKind, true), a.newBuildCmd(packKind, true), a.newCatalogDeleteCmd(packKind, "revision"))
	tag := &cobra.Command{Use: "tag", Short: "Manage organization Pack tags"}
	tag.AddCommand(a.newTagSetCmd(packKind), a.newCatalogDeleteCmd(packKind, "tag"))
	root.AddCommand(get, a.newBuildCmd(packKind, false), a.newRegisterCmd(packKind, false), a.newCatalogDeleteCmd(packKind, ""), revision, tag)
	return root
}

// listOptions are the filters every catalog list has.
type listOptions struct {
	Zone      string
	Labels    map[string]string
	Limit     int
	PageToken string
}

func newCatalogListCmd[T any](a *App, noun string, filterLabels bool, headers []string,
	pages func(context.Context, *kibotos.Client, listOptions) pageSeq[T],
	view func(T) any, row func(T) []string,
) *cobra.Command {
	var options listOptions
	var labels []string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List " + noun,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var err error
			options.Labels, err = parseLabels(labels)
			if err != nil {
				return err
			}
			if err := validateNonEmptyFlag(cmd, "zone", options.Zone); err != nil {
				return err
			}
			if err := validatePageLimit(cmd, options.Limit); err != nil {
				return err
			}
			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			page, err := readPages(cmd, pages(ctx, client, options))
			if err != nil {
				return err
			}
			p := a.printer()
			if p.IsJSON() {
				return p.JSON(viewPage(page, view))
			}
			if len(page.UnavailableZones) > 0 {
				p.Warnf("unavailable zones: %s", strings.Join(page.UnavailableZones, ", "))
			}
			rows := make([][]string, 0, len(page.Data))
			for _, item := range page.Data {
				values := row(item)
				if p.IsQuiet() {
					if err := p.ID(values[0]); err != nil {
						return err
					}
				} else {
					rows = append(rows, values)
				}
			}
			if p.IsQuiet() {
				return nil
			}
			if len(rows) == 0 {
				_, err := fmt.Fprintf(p.Out, "No %s found.\n", noun)
				return err
			}
			return p.Table(headers, rows)
		},
	}
	cmd.Flags().StringVarP(&options.Zone, "zone", "z", "", "Filter by zone")
	cmd.Flags().IntVar(&options.Limit, "limit", 0, "Maximum items per page (1–100)")
	cmd.Flags().StringVar(&options.PageToken, "page-token", "", "Fetch one page using this cursor")
	if filterLabels {
		cmd.Flags().StringArrayVarP(&labels, "label", "l", nil, "Filter by label (key=value, repeatable)")
	}
	return cmd
}

func (a *App) renderCatalogResource(id string, resource any, items []output.KV) error {
	p := a.printer()
	if p.IsJSON() {
		return p.JSON(resource)
	}
	if p.IsQuiet() {
		return p.ID(id)
	}
	return p.Details(items)
}

func (a *App) getPackRevision(cmd *cobra.Command, client *kibotos.Client, id, revision string) error {
	r, err := client.Packs.GetRevision(cmd.Context(), id, revision)
	if err != nil {
		return err
	}
	return a.renderCatalogResource(r.ID, r, []output.KV{
		{Key: "Pack", Value: r.PackID}, {Key: "Revision", Value: r.ID}, {Key: "Version", Value: r.Version},
		{Key: "Selection State", Value: string(r.SelectionState)}, {Key: "Selection Reason", Value: optionalText(r.SelectionReason)},
		{Key: "Delivery State", Value: string(r.DeliveryState)}, {Key: "Delivery Reason", Value: optionalText(r.DeliveryReason)},
		{Key: "Architectures", Value: strings.Join(r.Architectures, ", ")}, {Key: "Architecture", Value: r.Architecture}, {Key: "Capabilities", Value: strings.Join(r.ProvidedCapabilities, ", ")},
		{Key: "Requirements", Value: strings.Join(r.GuestRequirements, ", ")},
		{Key: "Zones", Value: strings.Join(r.Zones, ", ")}, {Key: "Published", Value: output.FormatTime(r.PublishedAt)},
	})
}

func (a *App) newPackRevisionGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "get [pack] [revision]",
		Short:   "Show a Pack revision",
		Args:    cobra.MaximumNArgs(2),
		Example: "  kibo pack revision get\n  kibo pack revision get pack_123 r2 --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, revision := strings.TrimSpace(firstArg(args)), ""
			if len(args) > 1 {
				revision = strings.TrimSpace(args[1])
			}
			if (ref == "" || revision == "") && !a.isInteractive() {
				return usageErrorWithHint("Pass a Pack ID and revision ID, for example `kibo pack revision get pack_123 r2`.", "Pack ID and revision ID are required")
			}
			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if ref != "" && revision != "" {
				return a.getPackRevision(cmd, client, ref, revision)
			}
			id, pack, err := a.resolvePack(ctx, client, ref, "", "Select a Pack:", nil)
			if err != nil {
				return err
			}
			if pack == nil {
				if pack, err = client.Packs.Get(ctx, id); err != nil {
					return err
				}
			}
			if revision == "" {
				if revision, err = a.pickPackRevision(id, pack); err != nil {
					return err
				}
			}
			return a.getPackRevision(cmd, client, id, revision)
		},
	}
}

// otherRevisionOption is the picker value that falls back to typing a revision.
const otherRevisionOption = "\x00other"

// pickPackRevision offers the revisions named by the Pack's tags (there is no
// API to list Pack revisions) and falls back to typing one.
func (a *App) pickPackRevision(id string, pack *kibotos.Pack) (string, error) {
	typed := func() (string, error) {
		return a.prompter().Input("Revision", pack.DefaultRevision, validateNonEmpty)
	}
	if len(pack.Tags) == 0 {
		return typed()
	}
	byRevision := map[string][]string{}
	for tag, rev := range pack.Tags {
		byRevision[rev] = append(byRevision[rev], tag)
	}
	revisions := slices.Sorted(maps.Keys(byRevision))
	rank := func(rev string) int {
		switch {
		case rev == pack.DefaultRevision:
			return 0
		case slices.Contains(byRevision[rev], "latest"):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(revisions, func(x, y string) int { return rank(x) - rank(y) })
	if pack.DefaultRevision != "" && byRevision[pack.DefaultRevision] == nil {
		revisions = slices.Insert(revisions, 0, pack.DefaultRevision)
	}
	options := make([]prompt.Option, 0, len(revisions)+1)
	for _, rev := range revisions {
		tags := byRevision[rev]
		slices.SortFunc(tags, func(x, y string) int {
			switch {
			case x == y:
				return 0
			case x == "latest":
				return -1
			case y == "latest":
				return 1
			}
			return strings.Compare(x, y)
		})
		label := rev
		if len(tags) > 0 {
			label += " · " + strings.Join(tags, ", ")
		} else {
			label += " · default"
		}
		options = append(options, prompt.Option{Value: rev, Label: label})
	}
	options = append(options, prompt.Option{Value: otherRevisionOption, Label: "Enter another revision…"})
	chosen, err := a.prompter().Select("Select a revision of "+id+":", "Revision", options, 0)
	if err != nil {
		return "", err
	}
	if chosen.Value == otherRevisionOption {
		return typed()
	}
	return chosen.Value, nil
}
