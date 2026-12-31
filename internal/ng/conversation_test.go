package ng

import (
	"reflect"
	"strings"
	"testing"
)

func TestLogEntries_KeepWordsWholeAndCutEachToolToOneLineAndTenLinesOfOutput(t *testing.T) {
	long := strings.Repeat("x", 120)
	tests := []struct {
		name string
		turn Turn
		want LogEntry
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
			name: "a tool still running",
			turn: Turn{Tool: &ToolCall{Name: "Bash", Input: "{}"}},
			want: LogEntry{Tool: &ToolShown{Name: "Bash", Input: "{}"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LogEntries([]Turn{tt.turn})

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
