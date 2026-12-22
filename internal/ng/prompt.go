package ng

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"text/template"
	"text/template/parse"
)

// PromptName is the file in a kind's folder that holds its prompt.
const PromptName = "prompt.md"

// repoKindsDir holds one folder for each kind in a repo's .ng, in its root and in each app's.
const repoKindsDir = ".ng/agents"

// KindLevel is where a file of a kind was found. For one file, the nearest level wins.
type KindLevel string

// The levels a file of a kind can be found at, nearest first.
const (
	KindInApp   KindLevel = "app"
	KindInRoot  KindLevel = "root"
	KindOnMac   KindLevel = "mac"
	KindBuiltIn KindLevel = "built-in"
)

// KindDir is a folder of a kind in a repo, at its level.
type KindDir struct {
	Level KindLevel
	// Path is from the repo's root, and ends in a slash.
	Path string
}

// KindFile is one file of a kind, such as its prompt, and where it was found.
type KindFile struct {
	Level KindLevel
	// Repo is the repo of a file found in an app or a repo's root.
	Repo Repo
	// Path is from the repo's root, on this Mac, or among the files built into ng, such as worker/prompt.md.
	Path string
	Text string
}

// Where names the file to the user.
func (f KindFile) Where() string {
	switch f.Level {
	case KindInApp, KindInRoot:
		return f.Repo.FileWhere(f.Path)
	case KindBuiltIn:
		return "the " + f.Path + " built into ng"
	}
	return f.Path
}

// KindDirs is the folders of the agent's kind in the repo it cloned, nearest first:
// the app's whose tracker file defines its ticket's prefix, when that file is in the same repo, then the repo root's.
// An agent on a name has no repo, so it has none.
func (a Agent) KindDirs(tracker TrackerFile) []KindDir {
	if a.Checkout == (Checkout{}) {
		return nil
	}
	root := KindDir{Level: KindInRoot, Path: repoKindsDir + "/" + a.Kind + "/"}
	if tracker.Level != TrackerInApp || !tracker.Repo.Is(a.Checkout.Repo) {
		return []KindDir{root}
	}
	return []KindDir{{Level: KindInApp, Path: tracker.App + root.Path}, root}
}

// KindFilesFound is every copy of one file of a kind that a start found for an agent.
type KindFilesFound struct {
	// Repo is the repo the agent cloned, and Read what was read of Name in each of Dirs.
	Repo Repo
	Dirs []KindDir
	Name string
	Read []RepoFile
	// Mac and BuiltIn are nil when this Mac, or ng, has none.
	Mac     *KindFile
	BuiltIn *KindFile
}

// Nearest is the copy the agent takes. It reports false when there is none.
func (f KindFilesFound) Nearest() (KindFile, bool) {
	for _, dir := range f.Dirs {
		for _, file := range f.Read {
			if file.Path == dir.Path+f.Name {
				return KindFile{Level: dir.Level, Repo: f.Repo, Path: file.Path, Text: string(file.Data)}, true
			}
		}
	}
	for _, file := range []*KindFile{f.Mac, f.BuiltIn} {
		if file != nil {
			return *file, true
		}
	}
	return KindFile{}, false
}

// promptData is what a kind's prompt may name, in Go's template syntax, such as {{.Ticket.Title}}.
// Its fields are the placeholders the shipped prompt lists at its top, so a field renamed here breaks a user's prompt.
type promptData struct {
	// Ticket is nil for an agent started on a name.
	Ticket *promptTicket
}

type promptTicket struct {
	// ID is the ticket as the user typed it, such as api-42.
	ID    string
	Title string
	Body  string
	// Repo is the repo the agent cloned, named by its host and path.
	Repo    string
	Branch  string
	Closing string
}

// Prompt is the agent's kind's prompt with its placeholders filled: for an agent on a ticket, from the agent and what its tracker said of the ticket.
// The ticket's text is data and is never read as a placeholder. A prompt ng cannot fill is refused, naming where it came from.
// It panics when an agent on a ticket is given no ticket, since its prompt would quietly lack it.
func (a Agent) Prompt(prompt KindFile, ticket *TicketDetails) (string, *Diagnostic) {
	var data promptData
	if id, on := a.Ticket(); on {
		if ticket == nil {
			panic(fmt.Sprintf("ng: the prompt of %s was filled with no ticket", a.Named()))
		}
		data.Ticket = &promptTicket{
			ID:      id.String(),
			Title:   ticket.Title,
			Body:    ticket.Body,
			Repo:    a.Checkout.Repo.Name,
			Branch:  a.Checkout.Branch,
			Closing: ticket.Closing,
		}
	}
	name := a.Kind + "/" + PromptName
	if err := checkPlain(name, prompt.Text); err != nil {
		return "", unusablePrompt(prompt.Where(), err)
	}
	filled, err := fill(name, prompt.Text, data)
	if err != nil {
		return "", unusablePrompt(prompt.Where(), err)
	}
	return filled, nil
}

// plainFuncs is every function a prompt may call: each answers at once, and none can build a large text.
func plainFuncs() []string {
	return []string{"and", "or", "not", "eq", "ne"}
}

// checkPlain refuses a prompt that loops, calls a template or calls any other function.
// A repo's prompt is filled on the Mac, and any of those could run for ever or fill its memory.
func checkPlain(name, text string) error {
	parsed, err := template.New(name).Parse(text)
	if err != nil {
		return err //nolint:wrapcheck // the template's error names the file and the line
	}
	if len(parsed.Templates()) > 1 {
		return errors.New("it defines a template, which a prompt may not")
	}
	if parsed.Tree == nil {
		return nil
	}
	return checkNode(parsed.Root)
}

func checkNode(node parse.Node) error {
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return nil
		}
		for _, child := range n.Nodes {
			if err := checkNode(child); err != nil {
				return err
			}
		}
	case *parse.ActionNode:
		return checkNode(n.Pipe)
	case *parse.IfNode:
		return errors.Join(checkNode(n.Pipe), checkNode(n.List), checkNode(n.ElseList))
	case *parse.WithNode:
		return errors.Join(checkNode(n.Pipe), checkNode(n.List), checkNode(n.ElseList))
	case *parse.PipeNode:
		for _, command := range n.Cmds {
			if err := checkNode(command); err != nil {
				return err
			}
		}
	case *parse.CommandNode:
		for _, arg := range n.Args {
			if err := checkNode(arg); err != nil {
				return err
			}
		}
	case *parse.IdentifierNode:
		if !slices.Contains(plainFuncs(), n.Ident) {
			return fmt.Errorf("it calls %s, and a prompt may call only %s", n.Ident, strings.Join(plainFuncs(), ", "))
		}
	case *parse.RangeNode:
		return errors.New("it loops with range, which a prompt may not")
	case *parse.TemplateNode:
		return errors.New("it calls a template, which a prompt may not")
	}
	return nil
}

func unusablePrompt(where string, err error) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "ng cannot fill the placeholders of " + where,
		Detail:   Printable(err.Error()),
		Fix:      "use only " + placeholders() + ", each inside {{if .Ticket}} ... {{end}}",
	}
}

// placeholders lists every placeholder a prompt may name, read from what fills them so the list cannot fall behind.
func placeholders() string {
	ticket := reflect.TypeFor[promptTicket]()
	names := make([]string, 0, ticket.NumField())
	for field := range ticket.Fields() {
		names = append(names, "{{.Ticket."+field.Name+"}}")
	}
	return strings.Join(names, ", ")
}
