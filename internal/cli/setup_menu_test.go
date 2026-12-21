package cli

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

// whatNext ends the setup menu's first page, where the next key typed picks a choice.
const whatNext = "What next?\r\n  1. Harnesses\r\n  2. Repos\r\n  3. Install tracker\r\n  4. Exit\r\n  > "

// menuPrompt ends every page of the menu, and is read in one piece with what came before it.
const menuPrompt = "\r\n  > "

func TestRun_SetupMenuLogsInToAProviderThenLooksAgain(t *testing.T) {
	keychain := &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-stored"}}
	p, code := startSetupWith(t, &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}, keychain,
		ngtest.Harness{ProviderIDs: []string{"acme", "zeta"}}, ngtest.Harness{HarnessID: "other"})

	screen := p.readUntil(t, whatNext)
	for _, key := range []string{"1", "1", "1"} {
		p.typeKeys(t, key+"\r")
		screen += p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "2\r")
	screen += p.readUntil(t, tokenPrompt)
	p.typeKeys(t, "tok-new\r")
	screen += p.readUntil(t, menuPrompt)
	for _, key := range []string{"4", "3"} {
		p.typeKeys(t, key+"\r")
		screen += p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "4\r")
	screen += p.readUntil(t, "Ready.\r\n")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if want := map[string]string{"fake.acme": "tok-stored", "fake.zeta": "tok-new"}; !maps.Equal(keychain.Stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

// logOutOfFake runs ng setup with the one login of the one-provider harness stored, and walks the menu to its confirmation.
func logOutOfFake(t *testing.T, keychain *setuptest.Keychain) (prompt, <-chan int, string) {
	t.Helper()
	p, code := startSetupWith(t, &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}, keychain, ngtest.Harness{})
	screen := p.readUntil(t, whatNext)
	for _, key := range []string{"1", "1"} {
		p.typeKeys(t, key+"\r")
		screen += p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "2\r")
	screen += p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "y\r")
	return p, code, screen
}

func TestRun_SetupMenuLogsOutAndExitPrintsTheChecklistAgain(t *testing.T) {
	keychain := loggedIn()
	p, code, screen := logOutOfFake(t, keychain)
	screen += p.readUntil(t, menuPrompt)
	for _, key := range []string{"3", "2"} {
		p.typeKeys(t, key+"\r")
		screen += p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "4\r")
	screen += p.readUntil(t, "Ready.\r\n")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if len(keychain.Stored) != 0 {
		t.Errorf("the Keychain holds %v, want nothing", keychain.Stored)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_SetupMenuFailureIsShownAndTheSameMenuComesBack(t *testing.T) {
	keychain := loggedIn()
	keychain.FailDelete = "fake.acme"
	p, code, _ := logOutOfFake(t, keychain)

	screen := p.readUntil(t, menuPrompt)

	want := "✗ log out: keychain: delete fake.acme: locked\r\n\r\nHarness fake\r\n  1. Log in\r\n  2. Log out\r\n  3. Remove\r\n  4. Back\r\n  > "
	if !strings.Contains(screen, want) {
		t.Errorf("screen = %q, want it to show the failure, then the harness's menu again", screen)
	}
	p.typeKeys(t, "\x03")
	if got := within(t, "setup to end", func() int { return <-code }); got != exitCancelled {
		t.Errorf("exit code = %d, want %d", got, exitCancelled)
	}
}

func TestRun_SetupMenuAddsAHarnessNotAddedAndItsLoginCanBeSkipped(t *testing.T) {
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}
	p, code := startSetupWith(t, config, loggedIn(), ngtest.Harness{}, ngtest.Harness{HarnessID: "other"})
	p.readUntil(t, whatNext)
	var screen string
	for _, key := range []string{"1", "2", "1", "2"} {
		p.typeKeys(t, key+"\r")
		screen = p.readUntil(t, menuPrompt)
	}

	if want := "\r\nHarness other\r\n  1. Log in\r\n  2. Make default\r\n  3. Remove\r\n  4. Back\r\n  > "; !strings.HasSuffix(screen, want) {
		t.Errorf("screen = %q, want the added harness's menu", screen)
	}
	if config.DefaultHarness != "fake" {
		t.Errorf("default harness = %q, want fake left as the default", config.DefaultHarness)
	}
	if want := []string{"fake", "other"}; !slices.Equal(config.Harnesses, want) {
		t.Errorf("config adds %v, want %v", config.Harnesses, want)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}

func TestRun_SetupMenuBackFromTheProviderQuestionChangesNothing(t *testing.T) {
	keychain := &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-stored"}}
	p, code := startSetupWith(t, &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}, keychain, ngtest.Harness{ProviderIDs: []string{"acme", "zeta"}})
	p.readUntil(t, whatNext)
	var screen string
	for _, key := range []string{"1", "1", "1", "3"} {
		p.typeKeys(t, key+"\r")
		screen = p.readUntil(t, menuPrompt)
	}

	if want := "\r\nHarness fake\r\n  1. Log in\r\n  2. Log out\r\n  3. Remove\r\n  4. Back\r\n  > "; !strings.HasSuffix(screen, want) {
		t.Errorf("screen = %q, want the harness's menu again", screen)
	}
	if want := map[string]string{"fake.acme": "tok-stored"}; !maps.Equal(keychain.Stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}

func TestRun_SetupMenuShowsAnUnsupportedHarnessWithNothingToPick(t *testing.T) {
	p, code := startSetupWith(t, &setuptest.Config{Exists: true, Harnesses: []string{"fake", "codex"}}, loggedIn(), ngtest.Harness{})
	p.readUntil(t, whatNext)

	p.typeKeys(t, "1\r")
	screen := p.readUntil(t, menuPrompt)

	want := "Harnesses\r\n  ✓ Harness fake   acme   logged in\r\n  ✗ codex          not supported by this ng\r\n\r\n  1. Harness fake\r\n  2. Back\r\n  > "
	if !strings.Contains(screen, want) {
		t.Errorf("screen = %q, want %q", screen, want)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}

func TestRun_SetupCtrlCAtTheMenuExits130(t *testing.T) {
	p, code := startSetupWith(t, &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}, loggedIn(), ngtest.Harness{})
	p.readUntil(t, whatNext)

	p.typeKeys(t, "\x03")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitCancelled {
		t.Errorf("exit code = %d, want %d", got, exitCancelled)
	}
}

func TestRun_SetupMenuAddThatCannotCheckTheLoginStillSaysItAdded(t *testing.T) {
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}
	p, code := startSetupWith(t, config, &setuptest.Keychain{Locked: true}, ngtest.Harness{}, ngtest.Harness{HarnessID: "other"})
	p.readUntil(t, whatNext)
	var screen string
	for _, key := range []string{"1", "2", "1"} {
		p.typeKeys(t, key+"\r")
		screen = p.readUntil(t, menuPrompt)
	}

	want := "✓ Added Harness other.\r\n\r\n✗ look for a login: keychain: get other.acme: locked\r\n"
	if !strings.Contains(screen, want) {
		t.Errorf("screen = %q, want it to say the harness was added, then why the login was not offered", screen)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}

func TestRun_SetupMenuPasteOfSeveralLinesAtASubmenuEndsSetup(t *testing.T) {
	keychain := loggedIn()
	p, code := startSetupWith(t, &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}, keychain, ngtest.Harness{})
	p.readUntil(t, whatNext)
	for _, key := range []string{"1", "1"} {
		p.typeKeys(t, key+"\r")
		p.readUntil(t, menuPrompt)
	}

	p.typeKeys(t, "\x1b[200~2\ry\r\x1b[201~")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitError {
		t.Errorf("exit code = %d, want %d", got, exitError)
	}
	if len(keychain.Stored) != 1 {
		t.Errorf("the Keychain holds %v, want the login left as it was", keychain.Stored)
	}
}

func TestRun_SetupMenuLogInToAOneProviderHarnessCanGoBack(t *testing.T) {
	keychain := loggedIn()
	p, code := startSetupWith(t, &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}, keychain, ngtest.Harness{})
	p.readUntil(t, whatNext)
	var screen string
	for _, key := range []string{"1", "1", "1"} {
		p.typeKeys(t, key+"\r")
		screen = p.readUntil(t, menuPrompt)
	}

	if want := "Pick the provider to log in to Harness fake with:\r\n  1. acme   logged in\r\n  2. Back\r\n  > "; !strings.HasSuffix(screen, want) {
		t.Errorf("screen = %q, want the provider question with Back", screen)
	}
	p.typeKeys(t, "2\r")
	if screen := p.readUntil(t, menuPrompt); !strings.HasSuffix(screen, "\r\nHarness fake\r\n  1. Log in\r\n  2. Log out\r\n  3. Remove\r\n  4. Back\r\n  > ") {
		t.Errorf("screen = %q, want the harness's menu again", screen)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}

func TestRun_SetupMenuMakesAHarnessTheDefaultThenLooksAgain(t *testing.T) {
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake", "other"}, DefaultHarness: "fake"}
	p, code := startSetupWith(t, config, loggedIn(), ngtest.Harness{}, ngtest.Harness{HarnessID: "other"})

	screen := p.readUntil(t, whatNext)
	for _, key := range []string{"1", "2", "2", "3", "3"} {
		p.typeKeys(t, key+"\r")
		screen += p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "4\r")
	screen += p.readUntil(t, "Ready.\r\n")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if config.DefaultHarness != "other" {
		t.Errorf("default harness = %q, want other", config.DefaultHarness)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_SetupMenuAddingTheFirstHarnessSaysItIsTheDefault(t *testing.T) {
	p, config, _, code := startSetup(t, ngtest.Harness{})
	p.readUntil(t, whatNext)
	var screen string
	for _, key := range []string{"1", "1", "1", "2"} {
		p.typeKeys(t, key+"\r")
		screen = p.readUntil(t, menuPrompt)
	}

	if want := "Harness fake is now the default harness.\r\n\r\nHarness fake\r\n  1. Log in\r\n  2. Remove\r\n  3. Back\r\n  > "; !strings.HasSuffix(screen, want) {
		t.Errorf("screen = %q, want it to say the harness is the default, then its menu with no Make default", screen)
	}
	if config.DefaultHarness != "fake" {
		t.Errorf("default harness = %q, want fake", config.DefaultHarness)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}

// startSetupWithSeeds runs ng setup on a terminal with one harness logged in, and ng shipping one tracker, github-projects, whose script stands as given.
func startSetupWithSeeds(t *testing.T, script ng.ShippedState) (prompt, *setuptest.Seeds, <-chan int) {
	t.Helper()
	seeds := &setuptest.Seeds{Shipped: []ng.TrackerSeed{{Name: "github-projects", Files: []ng.ShippedFile{
		{Name: "github-projects/ng-tracker", Path: "/home/dev/.config/ng/trackers/github-projects/ng-tracker", State: script},
	}}}}
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}
	p, code := startNgWith(t, setup.Machine{Config: config, Keychain: loggedIn(), Harnesses: []ng.Harness{ngtest.Harness{}}}, setup.Repos{}, seeds, "setup")
	return p, seeds, code
}

func TestRun_SetupMenuInstallsATrackerThenSaysItIsInstalled(t *testing.T) {
	p, seeds, code := startSetupWithSeeds(t, ng.ShippedMissing)

	screen := p.readUntil(t, whatNext)
	for _, key := range []string{"3", "1", "1", "2"} {
		p.typeKeys(t, key+"\r")
		screen += p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "4\r")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if seeds.Writes != 1 {
		t.Errorf("writes = %d, want the script written once", seeds.Writes)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_SetupMenuInstallLeavesAnEditedScriptAndSaysHowToGetNgs(t *testing.T) {
	p, seeds, code := startSetupWithSeeds(t, ng.ShippedEdited)
	p.readUntil(t, whatNext)
	var screen string
	for _, key := range []string{"3", "1"} {
		p.typeKeys(t, key+"\r")
		screen = p.readUntil(t, menuPrompt)
	}

	want := "Left /home/dev/.config/ng/trackers/github-projects/ng-tracker as you edited it. To get this ng's text, delete it and install github-projects again.\r\n"
	if !strings.Contains(screen, want) || seeds.Writes != 0 {
		t.Errorf("screen = %q with %d writes, want %q and no write", screen, seeds.Writes, want)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}
