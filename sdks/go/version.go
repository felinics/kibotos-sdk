package kibotos

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var versionFile string

// Version is the version of this SDK.
var Version = strings.TrimSpace(versionFile)
