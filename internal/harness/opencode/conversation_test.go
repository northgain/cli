package opencode

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/northgain/cli/internal/command"

	"github.com/northgain/cli/internal/ng"
)

func TestConversation_TurnsAreTheWordsAndToolCallsOldestFirst(t *testing.T) {
	printed, err := os.ReadFile(filepath.Join("testdata", "conversation.txt"))
	if err != nil {
		t.Fatal(err)
	}

	got, err := Harness{}.Conversation("/home/agent/scratch").Turns(printed)

	if err != nil {
		t.Fatalf("Turns failed: %v", err)
	}
	want := []ng.Turn{
		{Words: &ng.Words{Speaker: ng.SpeakerPerson, Text: "Fix the login bug\nplease"}},
		{Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: "I will run the tests."}},
		{Tool: &ng.ToolCall{Name: "bash", Input: `{"command":"go test ./..."}`, Output: "FAIL\nexit 1"}},
		{Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: "Fixed."}},
		{Tool: &ng.ToolCall{Name: "bash", Input: `{"command":"git push"}`}},
		{Tool: &ng.ToolCall{Name: "write", Input: `{"path":"a.go"`}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Turns = %+v, want %+v", got, want)
	}
}

func TestConversation_TurnsRefuseALineThatIsNotJSON(t *testing.T) {
	_, err := Harness{}.Conversation("/home/agent/scratch").Turns([]byte("{\"speaker\":\"agent\"\n"))

	if err == nil {
		t.Error("Turns took a line that is not JSON")
	}
}

func TestConversation_PathsAreTheDatabaseAndTheFilesSQLiteKeepsBesideIt(t *testing.T) {
	got := Harness{}.Conversation("/home/agent/scratch").Paths

	want := []string{".local/share/opencode/opencode.db", ".local/share/opencode/opencode.db-wal", ".local/share/opencode/opencode.db-shm"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Paths = %q, want %q", got, want)
	}
}

func TestConversation_ReadWithNoDatabasePrintsThatItLeftNothingOut(t *testing.T) {
	conversation := Harness{}.Conversation("/home/agent/scratch")
	env := command.Options{Env: map[string]string{"HOME": t.TempDir()}}

	got, err := command.Runner{}.RunWithOptions(t.Context(), env, conversation.Read[0], append(conversation.Read[1:], "100")...)

	if err != nil {
		t.Fatalf("Read failed: %v", got.Explain(err))
	}
	if got.Stdout != "0\n" {
		t.Errorf("Read printed %q, want %q", got.Stdout, "0\n")
	}
}
