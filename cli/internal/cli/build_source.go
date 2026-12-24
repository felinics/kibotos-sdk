package cli

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

// buildFlags are the flags of the commands that build a template or Pack.
type buildFlags struct {
	file, target, image string
	args                []string
	secrets, logins     []string
	noCache             bool

	displayName, description, zone string
	tags                           []string
	user, shell                    string
	addUser                        bool

	vcpus        int
	memory, disk string
	noWait       bool
}

func (f *buildFlags) register(cmd *cobra.Command, kind *catalogKind, revision bool) {
	flags := cmd.Flags()
	flags.StringVarP(&f.file, "file", "f", "", "Containerfile inside the directory (default: Containerfile or Dockerfile)")
	flags.StringVar(&f.target, "target", "", "Stage of the Containerfile to build (default: the last one)")
	flags.StringArrayVar(&f.args, "build-arg", nil, "Value of an ARG instruction as KEY=VALUE, or KEY to take it from the environment (repeatable; stays visible in the image)")
	flags.StringArrayVar(&f.secrets, "secret", nil, "Secret for RUN --mount=type=secret: NAME to read the environment variable NAME, id=NAME,env=VAR or id=NAME,src=FILE (repeatable)")
	flags.BoolVar(&f.noCache, "no-cache", false, "Run every step again")
	flags.StringVar(&f.image, "image", "", "Convert this image instead of building a directory, for example "+kind.exampleImage)
	flags.StringArrayVar(&f.logins, "registry-login", nil, "Account of a private registry: registry=HOST,username=NAME with env=VAR, src=FILE or src=- for the password (repeatable)")
	if revision {
		flags.StringVar(&f.displayName, "display-name", "", "New display name of the "+kind.noun)
		flags.StringVar(&f.description, "description", "", "New description of the "+kind.noun)
	} else {
		flags.StringVar(&f.displayName, "display-name", "", "Display name of the "+kind.noun+" (default: name of the directory or image)")
		flags.StringVar(&f.description, "description", "", "Description of the "+kind.noun+" (default: display name)")
		flags.StringVarP(&f.zone, "zone", "z", "", "Zone to build in and to create the "+kind.noun+" in")
	}
	flags.StringArrayVar(&f.tags, "tag", nil, "Tag to move to the new revision (repeatable)")
	if kind == templateKind {
		flags.StringVar(&f.user, "user", "", "Account processes run as (default: the one the image names); an image that runs as root needs --add-user as well")
		flags.BoolVar(&f.addUser, "add-user", false, "Add the account \"user\" to an image that would run as root, which a template cannot")
		flags.StringVar(&f.shell, "shell", "", "Absolute path of the shell (default /bin/sh)")
	}
	flags.IntVar(&f.vcpus, "builder-vcpus", 0, "vCPUs of the workspace the build runs in (default 2)")
	flags.StringVar(&f.memory, "builder-memory", "", "Memory of the workspace the build runs in, for example 4Gi (default 3Gi)")
	flags.StringVar(&f.disk, "builder-disk", "", "Disk of the workspace the build runs in, for example 40Gi (default 16Gi; large images need more)")
	flags.BoolVar(&f.noWait, "no-wait", false, "Return once the build has started and print the build")
}

// buildPlan is a build that is ready to be sent: the requests that create and
// start it, and the source unless it is an image.
type buildPlan struct {
	request kibotos.CreateBuildRequest
	start   kibotos.StartBuildRequest
	dir     string // a directory to send
	archive string // or a tar file, "-" for stdin
	name    string // what a new template or Pack is called by default
}

// plan checks the flags and the source, without a request to Kibotos. source is
// the path argument.
func (f *buildFlags) plan(a *App, cmd *cobra.Command, kind *catalogKind, source string) (*buildPlan, error) {
	for _, name := range []string{"file", "target", "image", "zone", "user", "shell", "display-name", "description"} {
		if cmd.Flags().Lookup(name) == nil {
			continue
		}
		value, _ := cmd.Flags().GetString(name)
		if err := validateNonEmptyFlag(cmd, name, value); err != nil {
			return nil, err
		}
	}
	if err := validateTagFlags(f.tags); err != nil {
		return nil, err
	}
	for _, text := range []struct {
		flag, value string
		check       func(string) error
	}{{"display-name", f.displayName, checkDisplayName}, {"description", f.description, checkDescription}} {
		if text.value != "" {
			if err := text.check(text.value); err != nil {
				return nil, usageErrorWithHint("Pass a valid --"+text.flag+" value.", "--%s: %v", text.flag, err)
			}
		}
	}
	plan := &buildPlan{request: kibotos.CreateBuildRequest{
		Kind: kind.build, DisplayName: f.displayName, Description: f.description, Zone: f.zone, Tags: f.tags,
		User: f.user, AddUser: f.addUser, Shell: f.shell,
	}}
	if err := f.resources(cmd, &plan.request.BuilderResources); err != nil {
		return nil, err
	}
	if err := f.source(cmd, plan, source); err != nil {
		return nil, err
	}
	var err error
	if plan.request.Source.BuildArgs, err = f.buildArgs(a.envLookup); err != nil {
		return nil, err
	}
	stdin := &stdinUse{taken: plan.archive == "-"}
	if plan.start.Secrets, err = f.buildSecrets(a, stdin); err != nil {
		return nil, err
	}
	if plan.start.RegistryLogins, err = f.registryLogins(a, stdin); err != nil {
		return nil, err
	}
	if plan.archive == "-" && a.stdinIsTerminal() {
		return nil, usageErrorWithHint("Pipe a tar file, for example `git archive HEAD | "+cmd.CommandPath()+" -`, or pass a directory.", "cannot read a tar file from the terminal")
	}
	return plan, nil
}

func (f *buildFlags) resources(cmd *cobra.Command, resources *kibotos.Resources) error {
	if cmd.Flags().Changed("builder-vcpus") {
		if f.vcpus < 1 {
			return usageError("--builder-vcpus must be greater than zero")
		}
		resources.Vcpus = f.vcpus
	}
	for _, size := range []struct {
		flag, value string
		mib         *int
	}{{"builder-memory", f.memory, &resources.MemoryMib}, {"builder-disk", f.disk, &resources.DiskMib}} {
		if !cmd.Flags().Changed(size.flag) {
			continue
		}
		mib, err := parseSizeMiB(size.value, size.flag)
		if err != nil {
			return err
		}
		*size.mib = mib
	}
	return nil
}

// source finds out what to build: an image, a directory or a tar file.
func (f *buildFlags) source(cmd *cobra.Command, plan *buildPlan, source string) error {
	request := &plan.request.Source
	if f.image != "" {
		if source != "" {
			return usageErrorWithHint("Pass a path to build a directory, or --image to convert an image.", "--image cannot be combined with a path")
		}
		for _, flag := range []string{"file", "target", "build-arg", "secret", "no-cache"} {
			if cmd.Flags().Changed(flag) {
				return usageErrorWithHint("Omit --"+flag+", or build a directory whose Containerfile starts with FROM "+f.image+".", "--%s cannot be combined with --image", flag)
			}
		}
		request.Type, request.Image = kibotos.BuildSourceTypeImage, f.image
		name, _, _ := strings.Cut(path.Base(f.image), "@")
		plan.name, _, _ = strings.Cut(name, ":")
		return nil
	}
	if source == "" {
		source = "."
	}
	request.Type, request.Containerfile, request.Target, request.NoCache = kibotos.BuildSourceTypeArchive, f.file, f.target, f.noCache
	if source == "-" {
		plan.archive = "-"
		return nil
	}
	info, err := os.Stat(source)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return usageErrorWithHint("Pass a directory with a Containerfile, or --image to convert an image.", "%q does not exist", source)
	case err != nil:
		return usageError("cannot read %q: %v", source, err)
	case !info.IsDir():
		plan.archive = source
		plan.name, _, _ = strings.Cut(filepath.Base(source), ".")
		return nil
	}
	plan.dir = source
	if abs, err := filepath.Abs(source); err == nil && filepath.Dir(abs) != abs {
		plan.name = filepath.Base(abs)
	}
	request.Containerfile, err = findContainerfile(source, f.file)
	return err
}

// findContainerfile returns the path of the Containerfile inside dir. --file
// names it from there or, as in other build tools, from the current directory.
func findContainerfile(dir, file string) (string, error) {
	isFile := func(name string) bool {
		info, err := os.Stat(name)
		return err == nil && !info.IsDir()
	}
	if file == "" {
		for _, name := range []string{"Containerfile", "Dockerfile"} {
			if isFile(filepath.Join(dir, name)) {
				return name, nil
			}
		}
		return "", usageErrorWithHint("Add one, name it with --file, or convert an existing image with --image.", "there is no Containerfile or Dockerfile in %q", dir)
	}
	if filepath.IsLocal(file) && isFile(filepath.Join(dir, file)) {
		return path.Clean(filepath.ToSlash(file)), nil
	}
	if isFile(file) {
		root, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		abs, err := filepath.Abs(file)
		if err != nil {
			return "", err
		}
		if inside, err := filepath.Rel(root, abs); err == nil && filepath.IsLocal(inside) {
			return filepath.ToSlash(inside), nil
		}
		return "", usageErrorWithHint("Only the directory is sent. Move the file into it, or build a directory that contains both.", "--file %q is not inside %q", file, dir)
	}
	return "", usageErrorWithHint("Pass the path of the Containerfile inside the directory.", "--file %q does not exist in %q", file, dir)
}

func (f *buildFlags) buildArgs(env func(string) string) (map[string]string, error) {
	args := map[string]string{}
	for _, arg := range f.args {
		key, value, ok := strings.Cut(arg, "=")
		if key == "" {
			return nil, usageErrorWithHint("Pass --build-arg KEY=VALUE.", "--build-arg needs a name")
		}
		if !ok {
			if value = env(key); value == "" {
				return nil, usageErrorWithHint("Set the variable, or pass --build-arg "+key+"=VALUE.", "--build-arg %s: the environment variable is not set", key)
			}
		}
		args[key] = value
	}
	if len(args) == 0 {
		return nil, nil
	}
	return args, nil
}

// parseSourceSpec reads "key=value,key=value". It never repeats a value in an
// error, because it may be a secret.
func parseSourceSpec(flag, spec string, known ...string) (map[string]string, error) {
	fields := map[string]string{}
	for field := range strings.SplitSeq(spec, ",") {
		key, value, ok := strings.Cut(field, "=")
		if !ok || !slices.Contains(known, key) {
			return nil, usageErrorWithHint("Use the fields "+strings.Join(known, ", ")+". Secret values are never passed on the command line.", "--%s has an unknown field", flag)
		}
		if value == "" {
			return nil, usageErrorWithHint("Give the field a value.", "--%s: %s is empty", flag, key)
		}
		if _, twice := fields[key]; twice {
			return nil, usageErrorWithHint("Repeat the flag instead.", "--%s: %s is given twice", flag, key)
		}
		fields[key] = value
	}
	if fields["env"] != "" && fields["src"] != "" {
		return nil, usageErrorWithHint("Use one of env and src.", "--%s has two sources", flag)
	}
	return fields, nil
}

func (f *buildFlags) buildSecrets(a *App, stdin *stdinUse) (map[string]string, error) {
	const hint = "Use --secret NAME to read an environment variable, --secret id=NAME,env=VAR or --secret id=NAME,src=FILE (src=- is stdin). Secret values are never passed on the command line."
	secrets := map[string]string{}
	for _, spec := range f.secrets {
		fields := map[string]string{"id": spec}
		if strings.ContainsAny(spec, "=,") {
			if !strings.Contains(","+spec, ",id=") {
				return nil, usageErrorWithHint(hint, "--secret does not take the value itself")
			}
			var err error
			if fields, err = parseSourceSpec("secret", spec, "id", "env", "src"); err != nil {
				return nil, err
			}
		}
		id := fields["id"]
		if id == "" {
			return nil, usageErrorWithHint(hint, "--secret needs the name of the secret")
		}
		if _, twice := secrets[id]; twice {
			return nil, usageErrorWithHint("Give each secret another name.", "--secret %s is given twice", id)
		}
		if fields["src"] == "" && fields["env"] == "" {
			fields["env"] = id
		}
		value, err := a.secretFrom("secret "+id, fields["env"], fields["src"], stdin)
		if err == nil {
			err = checkSecret("secret "+id, value)
		}
		if err != nil {
			return nil, err
		}
		secrets[id] = value
	}
	if len(secrets) == 0 {
		return nil, nil
	}
	return secrets, nil
}

func (f *buildFlags) registryLogins(a *App, stdin *stdinUse) ([]kibotos.RegistryLogin, error) {
	var logins []kibotos.RegistryLogin
	for _, spec := range f.logins {
		fields, err := parseSourceSpec("registry-login", spec, "registry", "username", "env", "src")
		if err != nil {
			return nil, err
		}
		login := kibotos.RegistryLogin{Registry: fields["registry"], Username: fields["username"]}
		if login.Registry == "" || login.Username == "" {
			return nil, usageErrorWithHint("Pass --registry-login registry=ghcr.io,username=NAME,env=VAR. Use docker.io for Docker Hub.", "--registry-login needs registry and username")
		}
		switch {
		case fields["env"] != "" || fields["src"] != "":
			login.Password, err = a.secretFrom("registry-login "+login.Registry, fields["env"], fields["src"], stdin)
			login.Password = strings.TrimRight(login.Password, "\r\n")
		case a.isInteractive():
			label := "Password of " + login.Username + " at " + login.Registry
			login.Password, err = a.prompter().Password(label, validateNonEmpty)
			err = hiddenInputError(err, "--registry-login", "Add env=VAR or src=FILE to --registry-login.")
		default:
			err = usageErrorWithHint("Add env=VAR, src=FILE or src=- (stdin) to --registry-login.", "--registry-login %s needs a password", login.Registry)
		}
		if err == nil {
			err = checkSecret("registry-login "+login.Registry, login.Password)
		}
		if err != nil {
			return nil, err
		}
		logins = append(logins, login)
	}
	return logins, nil
}

// stdinUse remembers that something reads stdin, which works only once.
type stdinUse struct{ taken bool }

// secretFrom reads a secret from an environment variable, a file, or stdin for
// the file "-".
func (a *App) secretFrom(flag, env, src string, stdin *stdinUse) (string, error) {
	if env != "" {
		value := a.envLookup(env)
		if value == "" {
			return "", usageErrorWithHint("Set the variable, or read the value from a file with src=FILE.", "--%s: the environment variable %s is not set", flag, env)
		}
		return value, nil
	}
	var raw []byte
	var err error
	if src == "-" {
		if stdin.taken {
			return "", usageErrorWithHint("Read the other value from an environment variable or a file.", "--%s: stdin is already used", flag)
		}
		stdin.taken = true
		raw, err = io.ReadAll(a.remainingStdin())
	} else {
		raw, err = os.ReadFile(src)
	}
	if err != nil {
		return "", usageError("--%s: %v", flag, err)
	}
	return string(raw), nil
}

// checkSecret refuses what Kibotos would refuse, before the build is created.
func checkSecret(flag, value string) error {
	if value == "" {
		return usageError("--%s: the value is empty", flag)
	}
	if utf8.RuneCountInString(strings.TrimSpace(value)) < 4 {
		return usageErrorWithHint("Kibotos hides secrets in the log, which needs at least 4 characters.", "--%s: the value is too short", flag)
	}
	return nil
}

// open returns the archive to upload.
func (p *buildPlan) open(ctx context.Context, a *App) (io.ReadCloser, error) {
	switch p.archive {
	case "":
		reader, writer := io.Pipe()
		go func() {
			root, err := os.OpenRoot(p.dir)
			if err == nil {
				err = kibotos.ArchiveDir(ctx, writer, root.FS(), p.request.Source.Containerfile)
				root.Close()
			}
			writer.CloseWithError(err)
		}()
		return reader, nil
	case "-":
		return io.NopCloser(a.remainingStdin()), nil
	}
	return os.Open(p.archive)
}
