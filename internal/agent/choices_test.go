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
