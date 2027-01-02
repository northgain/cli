package opencode

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/harness/harnesstest"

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
		{ID: "m1/-1", Words: &ng.Words{Speaker: ng.SpeakerPerson, Text: "Fix the login bug\nplease"}},
		{ID: "m2/0", Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: "I will run the tests."}},
		{ID: "m2/1", Tool: &ng.ToolCall{Name: "bash", Input: `{"command":"go test ./..."}`, Output: "FAIL\nexit 1"}},
		{ID: "m3/0", Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: "Fixed."}},
		{ID: "m3/1", Tool: &ng.ToolCall{Name: "bash", Input: `{"command":"git push"}`}},
		{ID: "m3/2", Tool: &ng.ToolCall{Name: "write", Input: `{"path":"a.go"`}},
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

func TestConversation_KeepsTheDatabaseAndTheFilesSQLiteKeepsBesideItInTheMarkedFolder(t *testing.T) {
	got := Harness{}.Conversation("/home/agent/scratch")

	if got.Folder != ".local/share/opencode" || !reflect.DeepEqual(got.Keep, []string{"opencode.db"}) {
		t.Errorf("Folder = %q, Keep = %q, want .local/share/opencode and opencode.db", got.Folder, got.Keep)
	}
	harnesstest.File(t, Harness{}.Launch(ng.LaunchInput{Dir: "/home/agent/scratch"}), got.Folder+"/.ng")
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

func TestConversation_ReadOpensTheDatabaseItCopies(t *testing.T) {
	conversation := Harness{}.Conversation("/home/agent/scratch")

	copied := filepath.Join(conversation.Folder, conversation.Keep[0])
	if conversation.Read[4] != copied {
		t.Errorf("the read opens %q, want %q, the database a reader is given", conversation.Read[4], copied)
	}
}
