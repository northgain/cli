package cli

import (
	"context"
	"fmt"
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
			{label: "Harnesses", run: m.harnessesPage},
			{label: "Exit", run: finish},
		}}, nil
	})
}

// harnessesPage lists every harness ng supports, added or not, because each is optional and each is managed from here.
func (m setupMenu) harnessesPage(ctx context.Context) (bool, error) {
	return false, m.ask.menu(ctx, func(ctx context.Context) (menuPage, error) {
		list, err := m.list(ctx)
		if err != nil {
			return menuPage{}, err
		}
		page := menuPage{heading: "Harnesses\n" + harnessRows(list, m.ask.color)}
		for _, harness := range list.Harnesses {
			if harness.Supported() {
				page.choices = append(page.choices, m.harnessChoice(harness.ID, harness.Name))
			}
		}
		for _, harness := range list.NotAdded {
			page.choices = append(page.choices, m.harnessChoice(harness.ID(), harness.Name()))
		}
		page.choices = append(page.choices, choice{label: "Back", run: finish})
		return page, nil
	})
}

func (m setupMenu) harnessChoice(id, name string) choice {
	return choice{label: name, run: func(ctx context.Context) (bool, error) {
		return false, m.harnessPage(ctx, id)
	}}
}

// harnessPage reads the list again each time, so it offers Add or Log in as the harness now stands.
func (m setupMenu) harnessPage(ctx context.Context, id string) error {
	return m.ask.menu(ctx, func(ctx context.Context) (menuPage, error) {
		list, err := m.list(ctx)
		if err != nil {
			return menuPage{}, err
		}
		if harness, found := addedHarness(list, id); found {
			return m.addedPage(harness), nil
		}
		for _, harness := range list.NotAdded {
			if harness.ID() == id {
				return menuPage{heading: harness.Name(), choices: []choice{
					{label: "Add", run: func(ctx context.Context) (bool, error) { return false, m.add(ctx, id) }},
					{label: "Back", run: finish},
				}}, nil
			}
		}
		return menuPage{}, fmt.Errorf("ng has no harness %s", id)
	})
}

func (m setupMenu) addedPage(harness ng.HarnessFound) menuPage {
	page := menuPage{heading: harness.Name}
	if len(harness.Logins) > 0 {
		page.choices = append(page.choices, choice{label: "Log in", run: func(ctx context.Context) (bool, error) {
			return false, m.login(ctx, harness)
		}})
	}
	if stored := storedProviders(harness); len(stored) > 0 {
		page.choices = append(page.choices, choice{label: "Log out", run: func(ctx context.Context) (bool, error) {
			return false, m.logout(ctx, harness, stored)
		}})
	}
	page.choices = append(page.choices, choice{label: "Back", run: finish})
	return page
}

func (m setupMenu) list(ctx context.Context) (setup.ListResult, error) {
	list, err := m.harnesses.List.Run(ctx, setup.ListInput{})
	if err != nil {
		return setup.ListResult{}, fmt.Errorf("list the harnesses: %w", err)
	}
	return list, nil
}

func (m setupMenu) login(ctx context.Context, harness ng.HarnessFound) error {
	provider := harness.Logins[0].Provider
	if len(harness.Logins) > 1 {
		i, picked, err := m.ask.pickOrBack(ctx, loginQuestion(harness.Name), providerRows(harness.Logins))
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
		i, picked, err := m.ask.pickOrBack(ctx, logoutQuestion(harness.Name), stored)
		if err != nil || !picked {
			return err
		}
		provider = stored[i]
	}
	result, err := m.harnesses.Logout.Run(ctx, setup.LogoutInput{Harness: harness.ID, Provider: provider, Ask: logoutAsker{m.ask}})
	if result.Declined {
		return m.ask.paragraph(nothingRemoved)
	}
	if done := logoutLines(result); done != "" {
		if printErr := m.ask.succeeded(done); printErr != nil {
			return printErr
		}
	}
	return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
}

func (m setupMenu) add(ctx context.Context, id string) error {
	result, err := m.harnesses.Add.Run(ctx, setup.AddInput{Harness: id, Ask: m.ask})
	// A skipped login prints nothing more, because the offer already said the harness was added.
	var done string
	switch {
	case result.Provider != "":
		done = savedLogin(result.Harness, result.Provider)
	case !result.Offered && result.HarnessID != "":
		done = addedLine(result)
	}
	if done != "" {
		if printErr := m.ask.succeeded(done); printErr != nil {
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

func harnessRows(list setup.ListResult, color bool) string {
	nameWidth, providerWidth := 0, 0
	for _, harness := range list.Harnesses {
		nameWidth = max(nameWidth, len(shownName(harness)))
		for _, login := range harness.Logins {
			providerWidth = max(providerWidth, len(login.Provider))
		}
	}
	for _, harness := range list.NotAdded {
		nameWidth = max(nameWidth, len(harness.Name()))
	}
	var rows strings.Builder
	for _, harness := range list.Harnesses {
		if !harness.Supported() {
			fmt.Fprintf(&rows, "  %s %-*s   not supported by this ng\n", paint("✗", red, color), nameWidth, shownName(harness))
			continue
		}
		for _, login := range harness.Logins {
			mark := paint("✗", red, color)
			if login.Credential == ng.CredentialStored {
				mark = paint("✓", green, color)
			}
			fmt.Fprintf(&rows, "  %s %-*s   %-*s   %s\n", mark, nameWidth, harness.Name, providerWidth, login.Provider, loginWords(login.Credential))
		}
	}
	for _, harness := range list.NotAdded {
		fmt.Fprintf(&rows, "  - %-*s   not added\n", nameWidth, harness.Name())
	}
	return rows.String()
}

func shownName(harness ng.HarnessFound) string {
	if !harness.Supported() {
		return unsupportedID(harness)
	}
	return harness.Name
}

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
		return loginState(credential)
	}
}
