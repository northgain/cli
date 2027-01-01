package claudecode

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/northgain/cli/internal/harness/harnesstest"
)

func TestPrompt_ReadsWhatWasTypedAndNotSent(t *testing.T) {
	harnesstest.CheckPrompts(t, Harness{}, map[string]string{
		"empty": "empty", "working": "empty", "queued": "empty", "narrow-empty": "empty",
		"draft": "draft", "beside": "draft", "bash": "draft", "pasted-lines": "draft", "pasted-long": "draft",
		"stashed": "empty", "command": "draft", "help": "empty", "narrow-stashed": "draft",
		"line": "line", "narrow-line": "line",
		"question": "not found",
	})
}

func TestPrompt_StashIsFreeOnlyWhenTheScreenProvesItAndTheDraftComesBack(t *testing.T) {
	for file, want := range map[string]bool{
		"empty": true, "draft": true, "narrow-empty": true, "pasted-lines": true,
		"stashed": false, "narrow-stashed": false, "help": false, "command": false, "bash": false, "question": false,
	} {
		t.Run(file, func(t *testing.T) {
			screen, err := os.ReadFile(filepath.Join("testdata", "prompt", file+".txt"))
			if err != nil {
				t.Fatal(err)
			}

			if got := (Harness{}).Prompt(string(screen)).StashFree(); got != want {
				t.Errorf("StashFree() = %t, want %t", got, want)
			}
		})
	}
}
