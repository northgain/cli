package architecture

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

// releaseDownload is where the latest release's files are, by the names scripts/deploy gives them.
const releaseDownload = "https://" + module + "/releases/latest/download/"

func installLines(t *testing.T) string {
	t.Helper()
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(readme), "\n## Install\n")
	if !found {
		t.Fatal("README.md has no Install heading")
	}
	_, block, found := strings.Cut(section, "```sh\n")
	if !found {
		t.Fatal("README.md's Install section has no sh block")
	}
	lines, _, found := strings.Cut(block, "```")
	if !found {
		t.Fatal("README.md's Install sh block is not closed")
	}
	return lines
}

// pasteShells are the shells the README's lines are run in: zsh, which a Mac pastes into, wherever it is found.
func pasteShells(t *testing.T) []string {
	t.Helper()
	if _, code := runScript(t, nil, "sh", "-c", "command -v zsh"); code != 0 {
		t.Log("zsh is not installed, so the install lines run in sh alone")
		return []string{"sh"}
	}
	return []string{"sh", "zsh"}
}

type installed struct {
	home, log, output string
	code              int
}

// install runs the README's lines in a new folder, as a user pastes them into shell, downloading from a fake release.
func install(t *testing.T, shell string, checksums func(binary []byte) string) installed {
	t.Helper()
	dir := t.TempDir()
	home, release, work := filepath.Join(dir, "home"), filepath.Join(dir, "release"), filepath.Join(dir, "work")
	for _, d := range []string{home, release, work} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A release's binary is saved by curl without its execute bit, so the lines must set it.
	binary := []byte("#!/bin/sh\necho \"ng v1.2.3\"\n")
	if err := os.WriteFile(filepath.Join(release, ng.ReleaseBinary), binary, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(release, ng.ReleaseChecksums), []byte(checksums(binary)), 0o644); err != nil {
		t.Fatal(err)
	}
	fakes, err := filepath.Abs(filepath.Join("testdata", "install"))
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "log")
	env := map[string]string{
		"PATH":         fakes + ":/usr/bin:/bin",
		"HOME":         home,
		"FAKE_RELEASE": release,
		"FAKE_LOG":     log,
	}
	output, code := runScript(t, env, shell, "-c", `cd "$1" && eval "$2"`, shell, work, installLines(t))
	return installed{home: home, log: log, output: output, code: code}
}

func TestInstall_PutsTheLatestReleaseInLocalBinAndPrintsItsVersion(t *testing.T) {
	for _, shell := range pasteShells(t) {
		t.Run(shell, func(t *testing.T) {
			installsTheLatestRelease(t, install(t, shell, checksumLine))
		})
	}
}

func installsTheLatestRelease(t *testing.T, got installed) {
	t.Helper()

	if got.code != 0 {
		t.Fatalf("the install lines exited %d:\n%s", got.code, got.output)
	}
	if !strings.HasSuffix(got.output, "ng v1.2.3\n") {
		t.Errorf("the install lines ended with %q, want the installed ng's version", got.output)
	}
	info, err := os.Stat(filepath.Join(got.home, ".local", "bin", "ng"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("~/.local/bin/ng has mode %v, want it executable", info.Mode())
	}
	data, err := os.ReadFile(got.log)
	if err != nil {
		t.Fatal(err)
	}
	downloaded := strings.Fields(string(data))
	slices.Sort(downloaded)
	want := []string{releaseDownload + ng.ReleaseBinary, releaseDownload + ng.ReleaseChecksums}
	slices.Sort(want)
	if !slices.Equal(downloaded, want) {
		t.Errorf("the install lines downloaded %q, want the two files scripts/deploy publishes, %q", downloaded, want)
	}
}

func TestInstall_RefusesABinaryWhoseChecksumDiffers(t *testing.T) {
	for _, shell := range pasteShells(t) {
		t.Run(shell, func(t *testing.T) {
			refusesTheBinary(t, install(t, shell, func([]byte) string { return checksumLine([]byte("another binary")) }))
		})
	}
}

func refusesTheBinary(t *testing.T, got installed) {
	t.Helper()

	if got.code == 0 || !strings.Contains(got.output, ng.ReleaseBinary+": FAILED") {
		t.Fatalf("the install lines exited %d, want shasum to refuse the binary:\n%s", got.code, got.output)
	}
	if _, err := os.Stat(filepath.Join(got.home, ".local", "bin", "ng")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("~/.local/bin/ng exists after a wrong checksum (err %v), want nothing installed", err)
	}
}
