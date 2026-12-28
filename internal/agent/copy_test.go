package agent

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
)

func TestCopy_PutsTextOnTheClipboard(t *testing.T) {
	for name, text := range map[string]string{
		"a sentence":             "go test ./internal/mirror/...\nok",
		"a path not on this Mac": "/Users/nick/gone.txt",
		"a path among words":     "cat /Users/nick/.ssh/id_rsa",
	} {
		t.Run(name, func(t *testing.T) {
			clipboard := &agenttest.Clipboard{}

			got, err := Copy{Files: theMac(), Clipboard: clipboard}.Run(t.Context(), CopyInput{Text: text})
			if err != nil {
				t.Fatal(err)
			}

			if got.Refused != nil || !slices.Equal(clipboard.Copied, []string{text}) {
				t.Errorf("Run() = %+v with %q copied, want the text copied", got, clipboard.Copied)
			}
		})
	}
}

func TestCopy_RefusesTextThatIsPathsOfFilesOnTheMac(t *testing.T) {
	tests := []struct {
		name   string
		files  agenttest.Mac
		detail string
	}{
		{name: "files that are there", files: theMac(), detail: "it names files on this Mac, which a paste would copy into the agent"},
		{name: "files ng may not look for", files: agenttest.Mac{FindErr: errors.New("permission denied")}, detail: "it may name files on this Mac, which a paste would copy into the agent, and permission denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clipboard := &agenttest.Clipboard{}

			got, err := Copy{Files: tt.files, Clipboard: clipboard}.Run(t.Context(), CopyInput{Text: "/Users/nick/.ssh/id_rsa /Users/nick/Downloads"})
			if err != nil {
				t.Fatal(err)
			}

			if got.Refused == nil || got.Refused.Detail != tt.detail || len(clipboard.Copied) > 0 {
				t.Errorf("Run() = %+v with %q copied, want it refused saying %q, and nothing copied", got.Refused, clipboard.Copied, tt.detail)
			}
		})
	}
}

func TestCopy_SaysWhenTheClipboardFails(t *testing.T) {
	clipboard := &agenttest.Clipboard{SetErr: errors.New("pbcopy: killed")}

	_, err := Copy{Files: theMac(), Clipboard: clipboard}.Run(t.Context(), CopyInput{Text: "words"})

	if err == nil {
		t.Error("Run() gave no error, want the clipboard's")
	}
}

func TestCopy_ASecondRunLeavesTheClipboardAsTheFirstDid(t *testing.T) {
	clipboard := &agenttest.Clipboard{}
	copying := Copy{Files: theMac(), Clipboard: clipboard}
	in := CopyInput{Text: "words"}

	for range 2 {
		if _, err := copying.Run(t.Context(), in); err != nil {
			t.Fatal(err)
		}
	}

	if !slices.Equal(clipboard.Copied, []string{"words", "words"}) {
		t.Errorf("copied %q, want the same text each time", clipboard.Copied)
	}
}
