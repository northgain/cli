package cli

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// choice is one numbered line of a menu: what it says, and what picking it does.
type choice struct {
	label string
	// run does what the label says, and reports whether the menu is finished.
	run func(ctx context.Context) (finished bool, err error)
}

// menuPage is one showing of a menu: a heading, then its choices.
type menuPage struct {
	heading string
	choices []choice
}

func finish(context.Context) (bool, error) {
	return true, nil
}

// menu shows the page show returns, runs the choice picked, and shows the page again until a choice finishes the menu.
// A choice that fails is reported in red and the page is shown again. A page that cannot be shown is reported and ends the menu.
// Only an error that endsTheRun ends the menu, and every menu above it, with an error.
func (a *terminalAsker) menu(ctx context.Context, show func(ctx context.Context) (menuPage, error)) error {
	for {
		page, err := show(ctx)
		if err != nil {
			if endsTheRun(ctx, err) {
				return err
			}
			return a.failed(err)
		}
		labels := make([]string, 0, len(page.choices))
		for _, c := range page.choices {
			labels = append(labels, c.label)
		}
		i, err := a.pick(ctx, page.heading, labels)
		if err != nil {
			return askFailed{err: err}
		}
		finished, err := page.choices[i].run(ctx)
		switch {
		case err != nil && endsTheRun(ctx, err):
			return err
		case err != nil:
			if err := a.failed(err); err != nil {
				return err
			}
		case finished:
			return nil
		}
	}
}

// askFailed is a menu question that could not be asked or answered.
type askFailed struct {
	err error
}

func (e askFailed) Error() string { return e.err.Error() }

func (e askFailed) Unwrap() error { return e.err }

// endsTheRun reports whether err leaves no safe way to ask again: Ctrl-C, ctx ending, or a question that failed.
// A paste of several lines is one such failure, because asking again would take the rest of the paste as answers.
func endsTheRun(ctx context.Context, err error) bool {
	var failed askFailed
	return errors.Is(err, context.Canceled) || ctx.Err() != nil || errors.Is(err, errMarkedPaste) || errors.As(err, &failed)
}

// pickOrBack reports false when Back was picked.
func (a *terminalAsker) pickOrBack(ctx context.Context, question string, options []string) (int, bool, error) {
	i, err := a.pick(ctx, question, append(slices.Clone(options), "Back"))
	if err != nil {
		return 0, false, askFailed{err: err}
	}
	if i == len(options) {
		return 0, false, nil
	}
	return i, true, nil
}

func (a *terminalAsker) succeeded(lines string) error {
	var text strings.Builder
	for line := range strings.Lines(lines) {
		text.WriteString(paint("✓ "+strings.TrimSuffix(line, "\n"), green, a.color) + "\n")
	}
	return a.paragraph(text.String())
}

func (a *terminalAsker) failed(err error) error {
	return a.paragraph(paint("✗ "+err.Error(), red, a.color) + "\n")
}
