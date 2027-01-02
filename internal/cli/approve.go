package cli

import (
	"errors"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// errNotAnswered ends an answer that was refused; the reason was already printed with its fix.
var errNotAnswered = errors.New("no request was answered")

func newApproveCommand(decide agent.Decide, s screen) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "approve [id]",
		Short: "Let an orchestrator do what it asked you for",
		Long: "Let an orchestrator start, stop, restart or remove a worker, when config.toml has such requests wait for you.\n" +
			"ng ls lists each one that waits, with its ID. With no ID it is the only one that waits.\n\n" +
			"It shows what the request would do and asks, unless --yes is given. ng run then carries it out.",
	}
	yes := cmd.Flags().Bool("yes", false, "Let it without asking")
	return decideCommand(cmd, decide, s, true, yes)
}

// decideCommand completes cmd as one that answers a request with allow. yes is nil for an answer that asks nothing.
func decideCommand(cmd *cobra.Command, decide agent.Decide, s screen, allow bool, yes *bool) *cobra.Command {
	var asJSON bool
	cmd.Args = atMostArgs(1)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		ask := askerFor(cmd, s, asJSON)
		result, err := decide.Run(cmd.Context(), agent.DecideInput{ID: arg(args, 0), Allow: allow, Yes: yes != nil && *yes, Ask: ask.orNone()})
		return respondDiagnosed(cmd, err, false, result.Diagnostics, errNotAnswered, func(out io.Writer) error {
			if asJSON {
				return writeDecideJSON(out, result)
			}
			return writeAfterQuestions(out, ask, decideLines(result))
		})
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

func decideLines(result agent.DecideResult) string {
	var text strings.Builder
	writeDiagnostics(&text, result.Diagnostics)
	if !result.Failed() {
		text.WriteString(result.Said() + "\n")
		return text.String()
	}
	for _, waiting := range result.Waiting {
		text.WriteString("  " + waiting.Orchestrator + " " + approvalLine(waiting) + "\n")
	}
	return text.String()
}

func approvalLine(waiting ng.Approval) string {
	return "asks to " + waiting.Asked() + ": ng approve " + waiting.ID() + ", or ng decline " + waiting.ID()
}

type approvalJSON struct {
	ID           string           `json:"id"`
	Orchestrator string           `json:"orchestrator"`
	Action       ng.RequestAction `json:"action"`
	Worker       string           `json:"worker"`
	AskedAt      time.Time        `json:"asked_at"`
	// UserAgreed means the orchestrator says the user agreed to run a worker they had stopped.
	UserAgreed bool `json:"user_agreed"`
	// New means a start makes the worker, and Afresh that it begins a conversation.
	New     bool     `json:"new"`
	Afresh  bool     `json:"afresh"`
	Running bool     `json:"running"`
	Harness string   `json:"harness"`
	Model   string   `json:"model"`
	Repos   []string `json:"repos"`
	Main    string   `json:"main"`
	Title   string   `json:"title"`
	// Lost is the work a removal throws away, and is null when there is none.
	Lost        *ng.Lost `json:"lost"`
	Instruction string   `json:"instruction"`
}

func newApprovalsJSON(waiting []ng.Approval) []approvalJSON {
	var rows []approvalJSON
	for _, a := range waiting {
		view := a.View()
		rows = append(rows, approvalJSON{
			ID: a.ID(), Orchestrator: a.Orchestrator, Action: a.Action, Worker: a.Worker, AskedAt: a.AskedAt, UserAgreed: a.UserAgreed,
			New: view.New, Afresh: view.Afresh, Running: view.Running, Harness: view.Harness, Model: view.Model,
			Repos: orEmpty(view.Repos), Main: view.Main, Title: view.Title, Lost: view.Lost, Instruction: view.Instruction,
		})
	}
	return rows
}

type decideJSON struct {
	// Answered means the hub kept the answer, and Allowed is which.
	Answered bool `json:"answered"`
	Allowed  bool `json:"allowed"`
	// Request is null when none was picked, and Waiting is every request that waited as the command began.
	Request     *approvalJSON   `json:"request"`
	Waiting     []approvalJSON  `json:"waiting"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

func writeDecideJSON(out io.Writer, result agent.DecideResult) error {
	said := decideJSON{Answered: result.Decided, Allowed: result.Decided && result.Allow, Waiting: orEmpty(newApprovalsJSON(result.Waiting)), Diagnostics: orEmpty(result.Diagnostics)}
	if result.Approval != nil {
		said.Request = &newApprovalsJSON([]ng.Approval{*result.Approval})[0]
	}
	return writeJSON(out, said)
}
