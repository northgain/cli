// Package source is ng's own source, which the hub's image is compiled from, and holds the checks that span the repo:
// imports follow ARCHITECTURE.md, pinned versions agree, scripts/deploy releases only what it should, and the README installs what it releases.
package source

import (
	"embed"
	"io/fs"
)

// Tests and testdata come too, as go:embed cannot leave them out; the hub's image drops them.
//
//go:embed source.go go.mod go.sum cmd internal
var files embed.FS

// Files is every file the ng program is built from, by its path from the module's root.
func Files() fs.FS {
	return files
}
