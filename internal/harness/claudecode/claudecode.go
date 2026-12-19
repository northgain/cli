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
	//go:embed resume.sh
	resume string
)

var tokenRest = regexp.MustCompile(`^[0-9]+-[A-Za-z0-9_-]+$`)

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
		LoginCheck: ng.LoginCheck{
			URL:     "https://api.anthropic.com/v1/models",
			Header:  "Authorization",
			Scheme:  "Bearer ",
			Fixed:   []string{"anthropic-version: 2023-06-01", "anthropic-beta: oauth-2025-04-20"},
			Refused: []int{401},
		},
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
	return ng.Launch{
		Dir:    input.Dir,
		Start:  append([]string{"claude"}, flags...),
		Resume: append([]string{"sh", "-c", resume, "sh", input.Dir}, flags...),
		Files: []ng.AgentFile{
			ng.JSONFile(".claude.json", firstRun{
				HasCompletedOnboarding: true,
				Projects:               map[string]project{input.Dir: {HasTrustDialogAccepted: true}},
			}),
			ng.ReadyFile(".claude/settings.json", settings),
			{Path: ".claude/CLAUDE.md", Content: input.Prompt},
		},
	}
}

// firstRun answers the screens Claude Code shows in a new home, which would wait for a key and hold back its hooks.
type firstRun struct {
	HasCompletedOnboarding bool               `json:"hasCompletedOnboarding"`
	Projects               map[string]project `json:"projects"`
}

type project struct {
	HasTrustDialogAccepted bool `json:"hasTrustDialogAccepted"`
}
