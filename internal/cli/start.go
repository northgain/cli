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
		asJSON  bool
		request ng.StartRequest
	)
	cmd := &cobra.Command{
		Use:   "start <kind> <ticket-or-name>",
		Short: "Start an agent in its own sandbox",
		Long: "Start an agent of a kind in its own sandboxed container, running a harness in tmux.\n\n" +
			"The kind is a folder under ~/.config/ng/agents/, one built into ng, such as worker, or, for an agent on a ticket,\n" +
			"a folder under .ng/agents/ of the repo it clones. Its agent.toml and its prompt.md are each the nearest there is:\n" +
			"first the app's whose tracker file defines the ticket's prefix, then the repo root's, then this Mac's, then ng's own.\n" +
			"A new agent runs on --harness, or on default_harness in config.toml, with --model or the harness's default_model.\n" +
			"An agent keeps its harness and model. A stopped agent is started again on the conversation it had.\n\n" +
			"A target written <prefix>-<number>, such as api-42, whose prefix a tracker file defines, is a ticket.\n" +
			"A new agent on a ticket asks its tracker for it before anything is built, clones the ticket's repo from its mirror\n" +
			"onto the ticket's branch, and tells the tracker once the agent is ready.\n" +
			"Anything else is a name. An agent keeps what it was started on.",
		Args: exactArgs("a kind and a ticket or a name", 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			request.Kind, request.Target = args[0], args[1]
			progress := cmd.OutOrStdout()
			if asJSON {
				progress = cmd.ErrOrStderr()
			}
			steps := &stepPrinter{out: progress, color: s.color && !asJSON, now: now}
			result, err := start.Run(cmd.Context(), agent.StartInput{Request: request, Progress: steps})
			stopped := errNotStarted
			if result.Running {
				stopped = errLoginRefused
			}
			if steps.failed != nil {
				return fmt.Errorf("print the steps of start: %w", errors.Join(steps.failed, err))
			}
			return respondDiagnosed(cmd, err, false, result.Diagnostics, stopped, func(out io.Writer) error {
				if asJSON {
					return writeStartJSON(out, result)
				}
				return writeStartText(out, result, steps.steps > 0)
			})
		},
	}
	cmd.Flags().StringVar(&request.Harness, "harness", "", "The harness a new agent runs on")
	cmd.Flags().StringVar(&request.Model, "model", "", "The model a new agent's harness uses")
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
	Created     bool            `json:"created"`
	Running     bool            `json:"running"`
	Prompt      *promptJSON     `json:"prompt,omitempty"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

// promptJSON says where a prompt came from: its level, and its path from the root of repo, on this Mac, or among the files built into ng.
type promptJSON struct {
	From ng.KindLevel `json:"from"`
	Repo string       `json:"repo,omitempty"`
	Path string       `json:"path"`
}

func writeStartJSON(out io.Writer, result agent.StartResult) error {
	view := startJSON{agentJSON: newAgentJSON(result.Agent), Created: result.Created, Running: result.Running, Diagnostics: orEmpty(result.Diagnostics)}
	if prompt := result.Prompt; prompt.Level != "" {
		view.Prompt = &promptJSON{From: prompt.Level, Repo: prompt.Repo.Name, Path: prompt.Path}
	}
	return writeJSON(out, view)
}

// stepPrinter prints each step of a start as it runs, its output beneath it, and how long it took.
type stepPrinter struct {
	out      io.Writer
	color    bool
	now      func() time.Time
	agent    ng.Agent
	ticket   *ng.TicketOn
	identity ng.GitIdentity
	// numbers is each action's step. Creating the network is part of creating the container, so both are one step.
	numbers map[ng.StartAction]int
	// lasts is each step's last action, which ends it.
	lasts map[int]ng.StartAction
	steps int
	step  int
	began time.Time
	// wrote means the current step has written output, so its time goes on a line of its own.
	wrote bool
	// failed is the first write that failed. Progress cannot return an error, so the command reports it.
	failed error
}

func (p *stepPrinter) Planned(plan ng.StartPlan) {
	p.agent, p.ticket, p.identity = plan.Agent, plan.Ticket, plan.GitIdentity
	p.numbers, p.lasts = map[ng.StartAction]int{}, map[int]ng.StartAction{}
	for i, action := range plan.Actions {
		if i == 0 || action != ng.CreateContainer || plan.Actions[i-1] != ng.CreateNetwork {
			p.steps++
		}
		p.numbers[action], p.lasts[p.steps] = p.steps, action
	}
}

func (p *stepPrinter) Began(action ng.StartAction) {
	if p.numbers[action] == p.step {
		return
	}
	p.step = p.numbers[action]
	p.began, p.wrote = p.now(), false
	p.write(fmt.Sprintf("[%d/%d] %s", p.step, p.steps, p.name(action)))
}

// Output comes from processes in the container, so nothing in it may drive the terminal.
func (p *stepPrinter) Output(line string) {
	if !p.wrote {
		p.write("\n")
		p.wrote = true
	}
	p.write(paint(outputIndent+ng.Printable(line), dim, p.color) + "\n")
}

func (p *stepPrinter) Ended(action ng.StartAction) {
	if p.lasts[p.numbers[action]] != action {
		return
	}
	took := elapsed(p.now().Sub(p.began))
	if p.wrote {
		p.write(outputIndent + "done in " + took + "\n")
		return
	}
	p.write(" (" + took + ")\n")
}

func (p *stepPrinter) name(action ng.StartAction) string {
	harness := p.agent.Harness
	switch action {
	case ng.BuildBaseImage:
		return "Building ng-base"
	case ng.BuildKindImage:
		return "Building the image of " + p.agent.Kind
	case ng.CreateNetwork, ng.CreateContainer:
		return "Creating " + p.agent.Container()
	case ng.StartContainer:
		return "Starting the sandbox"
	case ng.SetGitIdentity:
		return "Setting git to commit as " + p.identity.Name + " <" + p.identity.Email + ">"
	case ng.CloneRepo:
		return "Cloning " + p.agent.Checkout.Repo.Name + " on " + p.agent.Checkout.Branch
	case ng.StartHarness:
		return "Starting " + harness + withModel(p.agent.Model)
	case ng.ResumeHarness:
		return "Resuming " + harness + withModel(p.agent.Model)
	case ng.WaitForReady:
		return "Waiting for " + harness + " to be ready"
	case ng.CheckLogin:
		return "Checking the login of " + harness
	case ng.StartTicket:
		return "Telling " + p.ticket.Tracker.Tracker + " work on " + p.ticket.Ticket.String() + " has begun"
	}
	return string(action)
}

func (p *stepPrinter) write(text string) {
	if p.failed != nil {
		return
	}
	if err := writeText(p.out, text); err != nil {
		p.failed = err
	}
}

func withModel(model string) string {
	if model == "" {
		return " with its default model"
	}
	return ", model " + model
}

// elapsed shows tenths of a second under ten seconds, and whole seconds after.
func elapsed(d time.Duration) string {
	if d < 10*time.Second {
		return strconv.FormatFloat(d.Seconds(), 'f', 1, 64) + " s"
	}
	return strconv.Itoa(int(d.Round(time.Second).Seconds())) + " s"
}
