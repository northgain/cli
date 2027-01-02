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

			if len(got) != 1 {
				t.Fatalf("LogEntries() = %+v, want one entry", got)
			}
			tt.want.ID = got[0].ID
			if !reflect.DeepEqual(got[0], tt.want) {
				t.Errorf("LogEntries = %+v, want %+v", got, tt.want)
			}
		})
	}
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
