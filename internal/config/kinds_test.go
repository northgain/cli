package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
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

	written, err := files.Kinds().Apply(t.Context(), "helper/prompt.md")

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

			written, err := files.Kinds().Apply(t.Context(), "helper/prompt.md")

			if err != nil || written != tt.wantWritten {
				t.Errorf("WriteKindFile = %t, %v, want %t and no error", written, err, tt.wantWritten)
			}
			if got := readFile(t, path); got != tt.want {
				t.Errorf("the file holds %q, want %q", got, tt.want)
			}
			assertMode(t, path, 0o640)
			if again, err := files.Kinds().Apply(t.Context(), "helper/prompt.md"); err != nil || again {
				t.Errorf("a second WriteKindFile = %t, %v, want nothing written", again, err)
			}
		})
	}
}

func TestWriteKindFile_AFileNgDoesNotShipIsAnError(t *testing.T) {
	dir := t.TempDir()

	_, err := shippedTwice(dir).Kinds().Apply(t.Context(), "../config.toml")

	if err == nil {
		t.Error("WriteKindFile returned no error")
	}
	if entries, readErr := os.ReadDir(dir); readErr != nil || len(entries) != 0 {
		t.Errorf("the directory holds %d entries (%v), want nothing written", len(entries), readErr)
	}
}

func TestShippedKinds_NgNoLongerWritesTheWorkersFiles(t *testing.T) {
	found, err := New(t.TempDir(), nil).Kinds().Find(t.Context())

	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	var names, retired []string
	for _, file := range found {
		if file.Retired {
			retired = append(retired, file.Name)
		} else {
			names = append(names, file.Name)
		}
	}
	if len(names) != 0 {
		t.Errorf("ng writes %v, want no kind file", names)
	}
	if want := []string{"worker/agent.toml", "worker/prompt.md"}; !slices.Equal(retired, want) {
		t.Errorf("ng no longer ships %v, want %v", retired, want)
	}
}

func TestBuiltInKinds_EachHasAnAgentFileNgCanRead(t *testing.T) {
	files := New(t.TempDir(), nil)
	kinds, err := shippedTree.ReadDir(builtInDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range kinds {
		file, found, err := files.BuiltInKindFile(kind.Name(), ng.KindSettingsName)
		if err != nil || !found {
			t.Fatalf("BuiltInKindFile(%s) = %t, %v, want its agent.toml", kind.Name(), found, err)
		}
		if err := files.CheckKindSettings(file); err != nil {
			t.Errorf("CheckKindSettings: %v", err)
		}
	}
}

func TestCheckKindSettings_ABadFileInARepoIsNamedByItsPlaceThere(t *testing.T) {
	file := ng.KindFile{
		Level: ng.KindInRoot, Repo: ngtest.Repo("git@github.com:northgain/monorepo.git"), Path: ".ng/agents/reviewer/agent.toml", Text: "model = \"big\"\n",
	}

	err := New(t.TempDir(), nil).CheckKindSettings(file)

	if err == nil || !strings.Contains(err.Error(), "github.com/northgain/monorepo/.ng/agents/reviewer/agent.toml") || !strings.Contains(err.Error(), "ng does not know the key model") {
		t.Errorf("CheckKindSettings() = %v, want the file and the key named", err)
	}
}

func TestBuiltInPrompts_EachFillsForAnAgentOnATicketAndOnAName(t *testing.T) {
	repo := ngtest.Repo("git@github.com:northgain/monorepo.git")
	onTicket := ng.Agent{Target: "api-42", Kind: "worker", OnTicket: true, Checkout: ng.Checkout{Repo: repo, Branch: "42-fix-login"}}
	ticket := &ng.TicketDetails{Title: "Fix login", Body: "Login fails on Safari.", Closing: "Closes #42"}
	tests := []struct {
		name   string
		agent  ng.Agent
		ticket *ng.TicketDetails
		holds  []string
		lacks  []string
	}{
		{
			name:   "on a ticket",
			agent:  onTicket,
			ticket: ticket,
			holds:  []string{"# Worker", "api-42", "github.com/northgain/monorepo", "`42-fix-login`", "<ticket>\nTitle: Fix login\n\nLogin fails on Safari.\n</ticket>", "draft pull request", "\n  Closes #42\n"},
			lacks:  []string{"{{", "placeholders"},
		},
		{
			name:   "on a ticket whose tracker needs no closing text",
			agent:  onTicket,
			ticket: &ng.TicketDetails{Title: "Fix login"},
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
	files := New(t.TempDir(), nil)
	kinds, err := shippedTree.ReadDir(builtInDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range kinds {
		prompt, found, err := files.BuiltInKindFile(kind.Name(), ng.PromptName)
		if err != nil || !found {
			t.Fatalf("BuiltInKindFile(%s) = %t, %v, want its prompt", kind.Name(), found, err)
		}
		for _, tt := range tests {
			t.Run(kind.Name()+" "+tt.name, func(t *testing.T) {
				filled, refused := tt.agent.Prompt(prompt, tt.ticket)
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

func TestKindNames_IsEachFolderThatCanNameAKindAndEachBuiltIn(t *testing.T) {
	dir := t.TempDir()
	writeKindFile(t, dir, "worker/prompt.md", "Work.\n")
	writeKindFile(t, dir, "griller/agent.toml", "")
	writeKindFile(t, dir, "auditor/agent.toml", "")
	writeKindFile(t, dir, "Not A Kind/prompt.md", "")
	writeKindFile(t, dir, "notes.md", "")

	files := New(dir, nil)
	files.ships = fstest.MapFS{"builtin/worker/prompt.md": {Data: []byte("Work.\n")}, "builtin/zeta/prompt.md": {Data: []byte("Z.\n")}}

	got, err := files.KindNames(t.Context())

	if err != nil {
		t.Fatalf("KindNames: %v", err)
	}
	if want := []string{"auditor", "griller", "worker", "zeta"}; !reflect.DeepEqual(got, want) {
		t.Errorf("KindNames() = %q, want %q", got, want)
	}
}

func TestKindNames_NoAgentsFolderIsOnlyTheBuiltInKinds(t *testing.T) {
	got, err := New(t.TempDir(), nil).KindNames(t.Context())

	if want := []string{"worker"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("KindNames() = %q, %v, want %q and no error", got, err, want)
	}
}

func TestApplyKindFile_KeepsALinkTheUserMadeToACopyNgNoLongerShips(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles", "prompt.md")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, target, oldPrompt)
	link := filepath.Join(dir, "agents", "helper", "prompt.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	files := shippedOnce(dir)

	changed, err := files.Kinds().Apply(t.Context(), "helper/prompt.md")

	if err != nil || changed {
		t.Errorf("Apply = %t, %v, want nothing done", changed, err)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the link is gone: %v", err)
	}
}

func TestKindFile(t *testing.T) {
	dir := t.TempDir()
	writeKindFile(t, dir, "worker/prompt.md", "Work.\n")
	writeKindFile(t, dir, "empty/agent.toml", "")
	writeKindFile(t, dir, "flat", "")
	files := New(dir, nil)

	t.Run("a kind's file is read, with where it is", func(t *testing.T) {
		got, found, err := files.KindFile(t.Context(), "worker", ng.PromptName)

		want := ng.KindFile{Level: ng.KindOnMac, Path: filepath.Join(dir, "agents", "worker", "prompt.md"), Text: "Work.\n"}
		if err != nil || !found || got != want {
			t.Errorf("KindFile() = %+v, %t, %v, want %+v", got, found, err, want)
		}
	})
	for _, kind := range []string{"griller", "empty", "flat"} {
		t.Run("a file of "+kind+" that is not there is not found, saying where ng looked", func(t *testing.T) {
			got, found, err := files.KindFile(t.Context(), kind, ng.PromptName)

			if want := filepath.Join(dir, "agents", kind, "prompt.md"); err != nil || found || got.Path != want {
				t.Errorf("KindFile() = %+v, %t, %v, want not found at %s and no error", got, found, err, want)
			}
		})
	}
	t.Run("a file that cannot be read is an error", func(t *testing.T) {
		if err := os.MkdirAll(filepath.Join(dir, "agents", "odd", "Dockerfile"), 0o700); err != nil {
			t.Fatal(err)
		}

		if _, _, err := files.KindFile(t.Context(), "odd", ng.Dockerfile); err == nil {
			t.Error("KindFile() of a directory returned no error")
		}
	})
	t.Run("a file that links to nothing is an error naming it", func(t *testing.T) {
		link := filepath.Join(dir, "agents", "linked", "prompt.md")
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "nothing.md"), link); err != nil {
			t.Fatal(err)
		}

		_, _, err := files.KindFile(t.Context(), "linked", ng.PromptName)

		if err == nil || !strings.Contains(err.Error(), link) {
			t.Errorf("err = %v, want it to name %s", err, link)
		}
	})
	t.Run("a name that is not a kind's is refused before it becomes a path", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "prompt.md"), []byte("outside\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		_, _, err := files.KindFile(t.Context(), "..", ng.PromptName)

		if err == nil {
			t.Error("KindFile(..) read outside the agents folder")
		}
	})
}

func TestBuiltInKindFile(t *testing.T) {
	files := New(t.TempDir(), nil)
	files.ships = fstest.MapFS{"builtin/worker/prompt.md": {Data: []byte("Work.\n")}}

	t.Run("a kind built into ng has its file", func(t *testing.T) {
		got, found, err := files.BuiltInKindFile("worker", ng.PromptName)

		want := ng.KindFile{Level: ng.KindBuiltIn, Path: "worker/prompt.md", Text: "Work.\n"}
		if err != nil || !found || got != want {
			t.Errorf("BuiltInKindFile() = %+v, %t, %v, want %+v", got, found, err, want)
		}
	})
	t.Run("a kind ng does not build in has none", func(t *testing.T) {
		_, found, err := files.BuiltInKindFile("griller", ng.PromptName)

		if err != nil || found {
			t.Errorf("BuiltInKindFile() = %t, %v, want not found and no error", found, err)
		}
	})
	t.Run("a name that is not a kind's is refused", func(t *testing.T) {
		if _, _, err := files.BuiltInKindFile("../worker", ng.PromptName); err == nil {
			t.Error("BuiltInKindFile(../worker) returned no error")
		}
	})
}

// shippedOnce is an ng that ships a kind named helper, whose prompt it shipped once and ships no more.
func shippedOnce(dir string) Files {
	hashes := hashOf([]byte(oldPrompt)) + "  helper/prompt.md\n" +
		hashOf([]byte("description = \"Helps.\"\n")) + "  helper/agent.toml\n"
	return Files{dir: dir, ships: fstest.MapFS{
		"agents/helper/agent.toml": {Data: []byte("description = \"Helps.\"\n")},
		"agents/shipped.sha256":    {Data: []byte(hashes)},
	}}
}

func TestKindFiles_AFileNgNoLongerShipsIsRetired(t *testing.T) {
	tests := []struct {
		name string
		// prompt is what the prompt on this Mac holds, and is not written when it is empty.
		prompt string
		want   ng.ShippedState
	}{
		{name: "a file that is not there is missing", want: ng.ShippedMissing},
		{name: "text an older ng shipped is outdated", prompt: oldPrompt, want: ng.ShippedOutdated},
		{name: "any other text is the user's", prompt: "Do my work.\n", want: ng.ShippedEdited},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.prompt != "" {
				writeKindFile(t, dir, "helper/prompt.md", tt.prompt)
			}

			got, err := shippedOnce(dir).Kinds().Find(t.Context())

			if err != nil {
				t.Fatalf("Find: %v", err)
			}
			want := []ng.ShippedFile{
				{Name: "helper/agent.toml", Path: filepath.Join(dir, "agents", "helper", "agent.toml")},
				{Name: "helper/prompt.md", Path: filepath.Join(dir, "agents", "helper", "prompt.md"), State: tt.want, Retired: true},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("kind files = %+v, want %+v", got, want)
			}
		})
	}
}

func TestWriteKindFile_RemovesOnlyAFileNgNoLongerShipsThatTheUserNeverEdited(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantWritten bool
	}{
		{name: "text an older ng shipped is removed", content: oldPrompt, wantWritten: true},
		{name: "an edited file is kept", content: "Do my work.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeKindFile(t, dir, "helper/prompt.md", tt.content)
			files := shippedOnce(dir)

			written, err := files.Kinds().Apply(t.Context(), "helper/prompt.md")

			if err != nil || written != tt.wantWritten {
				t.Errorf("Write = %t, %v, want %t and no error", written, err, tt.wantWritten)
			}
			if _, statErr := os.Stat(path); tt.wantWritten != errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("after Write the file is there: %t, want %t", statErr == nil, !tt.wantWritten)
			}
			if again, err := files.Kinds().Apply(t.Context(), "helper/prompt.md"); err != nil || again {
				t.Errorf("a second Write = %t, %v, want nothing done", again, err)
			}
		})
	}
}
