package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

// setupMenu is what ng setup offers on a terminal once its checklist is done, so it has something to offer when every check is ok.
// Each choice runs the use case of the matching ng harness command.
type setupMenu struct {
	ask       *terminalAsker
	harnesses harnessCases
}

func (m setupMenu) run(ctx context.Context) error {
	return m.ask.menu(ctx, func(context.Context) (menuPage, error) {
		return menuPage{heading: "What next?", choices: []choice{
			{label: "Manage harnesses", run: m.manageHarnesses},
			{label: "Done", run: finish},
		}}, nil
	})
}

func (m setupMenu) manageHarnesses(ctx context.Context) (bool, error) {
	return false, m.ask.menu(ctx, func(ctx context.Context) (menuPage, error) {
		list, err := m.harnesses.List.Run(ctx, setup.ListInput{})
		if err != nil {
			return menuPage{}, fmt.Errorf("list the harnesses: %w", err)
		}
		page := menuPage{heading: "Harnesses\n" + harnessRows(list.Harnesses, m.ask.color)}
		for _, harness := range list.Harnesses {
			if !harness.Supported() {
				continue
			}
			id := harness.ID
			page.choices = append(page.choices, choice{label: harness.Name, run: func(ctx context.Context) (bool, error) {
				return false, m.manageHarness(ctx, id)
			}})
		}
		if len(list.NotAdded) > 0 {
			page.choices = append(page.choices, choice{label: "Add a harness", run: func(ctx context.Context) (bool, error) {
				return false, m.add(ctx, list.NotAdded)
			}})
		}
		page.choices = append(page.choices, choice{label: "Back", run: finish})
		return page, nil
	})
}

func (m setupMenu) manageHarness(ctx context.Context, id string) error {
	return m.ask.menu(ctx, func(ctx context.Context) (menuPage, error) {
		list, err := m.harnesses.List.Run(ctx, setup.ListInput{})
		if err != nil {
			return menuPage{}, fmt.Errorf("list the harnesses: %w", err)
		}
		harness, found := addedHarness(list, id)
		if !found {
			return menuPage{}, fmt.Errorf("%s is no longer added", id)
		}
		page := menuPage{heading: harness.Name, choices: []choice{{label: "Log in", run: func(ctx context.Context) (bool, error) {
			return false, m.login(ctx, harness)
		}}}}
		if stored := storedProviders(harness); len(stored) > 0 {
			page.choices = append(page.choices, choice{label: "Log out", run: func(ctx context.Context) (bool, error) {
				return false, m.logout(ctx, harness, stored)
			}})
		}
		page.choices = append(page.choices, choice{label: "Back", run: finish})
		return page, nil
	})
}

func (m setupMenu) login(ctx context.Context, harness ng.HarnessFound) error {
	provider := harness.Logins[0].Provider
	if len(harness.Logins) > 1 {
		i, picked, err := m.ask.pickOrBack(ctx, "Pick the provider to log in to "+harness.Name+" with:", providerRows(harness.Logins))
		if err != nil || !picked {
			return err
		}
		provider = harness.Logins[i].Provider
	}
	result, err := m.harnesses.Login.Run(ctx, setup.LoginInput{Harness: harness.ID, Provider: provider, Ask: m.ask})
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
	}
	return m.ask.succeeded(savedLogin(result.Harness, result.Provider))
}

// logout asks for the provider whenever the harness has several, even with one stored, so a logout always says which login it removes.
func (m setupMenu) logout(ctx context.Context, harness ng.HarnessFound, stored []string) error {
	provider := stored[0]
	if len(harness.Logins) > 1 {
		i, picked, err := m.ask.pickOrBack(ctx, "Pick the "+harness.Name+" login to remove:", stored)
		if err != nil || !picked {
			return err
		}
		provider = stored[i]
	}
	result, err := m.harnesses.Logout.Run(ctx, setup.LogoutInput{Harness: harness.ID, Provider: provider, Ask: logoutAsker{m.ask}})
	if result.Declined {
		return m.ask.paragraph("Nothing removed.\n")
	}
	if done := logoutLines(result); done != "" {
		if printErr := m.ask.succeeded(done); printErr != nil {
			return printErr
		}
	}
	return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
}

func (m setupMenu) add(ctx context.Context, notAdded []ng.HarnessFound) error {
	names := make([]string, 0, len(notAdded))
	for _, harness := range notAdded {
		names = append(names, harness.Name)
	}
	i, picked, err := m.ask.pickOrBack(ctx, "Pick the harness to add:", names)
	if err != nil || !picked {
		return err
	}
	result, err := m.harnesses.Add.Run(ctx, setup.AddInput{Harness: notAdded[i].ID, Ask: m.ask})
	// A skipped login prints nothing more, because the offer already said the harness was added.
	if result.Provider != "" {
		if printErr := m.ask.succeeded(savedLogin(result.Harness, result.Provider)); printErr != nil {
			return printErr
		}
	}
	return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
}

func addedHarness(list setup.ListResult, id string) (ng.HarnessFound, bool) {
	for _, harness := range list.Harnesses {
		if harness.ID == id && harness.Supported() {
			return harness, true
		}
	}
	return ng.HarnessFound{}, false
}

// storedProviders are those whose login may be in the Keychain, so logging out of them can remove something.
func storedProviders(harness ng.HarnessFound) []string {
	var stored []string
	for _, login := range harness.Logins {
		if login.Credential != ng.CredentialMissing {
			stored = append(stored, login.Provider)
		}
	}
	return stored
}

// harnessRows is one row per harness and provider, each with whether it is logged in.
func harnessRows(harnesses []ng.HarnessFound, color bool) string {
	if len(harnesses) == 0 {
		return "  No harness added yet.\n"
	}
	names := make([]string, len(harnesses))
	nameWidth, providerWidth := 0, 0
	for i, harness := range harnesses {
		names[i] = harness.Name
		if !harness.Supported() {
			names[i] = harness.ID
			// The ID is whatever config.toml holds, and a line end in it would fake a row.
			if !ng.IsHarnessID(names[i]) {
				names[i] = strconv.Quote(names[i])
			}
		}
		nameWidth = max(nameWidth, len(names[i]))
		for _, login := range harness.Logins {
			providerWidth = max(providerWidth, len(login.Provider))
		}
	}
	var rows strings.Builder
	for i, harness := range harnesses {
		if !harness.Supported() {
			fmt.Fprintf(&rows, "  %s %-*s   not supported by this ng\n", paint("✗", red, color), nameWidth, names[i])
			continue
		}
		for _, login := range harness.Logins {
			mark := paint("✗", red, color)
			if login.Credential == ng.CredentialStored {
				mark = paint("✓", green, color)
			}
			fmt.Fprintf(&rows, "  %s %-*s   %-*s   %s\n", mark, nameWidth, names[i], providerWidth, login.Provider, loginWords(login.Credential))
		}
	}
	return rows.String()
}

// providerRows names each provider, with where its login stands unless there is none.
func providerRows(logins []ng.LoginFound) []string {
	width := 0
	for _, login := range logins {
		width = max(width, len(login.Provider))
	}
	rows := make([]string, 0, len(logins))
	for _, login := range logins {
		row := login.Provider
		if login.Credential != ng.CredentialMissing {
			row = fmt.Sprintf("%-*s   %s", width, login.Provider, loginWords(login.Credential))
		}
		rows = append(rows, row)
	}
	return rows
}

func loginWords(credential ng.CredentialState) string {
	switch credential {
	case ng.CredentialStored:
		return "logged in"
	case ng.CredentialMissing:
		return "not logged in"
	default:
		return string(credential)
	}
}
