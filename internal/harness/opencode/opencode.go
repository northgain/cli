// Package opencode is the OpenCode harness.
package opencode

import (
	_ "embed"
	"regexp"

	"github.com/northgain/cli/internal/ng"
)

var (
	//go:embed directions/anthropic.txt
	anthropicDirections string
	//go:embed directions/openai.txt
	openaiDirections string
	//go:embed directions/xai.txt
	xaiDirections string
	//go:embed install.dockerfile
	install string
	//go:embed ready.js
	ready string
	//go:embed read.sh
	readScript string
	//go:embed read.sql
	readQuery string
)

var anthropicRest = regexp.MustCompile(`^[0-9]+-[A-Za-z0-9_-]+$`)

// Harness is OpenCode.
type Harness struct{}

// ID names OpenCode in config.toml and in the Keychain.
func (Harness) ID() string { return "opencode" }

// Name is how OpenCode is shown to the user.
func (Harness) Name() string { return "OpenCode" }

// Providers is each provider OpenCode logs in to, each with an API key the user creates in its console.
func (Harness) Providers() []ng.Provider {
	anthropic := apiKey("anthropic", "ANTHROPIC_API_KEY", anthropicDirections, "sk-ant-api")
	anthropic.Rest = anthropicRest
	anthropic.LoginCheck = ng.LoginCheck{
		URL:     "https://api.anthropic.com/v1/models",
		Header:  "x-api-key",
		Fixed:   []string{"anthropic-version: 2023-06-01"},
		Refused: []int{401},
	}
	openai := apiKey("openai", "OPENAI_API_KEY", openaiDirections, "sk-")
	// Every Anthropic key and token starts with sk- too.
	openai.Mistakes = []ng.Mistake{{Prefix: "sk-ant-", Why: "that is an Anthropic key or token, not an API key for openai"}}
	openai.LoginCheck = ng.BearerCheck("https://api.openai.com/v1/models", nil, 401)
	xai := apiKey("xai", "XAI_API_KEY", xaiDirections, "xai-")
	// xAI answers a key it does not know with 400, not 401.
	xai.LoginCheck = ng.BearerCheck("https://api.x.ai/v1/models", nil, 400, 401)
	return []ng.Provider{anthropic, openai, xai}
}

func apiKey(id, env, directions, prefix string) ng.Provider {
	return ng.Provider{ID: id, Env: env, Directions: directions, Credential: "an API key for " + id, Prefix: prefix}
}

// Install puts the pinned OpenCode in the agent image.
func (Harness) Install() string { return install }

// Launch runs OpenCode approving every permission: the agent's container is the only confinement.
// OpenCode takes its model from its config, and continuing with no session starts a new one.
func (Harness) Launch(input ng.LaunchInput) ng.Launch {
	start := []string{"opencode", "--standalone", "--auto"}
	if input.Opening != "" {
		start = append(start, "--prompt", input.Opening)
	}
	// Standalone keeps the server in this process, which is the one that holds the providers' keys.
	return ng.Launch{
		Dir:    input.Dir,
		Start:  append(start, input.Args...),
		Resume: append([]string{"opencode", "--standalone", "--auto", "--continue"}, input.Args...),
		Files: []ng.AgentFile{
			ng.JSONFile(".config/opencode/opencode.json", config{Update: "disable", Model: input.Model, MCP: servers(input.HasHubToken)}),
			ng.ReadyFile(".config/opencode/plugins/ng-ready.js", ready),
			{Path: ".config/opencode/AGENTS.md", Content: input.Prompt},
			ng.ConversationMark(dataFolder),
		},
	}
}

type config struct {
	Update string `json:"update"`
	Model  string `json:"model,omitempty"`
	MCP    *mcp   `json:"mcp,omitempty"`
}

type mcp struct {
	Servers map[string]server `json:"servers"`
}

// server is an MCP server. OpenCode fills {env:NAME} in its config from its environment as it reads it.
type server struct {
	Type    string            `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	// OAuth is false, as the hub takes only the token and has no login.
	OAuth bool `json:"oauth"`
	// CodeMode is false, or the model reaches the tools only from code it writes, and is not offered them.
	CodeMode bool    `json:"codemode"`
	Timeout  timeout `json:"timeout"`
}

// timeout is in milliseconds.
type timeout struct {
	Execution int64 `json:"execution"`
}

func servers(hasHubToken bool) *mcp {
	if !hasHubToken {
		return nil
	}
	return &mcp{Servers: map[string]server{ng.HubServer: {
		Type:    "remote",
		URL:     "http://{env:" + ng.HubEnv + "}",
		Headers: map[string]string{"Authorization": "Bearer {env:" + ng.HubTokenEnv + "}"},
		Timeout: timeout{Execution: ng.MostHubCall.Milliseconds()},
	}}}
}

// dataFolder is where OpenCode keeps its data under the home, and database the file of its sessions there.
// SQLite keeps database-wal and database-shm beside it while it writes.
const (
	dataFolder = ".local/share/opencode"
	database   = "opencode.db"
)

// Conversation reads the newest top-level session in OpenCode's database, with sqlite3, read-only.
// OpenCode runs only in the agent's folder, so the newest session is the folder's.
func (Harness) Conversation(string) ng.Conversation {
	return ng.Conversation{
		Folder: dataFolder,
		Keep:   []string{database},
		Read:   []string{"/bin/sh", "-c", readScript, "sh", dataFolder + "/" + database, readQuery},
		Turns:  turns,
	}
}
