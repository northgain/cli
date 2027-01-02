package claudecode

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/harness/harnesstest"
	"github.com/northgain/cli/internal/ng"
)

func TestConversation_TurnsAreTheWordsAndToolCallsOldestFirst(t *testing.T) {
	saved, err := os.ReadFile(filepath.Join("testdata", "conversation.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	got, err := Harness{}.Conversation("/home/agent/scratch").Turns(saved)

	if err != nil {
		t.Fatalf("Turns failed: %v", err)
	}
	want := []ng.Turn{
		{ID: "u1/0", Words: &ng.Words{Speaker: ng.SpeakerPerson, Text: "Fix the login bug in api/auth.go"}},
		{ID: "a2/1", Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: "I'll read the file."}},
		{ID: "a2/2", Tool: &ng.ToolCall{Name: "Bash", Input: `{"command":"go test ./api/...","description":"Run the api tests"}`, Output: "--- FAIL: TestLogin\nFAIL\nexit status 1"}},
		{ID: "a3/0", Tool: &ng.ToolCall{Name: "Read", Input: `{"file_path":"/home/agent/api/auth.go"}`, Output: "package api\n\nfunc Login() {}"}},
		{ID: "a4/0", Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: "Fixed: Login now checks the token."}},
		{ID: "a5/0", Tool: &ng.ToolCall{Name: "Bash", Input: `{"command":"git push"}`}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Turns =\n%s\nwant\n%s", shown(got), shown(want))
	}
}

func TestConversation_TurnsLeaveOutALineCutShort(t *testing.T) {
	saved := `{"type":"user","message":{"content":"first"}}` + "\n" + `{"type":"assistant","message":{"content":[{"type":"te`

	got, err := Harness{}.Conversation("/home/agent/scratch").Turns([]byte(saved))

	if err != nil {
		t.Fatalf("Turns failed: %v", err)
	}
	if len(got) != 1 || got[0].Words.Text != "first" {
		t.Errorf("Turns = %s, want the first line's words alone", shown(got))
	}
}

func TestConversation_ReadPrintsTheNewestConversationOfItsFolder(t *testing.T) {
	const line = `{"type":"user"}` + "\n"
	tests := []struct {
		name string
		// files are under the folder of /home/agent/scratch, each written in turn, so the last is the newest.
		files map[string]string
		order []string
		most  int
		want  string
	}{
		{name: "no conversation", want: "0\n"},
		{name: "the newest of two", files: map[string]string{"old.jsonl": "old\n", "new.jsonl": line}, order: []string{"old.jsonl", "new.jsonl"}, most: 100, want: "0\n" + line},
		{name: "a file that is not a conversation", files: map[string]string{"new.jsonl": line, "notes.txt": "x\n"}, order: []string{"new.jsonl", "notes.txt"}, most: 100, want: "0\n" + line},
		{name: "only the newest whole lines within the most", files: map[string]string{"a.jsonl": "first line\nsecond\nthird\n"}, order: []string{"a.jsonl"}, most: 10, want: "18\nthird\n"},
		{name: "exactly the most", files: map[string]string{"a.jsonl": "12345\n"}, order: []string{"a.jsonl"}, most: 6, want: "0\n12345\n"},
		{name: "one line longer than the most", files: map[string]string{"a.jsonl": "first\n0123456789abc"}, order: []string{"a.jsonl"}, most: 10, want: "19\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			conversation := Harness{}.Conversation("/home/agent/scratch")
			for i, name := range tt.order {
				file := filepath.Join(home, conversation.Folder, name)
				write(t, file, tt.files[name])
				stamp := time.Unix(int64(1_700_000_000+60*i), 0)
				if err := os.Chtimes(file, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}
			args := append(conversation.Read[1:], strconv.Itoa(max(tt.most, 1)))
			env := command.Options{Env: map[string]string{"HOME": home}}

			got, err := command.Runner{}.RunWithOptions(t.Context(), env, conversation.Read[0], args...)

			if err != nil {
				t.Fatalf("Read failed: %v", got.Explain(err))
			}
			if got.Stdout != tt.want {
				t.Errorf("Read printed %q, want %q", got.Stdout, tt.want)
			}
		})
	}
}

func TestConversation_FolderIsTheOneResumeLooksInAndTheLaunchMarks(t *testing.T) {
	const dir = "/home/agent/scratch/github.com+a_b"

	got := Harness{}.Conversation(dir).Folder

	if want := ".claude/projects/-home-agent-scratch-github-com-a-b"; got != want {
		t.Errorf("Folder = %q, want %q", got, want)
	}
	harnesstest.File(t, Harness{}.Launch(ng.LaunchInput{Dir: dir}), got+"/.ng")
}

func shown(turns []ng.Turn) string {
	var lines []string
	for _, turn := range turns {
		switch {
		case turn.Words != nil:
			lines = append(lines, string(turn.Words.Speaker)+": "+turn.Words.Text)
		case turn.Tool != nil:
			lines = append(lines, "tool "+turn.Tool.Name+" "+turn.Tool.Input+" -> "+turn.Tool.Output)
		}
	}
	return strings.Join(lines, "\n")
}
