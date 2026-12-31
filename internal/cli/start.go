package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

var (
	// errNotStarted ends a start that stopped on a problem; the problem was already printed with its fix.
	errNotStarted = errors.New("the agent was not started")
	// errLoginRefused ends a start whose agent came up and runs, but whose login a provider refused.
	errLoginRefused = errors.New("the agent is running, but its login was refused")
)

// outputIndent lines a step's output up under the step's name, after "[1/5] ".
const outputIndent = "      "

func newStartCommand(start agent.Start, s screen, now func() time.Time) *cobra.Command {
	var (
		asJSON           bool
		request          ng.StartRequest
		repos            []string
		noRepo, allRepos bool
	)
	cmd := &cobra.Command{
		Use:   "start [<kind>] <ticket-or-name>",
		Short: "Start an agent in its own sandbox",
		Long: "Start an agent of a kind in its own sandboxed container, running a harness in tmux.\n\n" +
			"The kind is a folder under ~/.config/ng/agents/, one built into ng, such as worker, or\n" +
			"a folder under .ng/agents/ of the repo its harness starts in. Its agent.toml and its prompt.md are each the nearest there is:\n" +
			"first the app's whose tracker file defines the ticket's prefix, then the repo root's, then this Mac's, then ng's own.\n" +
			"A new agent runs on --harness, or on default_harness in config.toml, with --model or the harness's default_model.\n" +
			"An agent keeps its harness and model. A stopped agent is started again on the conversation it had.\n\n" +
			"A target written <prefix>-<number>, such as api-42, whose prefix a tracker file defines, is a ticket.\n" +
			"With no kind, a new agent on a ticket is an orchestrator when the ticket has open child tickets, and a worker when it has none;\n" +
			"ng asks the tracker and says which it picked before it starts. An agent the ticket already has starts again, whatever its kind.\n" +
			"A new agent on a ticket asks its tracker for it before anything is built, clones its repos from their mirrors,\n" +
			"and tells the tracker once the agent is ready.\n" +
			"Anything else is a name. An agent keeps what it was started on.\n\n" +
			"A new agent clones the repos default_repos in config.toml names, or every repo listed there without default_repos,\n" +
			"or only each --repo, none with --no-repo, or every listed repo with --all-repos, and a ticket's own repo whatever is picked.\n" +
			"Each is on its default branch, at the remote's latest commit; ng makes no branch, and the agent makes its own.\n" +
			"The harness starts in the ticket's repo, the --main one, or the only one.\n" +
			"With several, no ticket and no --main it starts in the folder that holds them.\n" +
			"An agent keeps the repos and the main repo it started with.",
		Args: kindAndTarget,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				request.Target = args[0]
			} else {
				request.Kind, request.Target = args[0], args[1]
			}
			if err := exclusiveFlags(cmd, "repo", "no-repo", "all-repos"); err != nil {
				return err
			}
			// --main is not in the group above, since it goes with --repo and --all-repos.
			if err := exclusiveFlags(cmd, "main", "no-repo"); err != nil {
				return err
			}
			request.Repos = repoChoice(repos, noRepo, allRepos)
			steps := startSteps{newStepPrinter[ng.StartAction](cmd, s, now, asJSON)}
			result, err := start.Run(cmd.Context(), agent.StartInput{Request: request, Progress: steps})
			stopped := errNotStarted
			if result.Running {
				stopped = errLoginRefused
			}
			if failed := steps.failure(cmd, err); failed != nil {
				return failed
			}
			return respondDiagnosed(cmd, err, false, result.Diagnostics, stopped, func(out io.Writer) error {
				if asJSON {
					return writeStartJSON(out, result)
				}
				return writeStartText(out, result, len(steps.steps) > 0)
			})
		},
	}
	cmd.Flags().StringVar(&request.Harness, "harness", "", "The harness a new agent runs on")
	cmd.Flags().StringVar(&request.Model, "model", "", "The model a new agent's harness uses")
	cmd.Flags().StringArrayVar(&repos, "repo", nil, "A repo a new agent clones, such as cli or northgain/cli; repeat it for more (default default_repos, or all)")
	cmd.Flags().BoolVar(&noRepo, "no-repo", false, "Clone no repo but a ticket's own")
	cmd.Flags().BoolVar(&allRepos, "all-repos", false, "Clone every repo config.toml lists, whatever default_repos names")
	cmd.Flags().StringVar(&request.Main, "main", "", "The repo a new agent on a name starts in, and takes its kind's files from; one of those it clones")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and the steps to stderr")
	return cmd
}

func writeStartText(out io.Writer, result agent.StartResult, afterSteps bool) error {
	var text strings.Builder
	if afterSteps {
		text.WriteString("\n")
	}
	writeDiagnostics(&text, result.Diagnostics)
	named := result.Agent.Named()
	switch {
	case result.Failed():
	case !slices.Contains(result.Actions, ng.WaitForReady):
		text.WriteString(named + " is already running.\n")
	default:
		text.WriteString("Started " + named + ".\n")
		if result.Prompt.Level != "" {
			text.WriteString("Prompt from: " + result.Prompt.Where() + "\n")
		}
		text.WriteString("Attach with: " + result.Agent.AttachCommand() + "\n")
	}
	return writeText(out, text.String())
}

type startJSON struct {
	agentJSON
	// Picked is why the kind was picked, and is left out when the kind was named or the agent existed.
	Picked      *pickedJSON     `json:"picked,omitempty"`
	Created     bool            `json:"created"`
	Running     bool            `json:"running"`
	Prompt      *promptJSON     `json:"prompt,omitempty"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

// pickedJSON is why ng picked the agent's kind: how many direct children of its ticket are open.
type pickedJSON struct {
	OpenChildren int `json:"open_children"`
}

// promptJSON says where a prompt came from: its level, and its path from the root of repo, on this Mac, or among the files built into ng.
type promptJSON struct {
	From ng.KindLevel `json:"from"`
	Repo string       `json:"repo,omitempty"`
	Path string       `json:"path"`
}

func writeStartJSON(out io.Writer, result agent.StartResult) error {
	view := startJSON{agentJSON: newAgentJSON(result.Agent), Created: result.Created, Running: result.Running, Diagnostics: orEmpty(result.Diagnostics)}
	if result.Picked != nil {
		view.Picked = &pickedJSON{OpenChildren: result.Picked.Open}
	}
	if prompt := result.Prompt; prompt.Level != "" {
		view.Prompt = &promptJSON{From: prompt.Level, Repo: prompt.Repo.Name, Path: prompt.Path}
	}
	return writeJSON(out, view)
}

// stepPrinter prints each step of a run as it runs, its output beneath it, and how long it took.
type stepPrinter[A comparable] struct {
	out   io.Writer
	color bool
	now   func() time.Time
	steps ng.Steps[A]
	step  int
	began time.Time
	// wrote means the current step has written output, so its time goes on a line of its own.
	wrote bool
	// failed is the first write that failed. Progress cannot return an error, so the command reports it.
	failed error
}

// newStepPrinter prints a run's steps to stdout, or to stderr uncoloured when the result is JSON.
func newStepPrinter[A comparable](cmd *cobra.Command, s screen, now func() time.Time, asJSON bool) *stepPrinter[A] {
	out := cmd.OutOrStdout()
	if asJSON {
		out = cmd.ErrOrStderr()
	}
	return &stepPrinter[A]{out: out, color: s.color && !asJSON, now: now}
}

// failure is the error that ends a command whose steps could not all be printed, and nil when they were.
func (p *stepPrinter[A]) failure(cmd *cobra.Command, runErr error) error {
	if p.failed == nil {
		return nil
	}
	return fmt.Errorf("print the steps of %s: %w", commandName(cmd), errors.Join(p.failed, runErr))
}

// startSteps prints the steps of an agent's start.
type startSteps struct{ *stepPrinter[ng.StartAction] }

func (p startSteps) Picked(pick ng.KindPick) {
	p.write(pick.Words() + "\n")
}

func (p startSteps) Planned(plan ng.StartPlan) {
	p.steps = plan.Steps()
}

func (p *stepPrinter[A]) Began(action A) {
	number, step, found := p.steps.Of(action)
	if !found || number == p.step {
		return
	}
	p.step = number
	p.began, p.wrote = p.now(), false
	p.write(fmt.Sprintf("[%d/%d] %s", p.step, len(p.steps), step.Name))
}

// Output comes from processes in the container, so nothing in it may drive the terminal.
func (p *stepPrinter[A]) Output(line string) {
	if !p.wrote {
		p.write("\n")
		p.wrote = true
	}
	p.write(paint(outputIndent+ng.Printable(line), dim, p.color) + "\n")
}

func (p *stepPrinter[A]) Ended(action A) {
	if _, step, found := p.steps.Of(action); !found || !step.Ends(action) {
		return
	}
	took := elapsed(p.now().Sub(p.began))
	if p.wrote {
		p.write(outputIndent + "done in " + took + "\n")
		return
	}
	p.write(" (" + took + ")\n")
}

func (p *stepPrinter[A]) write(text string) {
	if p.failed != nil {
		return
	}
	if err := writeText(p.out, text); err != nil {
		p.failed = err
	}
}

// elapsed shows tenths of a second under ten seconds, and whole seconds after.
func elapsed(d time.Duration) string {
	if d < 10*time.Second {
		return strconv.FormatFloat(d.Seconds(), 'f', 1, 64) + " s"
	}
	return strconv.Itoa(int(d.Round(time.Second).Seconds())) + " s"
}

// kindAndTarget takes a kind and a ticket or a name, or a ticket alone, whose kind ng picks. A name alone is misuse, since only a ticket has children to pick from.
func kindAndTarget(cmd *cobra.Command, args []string) error {
	// "ng start worker" lacks its target, and is not a start on a name.
	if len(args) != 1 || args[0] == ng.WorkerKind || args[0] == ng.OrchestratorKind {
		return exactArgs("a kind and a ticket or a name, or a ticket alone", 2)(cmd, args)
	}
	// A target that cannot be used is the start's to refuse, as it is with a kind before it.
	if ng.CheckTarget(args[0]) != nil {
		return nil
	}
	refused := (ng.StartRequest{Target: args[0]}).Check()
	if refused == nil {
		return nil
	}
	return usageError{command: cmd.CommandPath(), err: errors.New(refused.Summary + ": " + refused.Fix)}
}

// repoChoice is the repos the flags pick, once at most one of them is given.
func repoChoice(repos []string, noRepo, allRepos bool) ng.RepoChoice {
	switch {
	case len(repos) > 0:
		return ng.RepoChoice{Pick: ng.ReposNamed, Names: repos}
	case noRepo:
		return ng.RepoChoice{Pick: ng.ReposNone}
	case allRepos:
		return ng.RepoChoice{Pick: ng.ReposAll}
	}
	return ng.RepoChoice{}
}
