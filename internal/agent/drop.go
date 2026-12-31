package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// Drops writes files into an agent's home.
type Drops interface {
	WriteHome(ctx context.Context, container, dir string, files []ng.AgentFile) error
}

// MacFiles is the files on this Mac, each named by its absolute path.
type MacFiles interface {
	// Find describes what is at path without following a link, and is false when nothing is there.
	Find(ctx context.Context, path string) (ng.MacFile, bool, error)
	// Read returns a plain file of at most most bytes, opening no link.
	Read(ctx context.Context, path string, most int64) (string, error)
}

// findOnMac is false when one of the paths has nothing on this Mac.
func findOnMac(ctx context.Context, files MacFiles, paths []string) ([]ng.MacFile, bool, error) {
	found := make([]ng.MacFile, 0, len(paths))
	for _, p := range paths {
		file, there, err := files.Find(ctx, p)
		if err != nil || !there {
			return nil, false, err //nolint:wrapcheck // the adapter names the path
		}
		found = append(found, file)
	}
	return found, true, nil
}

// dropped is a file a drop copies: its path in the agent's container, and what it holds.
type dropped struct {
	to, content string
}

// dropIn writes the files into folder in the agent's home, and gives their paths there written to paste.
func dropIn(ctx context.Context, drops Drops, to ng.Agent, folder string, files []dropped) (string, error) {
	written := make([]ng.AgentFile, len(files))
	inAgent := make([]string, len(files))
	for i, f := range files {
		inHome, ok := ng.InHome(f.to)
		if !ok {
			return "", fmt.Errorf("copy into %s: %s is not in its home", to.Named(), f.to)
		}
		written[i] = ng.AgentFile{Path: inHome, Content: f.content}
		inAgent[i] = f.to
	}
	if err := drops.WriteHome(ctx, to.Container(), folder, written); err != nil {
		return "", fmt.Errorf("copy into %s: %w", to.Named(), err)
	}
	return ng.PastedPaths(inAgent), nil
}
