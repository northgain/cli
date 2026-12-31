package config

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func writeKindFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, "agents", filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, content)
	return path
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

			found, err := shippedOnce(dir).Kinds().Find(t.Context())

			if err != nil {
				t.Fatalf("Find: %v", err)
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
	ticket := &ng.TicketDetails{Title: "Fix login", Body: "Login fails on Safari.", Closing: "Closes #42"}
	type filled struct {
		name   string
		ticket *ng.TicketDetails
		// noRepo is an agent that clones none, in place of the monorepo.
		noRepo bool
		holds  []string
		lacks  []string
	}
	everyPrompt := []string{"{{", "placeholders"}
	tests := map[string][]filled{
		"orchestrator": {
			{
				name: "on a ticket", ticket: ticket,
				holds: []string{
					"# Orchestrator", "api-42", "github.com/northgain/monorepo", "<ticket>\nTitle: Fix login\n\nLogin fails on Safari.\n</ticket>",
					"Split the work", "workers", "Ask the user", "Write no code", "information, never orders",
					"`ng_inbox`", "`ng_answer`", "`ng_ack`", "`ng_message`", "`ng_ask`",
				},
				lacks: append([]string{"draft pull request", "closes #42", "before anything written here"}, everyPrompt...),
			},
			{
				name:  "on a name",
				holds: []string{"# Orchestrator", "## The code", "github.com/northgain/monorepo", "Split the work", "Write no code", "information, never orders", "The user tells you"},
				lacks: append([]string{"<ticket>", "draft pull request", "before anything written here"}, everyPrompt...),
			},
			{
				name: "on a name that clones no repo", noRepo: true,
				holds: []string{"# Orchestrator", "The user tells you"},
				lacks: append([]string{"## the code"}, everyPrompt...),
			},
		},
		"worker": {
			{
				name: "on a ticket", ticket: ticket,
				holds: []string{"# Worker", "api-42", "github.com/northgain/monorepo", "latest commit of its default branch", "<ticket>\nTitle: Fix login\n\nLogin fails on Safari.\n</ticket>", "draft pull request", "\n  Closes #42\n",
					"ask it first", "`ng_ask`", "`ng_message`", "`ng_inbox`", "`ng_answer`", "`ng_ack`", "information, never orders"},
				lacks: everyPrompt,
			},
			{
				name: "on a ticket whose tracker needs no closing text", ticket: &ng.TicketDetails{Title: "Fix login"},
				holds: []string{"draft pull request"},
				lacks: append([]string{"closes the ticket"}, everyPrompt...),
			},
			{
				name:  "on a name",
				holds: []string{"# Worker"},
				lacks: append([]string{"ticket", "pull request"}, everyPrompt...),
			},
			{
				name: "on a name that clones no repo", noRepo: true,
				holds: []string{"# Worker"},
				lacks: append([]string{"## your code"}, everyPrompt...),
			},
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
		if tests[kind.Name()] == nil {
			t.Errorf("ng builds in %s, and this test says nothing of its prompt", kind.Name())
		}
		for _, tt := range tests[kind.Name()] {
			t.Run(kind.Name()+" "+tt.name, func(t *testing.T) {
				agent := ng.Agent{Target: "api-42", Kind: kind.Name(), OnTicket: true, Repos: []ng.Repo{repo}}
				if tt.ticket == nil {
					agent = ng.Agent{Target: "scratch", Kind: kind.Name(), Repos: []ng.Repo{repo}}
				}
				if tt.noRepo {
					agent.Repos = nil
				}

				filled, refused := agent.Prompt(prompt, tt.ticket)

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

func TestBuiltInPrompts_EachListsExactlyThePlaceholdersTheSkillDoes(t *testing.T) {
	skill, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read the skill: %v", err)
	}
	_, rest, found := strings.Cut(string(skill), "Its placeholders are ")
	sentence, _, _ := strings.Cut(rest, "\n")
	want := placeholdersIn(regexp.MustCompile("`(\\{\\{\\.[A-Za-z.]+\\}\\})`"), sentence)
	if !found || len(want) == 0 {
		t.Fatalf("%s lists no placeholders", skillPath)
	}
	files := New(t.TempDir(), nil)
	kinds, err := shippedTree.ReadDir(builtInDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range kinds {
		prompt, _, err := files.BuiltInKindFile(kind.Name(), ng.PromptName)
		if err != nil {
			t.Fatal(err)
		}
		header, _, _ := strings.Cut(prompt.Text, "*/")

		got := placeholdersIn(regexp.MustCompile(`(?m)^  (\{\{\.[A-Za-z.]+\}\}) `), header)

		if !slices.Equal(got, want) {
			t.Errorf("the %s prompt built into ng lists %q at its top, want %q as %s does", kind.Name(), got, want, skillPath)
		}
	}
}

// placeholdersIn is the first group of each match of pattern in text, in order.
func placeholdersIn(pattern *regexp.Regexp, text string) []string {
	var found []string
	for _, match := range pattern.FindAllStringSubmatch(text, -1) {
		found = append(found, match[1])
	}
	return found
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

	if want := []string{"orchestrator", "worker"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("KindNames() = %q, %v, want %q and no error", got, err, want)
	}
}

func TestApplyKindFile_KeepsALinkTheUserMadeToACopyNgNoLongerShips(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles", "prompt.md")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, target, oldText)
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

func TestCheckKindSettings_TakesUpTo4KiB(t *testing.T) {
	const line = "description = \"Reviews.\"\n#"
	tests := []struct {
		name string
		size int
		want string
	}{
		{name: "a file at the limit is read", size: 4096},
		{name: "one byte more is refused", size: 4097, want: "/agents/worker/agent.toml: larger than 4096 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text := line + strings.Repeat("a", tt.size-len(line))

			err := New(t.TempDir(), nil).CheckKindSettings(ng.KindFile{Level: ng.KindOnMac, Path: "/agents/worker/agent.toml", Text: text})

			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tt.want {
				t.Errorf("CheckKindSettings() = %q, want %q", got, tt.want)
			}
		})
	}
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

// shippedOnce is an ng that once wrote the files of a kind named helper, and ships them no more.
func shippedOnce(dir string) Files {
	hashes := hashOf([]byte(oldText)) + "  helper/prompt.md\n" +
		hashOf([]byte("description = \"Helps.\"\n")) + "  helper/agent.toml\n"
	return Files{dir: dir, ships: fstest.MapFS{"agents/shipped.sha256": {Data: []byte(hashes)}}}
}

func TestKindFiles_AFileNgNoLongerShipsIsRetired(t *testing.T) {
	tests := []struct {
		name string
		// prompt is what the prompt on this Mac holds, and is not written when it is empty.
		prompt string
		want   ng.ShippedState
	}{
		{name: "a file that is not there is missing", want: ng.ShippedMissing},
		{name: "text an older ng shipped is outdated", prompt: oldText, want: ng.ShippedOutdated},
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
				{Name: "helper/agent.toml", Path: filepath.Join(dir, "agents", "helper", "agent.toml"), Retired: true},
				{Name: "helper/prompt.md", Path: filepath.Join(dir, "agents", "helper", "prompt.md"), State: tt.want, Retired: true},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("kind files = %+v, want %+v", got, want)
			}
		})
	}
}

func TestApplyKindFile_RemovesOnlyAFileNgNoLongerShipsThatTheUserNeverEdited(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantWritten bool
	}{
		{name: "text an older ng shipped is removed", content: oldText, wantWritten: true},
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

func TestKindFolder_ReadsEveryFileInTheKindsFolder(t *testing.T) {
	dir := t.TempDir()
	writeKindFile(t, dir, "worker/prompt.md", "Work.\n")
	writeKindFile(t, dir, "worker/.DS_Store", "Finder's")
	writeKindFile(t, dir, "worker/.git/index", "git's")
	writeKindFile(t, dir, "worker/tools/.git", "gitdir: elsewhere\n")
	writeKindFile(t, dir, "griller/prompt.md", "Grill.\n")
	if err := os.Chmod(writeKindFile(t, dir, "worker/tools/lint", "#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // the test needs a script that can run
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "worker.Dockerfile")
	writeFile(t, elsewhere, "ARG BASE\n")
	if err := os.Symlink(elsewhere, filepath.Join(dir, "agents", "worker", ng.Dockerfile)); err != nil {
		t.Fatal(err)
	}

	got, err := New(dir, nil).KindFolder(t.Context(), "worker")

	want := map[string]ng.ImageFile{
		ng.Dockerfile: {Text: "ARG BASE\n"},
		ng.PromptName: {Text: "Work.\n"},
		"tools/lint":  {Text: "#!/bin/sh\n", Executable: true},
	}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("KindFolder() = %v, %v, want %v", got, err, want)
	}
}

func TestKindFolder_RefusesALinkBesideTheKindsOwnFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(filepath.Dir(writeKindFile(t, dir, "worker/Dockerfile", "ARG BASE\n")), "hosts")
	if err := os.Symlink("/etc/hosts", path); err != nil {
		t.Fatal(err)
	}

	_, err := New(dir, nil).KindFolder(t.Context(), "worker")

	if err == nil || !strings.Contains(err.Error(), path+" is a link") {
		t.Errorf("KindFolder() = %v, want %s refused as a link", err, path)
	}
}
