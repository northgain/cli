package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

// errCheckFoundWork ends `setup --check` with its own exit code; the checklist already said what is open.
var errCheckFoundWork = errors.New("setup --check found work to do")

func newSetupCommand(s setup.Setup, color bool, terminal *os.File) *cobra.Command {
	var check, asJSON bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Ready this Mac for ng",
		Long: "Ready this Mac for ng.\n\n" +
			"Setup looks for the programs ng needs, writes ng's default config file, and on a terminal asks you to pick a harness and sign in to it.\n" +
			"It never installs anything: for each open item it prints the command that fixes it, when it knows one.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			in := setup.Input{Check: check}
			var ask *terminalAsker
			// JSON is for a program, which cannot answer a question.
			if terminal != nil && !check && !asJSON {
				ask = &terminalAsker{in: terminal, out: cmd.OutOrStdout(), color: color}
				in.Ask = ask
			}
			result, err := s.Run(cmd.Context(), in)
			if err != nil {
				return fmt.Errorf("setup: %w", err)
			}
			write := writeSetupJSON
			if !asJSON {
				shown := ask != nil && ask.shown
				write = func(out io.Writer, result setup.Result) error { return writeSetupText(out, result, color, shown) }
			}
			if err := write(cmd.OutOrStdout(), result); err != nil {
				return fmt.Errorf("print setup: %w", err)
			}
			open := len(ng.OpenChecks(result.Left))
			switch {
			case open == 0:
				return nil
			// Without a terminal nothing could be asked, so what is open is work for the caller, as with --check.
			case check || ask == nil:
				return errCheckFoundWork
			default:
				return fmt.Errorf("setup is not finished: %d of %d checks still open", open, len(result.Left))
			}
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Report what is open and change nothing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

// writeSetupText prints the checklist as found, unless shown says it was printed before the first question.
func writeSetupText(out io.Writer, result setup.Result, color, shown bool) error {
	var text strings.Builder
	if !shown {
		writeChecklist(&text, result.Found, color)
	}

	for _, action := range result.Applied {
		switch action {
		case ng.WriteDefaultConfig:
			text.WriteString("\nWrote " + result.Config.Path + "\n")
		case ng.SignIn:
			text.WriteString("\nSaved the sign-in in the Keychain.\n")
		}
	}
	wasOpen := ng.OpenChecks(result.Found)
	var fixed []ng.Check
	for _, check := range result.Left {
		if check.State == ng.CheckOK && slices.ContainsFunc(wasOpen, func(open ng.Check) bool { return open.Name == check.Name }) {
			fixed = append(fixed, check)
		}
	}
	writeChecklist(&text, fixed, color)

	open := ng.OpenChecks(result.Left)
	for _, check := range open {
		d := check.Diagnostic
		text.WriteString("\n" + d.Summary + "\n  " + d.Detail + "\n")
		if d.Fix != "" {
			text.WriteString("  Fix: " + d.Fix + "\n")
		}
	}
	if len(open) == 0 {
		text.WriteString("\nReady.\n")
	}
	_, err := io.WriteString(out, text.String())
	return err //nolint:wrapcheck // the caller says what was being printed
}

func writeChecklist(text *strings.Builder, checks []ng.Check, color bool) {
	width := 0
	for _, check := range checks {
		width = max(width, len(check.Name))
	}
	for _, check := range checks {
		if check.State == ng.CheckOK {
			text.WriteString("  " + paint("✓", green, color) + " " + check.Name + "\n")
			continue
		}
		fmt.Fprintf(text, "  %s %-*s   %s\n", paint("✗", red, color), width, check.Name, check.State)
	}
}

type setupJSON struct {
	Ready   bool             `json:"ready"`
	Applied []ng.SetupAction `json:"applied"`
	Checks  []checkJSON      `json:"checks"`
}

type checkJSON struct {
	Name       string         `json:"name"`
	State      ng.CheckState  `json:"state"`
	Diagnostic *ng.Diagnostic `json:"diagnostic,omitempty"`
}

func writeSetupJSON(out io.Writer, result setup.Result) error {
	view := setupJSON{
		Ready:   len(ng.OpenChecks(result.Left)) == 0,
		Applied: append([]ng.SetupAction{}, result.Applied...),
		Checks:  make([]checkJSON, 0, len(result.Left)),
	}
	for _, check := range result.Left {
		item := checkJSON{Name: check.Name, State: check.State}
		if check.State != ng.CheckOK {
			item.Diagnostic = &check.Diagnostic
		}
		view.Checks = append(view.Checks, item)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	// A fix such as "a && b" must stay a command the user can copy.
	encoder.SetEscapeHTML(false)
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}

// terminalAsker asks the person at the terminal what setup cannot find out by itself.
type terminalAsker struct {
	in    *os.File
	out   io.Writer
	color bool
	// shown is set once the checklist is on the screen.
	shown bool
	// url is the sign-in link last shown, which is shown again only when it changes.
	url string
}

func (a *terminalAsker) ShowFound(checks []ng.Check) error {
	var text strings.Builder
	writeChecklist(&text, checks, a.color)
	a.shown = true
	_, err := io.WriteString(a.out, text.String())
	return err //nolint:wrapcheck // setup says what was being shown
}

func (a *terminalAsker) PickHarness(ctx context.Context, names []string) (int, error) {
	var text strings.Builder
	text.WriteString("\nPick the harness ng runs agents with:\n")
	for i, name := range names {
		fmt.Fprintf(&text, "  %d. %s\n", i+1, name)
	}
	if _, err := io.WriteString(a.out, text.String()); err != nil {
		return 0, err //nolint:wrapcheck // setup says what was being asked
	}
	for {
		line, err := askLine(ctx, a.in, a.out, "  > ")
		if err != nil {
			return 0, err
		}
		if n, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && n >= 1 && n <= len(names) {
			return n - 1, nil
		}
		if _, err := fmt.Fprintf(a.out, "  Type a number from 1 to %d.\n", len(names)); err != nil {
			return 0, err //nolint:wrapcheck // setup says what was being asked
		}
	}
}

func (a *terminalAsker) SigningIn(name string) error {
	_, err := io.WriteString(a.out, "\n"+name+" sign-in: your browser opens so you can sign in there.\n")
	return err //nolint:wrapcheck // setup says what was being shown
}

func (a *terminalAsker) AskCode(ctx context.Context, req ng.CodeRequest) (ng.Secret, error) {
	var text strings.Builder
	if req.Problem != "" {
		text.WriteString("  " + req.Problem + "\n")
	}
	if req.URL != "" && req.URL != a.url {
		a.url = req.URL
		text.WriteString("  If it did not open, open this link and paste the code it shows:\n  " + req.URL + "\n")
	}
	if _, err := io.WriteString(a.out, text.String()); err != nil {
		return ng.Secret{}, err //nolint:wrapcheck // the harness says what was being asked
	}
	return askSecret(ctx, a.in, a.out, "  Paste the code: ")
}
