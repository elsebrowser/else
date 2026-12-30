// Package version holds the release version shared by the CLI and the app.
package version

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var file string

// Number is the release version, such as 0.1.0. mac/scripts/build-info.sh puts the
// same file's contents in the app's Info.plist.
var Number = strings.TrimSpace(file)
