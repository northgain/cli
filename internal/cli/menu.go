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
// Only a cancel, or a terminal that cannot be asked, ends the menu with an error.
func (a *terminalAsker) menu(ctx context.Context, show func(ctx context.Context) (menuPage, error)) error {
	for {
		page, err := show(ctx)
		if err != nil {
			if cancelled(ctx, err) {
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
			return err
		}
		finished, err := page.choices[i].run(ctx)
		switch {
		case err != nil && cancelled(ctx, err):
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

// cancelled reports whether err ends the whole run: Ctrl-C at a prompt, or ctx ending.
func cancelled(ctx context.Context, err error) bool {
	return errors.Is(err, context.Canceled) || ctx.Err() != nil
}

// pickOrBack lists Back after the options, and reports false when it was picked.
func (a *terminalAsker) pickOrBack(ctx context.Context, question string, options []string) (int, bool, error) {
	i, err := a.pick(ctx, question, append(slices.Clone(options), "Back"))
	if err != nil || i == len(options) {
		return 0, false, err
	}
	return i, true, nil
}

// succeeded shows each line of what a choice did, green and marked done.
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
