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
	anthropic := apiKey("anthropic", anthropicDirections, "sk-ant-api")
	anthropic.Rest = anthropicRest
	openai := apiKey("openai", openaiDirections, "sk-")
	// Every Anthropic key and token starts with sk- too.
	openai.Mistakes = []ng.Mistake{{Prefix: "sk-ant-", Why: "that is an Anthropic key or token, not an API key for openai"}}
	return []ng.Provider{anthropic, openai, apiKey("xai", xaiDirections, "xai-")}
}

func apiKey(id, directions, prefix string) ng.Provider {
	return ng.Provider{ID: id, Directions: directions, Credential: "an API key for " + id, Prefix: prefix}
}
