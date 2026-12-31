package ng

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Conversation is where a harness saves an agent's conversation, and how ng reads it without the harness.
type Conversation struct {
	// Folder, under AgentHome, holds the conversation. The harness's launch writes ConversationMark in it, so it is there from the agent's start.
	Folder string
	// Keep names what a container made only to read needs copied in from Folder: entries whose path in it starts with one of them, or all when empty.
	Keep []string
	// Read runs as the agent, in its container or one made from its image, with the most bytes to print as one more argument, as Command adds it.
	// It prints how many bytes it left out on its first line, then the newest whole records that fit.
	Read []string
	// Turns reads what Read printed after its first line, oldest first, with every tool's output whole.
	Turns func(printed []byte) ([]Turn, error)
}

// Command is the read that prints at most most bytes of the conversation, as Parse reads it.
func (c Conversation) Command(most int) []string {
	return append(slices.Clone(c.Read), strconv.Itoa(most))
}

// Parse reads what Command printed: how many bytes the size limit left out, and the turns that fit.
func (c Conversation) Parse(printed string) (leftOut int, turns []Turn, err error) {
	first, rest, _ := strings.Cut(printed, "\n")
	leftOut, err = strconv.Atoi(strings.TrimSpace(first))
	if err != nil || leftOut < 0 {
		return 0, nil, fmt.Errorf("its first line %q is not how many bytes were left out", Printable(first))
	}
	turns, err = c.Turns([]byte(rest))
	if err != nil {
		return 0, nil, err
	}
	return leftOut, turns, nil
}

// Speaker says who said a turn's words.
type Speaker string

// The speakers of a conversation.
const (
	// SpeakerPerson is whoever typed to the agent: the user, or ng on their behalf.
	SpeakerPerson Speaker = "person"
	SpeakerAgent  Speaker = "agent"
)

// Turn is one turn of a saved conversation: words, or one call of a tool. Exactly one is set.
type Turn struct {
	Words *Words
	Tool  *ToolCall
}

// Words are what one speaker said.
type Words struct {
	Speaker Speaker
	Text    string
}

// ToolCall is one tool the agent ran, with what it gave the tool and what the tool answered.
type ToolCall struct {
	Name string
	// Input is what the agent gave the tool, as the harness saved it: JSON, or text.
	Input string
	// Output is what the tool answered, empty while it runs.
	Output string
}

// LogEntry is a turn as ng shows it: words in full, and a tool call on one line with the start of its output.
type LogEntry struct {
	Words *Words
	Tool  *ToolShown
}

// ToolShown is a tool call cut to what ng shows of it.
type ToolShown struct {
	Name string
	// Input is on one line, at most mostToolInput characters.
	Input string
	// Output is its first mostToolLines lines, and LinesLeft how many more there were.
	Output    []string
	LinesLeft int
}

const (
	mostToolLines = 10
	mostToolInput = 100
)

// LogEntries shapes turns for showing, the one place a tool's input and output are cut.
// Each turn is redacted whole before it is cut, so a cut never leaves the start of a secret to show.
func LogEntries(turns []Turn, secrets []Secret) []LogEntry {
	entries := make([]LogEntry, 0, len(turns))
	for _, turn := range turns {
		turn = turn.Redacted(secrets)
		switch {
		case turn.Words != nil:
			entries = append(entries, LogEntry{Words: turn.Words})
		case turn.Tool != nil:
			entries = append(entries, LogEntry{Tool: toolShown(*turn.Tool)})
		}
	}
	return entries
}

// Redacted is the turn with each secret in it replaced, as Redact does.
func (t Turn) Redacted(secrets []Secret) Turn {
	if t.Words != nil {
		words := *t.Words
		words.Text = Redact(words.Text, secrets)
		t.Words = &words
	}
	if t.Tool != nil {
		call := *t.Tool
		call.Name, call.Input, call.Output = Redact(call.Name, secrets), Redact(call.Input, secrets), Redact(call.Output, secrets)
		t.Tool = &call
	}
	return t
}

func toolShown(call ToolCall) *ToolShown {
	shown := &ToolShown{Name: call.Name, Input: cutLine(call.Input, mostToolInput)}
	output := strings.TrimRight(call.Output, "\n")
	if output == "" {
		return shown
	}
	lines := strings.Split(output, "\n")
	shown.Output = lines[:min(len(lines), mostToolLines)]
	shown.LinesLeft = len(lines) - len(shown.Output)
	return shown
}

// secretPiece is how many characters of a secret in a row Redact replaces wherever they are,
// so a secret a line's end, a border or a cut split in two is still replaced.
const secretPiece = 12

// Redact makes text safe to show: control characters dropped, then each secret replaced with [redacted], whole or in pieces.
// Dropping first means a control character inside a token cannot hide it from the replacement.
func Redact(text string, secrets []Secret) string {
	text = Printable(text)
	values := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		if value := Printable(secret.Reveal()); value != "" {
			values = append(values, value)
		}
	}
	// A longer value first, so one that holds another is replaced whole.
	slices.SortFunc(values, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, value := range values {
		text = strings.ReplaceAll(text, value, redacted)
	}
	return withoutPieces(text, values)
}

// withoutPieces replaces each run of text made of secretPiece characters in a row of one of values, and as much after it as goes on so.
func withoutPieces(text string, values []string) string {
	pieces := map[string]bool{}
	for _, value := range values {
		for i := 0; i+secretPiece <= len(value); i++ {
			pieces[value[i:i+secretPiece]] = true
		}
	}
	if len(pieces) == 0 {
		return text
	}
	var shown strings.Builder
	for i := 0; i < len(text); {
		if i+secretPiece > len(text) || !pieces[text[i:i+secretPiece]] {
			shown.WriteByte(text[i])
			i++
			continue
		}
		end := i + secretPiece
		for end < len(text) && pieces[text[end+1-secretPiece:end+1]] {
			end++
		}
		shown.WriteString(redacted)
		i = end
	}
	return shown.String()
}

// ConversationMark is the file a harness's launch writes in its conversation's folder.
// Docker cannot copy a folder that is not there, so the mark keeps it there before the harness saves anything.
func ConversationMark(folder string) AgentFile {
	return AgentFile{Path: folder + "/.ng", Content: "ng reads the conversation saved in this folder.\n"}
}
