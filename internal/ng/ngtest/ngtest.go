// Package ngtest holds fakes of the interfaces internal/ng declares, and values built from internal/ng, for the tests of every layer.
package ngtest

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// Harness is a harness that is never built into an image.
type Harness struct {
	HarnessID   string
	ProviderIDs []string
	// Env is its launch's.
	Env map[string]string
}

// ID is HarnessID, or "fake" when it is empty.
func (h Harness) ID() string {
	if h.HarnessID == "" {
		return "fake"
	}
	return h.HarnessID
}

// Name is "Harness " followed by the ID.
func (h Harness) Name() string { return "Harness " + h.ID() }

// Providers are the providers in ProviderIDs, or "acme" alone.
// Each takes tokens that start tok-, from a variable named for it, and refuses a login with 401.
func (h Harness) Providers() []ng.Provider {
	ids := h.ProviderIDs
	if ids == nil {
		ids = []string{"acme"}
	}
	providers := make([]ng.Provider, 0, len(ids))
	for _, id := range ids {
		providers = append(providers, ng.Provider{
			ID: id, Env: strings.ToUpper(id) + "_TOKEN", Directions: "Make a " + id + " token.\n", Credential: "a fake token", Prefix: "tok-",
			LoginCheck: ng.BearerCheck("https://api."+id+".test/v1/models", nil, 401),
		})
	}
	return providers
}

// Install is no Dockerfile lines.
func (Harness) Install() string { return "" }

// Launch starts fake with the model, resumes it with --continue, each followed by the args the settings add, and writes the prompt into its folder.
func (h Harness) Launch(input ng.LaunchInput) ng.Launch {
	start := []string{"fake", "--model", input.Model}
	if input.Opening != "" {
		start = append(start, input.Opening)
	}
	return ng.Launch{
		Dir:    input.Dir,
		Start:  append(start, input.Args...),
		Resume: append([]string{"fake", "--continue"}, input.Args...),
		Env:    h.Env,
		Files:  []ng.AgentFile{{Path: ".fake/prompt.md", Content: input.Prompt}},
	}
}

// Conversation is saved in .fake/conversation, and read by fake-read: each line is "person: words", "agent: words" or "tool name: output".
func (Harness) Conversation(string) ng.Conversation {
	return ng.Conversation{Folder: ".fake", Keep: []string{"conversation"}, Read: []string{"fake-read"}, Turns: fakeTurns}
}

func fakeTurns(printed []byte) ([]ng.Turn, error) {
	var turns []ng.Turn
	for line := range strings.Lines(string(printed)) {
		// A conversation only grows, so a line's number stays its own.
		id := strconv.Itoa(len(turns))
		said, words, found := strings.Cut(strings.TrimSuffix(line, "\n"), ": ")
		switch name, isTool := strings.CutPrefix(said, "tool "); {
		case !found:
			return nil, fmt.Errorf("fake-read printed %q", line)
		case isTool:
			turns = append(turns, ng.Turn{ID: id, Tool: &ng.ToolCall{Name: name, Output: words}})
		default:
			turns = append(turns, ng.Turn{ID: id, Words: &ng.Words{Speaker: ng.Speaker(said), Text: words}})
		}
	}
	return turns, nil
}

// Repo is the repo at url, which a test knows ng can name.
func Repo(url string) ng.Repo {
	repo, err := ng.ParseRepo(url)
	if err != nil {
		panic("ngtest: " + url + " " + err.Error())
	}
	return repo
}

// Closer is an io.Closer that runs itself, for a fake of a lock to release.
type Closer func()

// Close runs the Closer.
func (c Closer) Close() error {
	c()
	return nil
}

// ServiceSettings reads a service.toml written as its image then its ports, such as "postgres:18-alpine 5432", as the service its folder names.
// It stands for the settings reader ng.ServiceReads takes.
func ServiceSettings(_ ng.Repo, file ng.RepoFile) (ng.Service, error) {
	name, _ := ng.ServiceOf(file.Path) // ng hands it only a service.toml
	settings := strings.Fields(string(file.Data))
	if len(settings) == 0 {
		return ng.Service{}, errors.New(file.Path + ": names no image")
	}
	service := ng.Service{Name: name, Image: settings[0]}
	for _, port := range settings[1:] {
		p, err := strconv.Atoi(port)
		if err != nil {
			return ng.Service{}, fmt.Errorf("port %q: %w", port, err)
		}
		service.Ports = append(service.Ports, p)
	}
	return service, nil
}

// PromptEdge starts the fake harness's prompt, which is the rest of its last line that starts with it.
const PromptEdge = "> "

// Prompt reads what follows PromptEdge, and finds no prompt without it.
func (Harness) Prompt(screen string) ng.Prompt {
	at := strings.LastIndex(screen, PromptEdge)
	if at < 0 {
		return ng.Prompt{}
	}
	typed, below, _ := strings.Cut(screen[at+len(PromptEdge):], "\n")
	if below == Stashed {
		return ng.PromptOf(typed)
	}
	return ng.PromptOf(typed).WithStashFree()
}

// Stashed is the line under the fake harness's prompt while its stash holds a draft.
const Stashed = "stashed"

// StashKey is ng.KeyStash.
func (Harness) StashKey() ng.Key { return ng.KeyStash }
