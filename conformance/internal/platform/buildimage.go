package platform

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

// image is what a build produced, as far as anyone can tell.
type image struct {
	imageConfig
	bases []v1.BuildBaseImage
}

// imageConfig is what a stage of a Containerfile hands on to a stage that
// starts from it. The labels are nil if this server cannot know them.
type imageConfig struct {
	user   string
	labels map[string]string
}

const (
	packSchema = "app.kibotos.pack.schema"
	packMount  = "app.kibotos.pack.mount"
)

var mountName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// refusal says why the image cannot become a template or Pack, if it cannot.
func (i *image) refusal(request v1.CreateBuildRequest) string {
	switch {
	case request.Kind == "template" && runsAsRoot(i.user) && !value(request.AddUser, false):
		return fmt.Sprintf("its User is %q, but commands in a Workspace need an account other than root; name one with USER, or set add_user to true", i.user)
	case request.Kind != "pack" || i.labels == nil:
		return ""
	case i.labels[packSchema] != "v1":
		return fmt.Sprintf(`platform x86_64: %s is %q, a Pack image needs "v1"`, packSchema, i.labels[packSchema])
	case !mountName.MatchString(i.labels[packMount]):
		return fmt.Sprintf("%s %q must be 1 to 63 of [a-z0-9-], not starting or ending with -", packMount, i.labels[packMount])
	}
	return ""
}

func runsAsRoot(user string) bool {
	name, _, _ := strings.Cut(user, ":")
	return name == "" || name == "root" || name == "0"
}

// Entry is one entry of an uploaded archive.
type Entry struct {
	Name string `json:"name"`
	Type string `json:"type"` // file, directory, symlink or other
	Size int64  `json:"size"`
	Mode int64  `json:"mode"`
}

type buildFailure struct {
	code    v1.BuildFailureCode
	message string
}

func buildFailed(format string, arguments ...any) *buildFailure {
	return &buildFailure{"build_failed", fmt.Sprintf(format, arguments...)}
}

func digestOf(text string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text))) }

// logf adds a line to the log. Server.mu is held.
func (s *Server) logf(b *build, format string, arguments ...any) {
	b.log = append(b.log, b.mask(strings.ToValidUTF8(fmt.Sprintf(format, arguments...), "?")+"\n")...)
	s.notify()
}

// trimLog keeps at most the last size bytes of the log, whole lines only.
func (b *build) trimLog(size int) {
	drop := len(b.log) - size
	if drop <= 0 {
		return
	}
	if b.log[drop-1] != '\n' {
		drop += bytes.IndexByte(b.log[drop:], '\n') + 1
	}
	b.log, b.logStart = slices.Clone(b.log[drop:]), b.logStart+drop
}

// mask replaces every byte of a secret with an asterisk, so that the text keeps
// its length. A secret of several lines is looked for line by line.
func (b *build) mask(text string) string {
	hidden := slices.Collect(maps.Values(labelsOf(b.secrets.Secrets)))
	for _, login := range list(b.secrets.RegistryLogins) {
		hidden = append(hidden, login.Password)
	}
	masked := []byte(text)
	for line := range strings.Lines(strings.Join(hidden, "\n")) {
		if line = strings.TrimSpace(line); len(line) < minSecret {
			continue
		}
		for from := 0; ; from++ {
			at := strings.Index(text[from:], line)
			if at < 0 {
				break
			}
			from += at
			copy(masked[from:], strings.Repeat("*", len(line)))
		}
	}
	return string(masked)
}

func (s *Server) line(b *build, format string, arguments ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.EndedAt == nil {
		s.logf(b, format, arguments...)
	}
}

// buildImage runs the Containerfile of the archive, or converts an image.
func (s *Server) buildImage(b *build) (*image, *buildFailure) {
	if b.Source.Type == "image" {
		s.line(b, "pulling %s", *b.Source.Image)
		return &image{bases: []v1.BuildBaseImage{baseImage(*b.Source.Image)}}, nil
	}
	archive, err := b.workspace.guest.Files.Open(archivePath, "root")
	if err != nil {
		return nil, &buildFailure{"source_invalid", "No archive was uploaded."}
	}
	content, files, err := readArchive(archive.Content)
	if errors.Is(err, errOpaque) {
		s.line(b, "the archive is compressed with xz or zstd, which this server does not read; the build succeeds")
		return &image{imageConfig: imageConfig{user: guest.User}, bases: []v1.BuildBaseImage{}}, nil
	}
	if err != nil {
		return nil, &buildFailure{"source_invalid", "The archive cannot be extracted: " + err.Error()}
	}
	s.mu.Lock()
	b.content = content
	s.mu.Unlock()
	names := []string{"Containerfile", "Dockerfile"}
	if b.Source.Containerfile != nil {
		names = []string{path.Clean(*b.Source.Containerfile)}
	}
	for _, name := range names {
		if text, ok := files[name]; ok {
			return s.runContainerfile(b, string(text))
		}
	}
	return nil, buildFailed("The archive has no %s.", strings.Join(names, " or "))
}

var errOpaque = errors.New("a compression this server does not read")

// readArchive lists a tar archive and returns the content of its files.
func readArchive(data []byte) ([]Entry, map[string][]byte, error) {
	var source io.Reader = bytes.NewReader(data)
	switch {
	case bytes.HasPrefix(data, []byte{0x1f, 0x8b}):
		unzipped, err := gzip.NewReader(source)
		if err != nil {
			return nil, nil, err
		}
		source = unzipped
	case bytes.HasPrefix(data, []byte("\xfd7zXZ\x00")), bytes.HasPrefix(data, []byte{0x28, 0xb5, 0x2f, 0xfd}):
		return nil, nil, errOpaque
	case len(data) == 0:
		return nil, nil, errors.New("it is empty")
	}
	entries, files := []Entry{}, map[string][]byte{}
	for archive := tar.NewReader(source); ; {
		header, err := archive.Next()
		if err == io.EOF {
			return entries, files, nil
		}
		if err != nil {
			return nil, nil, err
		}
		name := path.Clean(header.Name)
		if path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return nil, nil, fmt.Errorf("%q leads out of the archive", header.Name)
		}
		entry := Entry{Name: name, Type: "other", Size: header.Size, Mode: header.Mode}
		switch header.Typeflag {
		case tar.TypeReg:
			entry.Type = "file"
			if files[name], err = io.ReadAll(archive); err != nil {
				return nil, nil, err
			}
		case tar.TypeDir:
			entry.Type = "directory"
		case tar.TypeSymlink:
			entry.Type = "symlink"
		}
		entries = append(entries, entry)
	}
}

func baseImage(reference string) v1.BuildBaseImage {
	digest := digestOf(reference)
	if _, pinned, ok := strings.Cut(reference, "@"); ok {
		digest = pinned
	}
	return v1.BuildBaseImage{Reference: reference, Digest: digest}
}

// instructions splits a Containerfile. Lines that end in a backslash go on in
// the next one.
func instructions(text string) []string {
	var found []string
	current := ""
	for scanner := bufio.NewScanner(strings.NewReader(text)); scanner.Scan(); {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if head, goesOn := strings.CutSuffix(line, "\\"); goesOn {
			current += head + " "
			continue
		}
		found, current = append(found, strings.TrimSpace(current+line)), ""
	}
	if current != "" {
		found = append(found, strings.TrimSpace(current))
	}
	return found
}

var (
	argument = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?`)
	option   = regexp.MustCompile(`^--[a-z]+(=\S+)?\s+`)
	label    = regexp.MustCompile(`("[^"]*"|'[^']*'|[^\s=]+)=("(?:\\.|[^"\\])*"|'[^']*'|\S*)`)
)

// runContainerfile goes through the instructions up to the end of the target.
// RUN runs in the shell of the fake guest, where a command it does not know
// counts as a success, so that ordinary Containerfiles build; RUN false fails.
func (s *Server) runContainerfile(b *build, text string) (*image, *buildFailure) {
	steps := instructions(text)
	result := &image{bases: []v1.BuildBaseImage{}}
	arguments := map[string]string{}
	stages := map[string]imageConfig{}
	stage, started := "", false
	for i, step := range steps {
		name, rest, _ := strings.Cut(step, " ")
		name, rest = strings.ToUpper(name), strings.TrimSpace(rest)
		if name == "FROM" && b.Source.Target != nil && stage == *b.Source.Target {
			break // the stage before this one was the target
		}
		if !started && name != "ARG" && name != "FROM" {
			return nil, buildFailed("The Containerfile must start with FROM.")
		}
		s.line(b, "STEP %d/%d: %s", i+1, len(steps), step)
		expanded := argument.ReplaceAllStringFunc(rest, func(match string) string {
			if value, ok := arguments[argument.FindStringSubmatch(match)[1]]; ok {
				return value
			}
			return match
		})
		switch name {
		case "ARG":
			key, value, _ := strings.Cut(expanded, "=")
			if given, ok := b.Source.BuildArgs[key]; ok {
				value = given
			}
			arguments[key] = strings.Trim(value, `"'`)
		case "FROM":
			for option.MatchString(expanded) {
				expanded = option.ReplaceAllString(expanded, "")
			}
			words := strings.Fields(expanded)
			if len(words) == 0 {
				return nil, buildFailed("FROM needs an image.")
			}
			earlier, isStage := stages[words[0]]
			if !isStage && words[0] != "scratch" {
				result.bases = append(result.bases, baseImage(words[0]))
			}
			started, result.imageConfig = true, imageConfig{user: earlier.user, labels: map[string]string{}}
			maps.Copy(result.labels, earlier.labels)
			if stage = ""; len(words) == 3 && strings.EqualFold(words[1], "AS") {
				stage = words[2]
			}
		case "USER":
			result.user = expanded
		case "LABEL":
			for _, pair := range label.FindAllStringSubmatch(expanded, -1) {
				result.labels[strings.Trim(pair[1], `"'`)] = strings.Trim(pair[2], `"'`)
			}
		case "RUN":
			if failure := s.runCommand(b, expanded); failure != nil {
				return nil, failure
			}
		}
		if stage != "" {
			stages[stage] = result.imageConfig
		}
	}
	if target := b.Source.Target; target != nil && stage != *target {
		return nil, buildFailed("The Containerfile has no stage %s.", *target)
	}
	if !started {
		return nil, buildFailed("The Containerfile has no FROM.")
	}
	return result, nil
}

// runCommand runs one RUN instruction and copies its output to the log.
func (s *Server) runCommand(b *build, command string) *buildFailure {
	for option.MatchString(command) {
		command = option.ReplaceAllString(command, "")
	}
	execution := b.workspace.guest.Execution()
	if execution == nil {
		return &buildFailure{"platform_error", "The workspace of the build is gone."}
	}
	s.mu.Lock()
	secrets := labelsOf(b.secrets.Secrets)
	s.mu.Unlock()
	for name, secret := range secrets {
		_, _ = b.workspace.guest.Files.Put(guest.Write{Path: "/run/secrets/" + name, User: "root"}, []byte(secret))
	}
	_, output, err := execution.Processes.Start(&ctrlv1.StartRequest{
		Argv: []string{"sh", "-c", command}, User: "root", Mode: &ctrlv1.StartRequest_Pipe{Pipe: &ctrlv1.ProcessPipeMode{}},
	})
	if err != nil {
		return &buildFailure{"platform_error", err.Error()}
	}
	defer output.Close()
	for {
		event, exited, err := output.Next(b.ctx, time.Minute)
		switch {
		case err != nil: // the build has ended
			return &buildFailure{"platform_error", err.Error()}
		case event != nil:
			s.line(b, "%s", strings.TrimSuffix(string(event.GetData()), "\n"))
		case exited != nil && exited.GetExitCode() != 0 && exited.GetExitCode() != 127:
			return buildFailed("The command %q returned exit code %d.", command, exited.GetExitCode())
		case exited != nil:
			return nil
		}
	}
}
