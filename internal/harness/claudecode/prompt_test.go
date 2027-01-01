package claudecode

import (
	"testing"

	"github.com/northgain/cli/internal/harness/harnesstest"
)

func TestPrompt_ReadsWhatWasTypedAndNotSent(t *testing.T) {
	harnesstest.CheckPrompts(t, Harness{}, map[string]string{
		"empty": "empty", "working": "empty", "queued": "empty", "narrow-empty": "empty",
		"draft": "draft", "beside": "draft", "bash": "draft", "pasted-lines": "draft", "pasted-long": "draft",
		"stashed": "empty", "command": "draft", "help": "empty", "narrow-stashed": "draft", "plan": "draft", "manual": "draft",
		"line": "line", "narrow-line": "line",
		"question": "not found",
	})
}

func TestPrompt_StashIsFreeOnlyWhenTheScreenProvesItAndTheDraftComesBack(t *testing.T) {
	for file, want := range map[string]bool{
		"empty": true, "draft": true, "narrow-empty": true, "pasted-lines": true, "plan": true, "manual": true,
		"stashed": false, "narrow-stashed": false, "help": false, "command": false, "bash": false, "question": false,
	} {
		t.Run(file, func(t *testing.T) {
			if got := harnesstest.Prompt(t, Harness{}, file).StashFree(); got != want {
				t.Errorf("StashFree() = %t, want %t", got, want)
			}
		})
	}
}
