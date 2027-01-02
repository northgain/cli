package opencode

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// row is one line read.sql prints: a speaker's words, or a tool's call.
type row struct {
	ID      string          `json:"id"`
	Speaker ng.Speaker      `json:"speaker"`
	Text    string          `json:"text"`
	Tool    string          `json:"tool"`
	Input   json.RawMessage `json:"input"`
	Output  *string         `json:"output"`
}

// turns reads what read.sql printed, oldest first. sqlite3 prints whole lines, so one that is not JSON is a fault.
func turns(printed []byte) ([]ng.Turn, error) {
	var found []ng.Turn
	for line := range bytes.Lines(printed) {
		var r row
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, fmt.Errorf("read OpenCode's conversation: %w", err)
		}
		switch {
		case r.Tool != "":
			call := &ng.ToolCall{Name: r.Tool, Input: input(r.Input)}
			if r.Output != nil {
				call.Output = *r.Output
			}
			found = append(found, ng.Turn{ID: r.ID, Tool: call})
		case r.Speaker == ng.SpeakerPerson || r.Speaker == ng.SpeakerAgent:
			found = append(found, ng.Turn{ID: r.ID, Words: &ng.Words{Speaker: r.Speaker, Text: r.Text}})
		}
	}
	return found, nil
}

// input is a tool's input as JSON, or the text OpenCode saved while the agent was still writing it.
func input(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	return string(raw)
}
