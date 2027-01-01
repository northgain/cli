package ng

import (
	"fmt"
	"strings"
	"testing"
)

func TestPrompt_HoldsALineHoweverItIsWrapped(t *testing.T) {
	tests := []struct {
		name   string
		prompt Prompt
		want   bool
	}{
		{name: "whole", prompt: PromptOf(WakeLine()), want: true},
		{name: "with the stash free", prompt: PromptOf(WakeLine()).WithStashFree(), want: true},
		{name: "wrapped", prompt: PromptOf(strings.Replace(WakeLine(), " ", "\n  ", 3)), want: true},
		{name: "beside other text", prompt: PromptOf("keep this. " + WakeLine())},
		{name: "cut short", prompt: PromptOf(WakeLine()[:20])},
		{name: "empty", prompt: PromptOf(" \n")},
		{name: "not found", prompt: Prompt{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.prompt.Holds(WakeLine()); got != tt.want {
				t.Errorf("Holds() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestPrompt_NeverShowsItsText(t *testing.T) {
	prompt := PromptOf("half a thought")

	if got := fmt.Sprintf("%v %+v %s", prompt, struct{ P Prompt }{prompt}, prompt); strings.Contains(got, "half") {
		t.Errorf("printed as %q, want its text left out", got)
	}
}
