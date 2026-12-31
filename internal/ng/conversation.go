package ng

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Conversation is where a harness saves an agent's conversation, and how ng reads it without the harness.
type Conversation struct {
	// Folder, under AgentHome, holds the conversation. The harness's launch writes ConversationMark in it, so it is there from the agent's start.
	Folder string
	// Keep names what a container made only to read needs copied in from Folder: entries whose path in it starts with one of them, or all when empty.
	Keep []string
	// Read runs as the agent, in its container or one made from its image, with the most bytes to print as one more argument.
	// It prints how many bytes it left out on its first line, then the newest whole records that fit.
	Read []string
	// Turns reads what Read printed after its first line, oldest first, with every tool's output whole.
	Turns func(printed []byte) ([]Turn, error)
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
func LogEntries(turns []Turn) []LogEntry {
	entries := make([]LogEntry, 0, len(turns))
	for _, turn := range turns {
		switch {
		case turn.Words != nil:
			entries = append(entries, LogEntry{Words: turn.Words})
		case turn.Tool != nil:
			entries = append(entries, LogEntry{Tool: toolShown(*turn.Tool)})
		}
	}
	return entries
}

func toolShown(call ToolCall) *ToolShown {
	shown := &ToolShown{Name: call.Name, Input: oneLine(call.Input, mostToolInput)}
	output := strings.TrimRight(call.Output, "\n")
	if output == "" {
		return shown
	}
	lines := strings.Split(output, "\n")
	shown.Output = lines[:min(len(lines), mostToolLines)]
	shown.LinesLeft = len(lines) - len(shown.Output)
	return shown
}

// oneLine joins text's lines and runs of spaces into single spaces, cut to most characters with an ellipsis.
func oneLine(text string, most int) string {
	joined := strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(joined) <= most {
		return joined
	}
	return string([]rune(joined)[:most-1]) + "…"
}

// Redact makes text safe to show: control characters dropped, then each secret's value replaced with [redacted].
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
	return text
}

// ConversationMark is the file a harness's launch writes in its conversation's folder.
// Docker cannot copy a folder that is not there, so the mark keeps it there before the harness saves anything.
func ConversationMark(folder string) AgentFile {
	return AgentFile{Path: folder + "/.ng", Content: "ng reads the conversation saved in this folder.\n"}
}
