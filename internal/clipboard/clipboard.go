// Package clipboard reads and writes the Mac's clipboard.
package clipboard

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/command"
)

const (
	osascript = "/usr/bin/osascript"
	pbcopy    = "/usr/bin/pbcopy"
	// pictureStart and pictureEnd are around the hex of a PNG that AppleScript returns.
	pictureStart = "«data PNGf"
	pictureEnd   = "»"
	// readPicture is AppleScript that returns the clipboard's PNG, and nothing when the clipboard holds none, which is error -1700.
	readPicture = "try\n\treturn the clipboard as «class PNGf»\non error number -1700\n\treturn \"\"\nend try"
)

type runner interface {
	RunWithOptions(ctx context.Context, opts command.Options, name string, args ...string) (command.Result, error)
}

// Mac is the Mac's clipboard, reached through osascript and pbcopy.
type Mac struct {
	runner runner
}

// New returns the clipboard, reached through r.
func New(r runner) Mac {
	return Mac{runner: r}
}

// ReadPicture returns the picture on the clipboard as a PNG, and false when the clipboard holds none.
func (m Mac) ReadPicture(ctx context.Context) ([]byte, bool, error) {
	result, err := m.runner.RunWithOptions(ctx, command.Options{KeepAll: true}, osascript, "-e", readPicture)
	if err != nil {
		return nil, false, fmt.Errorf("read the picture on the clipboard: %w", result.Explain(err))
	}
	out := strings.TrimSpace(result.Stdout)
	if out == "" {
		return nil, false, nil
	}
	data, isPicture := strings.CutPrefix(out, pictureStart)
	data, ended := strings.CutSuffix(data, pictureEnd)
	if !isPicture || !ended {
		return nil, false, errors.New("read the picture on the clipboard: osascript returned something else")
	}
	picture, err := hex.DecodeString(data)
	if err != nil {
		return nil, false, fmt.Errorf("read the picture on the clipboard: %w", err)
	}
	return picture, true, nil
}

// SetText puts text on the clipboard.
func (m Mac) SetText(ctx context.Context, text string) error {
	// pbcopy reads its input in the locale's encoding, and without one it garbles all that is not ASCII.
	opts := command.Options{Input: text, Env: map[string]string{"LANG": "en_US.UTF-8"}}
	if result, err := m.runner.RunWithOptions(ctx, opts, pbcopy); err != nil {
		return fmt.Errorf("copy to the clipboard: %w", result.Explain(err))
	}
	return nil
}
