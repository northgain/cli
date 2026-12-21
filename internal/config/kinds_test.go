package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/northgain/cli/internal/ng"
)

const (
	oldPrompt     = "Do the work.\n"
	currentPrompt = "Do the work, and test it.\n"
)

// shippedTwice is an ng that ships a kind named helper, whose prompt it shipped once before with other text.
func shippedTwice(dir string) Files {
	hashes := hashOf([]byte(oldPrompt)) + "  helper/prompt.md\n" +
		hashOf([]byte(currentPrompt)) + "  helper/prompt.md\n" +
		hashOf([]byte("description = \"Helps.\"\n")) + "  helper/agent.toml\n"
	return Files{dir: dir, ships: fstest.MapFS{
		"agents/helper/agent.toml": {Data: []byte("description = \"Helps.\"\n")},
		"agents/helper/prompt.md":  {Data: []byte(currentPrompt)},
		"agents/shipped.sha256":    {Data: []byte(hashes)},
	}}
}

func writeKindFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, "agents", filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, content)
	return path
}

func TestKindFiles_ComparesEachFileToTheOneNgShips(t *testing.T) {
	tests := []struct {
		name string
		// prompt is what the prompt on this Mac holds, and is not written when it is empty.
		prompt string
		want   ng.ShippedState
	}{
		{name: "a file that is not there is missing", want: ng.ShippedMissing},
		{name: "the text ng ships is current", prompt: currentPrompt, want: ng.ShippedCurrent},
		{name: "text an older ng shipped is outdated", prompt: oldPrompt, want: ng.ShippedOutdated},
		{name: "any other text is the user's", prompt: "Do my work.\n", want: ng.ShippedEdited},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.prompt != "" {
				writeKindFile(t, dir, "helper/prompt.md", tt.prompt)
			}

			got, err := shippedTwice(dir).Kinds().Find(t.Context())

			if err != nil {
				t.Fatalf("KindFiles: %v", err)
			}
			want := []ng.ShippedFile{
				{Name: "helper/agent.toml", Path: filepath.Join(dir, "agents", "helper", "agent.toml")},
				{Name: "helper/prompt.md", Path: filepath.Join(dir, "agents", "helper", "prompt.md"), State: tt.want},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("kind files = %+v, want %+v", got, want)
			}
		})
	}
}

func TestKindFiles_ReadsAnEditedAgentFileStrictly(t *testing.T) {
	tests := []struct {
		name    string
		content string
		// wantProblem is a part of the problem the user needs to find the mistake; empty means the file is accepted.
		wantProblem string
	}{
		{name: "another description is accepted", content: "description = \"Helps me.\"\n"},
		{name: "a key ng does not know is refused by name", content: "description = \"Helps me.\"\nmodel = \"big\"\n", wantProblem: "ng does not know the key model"},
		{name: "a known key in another letter case is refused", content: "Description = \"Helps me.\"\n", wantProblem: "ng does not know the key Description"},
		{name: "text that is not TOML is refused with its line", content: "description = \n", wantProblem: "line 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeKindFile(t, dir, "helper/agent.toml", tt.content)

			found, err := shippedTwice(dir).Kinds().Find(t.Context())

			if err != nil {
				t.Fatalf("KindFiles: %v", err)
			}
			got := found[0]
			if got.State != ng.ShippedEdited {
				t.Errorf("state = %q, want %q", got.State, ng.ShippedEdited)
			}
			switch {
			case tt.wantProblem == "" && got.Problem != "":
				t.Errorf("problem = %q, want the file accepted", got.Problem)
			case tt.wantProblem != "" && (!strings.Contains(got.Problem, tt.wantProblem) || !strings.Contains(got.Problem, path)):
				t.Errorf("problem = %q, want it to hold %q and the path", got.Problem, tt.wantProblem)
			}
		})
	}
}

func TestKindFiles_ADirectoryInAFilesPlaceIsItsProblem(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "agents", "helper", "prompt.md"), 0o700); err != nil {
		t.Fatal(err)
	}

	found, err := shippedTwice(dir).Kinds().Find(t.Context())

	if err != nil {
		t.Fatalf("KindFiles: %v", err)
	}
	if found[1].Problem == "" {
		t.Errorf("the prompt has no problem, want one: %+v", found[1])
	}
}

func TestWriteKindFile_WritesAMissingFilePrivately(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ng")
	files := shippedTwice(dir)

	written, err := files.Kinds().Write(t.Context(), "helper/prompt.md")

	if err != nil || !written {
		t.Fatalf("WriteKindFile = %t, %v, want the file written", written, err)
	}
	path := filepath.Join(dir, "agents", "helper", "prompt.md")
	if got := readFile(t, path); got != currentPrompt {
		t.Errorf("wrote %q, want %q", got, currentPrompt)
	}
	assertMode(t, path, 0o600)
	assertMode(t, filepath.Dir(path), 0o700)
	assertMode(t, filepath.Join(dir, "agents"), 0o700)
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Errorf("the directory holds %d entries (%v), want only prompt.md", len(entries), err)
	}
}

func TestWriteKindFile_ReplacesOnlyAFileTheUserNeverEdited(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantWritten bool
		want        string
	}{
		{name: "text an older ng shipped is replaced", content: oldPrompt, wantWritten: true, want: currentPrompt},
		{name: "an edited file is never overwritten", content: "Do my work.\n", want: "Do my work.\n"},
		{name: "the current text is left alone", content: currentPrompt, want: currentPrompt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeKindFile(t, dir, "helper/prompt.md", tt.content)
			if err := os.Chmod(path, 0o640); err != nil {
				t.Fatal(err)
			}
			files := shippedTwice(dir)

			written, err := files.Kinds().Write(t.Context(), "helper/prompt.md")

			if err != nil || written != tt.wantWritten {
				t.Errorf("WriteKindFile = %t, %v, want %t and no error", written, err, tt.wantWritten)
			}
			if got := readFile(t, path); got != tt.want {
				t.Errorf("the file holds %q, want %q", got, tt.want)
			}
			assertMode(t, path, 0o640)
			if again, err := files.Kinds().Write(t.Context(), "helper/prompt.md"); err != nil || again {
				t.Errorf("a second WriteKindFile = %t, %v, want nothing written", again, err)
			}
		})
	}
}

func TestWriteKindFile_AFileNgDoesNotShipIsAnError(t *testing.T) {
	dir := t.TempDir()

	_, err := shippedTwice(dir).Kinds().Write(t.Context(), "../config.toml")

	if err == nil {
		t.Error("WriteKindFile returned no error")
	}
	if entries, readErr := os.ReadDir(dir); readErr != nil || len(entries) != 0 {
		t.Errorf("the directory holds %d entries (%v), want nothing written", len(entries), readErr)
	}
}

func TestShippedKinds_WorkerHasItsAgentFileAndPrompt(t *testing.T) {
	names, err := New(t.TempDir(), nil).Kinds().names()

	if err != nil {
		t.Fatalf("names: %v", err)
	}
	if want := []string{"worker/agent.toml", "worker/prompt.md"}; !slices.Equal(names, want) {
		t.Errorf("ng ships %v, want %v", names, want)
	}
}

func TestShippedKinds_EveryAgentFileIsOneNgCanRead(t *testing.T) {
	files := New(t.TempDir(), nil)
	names, err := files.Kinds().names()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if filepath.Base(name) != kindSettingsName {
			continue
		}
		data, err := shippedTree.ReadFile(kindsDir + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkKindSettings(name, data); err != nil {
			t.Errorf("checkKindSettings: %v", err)
		}
	}
}

func TestShippedKinds_EveryPromptFillsForAnAgentOnATicketAndOnAName(t *testing.T) {
	repo := ng.Repo{URL: "git@github.com:northgain/monorepo.git", Name: "github.com/northgain/monorepo", Site: "https://github.com"}
	onTicket := ng.Agent{Target: "api-42", Kind: "worker", OnTicket: true, Checkout: ng.Checkout{Repo: repo, Branch: "42-fix-login"}}
	ticket := ng.TicketDetails{Title: "Fix login", Body: "Login fails on Safari.", Repo: repo, Branch: "42-fix-login", Closing: "Closes #42"}
	tests := []struct {
		name   string
		agent  ng.Agent
		ticket ng.TicketDetails
		holds  []string
		lacks  []string
	}{
		{
			name:   "on a ticket",
			agent:  onTicket,
			ticket: ticket,
			holds:  []string{"# Worker", "api-42", "github.com/northgain/monorepo", "`42-fix-login`", "Title: Fix login", "Login fails on Safari.", "draft pull request", "\n  Closes #42\n"},
			lacks:  []string{"{{", "placeholders"},
		},
		{
			name:   "on a ticket whose tracker needs no closing text",
			agent:  onTicket,
			ticket: ng.TicketDetails{Title: "Fix login", Repo: repo, Branch: "42-fix-login"},
			holds:  []string{"draft pull request"},
			lacks:  []string{"{{", "closes the ticket"},
		},
		{
			name:  "on a name",
			agent: ng.Agent{Target: "scratch", Kind: "worker"},
			holds: []string{"# Worker"},
			lacks: []string{"{{", "placeholders", "ticket", "pull request"},
		},
	}
	names, err := New(t.TempDir(), nil).Kinds().names()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if filepath.Base(name) != ng.PromptName {
			continue
		}
		prompt, err := shippedTree.ReadFile(kindsDir + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, tt := range tests {
			t.Run(name+" "+tt.name, func(t *testing.T) {
				filled, refused := tt.agent.Prompt(string(prompt), tt.ticket)
				if refused != nil {
					t.Fatalf("Prompt() refused: %+v", refused)
				}
				for _, want := range tt.holds {
					if !strings.Contains(filled, want) {
						t.Errorf("the prompt lacks %q:\n%s", want, filled)
					}
				}
				for _, unwanted := range tt.lacks {
					if strings.Contains(strings.ToLower(filled), unwanted) {
						t.Errorf("the prompt holds %q:\n%s", unwanted, filled)
					}
				}
			})
		}
	}
}

func TestKindNames_IsEachFolderThatCanNameAKind(t *testing.T) {
	dir := t.TempDir()
	writeKindFile(t, dir, "worker/prompt.md", "Work.\n")
	writeKindFile(t, dir, "griller/agent.toml", "")
	writeKindFile(t, dir, "Not A Kind/prompt.md", "")
	writeKindFile(t, dir, "notes.md", "")

	got, err := New(dir, nil).KindNames(t.Context())

	if err != nil {
		t.Fatalf("KindNames: %v", err)
	}
	if want := []string{"griller", "worker"}; !reflect.DeepEqual(got, want) {
		t.Errorf("KindNames() = %q, want %q", got, want)
	}
}

func TestKindNames_NoAgentsFolderIsNoKind(t *testing.T) {
	got, err := New(t.TempDir(), nil).KindNames(t.Context())

	if err != nil || len(got) != 0 {
		t.Errorf("KindNames() = %q, %v, want none and no error", got, err)
	}
}

func TestKindPrompt(t *testing.T) {
	dir := t.TempDir()
	writeKindFile(t, dir, "worker/prompt.md", "Work.\n")
	writeKindFile(t, dir, "empty/agent.toml", "")
	files := New(dir, nil)

	t.Run("a kind's prompt is read", func(t *testing.T) {
		prompt, found, err := files.KindPrompt(t.Context(), "worker")

		if err != nil || !found || prompt != "Work.\n" {
			t.Errorf("KindPrompt() = %q, %t, %v, want its prompt", prompt, found, err)
		}
	})
	t.Run("a kind with no folder is not found", func(t *testing.T) {
		_, found, err := files.KindPrompt(t.Context(), "griller")

		if err != nil || found {
			t.Errorf("KindPrompt() = %t, %v, want not found and no error", found, err)
		}
	})
	t.Run("a kind with no prompt is an error naming the file", func(t *testing.T) {
		_, _, err := files.KindPrompt(t.Context(), "empty")

		if want := filepath.Join(dir, "agents", "empty", "prompt.md"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to name %s", err, want)
		}
	})
	t.Run("a name that is not a kind's is refused before it becomes a path", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "prompt.md"), []byte("outside\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		_, _, err := files.KindPrompt(t.Context(), "..")

		if err == nil {
			t.Error("KindPrompt(..) read outside the agents folder")
		}
	})
}

func TestKindDockerfile(t *testing.T) {
	dir := t.TempDir()
	writeKindFile(t, dir, "worker/Dockerfile", "ARG BASE\nFROM ${BASE}\n")
	writeKindFile(t, dir, "plain/prompt.md", "Work.\n")
	if err := os.MkdirAll(filepath.Join(dir, "agents", "odd", "Dockerfile"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeKindFile(t, dir, "linked/prompt.md", "Work.\n")
	if err := os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, "agents", "linked", "Dockerfile")); err != nil {
		t.Fatal(err)
	}
	files := New(dir, nil)
	tests := []struct {
		name      string
		kind      string
		want      string
		wantFound bool
		wantErr   bool
	}{
		{name: "a kind's Dockerfile is read", kind: "worker", want: "ARG BASE\nFROM ${BASE}\n", wantFound: true},
		{name: "a kind with no Dockerfile has none", kind: "plain"},
		{name: "a kind with no folder has none", kind: "griller"},
		{name: "a Dockerfile that cannot be read is an error", kind: "odd", wantErr: true},
		{name: "a Dockerfile that links to nothing is an error", kind: "linked", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := files.KindDockerfile(t.Context(), tt.kind)

			if got != tt.want || found != tt.wantFound || (err != nil) != tt.wantErr {
				t.Errorf("KindDockerfile(%s) = %q, %t, %v, want %q, %t, error %t", tt.kind, got, found, err, tt.want, tt.wantFound, tt.wantErr)
			}
		})
	}
}
