//go:build e2e

package e2e

import (
	"context"
	"slices"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func TestZones(t *testing.T) {
	t.Parallel()
	page, err := client.Zones.List(t.Context(), kibotos.ListZonesRequest{Limit: 1})
	need(t, err)
	check(t, len(page.Data) == 1, "page %+v", page)
	defaults := 0
	for zone, err := range client.Zones.Iter(t.Context(), kibotos.ListZonesRequest{}) {
		need(t, err)
		if zone.Default {
			defaults++
		}
	}
	check(t, defaults == 1, "%d default zones", defaults)
}

func TestRegistryCredential(t *testing.T) {
	t.Parallel()
	credential, err := client.Registry.CreateCredential(t.Context(), kibotos.CreateRegistryCredentialRequest{Repository: "e2e/" + run, LifetimeSeconds: 900})
	lacking(t, "registry", err)
	check(t, credential.Username != "" && credential.Password != "" && credential.Registry != "" && time.Until(credential.ExpiresAt) > time.Minute,
		"a credential for %s that expires at %v", credential.Registry, credential.ExpiresAt)
}

func TestTemplates(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	found, err := client.Templates.Get(ctx, template)
	need(t, err)
	check(t, found.ID == template, "template %+v", found)
	got := ids(t, client.Templates.Iter(ctx, kibotos.ListTemplatesRequest{Limit: 1}), func(v kibotos.Template) string { return v.ID })
	check(t, slices.Contains(got, template), "templates %v", got)
	page, err := client.Templates.List(ctx, kibotos.ListTemplatesRequest{Limit: 1, Owner: kibotos.CatalogOwnerPlatform})
	check(t, err == nil && len(page.Data) == 1, "page %+v, %v", page, err)
	for _, err := range client.Templates.Pages(ctx, kibotos.ListTemplatesRequest{Zone: shared(t).Zone}) {
		need(t, err)
	}

	repository, digest := image(t, "KIBOTOS_E2E_TEMPLATE_IMAGE")
	created, err := client.Templates.Create(ctx, kibotos.CreateTemplateRequest{
		DisplayName: run, Description: "Created by a test", Repository: repository, Digest: digest,
	})
	lacking(t, "templates of organizations", err)
	id := created.ID
	cleanup(t, func(ctx context.Context) error { return deleteTemplate(ctx, id) })
	check(t, created.DisplayName == run && created.Revision.ID != "" && created.Tags["latest"] == created.Revision.ID, "created %+v", created)
	second, err := client.Templates.CreateRevision(ctx, id, kibotos.CreateTemplateRevisionRequest{Repository: repository, Digest: digest, Tags: []string{"next"}})
	need(t, err)
	revisions := ids(t, client.Templates.IterRevisions(ctx, id, kibotos.ListTemplateRevisionsRequest{Limit: 1}), func(r kibotos.TemplateRevision) string { return r.ID })
	check(t, slices.Contains(revisions, second.ID) && slices.Contains(revisions, created.Revision.ID), "revisions %v", revisions)
	list, err := client.Templates.ListRevisions(ctx, id, kibotos.ListTemplateRevisionsRequest{Limit: 1})
	check(t, err == nil && len(list.Data) == 1, "revisions %+v, %v", list, err)
	revision, err := client.Templates.GetRevision(ctx, id, second.ID)
	check(t, err == nil && revision.ID == second.ID && revision.TemplateID == id, "revision %+v, %v", revision, err)

	tag, err := client.Templates.SetTag(ctx, id, "stable", kibotos.SetTemplateTagRequest{Revision: created.Revision.ID, ExpectAbsent: true})
	check(t, err == nil && tag.Revision == created.Revision.ID, "tag %+v, %v", tag, err)
	_, err = client.Templates.SetTag(ctx, id, "stable", kibotos.SetTemplateTagRequest{Revision: second.ID, ExpectedRevision: second.ID})
	check(t, kibotos.IsConflict(err), "a tag that somebody moved: %v", err)
	need(t, client.Templates.DeleteTag(ctx, id, "stable", created.Revision.ID))
	need(t, client.Templates.DeleteTag(ctx, id, "next", second.ID))
	need(t, client.Templates.DeleteRevision(ctx, id, second.ID))
	need(t, deleteTemplate(ctx, id))
	_, err = client.Templates.Get(ctx, id)
	check(t, kibotos.IsNotFound(err), "a deleted template: %v", err)
}

// deleteTemplate deletes a template with its tags and revisions.
func deleteTemplate(ctx context.Context, id string) error {
	template, err := client.Templates.Get(ctx, id)
	if err != nil {
		return err
	}
	for tag, revision := range template.Tags {
		if err := client.Templates.DeleteTag(ctx, id, tag, revision); err != nil {
			return err
		}
	}
	for revision, err := range client.Templates.IterRevisions(ctx, id, kibotos.ListTemplateRevisionsRequest{}) {
		if err != nil {
			return err
		}
		if err := client.Templates.DeleteRevision(ctx, id, revision.ID); err != nil {
			return err
		}
	}
	return client.Templates.Delete(ctx, id)
}

func TestPacks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	got := ids(t, client.Packs.Iter(ctx, kibotos.ListPacksRequest{Limit: 1}), func(v kibotos.Pack) string { return v.ID })
	page, err := client.Packs.List(ctx, kibotos.ListPacksRequest{Zone: shared(t).Zone, Limit: 1})
	need(t, err)
	check(t, len(page.Data) == min(len(got), 1), "page %+v", page)
	for _, err := range client.Packs.Pages(ctx, kibotos.ListPacksRequest{}) {
		need(t, err)
	}

	repository, digest := image(t, "KIBOTOS_E2E_PACK_IMAGE")
	first, err := client.Packs.Create(ctx, kibotos.CreatePackRequest{DisplayName: run, Description: "Created by a test", Repository: repository, Digest: digest})
	lacking(t, "Packs of organizations", err)
	id, revisions := first.PackID, []string{first.ID}
	cleanup(t, func(ctx context.Context) error { return deletePack(ctx, id, revisions) })
	second, err := client.Packs.CreateRevision(ctx, id, kibotos.CreatePackRevisionRequest{Repository: repository, Digest: digest})
	need(t, err)
	revisions = append(revisions, second.ID)
	pack, err := client.Packs.Get(ctx, id)
	check(t, err == nil && pack.Tags["latest"] == first.ID && pack.DisplayName == run, "pack %+v, %v", pack, err)
	revision, err := client.Packs.GetRevision(ctx, id, second.ID)
	check(t, err == nil && revision.ID == second.ID, "revision %+v, %v", revision, err)
	tag, err := client.Packs.SetTag(ctx, id, "latest", kibotos.SetPackTagRequest{Revision: second.ID, ExpectedRevision: first.ID})
	check(t, err == nil && tag.Revision == second.ID, "tag %+v, %v", tag, err)
	need(t, client.Packs.DeleteRevision(ctx, id, first.ID))
	need(t, client.Packs.DeleteTag(ctx, id, "latest", second.ID))
	need(t, client.Packs.DeleteRevision(ctx, id, second.ID))
	need(t, client.Packs.Delete(ctx, id))
}

// deletePack deletes a Pack with its tags and the given revisions.
func deletePack(ctx context.Context, id string, revisions []string) error {
	pack, err := client.Packs.Get(ctx, id)
	if err != nil {
		return err
	}
	for tag, revision := range pack.Tags {
		if err := client.Packs.DeleteTag(ctx, id, tag, revision); err != nil {
			return err
		}
	}
	for _, revision := range revisions {
		if err := client.Packs.DeleteRevision(ctx, id, revision); err != nil && !kibotos.IsNotFound(err) {
			return err
		}
	}
	return client.Packs.Delete(ctx, id)
}
