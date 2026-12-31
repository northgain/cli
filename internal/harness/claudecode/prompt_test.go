package claudecode

import (
	"testing"

	"github.com/northgain/cli/internal/harness/harnesstest"
)

func TestPrompt_ReadsWhatWasTypedAndNotSent(t *testing.T) {
	harnesstest.CheckPrompts(t, Harness{}, map[string]string{
		"empty": "empty", "working": "empty", "queued": "empty", "narrow-empty": "empty",
		"draft": "draft", "beside": "draft", "bash": "draft", "pasted-lines": "draft", "pasted-long": "draft",
		"line": "line", "narrow-line": "line",
		"question": "not found",
	})
}
