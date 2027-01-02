package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/service"
	"github.com/northgain/cli/internal/setup"
)

// terminalAsker asks the person at the terminal what a use case cannot find out by itself.
type terminalAsker struct {
	in    *os.File
	out   io.Writer
	color bool
	// wrote means something is on the screen already, so the next paragraph starts after a blank line.
	wrote bool
}

func (a *terminalAsker) PickProvider(ctx context.Context, q setup.ProviderQuestion) (int, error) {
	return a.pick(ctx, providerQuestion(q.Harness, q.Remove), q.Providers)
}

func (a *terminalAsker) pick(ctx context.Context, question string, options []string) (int, error) {
	var text strings.Builder
	text.WriteString(question + "\n")
	for i, option := range options {
		fmt.Fprintf(&text, "  %d. %s\n", i+1, option)
	}
	if err := a.paragraph(text.String()); err != nil {
		return 0, err
	}
	for {
		line, err := askLine(ctx, a.in, a.out, "  > ")
		if err != nil {
			return 0, err
		}
		if n, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && n >= 1 && n <= len(options) {
			return n - 1, nil
		}
		if _, err := fmt.Fprintf(a.out, "  Type a number from 1 to %d.\n", len(options)); err != nil {
			return 0, err //nolint:wrapcheck // the use case says what was being asked
		}
	}
}

// OfferLogin lists Skip after the providers, so a harness with one provider is offered the same way as one with several.
func (a *terminalAsker) OfferLogin(ctx context.Context, harness string, providers []string) (int, bool, error) {
	i, err := a.pick(ctx, "Added "+harness+". Log in now?", append(slices.Clone(providers), "Skip"))
	if err != nil || i == len(providers) {
		return 0, false, err
	}
	return i, true, nil
}

func providerQuestion(harness string, remove bool) string {
	if remove {
		return "Pick the " + harness + " login to remove:"
	}
	return "Pick the provider to log in to " + harness + " with:"
}

func (a *terminalAsker) ConfirmLogout(ctx context.Context, harness, provider string) (bool, error) {
	return a.confirm(ctx, "Remove the "+harness+" "+provider+" login from the Keychain?")
}

func (a *terminalAsker) ConfirmRemove(ctx context.Context, question setup.RemoveQuestion) (bool, error) {
	return a.confirm(ctx, removeQuestion(question))
}

func (a *terminalAsker) ConfirmRemoveAgent(ctx context.Context, question agent.RemoveQuestion) (bool, error) {
	return a.confirmWarning(ctx, question.Agent.RemoveWarning(question.Running, "run "+question.Agent.StopCommand(), question.Lost, mostLostLines))
}

// mostLostLines keeps the question of a removal near the work it lists.
const mostLostLines = 40

func (a *terminalAsker) ConfirmHandWorker(ctx context.Context, question agent.HandQuestion) (bool, error) {
	return a.confirmWarning(ctx, question.Handover.Warning(question.Worker))
}

// mostInstruction is how many characters of a first instruction the question of a request shows.
const mostInstruction = 2000

func (a *terminalAsker) ConfirmRequest(ctx context.Context, question agent.DecideQuestion) (bool, error) {
	return a.confirmWarning(ctx, question.Approval.Warning(question.At, mostLostLines, mostInstruction))
}

func (a *terminalAsker) ConfirmStopService(ctx context.Context, question service.StopQuestion) (bool, error) {
	return a.confirmWarning(ctx, question.Service.StopWarning(question.Users))
}

// confirmWarning shows its lines before the question, since the terminal is raw while it asks and would not start each line at the left.
func (a *terminalAsker) confirmWarning(ctx context.Context, warning ng.Warning) (bool, error) {
	if err := a.paragraph(strings.Join(warning.Lines, "\n") + "\n"); err != nil {
		return false, err
	}
	return a.confirm(ctx, warning.Question)
}

// confirm takes only y or yes as a yes, so a stray Enter changes nothing.
func (a *terminalAsker) confirm(ctx context.Context, question string) (bool, error) {
	if err := a.paragraph(""); err != nil {
		return false, err
	}
	line, err := askLine(ctx, a.in, a.out, question+" [y/N] ")
	if err != nil {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

func removeQuestion(question setup.RemoveQuestion) string {
	text := "Remove " + removedName(question.HarnessID, question.Harness) + "?"
	if len(question.Logins) > 0 {
		text += " This logs out of " + ng.InWords(question.Logins) + "."
	}
	if question.Only {
		text += " It is your only harness, so no agent can start until you add one."
	}
	return text
}

// AskToken shows the directions once, then each reason a token was refused, so a retry is short.
func (a *terminalAsker) AskToken(ctx context.Context, req setup.TokenRequest) (ng.Secret, error) {
	if req.Problem == "" {
		directions := strings.TrimRight(req.Directions, "\n") + "\n"
		if err := a.paragraph(req.Harness + " needs a token for " + req.Provider + ".\n" + directions); err != nil {
			return ng.Secret{}, err
		}
	} else if err := a.write("  " + req.Problem + "\n"); err != nil {
		return ng.Secret{}, err
	}
	token, err := askSecret(ctx, a.in, a.out, "Paste the token (it will not show): ")
	switch {
	case errors.Is(err, errMultiLine):
		return ng.Secret{}, setup.RefusedTokenError{Why: errMultiLine.Error() + ": copy the token as one line"}
	case err != nil:
		return ng.Secret{}, err
	}
	// A copied token often carries a space at either end, which no token holds.
	return ng.NewSecret(strings.TrimSpace(token.Reveal())), nil
}

// askText asks for one line, shown as it is typed, without the spaces at either end.
// A question that fails ends the menus, as a failed pick does.
func (a *terminalAsker) askText(ctx context.Context, question string) (string, error) {
	if err := a.paragraph(question + "\n"); err != nil {
		return "", err
	}
	line, err := askLine(ctx, a.in, a.out, "  > ")
	if err != nil {
		return "", askFailed{err: err}
	}
	return strings.TrimSpace(line), nil
}

// paragraph writes text after a blank line, unless it is the first thing on the screen.
func (a *terminalAsker) paragraph(text string) error {
	return a.write(a.nextParagraph(text))
}

// nextParagraph marks the screen as written and returns text after a blank line when something was on it already,
// as every paragraph is. The caller prints what it returns.
func (a *terminalAsker) nextParagraph(text string) string {
	if a.wrote {
		text = "\n" + text
	}
	a.wrote = true
	return text
}

func (a *terminalAsker) write(text string) error {
	a.wrote = true
	_, err := io.WriteString(a.out, text)
	return err //nolint:wrapcheck // the use case says what was being shown or asked
}

// asker is every asker a command hands a use case, so the compiler checks the terminal asker answers them all.
type asker interface {
	setup.AddAsker
	setup.LoginAsker
	setup.LogoutAsker
	setup.RemoveAsker
	agent.RemoveAsker
	agent.HandAsker
	agent.DecideAsker
	service.Asker
}

// orNone is a as a use case's asker, and a nil interface when a is nil, because a nil pointer in an interface is not nil.
func (a *terminalAsker) orNone() asker {
	if a == nil {
		return nil
	}
	return a
}

// writeAfterQuestions prints text after what ask put on the screen, with a blank line between. ask is nil when nothing was asked.
func writeAfterQuestions(out io.Writer, ask *terminalAsker, text string) error {
	if ask != nil && text != "" {
		text = ask.nextParagraph(text)
	}
	return writeText(out, text)
}
