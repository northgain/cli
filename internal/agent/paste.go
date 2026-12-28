package agent

import (
	"context"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Paste turns a paste of files dropped on the terminal into the same files in an agent's container.
type Paste struct {
	Files MacFiles
	Drops Drops
	Now   func() time.Time
}

// PasteInput is the agent pasted to, and what was pasted.
type PasteInput struct {
	Agent ng.Agent
	Text  string
}

// PasteResult is what to send the agent. When ng refused the files, it is the text as it was, and Refused says why.
type PasteResult struct {
	Text    string
	Refused *ng.Diagnostic
}

// Run copies the files only when the text is wholly paths of what is on this Mac, and gives their paths in the container.
// Any other text, and any that fails, is given back as it was.
func (p Paste) Run(ctx context.Context, in PasteInput) (PasteResult, error) {
	asItWas := PasteResult{Text: in.Text}
	paths, ok := ng.DroppedPaths(in.Text)
	if !ok {
		return asItWas, nil
	}
	found, onMac, err := findOnMac(ctx, p.Files, paths)
	if err != nil || !onMac {
		return asItWas, err
	}
	folder := ng.DropFolder(p.Now())
	files, refused := ng.PlanDrop(folder, found)
	if refused != nil {
		asItWas.Refused = refused
		return asItWas, nil
	}
	copies := make([]dropped, len(files))
	for i, f := range files {
		content, err := p.Files.Read(ctx, f.From, ng.MostDropped)
		if err != nil {
			return asItWas, err //nolint:wrapcheck // the adapter names the file
		}
		copies[i] = dropped{to: f.To, content: content}
	}
	text, err := dropIn(ctx, p.Drops, in.Agent, folder, copies)
	if err != nil {
		return asItWas, err
	}
	return PasteResult{Text: text}, nil
}
