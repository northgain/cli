package agent_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func TestChoices_OffersEveryKindAndEachAddedHarness(t *testing.T) {
	choices := agent.Choices{Settings: agenttest.AddedSettings(), Kinds: agenttest.Kinds{"worker": {}, "griller": {}}, Harnesses: []ng.Harness{ngtest.Harness{}}}

	got, err := choices.Run(t.Context(), agent.ChoicesInput{})
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"griller", "worker"}; !slices.Equal(got.Kinds, want) {
		t.Errorf("Kinds = %q, want %q", got.Kinds, want)
	}
	if want := []string{"fake"}; !slices.Equal(got.Harnesses, want) {
		t.Errorf("Harnesses = %q, want %q", got.Harnesses, want)
	}
	if got.DefaultHarness != "fake" {
		t.Errorf("DefaultHarness = %q, want fake", got.DefaultHarness)
	}
}

func TestChoices_SaysToRunSetupWithNoSettingsFile(t *testing.T) {
	choices := agent.Choices{Settings: agenttest.Settings{}, Kinds: agenttest.Kinds{}}

	_, err := choices.Run(t.Context(), agent.ChoicesInput{})

	if err == nil || !strings.Contains(err.Error(), "run ng setup") {
		t.Errorf("err = %v, want one that says to run ng setup", err)
	}
}

func TestChoices_TicksTheReposDefaultReposNames(t *testing.T) {
	cli, web := ngtest.Repo("https://github.com/northgain/cli"), ngtest.Repo("https://github.com/northgain/web")
	tests := []struct {
		name        string
		defaults    ng.RepoChoice
		wantDefault []ng.Repo
		wantRefused string
	}{
		{name: "left out, every repo", wantDefault: []ng.Repo{cli, web}},
		{name: "named, only those", defaults: ng.RepoChoice{Only: []string{"web"}}, wantDefault: []ng.Repo{web}},
		{name: "a name that is not listed refuses every start", defaults: ng.RepoChoice{Only: []string{"api"}}, wantRefused: `default_repos in config.toml: "api" is not one of the repos ng works on`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := agenttest.AddedSettings()
			settings.Held.File.Repos, settings.Held.File.DefaultRepos = []ng.Repo{cli, web}, tt.defaults
			choices := agent.Choices{Settings: settings, Kinds: agenttest.Kinds{}, Harnesses: []ng.Harness{ngtest.Harness{}}}

			got, err := choices.Run(t.Context(), agent.ChoicesInput{})
			if err != nil {
				t.Fatal(err)
			}

			refused := ""
			if got.Refused != nil {
				refused = got.Refused.Summary
			}
			if !slices.Equal(got.DefaultRepos, tt.wantDefault) || refused != tt.wantRefused {
				t.Errorf("DefaultRepos = %v, refused %q, want %v, refused %q", got.DefaultRepos, refused, tt.wantDefault, tt.wantRefused)
			}
		})
	}
}
