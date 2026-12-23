package platform

import (
	"maps"
	"slices"
	"strings"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

// missingDigest is an image that is not in the registry. Registering it fails
// like an image that was never pushed.
var missingDigest = "sha256:" + strings.Repeat("0", 64)

// setTag moves tag to revision when it still is where the caller saw it.
func setTag(tags map[string]string, tag, revision string, expected *string, absent bool) error {
	if (expected != nil) == absent {
		return invalid("expected_revision", "Send either expected_revision or expect_absent set to true.")
	}
	current, exists := tags[tag]
	if absent && exists || expected != nil && current != *expected {
		return conflict("The tag changed since it was read.").with("revision", current)
	}
	tags[tag] = revision
	return nil
}

func deleteTag(tags map[string]string, tag, expected string) error {
	current, exists := tags[tag]
	switch {
	case !exists:
		return fail(404, "not_found", "The tag was not found.")
	case current != expected:
		return conflict("The tag changed since it was read.").with("revision", current)
	}
	delete(tags, tag)
	return nil
}

// bind points tags at a new revision. latest is added while there is none.
func bind(tags map[string]string, revision string, names []string) {
	for _, name := range names {
		tags[name] = revision
	}
	if _, ok := tags["latest"]; !ok {
		tags["latest"] = revision
	}
}

// renamed is the new value of a name or a description, where leaving it out and
// leaving it empty both keep the current one.
func renamed(current string, requested *string) string {
	if value(requested, "") == "" {
		return current
	}
	return *requested
}

func tagged(tags map[string]string, revision string) bool {
	return slices.Contains(slices.Collect(maps.Values(tags)), revision)
}

// defaultRevision is where latest points.
func defaultRevision(tags map[string]string) *string {
	if revision, ok := tags["latest"]; ok {
		return &revision
	}
	return nil
}

var allZones = func() []string {
	ids := []string{}
	for _, zone := range zones {
		ids = append(ids, zone.ID)
	}
	return ids
}()

const (
	platformOwner     v1.CatalogOwner = "platform"
	organizationOwner v1.CatalogOwner = "organization"
)

func platformOwned() *problem {
	return fail(403, "permission_denied", "What the platform provides cannot be changed.")
}
