// Package macfile reads the files on this Mac that the user hands an agent or points ng at.
package macfile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"

	"github.com/northgain/cli/internal/ng"
)

// Files is every file on this Mac, each named by its absolute path.
type Files struct{}

// Find describes what is at path without following a link, and is false when nothing is there.
func (Files) Find(_ context.Context, path string) (ng.MacFile, bool, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ng.MacFile{}, false, nil
	case err != nil:
		return ng.MacFile{}, false, fmt.Errorf("look for %s: %w", path, err)
	}
	return ng.MacFile{Path: path, Mode: info.Mode(), Size: info.Size()}, true, nil
}

// Read returns a plain file of at most most bytes. It opens no link, and never waits on a pipe, so what it checks is what it reads.
func (Files) Read(_ context.Context, path string, most int64) (string, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	defer file.Close() //nolint:errcheck // only read
	info, err := file.Stat()
	switch {
	case err != nil:
		return "", fmt.Errorf("read %s: %w", path, err)
	case !info.Mode().IsRegular():
		return "", fmt.Errorf("read %s: it is not a plain file", path)
	}
	content, err := io.ReadAll(io.LimitReader(file, most+1))
	switch {
	case err != nil:
		return "", fmt.Errorf("read %s: %w", path, err)
	case int64(len(content)) > most:
		return "", fmt.Errorf("read %s: it is over %d bytes", path, most)
	}
	return string(content), nil
}
