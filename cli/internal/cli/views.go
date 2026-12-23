package cli

import (
	"fmt"
	"iter"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

// deref returns the value of an optional field, or an empty string.
func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func workspaceLabel(ws *kibotos.Workspace) string { return resourceLabel(ws.ID, deref(ws.Name)) }

// The API sends null for a name nobody set. The JSON output of kibo has an
// empty string there, so scripts can use the field without a check. The view
// types below put that string in place of the pointer of the SDK type.

type workspaceView struct {
	*kibotos.WorkspaceData
	Name string `json:"name"`
}

func viewWorkspace(ws *kibotos.Workspace) any {
	return workspaceView{&ws.WorkspaceData, deref(ws.Name)}
}

type volumeView struct {
	kibotos.Volume
	Name string `json:"name"`
}

func viewVolume(v kibotos.Volume) any { return volumeView{v, deref(v.Name)} }

type egressView struct {
	kibotos.Egress
	Name string `json:"name"`
}

func viewEgress(e kibotos.Egress) any { return egressView{e, deref(e.Name)} }

type resolverView struct {
	kibotos.Resolver
	Name string `json:"name"`
}

func viewResolver(r kibotos.Resolver) any { return resolverView{r, deref(r.Name)} }

type templateView struct {
	kibotos.Template
	Description     string `json:"description"`
	DefaultRevision string `json:"default_revision"`
}

func viewTemplate(t kibotos.Template) any {
	return templateView{t, deref(t.Description), deref(t.DefaultRevision)}
}

type templateWithRevisionView struct {
	kibotos.TemplateWithRevision
	Description     string `json:"description"`
	DefaultRevision string `json:"default_revision"`
}

func viewTemplateWithRevision(t kibotos.TemplateWithRevision) any {
	return templateWithRevisionView{t, deref(t.Description), deref(t.DefaultRevision)}
}

func viewPlain[T any](v T) any { return v }

// listView is a page of a list that several zones answer. Unlike the page of
// the SDK it always has unavailable_zones.
type listView struct {
	Data             []any    `json:"data"`
	NextPageToken    *string  `json:"next_page_token"`
	UnavailableZones []string `json:"unavailable_zones"`
}

func viewPage[T any](page *kibotos.Page[T], view func(T) any) listView {
	out := listView{Data: make([]any, 0, len(page.Data)), NextPageToken: page.NextPageToken, UnavailableZones: page.UnavailableZones}
	if out.UnavailableZones == nil {
		out.UnavailableZones = []string{}
	}
	for _, item := range page.Data {
		out.Data = append(out.Data, view(item))
	}
	return out
}

// pageSeq is what the Pages methods of the SDK return.
type pageSeq[T any] = iter.Seq2[*kibotos.Page[T], error]

// readPages reads the one page that --limit or --page-token asks for, and
// every page without those flags.
func readPages[T any](cmd *cobra.Command, noun string, pages pageSeq[T]) (*kibotos.Page[T], error) {
	if cmd.Flags().Changed("limit") || cmd.Flags().Changed("page-token") {
		for page, err := range pages {
			return page, err
		}
	}
	return collectPages(noun, pages)
}

// collectPages reads every page into one. noun is the plural resource name.
func collectPages[T any](noun string, pages pageSeq[T]) (*kibotos.Page[T], error) {
	all := &kibotos.Page[T]{Data: []T{}, UnavailableZones: []string{}}
	seenTokens, seenZones := map[string]bool{}, map[string]bool{}
	for page, err := range pages {
		if err != nil {
			return nil, err
		}
		all.Data = append(all.Data, page.Data...)
		for _, zone := range page.UnavailableZones {
			if !seenZones[zone] {
				seenZones[zone] = true
				all.UnavailableZones = append(all.UnavailableZones, zone)
			}
		}
		token := page.Token()
		if token != "" && seenTokens[token] {
			return nil, fmt.Errorf("repeated page token while listing %s", noun)
		}
		seenTokens[token] = true
	}
	return all, nil
}

// collectItems reads every item of a list that one zone answers.
func collectItems[T any](items iter.Seq2[T, error]) ([]T, error) {
	all := []T{}
	for item, err := range items {
		if err != nil {
			return nil, err
		}
		all = append(all, item)
	}
	return all, nil
}
