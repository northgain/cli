package agent

import (
	"context"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Screenshot copies the picture on the Mac's clipboard into an agent's container.
type Screenshot struct {
	Clipboard Clipboard
	Drops     Drops
	Now       func() time.Time
}

// ScreenshotInput is the agent the picture is for.
type ScreenshotInput struct {
	Agent ng.Agent
}

// ScreenshotResult is the picture's path in the container, written to paste. It is empty when there is nothing to paste:
// the clipboard held no picture, or ng refused it, as Refused says.
type ScreenshotResult struct {
	Text    string
	Refused *ng.Diagnostic
}

// Run copies nothing when the clipboard holds no picture.
func (s Screenshot) Run(ctx context.Context, in ScreenshotInput) (ScreenshotResult, error) {
	picture, found, err := s.Clipboard.ReadPicture(ctx)
	if err != nil || !found {
		return ScreenshotResult{}, err //nolint:wrapcheck // the adapter says what it was doing
	}
	if refused := ng.DropTooLarge("the screenshot", int64(len(picture))); refused != nil {
		return ScreenshotResult{Refused: refused}, nil
	}
	folder := ng.DropFolder(s.Now())
	text, err := dropIn(ctx, s.Drops, in.Agent, folder, []dropped{{to: folder + "/" + ng.ScreenshotName, content: string(picture)}})
	if err != nil {
		return ScreenshotResult{}, err
	}
	return ScreenshotResult{Text: text}, nil
}
