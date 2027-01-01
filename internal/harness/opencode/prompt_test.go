package opencode

import (
	"testing"

	"github.com/northgain/cli/internal/harness/harnesstest"
)

func TestPrompt_ReadsWhatWasTypedAndNotSent(t *testing.T) {
	harnesstest.CheckPrompts(t, Harness{}, map[string]string{
		"empty": "empty", "working": "empty", "queued": "empty", "narrow-empty": "empty", "wide-empty": "empty",
		"draft": "draft", "beside": "draft", "slash": "draft", "pasted-lines": "draft", "pasted-long": "draft", "wide-draft": "draft",
		"line": "line", "narrow-line": "line",
		"question": "not found", "shell": "not found",
	})
}
