package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// terminalAsker asks the person at the terminal what a use case cannot find out by itself.
type terminalAsker struct {
	in    *os.File
	out   io.Writer
	color bool
	shown bool
	// wrote means something is on the screen already, so the next paragraph starts after a blank line.
	wrote bool
	// url is the login link last shown, which is shown again only when it changes.
	url string
}

func (a *terminalAsker) ShowFound(checks []ng.Check) error {
	var text strings.Builder
	writeChecklist(&text, checks, a.color)
	a.shown = true
	return a.write(text.String())
}

func (a *terminalAsker) PickHarness(ctx context.Context, names []string) (int, error) {
	return a.pick(ctx, "Pick the harness ng runs agents with:", names)
}

func (a *terminalAsker) PickProvider(ctx context.Context, harness string, providers []string) (int, error) {
	return a.pick(ctx, "Pick the provider to log in to "+harness+" with:", providers)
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

// logoutAsker is the terminal asker with the provider question worded for a logout.
type logoutAsker struct {
	*terminalAsker
}

func (a logoutAsker) PickProvider(ctx context.Context, harness string, providers []string) (int, error) {
	return a.pick(ctx, "Pick the "+harness+" login to remove:", providers)
}

// ConfirmLogout takes only y or yes as a yes, so a stray Enter keeps the login.
func (a *terminalAsker) ConfirmLogout(ctx context.Context, harness, provider string) (bool, error) {
	if err := a.paragraph(""); err != nil {
		return false, err
	}
	line, err := askLine(ctx, a.in, a.out, "Remove the "+harness+" "+provider+" login from the Keychain? [y/N] ")
	if err != nil {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

func (a *terminalAsker) LoggingIn(name string) error {
	return a.paragraph(name + " login: your browser opens so you can log in there.\n")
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
	if err := a.write(text.String()); err != nil {
		return ng.Secret{}, err
	}
	return askSecret(ctx, a.in, a.out, "  Paste the code: ")
}

// paragraph writes text after a blank line, unless it is the first thing on the screen.
func (a *terminalAsker) paragraph(text string) error {
	if a.wrote {
		text = "\n" + text
	}
	return a.write(text)
}

func (a *terminalAsker) write(text string) error {
	a.wrote = true
	_, err := io.WriteString(a.out, text)
	return err //nolint:wrapcheck // the use case says what was being shown or asked
}
