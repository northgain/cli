package agent

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func droppedAt() time.Time { return time.Date(2026, 12, 28, 10, 18, 4, 0, time.UTC) }

const dropFolder = "/home/agent/drops/20261228-101804.000000000"

func theMac() agenttest.Mac {
	return agenttest.Mac{
		Files:   map[string]string{"/Users/nick/My Shot.png": "png", "/Users/nick/notes.txt": "notes", "/Users/nick/.ssh/id_rsa": "private"},
		Folders: []string{"/Users/nick/Downloads"},
		Links:   []string{"/Users/nick/link-to-secret"},
	}
}

func pasting(d *agenttest.Docker) Paste {
	return Paste{Files: theMac(), Drops: d, Now: droppedAt}
}

func TestPaste_CopiesTheFilesAPasteNamesAndPastesTheirPathsInTheAgent(t *testing.T) {
	d := &agenttest.Docker{}

	got, err := pasting(d).Run(t.Context(), PasteInput{Agent: agenttest.Scratch(), Text: `/Users/nick/My\ Shot.png /Users/nick/notes.txt `})
	if err != nil {
		t.Fatal(err)
	}

	if want := dropFolder + `/My\ Shot.png ` + dropFolder + "/notes.txt"; got.Text != want || got.Refused != nil {
		t.Errorf("Run() = %+v, want the text %q", got, want)
	}
	if want := []string{"write-home " + agenttest.Scratch().Container() + " " + dropFolder}; !slices.Equal(d.Calls, want) {
		t.Errorf("calls = %q, want %q", d.Calls, want)
	}
	want := []ng.AgentFile{
		{Path: "drops/20261228-101804.000000000/My Shot.png", Content: "png"},
		{Path: "drops/20261228-101804.000000000/notes.txt", Content: "notes"},
	}
	if !slices.Equal(d.Files, want) {
		t.Errorf("files = %+v, want %+v", d.Files, want)
	}
}

func TestPaste_PassesUnchangedTextThatIsNotWhollyFilesOnTheMac(t *testing.T) {
	for name, text := range map[string]string{
		"a sentence":                "look at /Users/nick/notes.txt",
		"a path not on this Mac":    "/Users/nick/gone.txt",
		"one of two not on the Mac": "/Users/nick/notes.txt /Users/nick/gone.txt",
	} {
		t.Run(name, func(t *testing.T) {
			d := &agenttest.Docker{}

			got, err := pasting(d).Run(t.Context(), PasteInput{Agent: agenttest.Scratch(), Text: text})
			if err != nil {
				t.Fatal(err)
			}

			if got.Text != text || got.Refused != nil || len(d.Calls) > 0 {
				t.Errorf("Run() = %+v with calls %q, want the text as it was and nothing copied", got, d.Calls)
			}
		})
	}
}

func TestPaste_RefusesWhatIsNotAPlainFileAndPastesTheTextAsItWas(t *testing.T) {
	for name, text := range map[string]string{"a folder": "/Users/nick/Downloads", "a link": "/Users/nick/notes.txt /Users/nick/link-to-secret"} {
		t.Run(name, func(t *testing.T) {
			d := &agenttest.Docker{}

			got, err := pasting(d).Run(t.Context(), PasteInput{Agent: agenttest.Scratch(), Text: text})
			if err != nil {
				t.Fatal(err)
			}

			if got.Text != text || got.Refused == nil || got.Refused.Reason != ng.ReasonUnusable || len(d.Calls) > 0 {
				t.Errorf("Run() = %+v with calls %q, want the text as it was, why, and nothing copied", got, d.Calls)
			}
		})
	}
}

func TestPaste_AFailedCopyPastesTheTextAsItWas(t *testing.T) {
	grown := theMac()
	grown.Files["/Users/nick/notes.txt"] = string(make([]byte, ng.MostDropped+1))
	tests := []struct {
		name  string
		paste Paste
	}{
		{name: "docker fails", paste: Paste{Files: theMac(), Drops: &agenttest.Docker{WriteErr: errors.New("no such container")}, Now: droppedAt}},
		{name: "ng may not look for the files", paste: Paste{Files: agenttest.Mac{FindErr: errors.New("permission denied")}, Drops: &agenttest.Docker{}, Now: droppedAt}},
		{name: "a file that grew too large to read", paste: Paste{Files: grownMac{grown}, Drops: &agenttest.Docker{}, Now: droppedAt}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.paste.Run(t.Context(), PasteInput{Agent: agenttest.Scratch(), Text: "/Users/nick/notes.txt"})

			if err == nil || got.Text != "/Users/nick/notes.txt" {
				t.Errorf("Run() = %+v, %v, want the text as it was and an error", got, err)
			}
		})
	}
}

func TestPaste_EachPasteIsANewFolder(t *testing.T) {
	d := &agenttest.Docker{}
	paste := pasting(d)
	now := droppedAt()
	paste.Now = func() time.Time { now = now.Add(time.Millisecond); return now }
	in := PasteInput{Agent: agenttest.Scratch(), Text: "/Users/nick/notes.txt"}

	first, err := paste.Run(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := paste.Run(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}

	if first.Text == second.Text || len(d.Calls) != 2 || d.Calls[0] == d.Calls[1] {
		t.Errorf("two pastes gave %q and %q with calls %q, want two folders", first.Text, second.Text, d.Calls)
	}
}

// grownMac is a Mac whose files were small when found and have grown since.
type grownMac struct{ agenttest.Mac }

func (g grownMac) Find(ctx context.Context, path string) (ng.MacFile, bool, error) {
	file, found, err := g.Mac.Find(ctx, path)
	file.Size = 1
	return file, found, err //nolint:wrapcheck // a fake stands for the adapter, which names the path
}
