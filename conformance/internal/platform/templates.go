package platform

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

// brokenTemplate is a platform template whose workspaces never start.
const brokenTemplate = "broken"

type template struct {
	v1.Template
	sequence  int64
	number    int // of the newest revision
	revisions []*templateRevision
}

type templateRevision struct {
	v1.TemplateRevision
	sequence int64
}

func (s *Server) templateOperations() map[string]handler {
	return map[string]handler{
		"listTemplates":          s.listTemplates,
		"getTemplate":            s.getTemplate,
		"createTemplate":         s.createTemplate,
		"deleteTemplate":         s.deleteTemplate,
		"listTemplateRevisions":  s.listTemplateRevisions,
		"getTemplateRevision":    s.getTemplateRevision,
		"createTemplateRevision": s.createTemplateRevision,
		"deleteTemplateRevision": s.deleteTemplateRevision,
		"setTemplateTag":         s.setTemplateTag,
		"deleteTemplateTag":      s.deleteTemplateTag,
	}
}

func (s *Server) platformTemplates() []*template {
	var templates []*template
	for id, name := range map[string]string{"python-3.12": "Python 3.12", "node-24": "Node.js 24", "ubuntu-24.04": "Ubuntu 24.04", brokenTemplate: "A template that never starts"} {
		t := &template{Template: v1.Template{
			ID: id, DisplayName: name, Description: pointer("A template of the conformance server."), Owner: platformOwner,
			Tags: map[string]string{}, Zones: allZones, CreatedAt: pointer(started), UpdatedAt: pointer(started),
		}}
		templates = append(templates, t)
	}
	slices.SortFunc(templates, func(a, b *template) int { return strings.Compare(a.ID, b.ID) })
	for _, t := range templates {
		t.sequence = s.next()
		s.addRevision(t, "stable")
		s.addRevision(t, "latest")
	}
	return templates
}

func (s *Server) listTemplates(c *call) (reply, error) {
	filter, unavailable, err := s.listZonesOf(c)
	if err != nil {
		return reply{}, err
	}
	owner := c.URL.Query().Get("owner")
	matching := slices.DeleteFunc(slices.Clone(s.templates), func(t *template) bool {
		return owner != "" && owner != string(t.Owner) || !slices.ContainsFunc(t.Zones, func(zone string) bool { return s.listed(zone, filter) })
	})
	matching, next, err := page(s, c, matching, func(t *template) string { return byZone(value(t.Zone, ""), t.sequence) })
	if err != nil {
		return reply{}, err
	}
	data := []v1.Template{}
	for _, t := range matching {
		data = append(data, t.Template)
	}
	return reply{http.StatusOK, v1.TemplatePage{Data: data, NextPageToken: next, UnavailableZones: unavailable}}, nil
}

func (s *Server) getTemplate(c *call) (reply, error) {
	t, err := s.template(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, t.Template}, nil
}

func (s *Server) createTemplate(c *call) (reply, error) {
	request, err := read[v1.CreateTemplateRequest](c)
	if err != nil {
		return reply{}, err
	}
	zone, err := s.createIn(request.Zone)
	if err != nil {
		return reply{}, err
	}
	if request.Digest == missingDigest {
		return reply{}, imageMissing("template_unavailable")
	}
	now := time.Now().UTC()
	t := &template{sequence: s.next(), Template: v1.Template{
		ID: newID("tpl"), DisplayName: request.DisplayName, Description: &request.Description, Owner: organizationOwner,
		Tags: map[string]string{}, Zone: &zone, Zones: []string{zone}, CreatedAt: &now, UpdatedAt: &now,
	}}
	s.templates = append(s.templates, t)
	revision := s.addRevision(t, list(request.Tags)...)
	return reply{http.StatusCreated, v1.TemplateWithRevision{
		ID: t.ID, DisplayName: t.DisplayName, Description: t.Description, Owner: t.Owner, Tags: t.Tags, Zone: t.Zone, Zones: t.Zones,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, DefaultRevision: t.DefaultRevision, Revision: revision.TemplateRevision,
	}}, nil
}

func (s *Server) createTemplateRevision(c *call) (reply, error) {
	request, err := read[v1.CreateTemplateRevisionRequest](c)
	if err != nil {
		return reply{}, err
	}
	t, err := s.ownTemplate(c)
	if err != nil {
		return reply{}, err
	}
	if request.Digest == missingDigest {
		return reply{}, imageMissing("template_unavailable")
	}
	t.rename(request.DisplayName, request.Description)
	revision := s.addRevision(t, list(request.Tags)...)
	return reply{http.StatusCreated, revision.TemplateRevision}, nil
}

func (s *Server) deleteTemplate(c *call) (reply, error) {
	t, err := s.ownTemplate(c)
	if err != nil {
		return reply{}, err
	}
	if len(t.revisions) > 0 {
		return reply{}, templateState()
	}
	s.templates = slices.DeleteFunc(s.templates, func(other *template) bool { return other == t })
	return reply{status: http.StatusNoContent}, nil
}

func (s *Server) listTemplateRevisions(c *call) (reply, error) {
	t, err := s.template(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	// Only the newest revision and the tagged ones are listed.
	matching := slices.DeleteFunc(slices.Clone(t.revisions), func(r *templateRevision) bool {
		return r != t.revisions[len(t.revisions)-1] && !tagged(t.Tags, r.ID)
	})
	matching, next, err := page(s, c, matching, func(r *templateRevision) string { return byZone("", r.sequence) })
	if err != nil {
		return reply{}, err
	}
	data := []v1.TemplateRevision{}
	for _, r := range matching {
		data = append(data, r.TemplateRevision)
	}
	return reply{http.StatusOK, v1.TemplateRevisionPage{Data: data, NextPageToken: next}}, nil
}

func (s *Server) getTemplateRevision(c *call) (reply, error) {
	t, err := s.template(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	revision, err := t.revision(c.PathValue("revision_id"))
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, revision.TemplateRevision}, nil
}

func (s *Server) deleteTemplateRevision(c *call) (reply, error) {
	t, err := s.ownTemplate(c)
	if err != nil {
		return reply{}, err
	}
	revision, err := t.revision(c.PathValue("revision_id"))
	if err != nil {
		return reply{}, err
	}
	used := slices.ContainsFunc(s.workspaces, func(w *workspace) bool {
		return !w.deleted && w.Template == v1.WorkspaceTemplate{ID: t.ID, Revision: revision.ID}
	})
	if used || tagged(t.Tags, revision.ID) {
		return reply{}, templateState()
	}
	t.revisions = slices.DeleteFunc(t.revisions, func(other *templateRevision) bool { return other == revision })
	t.touch()
	return reply{status: http.StatusNoContent}, nil
}

func (s *Server) setTemplateTag(c *call) (reply, error) {
	request, err := read[v1.SetTemplateTagRequest](c)
	if err != nil {
		return reply{}, err
	}
	t, err := s.ownTemplate(c)
	if err != nil {
		return reply{}, err
	}
	if _, err := t.revision(request.Revision); err != nil {
		return reply{}, err
	}
	tag := c.PathValue("tag")
	if err := setTag(t.Tags, tag, request.Revision, request.ExpectedRevision, value(request.ExpectAbsent, false)); err != nil {
		return reply{}, err
	}
	t.touch()
	return reply{http.StatusOK, v1.TemplateTag{Tag: tag, Revision: request.Revision}}, nil
}

func (s *Server) deleteTemplateTag(c *call) (reply, error) {
	t, err := s.ownTemplate(c)
	if err != nil {
		return reply{}, err
	}
	if err := deleteTag(t.Tags, c.PathValue("tag"), c.URL.Query().Get("expected_revision")); err != nil {
		return reply{}, err
	}
	t.touch()
	return reply{status: http.StatusNoContent}, nil
}

func (s *Server) template(id string) (*template, error) {
	for _, t := range s.templates {
		if t.ID == id {
			return t, nil
		}
	}
	return nil, notFound("template")
}

// ownTemplate finds the template a write names.
func (s *Server) ownTemplate(c *call) (*template, error) {
	t, err := s.template(c.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if t.Owner == platformOwner {
		return nil, platformOwned()
	}
	return t, s.reachable(*t.Zone)
}

func (t *template) revision(id string) (*templateRevision, error) {
	for _, revision := range t.revisions {
		if revision.ID == id {
			return revision, nil
		}
	}
	return nil, notFound("template_revision")
}

// touch updates what the template says about its tags and revisions.
func (t *template) touch() {
	t.UpdatedAt = pointer(time.Now().UTC())
	t.DefaultRevision = defaultRevision(t.Tags)
}

func (t *template) rename(name, description *string) {
	t.DisplayName, t.Description = renamed(t.DisplayName, name), pointer(renamed(value(t.Description, ""), description))
}

func (s *Server) addRevision(t *template, tags ...string) *templateRevision {
	t.number++
	now := time.Now().UTC()
	revision := &templateRevision{sequence: s.next(), TemplateRevision: v1.TemplateRevision{
		ID: "r" + strconv.Itoa(t.number), TemplateID: t.ID, Status: "ready", CreatedAt: now, PublishedAt: &now, ReadyAt: &now, Zones: t.Zones,
		DeliveryState: "ready", SelectionState: "selectable",
		PlatformDirectories: []v1.PlatformDirectories{{Architecture: "x86_64", Directories: []string{}}},
		Process:             v1.TemplateProcess{Env: map[string]string{}},
	}}
	t.revisions = append(t.revisions, revision)
	bind(t.Tags, revision.ID, tags)
	t.touch()
	return revision
}

// selectTemplate finds the revision a new workspace starts from.
func (s *Server) selectTemplate(input v1.WorkspaceTemplateInput, zone string) (*template, *templateRevision, error) {
	t, err := s.template(input.ID)
	if err != nil {
		return nil, nil, err
	}
	if !slices.Contains(t.Zones, zone) {
		return nil, nil, fail(http.StatusBadRequest, "template_unavailable_in_zone", "The template belongs to another zone.")
	}
	id := value(input.Revision, "")
	if id != "" && input.Tag != nil {
		return nil, nil, invalid("template", "Set tag or revision, not both.")
	}
	if id == "" {
		tag := value(input.Tag, "latest")
		if id = t.Tags[tag]; id == "" {
			return nil, nil, notFound("template_revision")
		}
	}
	revision, err := t.revision(id)
	return t, revision, err
}

// templateState refuses to delete a template that has revisions, or a revision
// a tag or a workspace refers to.
func templateState() *problem {
	return fail(http.StatusConflict, "invalid_state", "The template's current state does not allow this operation.")
}

func imageMissing(code string) *problem {
	return fail(http.StatusConflict, code, "The image is not in the registry.")
}

// started is when everything the platform provides was published.
var started = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
