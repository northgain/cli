package ng

import (
	"errors"
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"
	"text/template"
	"text/template/parse"
)

// The files in a kind's folder that a start reads for a harness it starts afresh.
const (
	// PromptName holds the kind's prompt.
	PromptName = "prompt.md"
	// KindSettingsName holds the kind's settings.
	KindSettingsName = "agent.toml"
)

// KindFileNames is every file ng itself reads in a kind's folder. Any other is there for the kind's Dockerfile to copy.
func KindFileNames() []string {
	return []string{KindSettingsName, PromptName, Dockerfile}
}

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

// InRepo means the file is in the agent's main repo, in an app or at its root.
func (f KindFile) InRepo() bool {
	return f.Level == KindInApp || f.Level == KindInRoot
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

// KindDirs is the folders of the agent's kind in its main repo, nearest first:
// the app's whose tracker file defines its ticket's prefix, when that file is in the same repo, then the repo root's.
// An agent with no main repo has none. One on a name has no tracker file, so it has only the root's.
func (a Agent) KindDirs(tracker TrackerFile) []KindDir {
	main, has := a.MainRepo()
	if !has {
		return nil
	}
	root := KindDir{Level: KindInRoot, Path: repoKindsDir + "/" + a.Kind + "/"}
	if tracker.Level != TrackerInApp || !tracker.Repo.Is(main) {
		return []KindDir{root}
	}
	return []KindDir{{Level: KindInApp, Path: tracker.App + root.Path}, root}
}

// KindFilesFound is every copy of a kind's files that a start found for an agent.
type KindFilesFound struct {
	// Repo is the agent's main repo, and Read every one of the kind's files in Dirs, all from one commit.
	Repo Repo
	Dirs []KindDir
	Read []RepoFile
	// MacDir is this Mac's folder of the kind, whether it is there or not, and ends in a slash.
	MacDir string
	// Mac and BuiltIn hold each file this Mac and ng have, by its name.
	Mac     map[string]KindFile
	BuiltIn map[string]KindFile
}

// Nearest is the copy of the file name, such as prompt.md, that the agent takes. It reports false when there is none.
func (f KindFilesFound) Nearest(name string) (KindFile, bool) {
	for _, dir := range f.Dirs {
		for _, file := range f.Read {
			if file.Path == dir.Path+name {
				return KindFile{Level: dir.Level, Repo: f.Repo, Path: file.Path, Text: string(file.Data)}, true
			}
		}
	}
	for _, files := range []map[string]KindFile{f.Mac, f.BuiltIn} {
		if file, found := files[name]; found {
			return file, true
		}
	}
	return KindFile{}, false
}

// CheckKind refuses a kind found nowhere, naming every place ng looked.
// A kind exists when this Mac or ng has it, as known lists, or when the agent's main repo holds its agent.toml or its prompt.
func (a Agent) CheckKind(known []string, found KindFilesFound) error {
	inRepo := slices.ContainsFunc(found.Read, func(file RepoFile) bool { return path.Base(file.Path) != Dockerfile })
	if slices.Contains(known, a.Kind) || inRepo {
		return nil
	}
	looked := make([]string, 0, len(found.Dirs)+2)
	for _, dir := range found.Dirs {
		looked = append(looked, found.Repo.FileWhere(dir.Path))
	}
	return NameError{What: "a kind", Name: a.Kind, Valid: known, Looked: append(looked, found.MacDir, "the kinds built into ng")}
}

// Unusable refuses a kind's file for what err says is wrong with it.
// A repo's copy is read from its mirror, so an edit counts only once it is on the default branch.
func (f KindFile) Unusable(err error) *Diagnostic {
	refused := Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "ng cannot use " + f.Where(),
		Detail:   Printable(err.Error()),
		Fix:      "edit " + f.Where(),
	}
	if f.InRepo() {
		refused.Fix = "correct it on the default branch of " + Printable(f.Repo.Name)
	}
	return &refused
}

// promptData is what a kind's prompt may name, in Go's template syntax, such as {{.Ticket.Title}}.
// Its fields are the placeholders the shipped prompt lists at its top, so a field renamed here breaks a user's prompt.
type promptData struct {
	// Ticket is nil for an agent started on a name.
	Ticket *promptTicket
	// Repos lists each repo the agent cloned and its folder, one to a line, since a prompt may not loop. It is empty for an agent that clones none.
	Repos string
	// Branch is the branch every repo is on.
	Branch string
}

func (a Agent) repoLines() string {
	var lines []string
	for _, clone := range a.Clones() {
		lines = append(lines, "- "+clone.Repo.Name+" in "+clone.Dir)
	}
	return strings.Join(lines, "\n")
}

type promptTicket struct {
	// ID is the ticket as the user typed it, such as api-42.
	ID    string
	Title string
	Body  string
	// Repo is the ticket's own repo, named by its host and path.
	Repo    string
	Branch  string
	Closing string
}

// Prompt is the agent's kind's prompt with its placeholders filled: for an agent on a ticket, from the agent and what its tracker said of the ticket.
// The ticket's text is data and is never read as a placeholder. A prompt ng cannot fill is refused, naming where it came from.
// It panics when an agent on a ticket is given no ticket, since its prompt would quietly lack it.
func (a Agent) Prompt(prompt KindFile, ticket *TicketDetails) (string, *Diagnostic) {
	data := promptData{Repos: a.repoLines(), Branch: a.Checkout.Branch}
	if id, on := a.Ticket(); on {
		if ticket == nil {
			panic(fmt.Sprintf("ng: the prompt of %s was filled with no ticket", a.Named()))
		}
		main, _ := a.MainRepo()
		data.Ticket = &promptTicket{
			ID:      id.String(),
			Title:   ticket.Title,
			Body:    ticket.Body,
			Repo:    main.Name,
			Branch:  a.Checkout.Branch,
			Closing: ticket.Closing,
		}
	}
	filled, err := fill(a.Kind+"/"+PromptName, prompt.Text, data, checkPlain)
	if err != nil {
		return "", unusablePrompt(prompt.Where(), err)
	}
	return filled, nil
}

// checkPlain refuses a prompt that does more than print and test its placeholders: a loop, a template, or a function beyond a few tests.
// A repo's prompt is filled on the Mac, where any of those could run for ever or fill its memory, so what it does not know it refuses.
func checkPlain(parsed *template.Template) error {
	if len(parsed.Templates()) > 1 {
		return errors.New("it defines a template, which a prompt may not")
	}
	if parsed.Tree == nil {
		return nil
	}
	return plain{funcs: []string{"and", "or", "not", "eq", "ne"}}.check(parsed.Root)
}

// plain walks a prompt's steps, and funcs is every function it may call: each answers at once, and none can build a large text.
type plain struct {
	funcs []string
}

func (p plain) check(node parse.Node) error {
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return nil
		}
		return p.all(n.Nodes)
	case *parse.ActionNode:
		return p.check(n.Pipe)
	case *parse.IfNode:
		return p.all([]parse.Node{n.Pipe, n.List, n.ElseList})
	case *parse.WithNode:
		return p.all([]parse.Node{n.Pipe, n.List, n.ElseList})
	case *parse.PipeNode:
		if n == nil {
			return nil
		}
		for _, command := range n.Cmds {
			if err := p.check(command); err != nil {
				return err
			}
		}
		return nil
	case *parse.CommandNode:
		return p.all(n.Args)
	case *parse.IdentifierNode:
		if !slices.Contains(p.funcs, n.Ident) {
			return fmt.Errorf("it calls %s, and a prompt may call only %s", n.Ident, strings.Join(p.funcs, ", "))
		}
		return nil
	case *parse.TextNode, *parse.CommentNode, *parse.FieldNode, *parse.DotNode, *parse.NilNode,
		*parse.BoolNode, *parse.NumberNode, *parse.StringNode, *parse.VariableNode:
		return nil
	case *parse.RangeNode:
		return errors.New("it loops with range, which a prompt may not")
	case *parse.TemplateNode:
		return errors.New("it calls a template, which a prompt may not")
	}
	return fmt.Errorf("it holds %s, which a prompt may not", node)
}

func (p plain) all(nodes []parse.Node) error {
	for _, node := range nodes {
		if err := p.check(node); err != nil {
			return err
		}
	}
	return nil
}

func unusablePrompt(where string, err error) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "ng cannot fill the placeholders of " + where,
		Detail:   Printable(err.Error()),
		Fix:      "use only " + placeholders(reflect.TypeFor[promptData](), "") + ", and, each inside {{if .Ticket}} ... {{end}}, " + placeholders(reflect.TypeFor[promptTicket](), ".Ticket"),
	}
}

// placeholders lists every placeholder of data, one struct of what a prompt may name, each under prefix.
// It reads them from the struct that fills them, so the list cannot fall behind. A field that is itself such a struct is left out.
func placeholders(data reflect.Type, prefix string) string {
	var names []string
	for field := range data.Fields() {
		if field.Type.Kind() == reflect.String {
			names = append(names, "{{"+prefix+"."+field.Name+"}}")
		}
	}
	return strings.Join(names, ", ")
}
