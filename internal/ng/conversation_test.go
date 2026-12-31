package ng

import (
	"reflect"
	"strings"
	"testing"
)

func TestLogEntries_KeepWordsWholeAndCutEachToolToOneLineAndTenLinesOfOutput(t *testing.T) {
	long := strings.Repeat("x", 120)
	tests := []struct {
		name    string
		turn    Turn
		secrets []string
		want    LogEntry
	}{
		{
			name: "words, whole",
			turn: Turn{Words: &Words{Speaker: SpeakerAgent, Text: "line one\nline two"}},
			want: LogEntry{Words: &Words{Speaker: SpeakerAgent, Text: "line one\nline two"}},
		},
		{
			name: "a tool whose input spans lines and whose output is short",
			turn: Turn{Tool: &ToolCall{Name: "Bash", Input: "{\n  \"command\":  \"ls\"\n}", Output: "a\nb\n"}},
			want: LogEntry{Tool: &ToolShown{Name: "Bash", Input: `{ "command": "ls" }`, Output: []string{"a", "b"}}},
		},
		{
			name: "a tool with exactly ten lines of output",
			turn: Turn{Tool: &ToolCall{Name: "Read", Output: "1\n2\n3\n4\n5\n6\n7\n8\n9\n10"}},
			want: LogEntry{Tool: &ToolShown{Name: "Read", Output: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}}},
		},
		{
			name: "a tool with eleven lines of output",
			turn: Turn{Tool: &ToolCall{Name: "Read", Output: "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11"}},
			want: LogEntry{Tool: &ToolShown{Name: "Read", Output: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}, LinesLeft: 1}},
		},
		{
			name: "a tool whose input is longer than a line holds",
			turn: Turn{Tool: &ToolCall{Name: "Write", Input: long}},
			want: LogEntry{Tool: &ToolShown{Name: "Write", Input: strings.Repeat("x", 99) + "…"}},
		},
		{
			name:    "a token where the input is cut, redacted before the cut",
			turn:    Turn{Tool: &ToolCall{Name: "Bash", Input: strings.Repeat("x", 95) + "ghp_s3cret", Output: "pushed with ghp_s3cret"}},
			secrets: []string{"ghp_s3cret"},
			want:    LogEntry{Tool: &ToolShown{Name: "Bash", Input: strings.Repeat("x", 95) + "[red…", Output: []string{"pushed with [redacted]"}}},
		},
		{
			name:    "a token in words",
			turn:    Turn{Words: &Words{Speaker: SpeakerPerson, Text: "use ghp_s3cret"}},
			secrets: []string{"ghp_s3cret"},
			want:    LogEntry{Words: &Words{Speaker: SpeakerPerson, Text: "use [redacted]"}},
		},
		{
			name: "a tool still running",
			turn: Turn{Tool: &ToolCall{Name: "Bash", Input: "{}"}},
			want: LogEntry{Tool: &ToolShown{Name: "Bash", Input: "{}"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LogEntries([]Turn{tt.turn}, secretsOf(tt.secrets))

			if len(got) != 1 || !reflect.DeepEqual(got[0], tt.want) {
				t.Errorf("LogEntries = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRedact_ReplacesEachSecretAndDropsControlCharacters(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		secrets []string
		want    string
	}{
		{name: "a token", text: "GH_TOKEN=ghp_abc123 git push", secrets: []string{"ghp_abc123"}, want: "GH_TOKEN=[redacted] git push"},
		{name: "a token twice", text: "ghp_abc ghp_abc", secrets: []string{"ghp_abc"}, want: "[redacted] [redacted]"},
		{name: "a token split by a control character", text: "ghp_\x1babc", secrets: []string{"ghp_abc"}, want: "[redacted]"},
		{name: "a token that holds another", text: "sk-ant-oat01-abc", secrets: []string{"abc", "sk-ant-oat01-abc"}, want: "[redacted]"},
		{name: "an empty secret", text: "words", secrets: []string{""}, want: "words"},
		{name: "control characters, no secrets", text: "\x1b[31mred\x1b[0m\tand\n", want: "[31mred[0m\tand\n"},
		{name: "a long token split across two lines", text: "gho_0123456789abcdefgh\nijklmnopqrstuvwxyz0123", secrets: []string{"gho_0123456789abcdefghijklmnopqrstuvwxyz0123"}, want: "[redacted]\n[redacted]"},
		{name: "the start of a long token cut short", text: "url https://x:gho_0123456789ab", secrets: []string{"gho_0123456789abcdefghijklmnopqrstuvwxyz0123"}, want: "url https://x:[redacted]"},
		{name: "fewer characters of a token than a piece are left", text: "ends gho_0123", secrets: []string{"gho_0123456789abcdefghijklmnopqrstuvwxyz0123"}, want: "ends gho_0123"},
		{name: "a short token whole", text: "pin 1234", secrets: []string{"1234"}, want: "pin [redacted]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			secrets := make([]Secret, 0, len(tt.secrets))
			for _, value := range tt.secrets {
				secrets = append(secrets, NewSecret(value))
			}

			if got := Redact(tt.text, secrets); got != tt.want {
				t.Errorf("Redact(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

func secretsOf(values []string) []Secret {
	secrets := make([]Secret, 0, len(values))
	for _, value := range values {
		secrets = append(secrets, NewSecret(value))
	}
	return secrets
}

func TestConversation_ParseReadsWhatWasLeftOutThenTheTurns(t *testing.T) {
	conversation := Conversation{Read: []string{"read"}, Turns: func(printed []byte) ([]Turn, error) {
		return []Turn{{Words: &Words{Speaker: SpeakerAgent, Text: string(printed)}}}, nil
	}}
	tests := []struct {
		name        string
		printed     string
		wantLeftOut int
		wantErr     bool
	}{
		{name: "a count, then the turns", printed: "2048\nsaid\n", wantLeftOut: 2048},
		{name: "nothing left out and nothing saved", printed: "0\n", wantLeftOut: 0},
		{name: "a first line that is not a count", printed: "said\n", wantErr: true},
		{name: "a negative count", printed: "-1\nsaid\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			leftOut, turns, err := conversation.Parse(tt.printed)

			if (err != nil) != tt.wantErr || leftOut != tt.wantLeftOut {
				t.Errorf("Parse = %d, %v, want %d and an error %t", leftOut, err, tt.wantLeftOut, tt.wantErr)
			}
			if !tt.wantErr && len(turns) != 1 {
				t.Errorf("turns = %+v, want what Turns read after the first line", turns)
			}
		})
	}
	if got := conversation.Command(512); !reflect.DeepEqual(got, []string{"read", "512"}) || !reflect.DeepEqual(conversation.Read, []string{"read"}) {
		t.Errorf("Command(512) = %q and Read = %q, want the most added to a copy", got, conversation.Read)
	}
}

func TestRepoDiff_RedactedReplacesEachSecretAndTheStartOfOneACutLeft(t *testing.T) {
	secrets := secretsOf([]string{"ghp_s3cret"})
	diff := RepoDiff{
		Default:     "main",
		Commits:     DiffPart{Text: "token ghp_s3cret\nthen ghp_s3", Cut: true},
		Uncommitted: DiffPart{Text: "ends with g", Failed: "git said ghp_s3cret"},
		Untracked:   Untracked{Names: []string{"ghp_s3cret.txt", "ok.txt"}},
	}

	got := diff.Redacted(secrets)

	if got.Commits.Text != "token [redacted]\nthen " {
		t.Errorf("Commits = %q, want the secret replaced and the start of one cut off", got.Commits.Text)
	}
	if got.Uncommitted.Text != "ends with g" || got.Uncommitted.Failed != "git said [redacted]" {
		t.Errorf("Uncommitted = %+v, want text not cut left whole, and what git said redacted", got.Uncommitted)
	}
	if !reflect.DeepEqual(got.Untracked.Names, []string{"[redacted].txt", "ok.txt"}) {
		t.Errorf("Untracked = %q, want each name redacted", got.Untracked.Names)
	}
}
