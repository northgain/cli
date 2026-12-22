package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

// setupMenu runs the use case of the matching ng harness or ng repo command for each choice, so the menu and the commands cannot drift.
type setupMenu struct {
	ask     *terminalAsker
	machine setup.Machine
	repos   setup.Repos
	seeds   setup.Shipped
}

func (m setupMenu) run(ctx context.Context) error {
	return m.ask.menu(ctx, func(context.Context) (menuPage, error) {
		return menuPage{heading: "What next?", choices: []choice{
			{label: "Harnesses", run: m.harnessesPage},
			{label: "Repos", run: m.reposPage},
			{label: "Install tracker", run: m.trackersPage},
			{label: "Exit", run: finish},
		}}, nil
	})
}

// reposPage lists the repos again each time, so it shows the repo an add just made.
func (m setupMenu) reposPage(ctx context.Context) (bool, error) {
	return false, m.ask.menu(ctx, func(ctx context.Context) (menuPage, error) {
		list, err := setup.ListRepos{Repos: m.repos}.Run(ctx, setup.ListReposInput{})
		if err != nil {
			return menuPage{}, fmt.Errorf("list the repos: %w", err)
		}
		return menuPage{heading: "Repos\n" + repoRows(list.Repos, m.ask.color), choices: []choice{
			{label: "Add a repo", run: stay(m.addRepo)},
			{label: "Back", run: finish},
		}}, nil
	})
}

// addRepo takes an empty answer as Back, since a typed address has no list to offer Back in.
func (m setupMenu) addRepo(ctx context.Context) error {
	url, err := m.ask.askText(ctx, "Paste the repo's https or ssh address, or press Enter to go back:")
	if err != nil || url == "" {
		return err
	}
	result, err := setup.AddRepo{Repos: m.repos}.Run(ctx, setup.AddRepoInput{URL: url})
	if ng.Stopped(result.Diagnostics) {
		var why strings.Builder
		writeDiagnostics(&why, result.Diagnostics)
		return m.ask.failed(why.String())
	}
	if text := repoAddText(result); text != "" {
		if printErr := m.ask.succeeded(text); printErr != nil {
			return printErr
		}
	}
	return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
}

func repoRows(repos []ng.RepoFound, color bool) string {
	rows := make([]stateRow, 0, len(repos))
	for _, found := range repos {
		state := found.State()
		rows = append(rows, stateRow{ok: state == ng.MirrorReady, name: found.Repo.Name, words: state.Words()})
	}
	return stateRows("No repo is added yet.", rows, color)
}

// stateRow is one row of a menu's list: a mark, a name, and how the thing named stands.
type stateRow struct {
	ok          bool
	name, words string
}

// stateRows lines up the rows under a menu's heading, or says empty when there are none.
func stateRows(empty string, rows []stateRow, color bool) string {
	if len(rows) == 0 {
		return "  " + empty + "\n"
	}
	width := 0
	for _, row := range rows {
		width = max(width, len(row.name))
	}
	var text strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&text, "  %s %-*s   %s\n", checkMark(row.ok, color), width, row.name, row.words)
	}
	return text.String()
}

// trackersPage lists the trackers ng ships again each time, so it shows what an install just did.
func (m setupMenu) trackersPage(ctx context.Context) (bool, error) {
	return false, m.ask.menu(ctx, func(ctx context.Context) (menuPage, error) {
		list, err := setup.ListSeeds{Seeds: m.seeds}.Run(ctx, setup.ListSeedsInput{})
		if err != nil {
			return menuPage{}, fmt.Errorf("list the trackers ng ships: %w", err)
		}
		page := menuPage{heading: "Install tracker\n" + seedRows(list.Seeds, m.ask.color)}
		for _, seed := range list.Seeds {
			page.choices = append(page.choices, choice{label: seed.Name, run: stay(func(ctx context.Context) error { return m.installTracker(ctx, seed.Name) })})
		}
		page.choices = append(page.choices, choice{label: "Back", run: finish})
		return page, nil
	})
}

// installTracker shows what it wrote also before a failure, so the user knows what is already there.
func (m setupMenu) installTracker(ctx context.Context, name string) error {
	result, err := setup.InstallTracker{Seeds: m.seeds}.Run(ctx, setup.InstallTrackerInput{Tracker: name})
	var wrote, kept strings.Builder
	for _, file := range result.Seed.Files {
		switch {
		case file.Applied == ng.ShippedWrite:
			fmt.Fprintf(&wrote, "Wrote %s\n", file.Path)
		case file.Applied == ng.ShippedUpdate:
			fmt.Fprintf(&wrote, "Updated %s to this ng's text\n", file.Path)
		case file.Applied == ng.ShippedRemove:
			fmt.Fprintf(&wrote, "Removed %s, which this ng no longer ships\n", file.Path)
		case file.State == ng.ShippedEdited:
			fmt.Fprintf(&kept, "Left %s as you edited it. To get this ng's text, delete it and install %s again.\n", file.Path, name)
		}
	}
	if wrote.Len() > 0 {
		if printErr := m.ask.succeeded(wrote.String()); printErr != nil {
			return printErr
		}
	}
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
	}
	if kept.Len() == 0 && wrote.Len() == 0 {
		kept.WriteString(name + " is installed already.\n")
	}
	if kept.Len() > 0 {
		if printErr := m.ask.paragraph(kept.String()); printErr != nil {
			return printErr
		}
	}
	inRepo, onMac := result.Seed.SettingsWhere()
	return m.ask.paragraph(fmt.Sprintf("Its settings go in %s in a repo, or in %s on this Mac.\n", inRepo, onMac))
}

func seedRows(seeds []ng.TrackerSeed, color bool) string {
	rows := make([]stateRow, 0, len(seeds))
	for _, seed := range seeds {
		state := seed.State()
		rows = append(rows, stateRow{ok: state.Installed(), name: seed.Name, words: string(state)})
	}
	return stateRows("This ng ships no tracker.", rows, color)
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

// harnessPage reads the list again each time, so it offers what the harness allows as it now stands.
func (m setupMenu) harnessPage(ctx context.Context, id string) error {
	return m.ask.menu(ctx, func(ctx context.Context) (menuPage, error) {
		list, err := m.list(ctx)
		if err != nil {
			return menuPage{}, err
		}
		harness, added, err := harnessInList(list, id)
		if err != nil {
			return menuPage{}, err
		}
		page := menuPage{heading: harness.Name}
		for _, action := range ng.HarnessActions(harness, added) {
			page.choices = append(page.choices, m.actionChoice(action, harness))
		}
		page.choices = append(page.choices, choice{label: "Back", run: finish})
		return page, nil
	})
}

func (m setupMenu) actionChoice(action ng.HarnessAction, harness ng.HarnessFound) choice {
	switch action {
	case ng.AddHarness:
		return choice{label: "Add", run: stay(func(ctx context.Context) error { return m.add(ctx, harness.ID) })}
	case ng.LoginHarness:
		return choice{label: "Log in", run: stay(func(ctx context.Context) error { return m.login(ctx, harness) })}
	case ng.LogoutHarness:
		return choice{label: "Log out", run: stay(func(ctx context.Context) error { return m.logout(ctx, harness) })}
	case ng.MakeDefaultHarness:
		return choice{label: "Make default", run: stay(func(ctx context.Context) error { return m.makeDefault(ctx, harness.ID) })}
	case ng.RemoveHarness:
		return choice{label: "Remove", run: func(ctx context.Context) (bool, error) { return m.remove(ctx, harness.ID) }}
	default:
		panic(fmt.Sprintf("setup menu: no choice for harness action %q", action))
	}
}

func (m setupMenu) list(ctx context.Context) (setup.ListResult, error) {
	list, err := setup.List{Machine: m.machine}.Run(ctx, setup.ListInput{})
	if err != nil {
		return setup.ListResult{}, fmt.Errorf("list the harnesses: %w", err)
	}
	return list, nil
}

func (m setupMenu) login(ctx context.Context, harness ng.HarnessFound) error {
	// The provider is asked for even when there is one, because the token prompt that follows has no way back.
	i, picked, err := m.ask.pickOrBack(ctx, providerQuestion(harness.Name, false), providerRows(harness.Logins))
	if err != nil || !picked {
		return err
	}
	result, err := setup.Login{Machine: m.machine}.Run(ctx, setup.LoginInput{Harness: harness.ID, Provider: harness.Logins[i].Provider, Ask: m.ask})
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
	}
	return m.ask.succeeded(savedLogin(result.Harness, result.Provider))
}

// logout asks for the provider whenever the harness has several, even with one stored, so a logout always says which login it removes.
func (m setupMenu) logout(ctx context.Context, harness ng.HarnessFound) error {
	stored := ng.LogoutProviders(harness)
	if len(stored) == 0 {
		return fmt.Errorf("log out: %s has no login to remove", harness.Name)
	}
	provider := stored[0]
	if len(harness.Logins) > 1 {
		i, picked, err := m.ask.pickOrBack(ctx, providerQuestion(harness.Name, true), stored)
		if err != nil || !picked {
			return err
		}
		provider = stored[i]
	}
	result, err := setup.Logout{Machine: m.machine}.Run(ctx, setup.LogoutInput{Harness: harness.ID, Provider: provider, Ask: m.ask})
	if printErr := m.showRemoval(logoutLines(result.Harness, result.Removed, result.Gone), result.Declined); printErr != nil {
		return printErr
	}
	return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
}

func (m setupMenu) makeDefault(ctx context.Context, id string) error {
	result, err := setup.MakeDefault{Machine: m.machine}.Run(ctx, setup.MakeDefaultInput{Harness: id})
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
	}
	return m.ask.succeeded(madeDefaultLine(result.Harness))
}

// stay runs an action that leaves its page up, to show what the action changed.
func stay(run func(ctx context.Context) error) func(ctx context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) { return false, run(ctx) }
}

// remove finishes the harness's page once the harness is gone, so the menu goes back to the list, where it shows as not added.
func (m setupMenu) remove(ctx context.Context, id string) (bool, error) {
	result, err := setup.Remove{Machine: m.machine}.Run(ctx, setup.RemoveInput{Harness: id, Ask: m.ask})
	if printErr := m.showRemoval(removeLines(result), result.Declined); printErr != nil {
		return false, printErr
	}
	return result.TakenOut, err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
}

// showRemoval shows what was removed in green, also before a failure, so the user knows what is already gone.
func (m setupMenu) showRemoval(lines string, declined bool) error {
	switch {
	case declined:
		return m.ask.paragraph(nothingRemoved)
	case lines == "":
		return nil
	}
	return m.ask.succeeded(lines)
}

func (m setupMenu) add(ctx context.Context, id string) error {
	result, err := setup.Add{Machine: m.machine}.Run(ctx, setup.AddInput{Harness: id, Ask: m.ask})
	// A skipped login prints nothing more about the add, because the offer already said the harness was added.
	var done string
	switch {
	case result.Provider != "":
		done = savedLogin(result.Harness, result.Provider)
	case !result.Offered && result.HarnessID != "":
		done = addedLine(result)
	}
	if result.MadeDefault {
		done += madeDefaultLine(result.Harness)
	}
	if done != "" {
		if printErr := m.ask.succeeded(done); printErr != nil {
			return printErr
		}
	}
	return err //nolint:wrapcheck // the use case says what failed, and the menu shows it as it is
}

func harnessRows(list setup.ListResult, color bool) string {
	nameWidth, providerWidth := 0, 0
	logins := loginRows(list.Harnesses)
	for _, row := range logins {
		nameWidth = max(nameWidth, len(markDefault(shownName(row.Harness), row.Harness)))
		if row.Login != nil {
			providerWidth = max(providerWidth, len(row.Login.Provider))
		}
	}
	for _, harness := range list.NotAdded {
		nameWidth = max(nameWidth, len(harness.Name()))
	}
	var rows strings.Builder
	for _, row := range logins {
		name := markDefault(shownName(row.Harness), row.Harness)
		if row.Login == nil {
			fmt.Fprintf(&rows, "  %s %-*s   %s\n", checkMark(false, color), nameWidth, name, notSupported)
			continue
		}
		mark := checkMark(row.Login.Credential == ng.CredentialStored, color)
		fmt.Fprintf(&rows, "  %s %-*s   %-*s   %s\n", mark, nameWidth, name, providerWidth, row.Login.Provider, row.Login.Credential.Words())
	}
	for _, harness := range list.NotAdded {
		fmt.Fprintf(&rows, "  - %-*s   not added\n", nameWidth, harness.Name())
	}
	return rows.String()
}

// harnessInList looks in both the added harnesses and those not added, and reports which.
func harnessInList(list setup.ListResult, id string) (harness ng.HarnessFound, added bool, err error) {
	for _, harness := range list.Harnesses {
		if harness.ID == id {
			return harness, true, nil
		}
	}
	for _, harness := range list.NotAdded {
		if harness.ID() == id {
			return ng.HarnessFound{ID: harness.ID(), Name: harness.Name()}, false, nil
		}
	}
	return ng.HarnessFound{}, false, fmt.Errorf("ng has no harness %s", id)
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
			row = fmt.Sprintf("%-*s   %s", width, login.Provider, login.Credential.Words())
		}
		rows = append(rows, row)
	}
	return rows
}
