package agent

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// Clipboard is the Mac's clipboard.
type Clipboard interface {
	// ReadPicture returns the picture on the clipboard as a PNG, and false when it holds none.
	ReadPicture(ctx context.Context) ([]byte, bool, error)
	SetText(ctx context.Context, text string) error
}

// Copy puts text selected in an agent's session on the Mac's clipboard.
type Copy struct {
	Files     MacFiles
	Clipboard Clipboard
}

// CopyInput is the text selected.
type CopyInput struct {
	Text string
}

// CopyResult says why nothing was copied when the text was refused.
type CopyResult struct {
	Refused *ng.Diagnostic
}

// Run refuses text that a paste would turn into files copied into an agent, so an agent cannot draw the path of a secret for the user to copy and paste back.
// Text whose paths ng may not look up is refused too, since ng cannot tell.
func (c Copy) Run(ctx context.Context, in CopyInput) (CopyResult, error) {
	if paths, ok := ng.DroppedPaths(in.Text); ok {
		_, onMac, err := findOnMac(ctx, c.Files, paths)
		refused := &ng.Diagnostic{Severity: ng.SeverityError, Reason: ng.ReasonUnusable, Summary: "ng did not copy it"}
		switch {
		case err != nil:
			refused.Detail = "it may name files on this Mac, which a paste would copy into the agent, and " + err.Error()
			return CopyResult{Refused: refused}, nil
		case onMac:
			refused.Detail = "it names files on this Mac, which a paste would copy into the agent"
			return CopyResult{Refused: refused}, nil
		}
	}
	return CopyResult{}, c.Clipboard.SetText(ctx, in.Text) //nolint:wrapcheck // the adapter says what it was doing
}
