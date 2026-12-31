package claudecode

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// record is one line of a conversation Claude Code saved. Only a user's or the assistant's message is a turn.
type record struct {
	Type    string `json:"type"`
	IsMeta  bool   `json:"isMeta"`
	Message struct {
		Content content `json:"content"`
	} `json:"message"`
}

// content is a message's text, or its blocks: text, a tool's use, or a tool's result.
type content []block

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   content         `json:"content"`
}

// UnmarshalJSON reads content saved as plain text as one text block.
func (c *content) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*c = content{{Type: "text", Text: text}}
		return nil
	}
	var blocks []block
	if err := json.Unmarshal(data, &blocks); err != nil {
		return err //nolint:wrapcheck // the caller says which line
	}
	*c = blocks
	return nil
}

// text joins the text of every text block.
func (c content) text() string {
	var texts []string
	for _, b := range c {
		if b.Type == "text" && b.Text != "" {
			texts = append(texts, b.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// turns reads a saved conversation, oldest first. Each tool's result is joined to its call by the call's ID.
// A line that is not JSON is left out: the line being written as the file is read is cut short.
func turns(printed []byte) ([]ng.Turn, error) {
	var found []ng.Turn
	calls := map[string]*ng.ToolCall{}
	for line := range bytes.Lines(printed) {
		var r record
		if json.Unmarshal(line, &r) != nil || r.IsMeta {
			continue
		}
		switch r.Type {
		case "user":
			found = append(found, userTurns(r.Message.Content, calls)...)
		case "assistant":
			found = append(found, assistantTurns(r.Message.Content, calls)...)
		}
	}
	return found, nil
}

func userTurns(c content, calls map[string]*ng.ToolCall) []ng.Turn {
	var found []ng.Turn
	for _, b := range c {
		switch b.Type {
		case "text":
			found = append(found, ng.Turn{Words: &ng.Words{Speaker: ng.SpeakerPerson, Text: b.Text}})
		case "tool_result":
			if call, ok := calls[b.ToolUseID]; ok {
				call.Output = b.Content.text()
			}
		}
	}
	return found
}

func assistantTurns(c content, calls map[string]*ng.ToolCall) []ng.Turn {
	var found []ng.Turn
	for _, b := range c {
		switch b.Type {
		case "text":
			found = append(found, ng.Turn{Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: b.Text}})
		case "tool_use":
			call := &ng.ToolCall{Name: b.Name, Input: string(b.Input)}
			calls[b.ID] = call
			found = append(found, ng.Turn{Tool: call})
		}
	}
	return found
}
