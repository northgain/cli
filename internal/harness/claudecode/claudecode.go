// Package claudecode is the Claude Code harness.
package claudecode

import (
	_ "embed"
	"regexp"

	"github.com/northgain/cli/internal/ng"
)

var (
	//go:embed directions/anthropic.txt
	directions string
	//go:embed install.dockerfile
	install string
	//go:embed settings.json
	settings string
	//go:embed keybindings.json
	keybindings string
	//go:embed resume.sh
	resume string
	//go:embed read.sh
	readScript string
)

var (
	tokenRest     = regexp.MustCompile(`^[0-9]+-[A-Za-z0-9_-]+$`)
	notFolderName = regexp.MustCompile(`[^A-Za-z0-9]`)
)

// Harness is Claude Code.
type Harness struct{}

// ID names Claude Code in config.toml and in the Keychain.
func (Harness) ID() string { return "claude-code" }

// Name is how Claude Code is shown to the user.
func (Harness) Name() string { return "Claude Code" }

// Providers is Anthropic alone. Only a token claude setup-token gives is taken, so agents run on the user's Claude plan.
func (Harness) Providers() []ng.Provider {
	return []ng.Provider{{
		ID:         "anthropic",
		Env:        "CLAUDE_CODE_OAUTH_TOKEN",
		Directions: directions,
		Credential: "a token claude setup-token gives",
		Prefix:     "sk-ant-oat",
		Rest:       tokenRest,
		// Listing models spends nothing, and an OAuth token must name the beta that lets it reach the API.
		LoginCheck: ng.BearerCheck("https://api.anthropic.com/v1/models",
			[]string{"anthropic-version: 2023-06-01", "anthropic-beta: oauth-2025-04-20"}, 401),
	}}
}

// Install puts the pinned Claude Code in the agent image.
func (Harness) Install() string { return install }

// Launch runs Claude Code with its permission prompts off: the agent's container is the only confinement.
func (Harness) Launch(input ng.LaunchInput) ng.Launch {
	flags := []string{"--dangerously-skip-permissions"}
	if input.Model != "" {
		flags = append(flags, "--model", input.Model)
	}
	// The opening goes before the user's args, one of which could take it for its own value.
	start := append([]string{"claude"}, flags...)
	if input.Opening != "" {
		start = append(start, input.Opening)
	}
	flags = append(flags, input.Args...)
	return ng.Launch{
		Dir:    input.Dir,
		Start:  append(start, input.Args...),
		Resume: append([]string{"sh", "-c", resume, "sh", projectFolder(input.Dir)}, flags...),
		// Claude Code reads it from its environment alone, and would still ask about an rm it cannot check.
		Env: map[string]string{"CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS": "1"},
		Files: []ng.AgentFile{
			ng.JSONFile(".claude.json", state{
				HasCompletedOnboarding: true,
				Projects:               map[string]project{input.Dir: {HasTrustDialogAccepted: true}},
				MCPServers:             servers(input.HasHubToken),
			}),
			ng.ReadyFile(".claude/settings.json", settings),
			{Path: ".claude/CLAUDE.md", Content: input.Prompt},
			{Path: ".claude/keybindings.json", Content: keybindings},
			ng.ConversationMark(projectFolder(input.Dir)),
		},
	}
}

// state answers the screens Claude Code shows in a new home, which would wait for a key and hold back its hooks.
// It holds the MCP servers of the user's own scope, which Claude Code uses without asking.
type state struct {
	HasCompletedOnboarding bool               `json:"hasCompletedOnboarding"`
	Projects               map[string]project `json:"projects"`
	MCPServers             map[string]server  `json:"mcpServers,omitempty"`
}

type project struct {
	HasTrustDialogAccepted bool `json:"hasTrustDialogAccepted"`
}

// server is an MCP server. Claude Code fills ${NAME} in its URL and headers from its environment each time it connects.
type server struct {
	Type    string            `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	// AlwaysLoad offers the tools from the first prompt, where Claude Code would have the model search for them.
	AlwaysLoad bool `json:"alwaysLoad"`
	// Timeout is how many milliseconds a call may take, and as long may pass with no word from the server.
	Timeout int64 `json:"timeout"`
}

func servers(hasHubToken bool) map[string]server {
	if !hasHubToken {
		return nil
	}
	return map[string]server{ng.HubServer: {
		Type:       "http",
		URL:        "http://${" + ng.HubEnv + "}",
		Headers:    map[string]string{"Authorization": "Bearer ${" + ng.HubTokenEnv + "}"},
		AlwaysLoad: true,
		Timeout:    ng.MostHubCall.Milliseconds(),
	}}
}

// projectFolder is where Claude Code keeps the conversations of dir, under the home:
// the folder's path with all but its letters and digits as a -.
func projectFolder(dir string) string {
	return ".claude/projects/" + notFolderName.ReplaceAllString(dir, "-")
}

// Conversation reads the newest conversation Claude Code saved for dir, a file of one JSON record a line.
func (Harness) Conversation(dir string) ng.Conversation {
	folder := projectFolder(dir)
	return ng.Conversation{
		Folder: folder,
		Read:   []string{"/bin/sh", "-c", readScript, "sh", folder},
		Turns:  turns,
	}
}
