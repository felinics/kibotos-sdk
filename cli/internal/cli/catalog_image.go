package cli

import (
	"regexp"
	"slices"
	"strings"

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
