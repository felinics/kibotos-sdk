package platform

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

type pack struct {
	v1.Pack
	sequence  int64
	number    int
	revisions []*v1.PackRevision
}

func (s *Server) packOperations() map[string]handler {
	return map[string]handler{
		"listPacks":          s.listPacks,
		"getPack":            s.getPack,
		"createPack":         s.createPack,
		"deletePack":         s.deletePack,
		"getPackRevision":    s.getPackRevision,
		"createPackRevision": s.createPackRevision,
		"deletePackRevision": s.deletePackRevision,
		"setPackTag":         s.setPackTag,
		"deletePackTag":      s.deletePackTag,
	}
}

func (s *Server) platformPacks() []*pack {
	var packs []*pack
	for _, seed := range []struct{ id, name, capability string }{
		{"code-editor", "Code editor", "editor.v1"},
		{"kibotos-desktop-env", "Desktop", "desktop.v1"},
		{"document-tools", "Document tools", "documents.v1"},
	} {
		p := &pack{sequence: s.next(), Pack: v1.Pack{
			ID: seed.id, DisplayName: seed.name, Description: "A pack of the conformance server.", Owner: platformOwner,
			Tags: map[string]string{}, Zones: allZones, ProvidedCapabilities: []string{seed.capability},
		}}
		p.addRevision("stable")
		p.addRevision("latest")
		packs = append(packs, p)
	}
	return packs
}

func (s *Server) listPacks(c *call) (reply, error) {
	filter, unavailable, err := s.listZonesOf(c)
	if err != nil {
		return reply{}, err
	}
	matching := slices.DeleteFunc(slices.Clone(s.packs), func(p *pack) bool {
		return !slices.ContainsFunc(p.Zones, func(zone string) bool { return s.listed(zone, filter) })
	})
	matching, next, err := page(s, c, matching, func(p *pack) string { return p.ID })
	if err != nil {
		return reply{}, err
	}
	data := []v1.Pack{}
	for _, p := range matching {
		data = append(data, s.shown(p))
	}
	return reply{http.StatusOK, v1.PackPage{Data: data, NextPageToken: next, UnavailableZones: unavailable}}, nil
}

func (s *Server) getPack(c *call) (reply, error) {
	p, err := s.pack(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, s.shown(p)}, nil
}

func (s *Server) createPack(c *call) (reply, error) {
	request, err := read[v1.CreatePackRequest](c)
	if err != nil {
		return reply{}, err
	}
	zone, err := s.createIn(request.Zone)
	if err != nil {
		return reply{}, err
	}
	if request.Digest == missingDigest {
		return reply{}, imageMissing("pack_unavailable")
	}
	p := &pack{sequence: s.next(), Pack: v1.Pack{
		ID: newID("pck"), DisplayName: request.DisplayName, Description: request.Description, Owner: organizationOwner,
		Tags: map[string]string{}, Zones: []string{zone}, ProvidedCapabilities: []string{},
	}}
	s.packs = append(s.packs, p)
	return reply{http.StatusCreated, p.addRevision(list(request.Tags)...)}, nil
}

func (s *Server) createPackRevision(c *call) (reply, error) {
	request, err := read[v1.CreatePackRevisionRequest](c)
	if err != nil {
		return reply{}, err
	}
	p, err := s.ownPack(c)
	if err != nil {
		return reply{}, err
	}
	if request.Digest == missingDigest {
		return reply{}, imageMissing("pack_unavailable")
	}
	p.rename(request.DisplayName, request.Description)
	return reply{http.StatusCreated, p.addRevision(list(request.Tags)...)}, nil
}

func (s *Server) deletePack(c *call) (reply, error) {
	p, err := s.ownPack(c)
	if err != nil {
		return reply{}, err
	}
	if len(p.revisions) > 0 {
		return reply{}, packState()
	}
	s.packs = slices.DeleteFunc(s.packs, func(other *pack) bool { return other == p })
	return reply{status: http.StatusNoContent}, nil
}

// packState refuses to delete a Pack that has revisions, or a revision a tag or
// a workspace refers to. For a revision of a template the code is another one.
func packState() *problem {
	return fail(http.StatusConflict, "invalid_state", "The Pack or revision cannot be changed in its current state.")
}

func (s *Server) getPackRevision(c *call) (reply, error) {
	p, err := s.pack(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	revision, err := p.revision(c.PathValue("revision_id"))
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, revision}, nil
}

func (s *Server) deletePackRevision(c *call) (reply, error) {
	p, err := s.ownPack(c)
	if err != nil {
		return reply{}, err
	}
	revision, err := p.revision(c.PathValue("revision_id"))
	if err != nil {
		return reply{}, err
	}
	used := slices.ContainsFunc(s.workspaces, func(w *workspace) bool {
		return !w.deleted && slices.ContainsFunc(w.Packs, func(bound v1.WorkspacePack) bool { return bound.ID == p.ID && bound.Revision == revision.ID })
	})
	if used || tagged(p.Tags, revision.ID) {
		return reply{}, packState()
	}
	p.revisions = slices.DeleteFunc(p.revisions, func(other *v1.PackRevision) bool { return other == revision })
	return reply{status: http.StatusNoContent}, nil
}

func (s *Server) setPackTag(c *call) (reply, error) {
	request, err := read[v1.SetPackTagRequest](c)
	if err != nil {
		return reply{}, err
	}
	p, err := s.ownPack(c)
	if err != nil {
		return reply{}, err
	}
	if _, err := p.revision(request.Revision); err != nil {
		return reply{}, err
	}
	tag := c.PathValue("tag")
	if err := setTag(p.Tags, tag, request.Revision, request.ExpectedRevision, value(request.ExpectAbsent, false)); err != nil {
		return reply{}, err
	}
	p.touch()
	return reply{http.StatusOK, v1.PackTag{Tag: tag, Revision: request.Revision}}, nil
}

func (s *Server) deletePackTag(c *call) (reply, error) {
	p, err := s.ownPack(c)
	if err != nil {
		return reply{}, err
	}
	if err := deleteTag(p.Tags, c.PathValue("tag"), c.URL.Query().Get("expected_revision")); err != nil {
		return reply{}, err
	}
	p.touch()
	return reply{status: http.StatusNoContent}, nil
}

func (p *pack) rename(name, description *string) {
	p.DisplayName, p.Description = renamed(p.DisplayName, name), renamed(p.Description, description)
}

// shown is the Pack as an answer has it. With the setting future it is one for
// several architectures, and what is not known is empty: the architecture, the
// default revision without a tag latest, and the time of publication without a
// revision.
func (s *Server) shown(p *pack) v1.Pack {
	answer := p.Pack
	if !s.control.Settings().Future {
		return answer
	}
	answer.Architecture, answer.Architectures = "", []string{"aarch64", "x86_64"}
	if defaultRevision(p.Tags) == nil {
		answer.DefaultRevision = ""
	}
	if len(p.revisions) == 0 {
		answer.PublishedAt = time.Time{}
	}
	return answer
}

func (s *Server) pack(id string) (*pack, error) {
	for _, p := range s.packs {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, notFound("pack")
}

func (s *Server) ownPack(c *call) (*pack, error) {
	p, err := s.pack(c.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if p.Owner == platformOwner {
		return nil, platformOwned()
	}
	return p, s.reachable(p.Zones[0])
}

func (p *pack) revision(id string) (*v1.PackRevision, error) {
	for _, revision := range p.revisions {
		if revision.ID == id {
			return revision, nil
		}
	}
	return nil, notFound("pack")
}

func (p *pack) addRevision(tags ...string) *v1.PackRevision {
	p.number++
	id := "r" + strconv.Itoa(p.number)
	revision := &v1.PackRevision{
		ID: id, PackID: p.ID, Version: "1.0." + strconv.Itoa(p.number), Architecture: "x86_64", Architectures: []string{"x86_64"},
		DeliveryState: "ready", SelectionState: "selectable", GuestRequirements: []string{}, ProvidedCapabilities: p.ProvidedCapabilities,
		PublishedAt: time.Now().UTC(), Zones: p.Zones,
	}
	p.revisions = append(p.revisions, revision)
	bind(p.Tags, id, tags)
	p.touch()
	return revision
}

// touch copies what a Pack says about itself from its default revision.
func (p *pack) touch() {
	id := value(defaultRevision(p.Tags), p.DefaultRevision)
	if revision, err := p.revision(id); err == nil {
		p.DefaultRevision, p.Version, p.PublishedAt = id, revision.Version, revision.PublishedAt
		p.Architecture, p.Architectures, p.GuestRequirements = revision.Architecture, revision.Architectures, revision.GuestRequirements
	}
}

// selectPacks resolves the packs a workspace binds.
func (s *Server) selectPacks(inputs []v1.WorkspacePackSelectorInput) ([]v1.WorkspacePack, error) {
	bound := []v1.WorkspacePack{}
	for _, input := range inputs {
		selector, err := readSelector(input)
		if err != nil {
			return nil, err
		}
		p, err := s.pack(selector.ID)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(bound, func(other v1.WorkspacePack) bool { return other.ID == p.ID }) {
			return nil, invalid("packs", "Pack IDs must be unique.")
		}
		binding := v1.WorkspacePack{ID: p.ID, ProvidedCapabilities: p.ProvidedCapabilities, Revision: value(selector.Revision, "")}
		if selector.Revision == nil {
			binding.Tag = pointer(value(selector.Tag, "latest"))
			if binding.Revision = p.Tags[*binding.Tag]; binding.Revision == "" {
				return nil, notFound("pack").with("pack_id", p.ID).with("tag", *binding.Tag)
			}
		}
		if _, err := p.revision(binding.Revision); err != nil {
			return nil, err
		}
		bound = append(bound, binding)
	}
	return bound, nil
}

// readSelector reads a string ID, or an object with id and a tag or revision.
func readSelector(input v1.WorkspacePackSelectorInput) (v1.WorkspacePackSelectorInput1, error) {
	var selector v1.WorkspacePackSelectorInput1
	data, err := input.MarshalJSON()
	if err != nil {
		return selector, err
	}
	if json.Unmarshal(data, &selector.ID) == nil {
		return selector, nil
	}
	return selector, json.Unmarshal(data, &selector)
}

// followTags updates the Packs of a workspace that follow a tag.
func (s *Server) followTags(w *workspace) {
	for i, bound := range w.Packs {
		if p, err := s.pack(bound.ID); err == nil && bound.Tag != nil && p.Tags[*bound.Tag] != "" {
			w.Packs[i].Revision = p.Tags[*bound.Tag]
		}
	}
}
