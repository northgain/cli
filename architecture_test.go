package source

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

const module = "github.com/northgain/cli"

const root = "."

type layer struct {
	dir      string
	internal []string
	// testInternal is what the package's tests may import beside internal.
	testInternal []string
	stdOnly      bool
	pure         bool
	test         bool
}

func layers() []layer {
	useCases := []string{"internal/agent", "internal/setup", "internal/service", "internal/epic", "internal/brain", "internal/message", "internal/request", "internal/checkout"}
	edge := append([]string{"internal/ng"}, useCases...)
	adapter := []string{"internal/ng", "internal/command"}
	harness := append([]string{"internal/harness/harnesstest"}, adapter...)
	sqliteAdapter := append([]string{"internal/sqlitefile"}, adapter...)
	fileAdapter := append([]string{"internal/atomicfile"}, adapter...)
	return []layer{
		{dir: "cmd/ng", internal: []string{"internal", root}},
		// ng's own source, which only the wiring hands to the hub's image. Its tests check the whole repo.
		{dir: root, stdOnly: true, testInternal: adapter},
		{dir: "internal/cli", internal: edge},
		// The hub is tested over a real store.
		{dir: "internal/hub", internal: edge, testInternal: []string{"internal/store"}},
		{dir: "internal/runner", internal: edge},
		{dir: "internal/screen", internal: append([]string{"internal/terminaltest"}, edge...)},
		{dir: "internal/terminaltest", stdOnly: true, test: true},
		{dir: "internal/agent", internal: []string{"internal/ng"}},
		{dir: "internal/agent/agenttest", internal: []string{"internal/ng"}},
		{dir: "internal/setup", internal: []string{"internal/ng"}},
		{dir: "internal/setup/setuptest", internal: []string{"internal/ng"}},
		{dir: "internal/service", internal: []string{"internal/ng"}},
		{dir: "internal/service/servicetest", internal: []string{"internal/ng"}},
		{dir: "internal/epic", internal: []string{"internal/ng"}},
		{dir: "internal/brain", internal: []string{"internal/ng"}},
		{dir: "internal/checkout", internal: []string{"internal/ng"}},
		{dir: "internal/checkout/checkouttest", internal: []string{"internal/ng"}},
		{dir: "internal/message", internal: []string{"internal/ng"}},
		{dir: "internal/request", internal: []string{"internal/ng"}},
		{dir: "internal/brainindex", internal: sqliteAdapter},
		{dir: "internal/docker/image/activity", stdOnly: true},
		{dir: "internal/docker", internal: adapter},
		{dir: "internal/tracker", internal: adapter},
		{dir: "internal/clipboard", internal: adapter},
		{dir: "internal/macfile", internal: adapter},
		{dir: "internal/release", internal: adapter},
		{dir: "internal/install", internal: fileAdapter},
		{dir: "internal/launchd", internal: fileAdapter},
		{dir: "internal/gh", internal: adapter},
		{dir: "internal/harness/harnesstest", internal: []string{"internal/ng"}},
		{dir: "internal/harness/claudecode", internal: harness},
		{dir: "internal/harness/opencode", internal: harness},
		{dir: "internal/keychain", internal: adapter},
		{dir: "internal/lock", internal: adapter},
		{dir: "internal/config", internal: fileAdapter},
		{dir: "internal/store", internal: sqliteAdapter},
		{dir: "internal/sqlitefile"},
		{dir: "internal/atomicfile", stdOnly: true},
		{dir: "internal/git", internal: adapter},
		{dir: "internal/ng/ngtest", internal: []string{"internal/ng"}, stdOnly: true, pure: true},
		{dir: "internal/ng", stdOnly: true, pure: true},
		{dir: "internal/command/commandtest", internal: []string{"internal/command"}, stdOnly: true},
		{dir: "internal/command", stdOnly: true},
	}
}

// moduleOwners names the one package whose code may import each module. Tests are free to use it.
func moduleOwners() map[string]string {
	return map[string]string{
		"charm.land/bubbletea/v2":                "internal/screen",
		"charm.land/cvt":                         "internal/screen",
		"charm.land/lipgloss/v2":                 "internal/screen",
		"github.com/BurntSushi/toml":             "internal/config",
		"github.com/creack/pty":                  "internal/screen",
		"github.com/modelcontextprotocol/go-sdk": "internal/hub",
		"golang.org/x/term":                      "internal/cli",
		"modernc.org/sqlite":                     "internal/sqlitefile",
	}
}

// testModules are what a test may import even in a package that imports only the standard library.
func testModules() []string {
	return []string{"github.com/creack/pty"}
}

func impure() []string {
	return []string{"database/sql", "io/ioutil", "log", "net", "os", "plugin", "syscall"}
}

// pureValues are packages under an impure one that only hold values, such as an address, and do no I/O.
func pureValues() []string {
	return []string{"net/netip"}
}

func TestImportsFollowTheStack(t *testing.T) {
	for _, violation := range check(t, os.DirFS(".")) {
		t.Error(violation)
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		name string
		file string
		src  string
		want string
	}{
		{name: "an edge may import a use case", file: "internal/cli/a.go", src: `package cli; import _ "github.com/northgain/cli/internal/agent"`},
		{name: "an adapter may import the domain", file: "internal/docker/a.go", src: `package docker; import _ "github.com/northgain/cli/internal/ng"`},
		{name: "a package may import its own subpackage", file: "internal/store/a.go", src: `package store; import _ "github.com/northgain/cli/internal/store/migrate"`},
		{name: "wiring may import an adapter", file: "cmd/ng/a.go", src: `package main; import _ "github.com/northgain/cli/internal/docker"`},
		{name: "an edge may not import an adapter", file: "internal/cli/a.go", src: `package cli; import _ "github.com/northgain/cli/internal/docker"`, want: "internal/cli/a.go: internal/cli may not import internal/docker"},
		{name: "the hub's tests may open its store", file: "internal/hub/a_test.go", src: `package hub; import _ "github.com/northgain/cli/internal/store"`},
		{name: "the hub itself may not import its store", file: "internal/hub/a.go", src: `package hub; import _ "github.com/northgain/cli/internal/store"`, want: "internal/hub/a.go: internal/hub may not import internal/store"},
		{name: "an edge may not import another edge", file: "internal/hub/a.go", src: `package hub; import _ "github.com/northgain/cli/internal/runner"`, want: "internal/hub/a.go: internal/hub may not import internal/runner"},
		{name: "a use case may not import an adapter", file: "internal/agent/a.go", src: `package agent; import _ "github.com/northgain/cli/internal/docker"`, want: "internal/agent/a.go: internal/agent may not import internal/docker"},
		{name: "a use case may not import another use case", file: "internal/epic/a.go", src: `package epic; import _ "github.com/northgain/cli/internal/agent"`, want: "internal/epic/a.go: internal/epic may not import internal/agent"},
		{name: "an adapter may not import another adapter", file: "internal/docker/a.go", src: `package docker; import _ "github.com/northgain/cli/internal/git"`, want: "internal/docker/a.go: internal/docker may not import internal/git"},
		{name: "a nested adapter file is held to its adapter's rule", file: "internal/gh/api/a.go", src: `package api; import _ "github.com/northgain/cli/internal/docker"`, want: "internal/gh/api/a.go: internal/gh may not import internal/docker"},
		{name: "the domain may not import a module", file: "internal/ng/a.go", src: `package ng; import _ "example.com/lib"`, want: "internal/ng/a.go: internal/ng may not import the module example.com/lib"},
		{name: "the runner may not import any other module", file: "internal/command/a.go", src: `package command; import _ "example.com/lib"`, want: "internal/command/a.go: internal/command may not import the module example.com/lib"},
		{name: "a test of the runner may open a pseudo-terminal", file: "internal/command/a_test.go", src: `package command; import _ "github.com/creack/pty"`},
		{name: "the runner itself may not open a pseudo-terminal", file: "internal/command/a.go", src: `package command; import _ "github.com/creack/pty"`, want: "internal/command/a.go: internal/command may not import the module github.com/creack/pty, which only internal/screen imports"},
		{name: "a test of the runner may import no other module", file: "internal/command/a_test.go", src: `package command; import _ "example.com/lib"`, want: "internal/command/a_test.go: internal/command may not import the module example.com/lib"},
		{name: "the commands may import the module that reads a secret", file: "internal/cli/a.go", src: `package cli; import _ "golang.org/x/term"`},
		{name: "a module is imported only by the package that owns it", file: "internal/hub/a.go", src: `package hub; import _ "golang.org/x/term"`, want: "internal/hub/a.go: internal/hub may not import the module golang.org/x/term, which only internal/cli imports"},
		{name: "a package inside an owned module is owned too", file: "internal/hub/a.go", src: `package hub; import _ "modernc.org/sqlite/lib"`, want: "internal/hub/a.go: internal/hub may not import the module modernc.org/sqlite/lib, which only internal/sqlitefile imports"},
		{name: "a test may import a module another package owns", file: "internal/cli/a_test.go", src: `package cli; import _ "modernc.org/sqlite"`},
		{name: "the domain may not do I/O", file: "internal/ng/a.go", src: `package ng; import _ "os"`, want: "internal/ng/a.go: internal/ng does no I/O, so it may not import os"},
		{name: "the domain may not do I/O through a subpackage", file: "internal/ng/a.go", src: `package ng; import _ "net/http/httputil"`, want: "internal/ng/a.go: internal/ng does no I/O, so it may not import net/http/httputil"},
		{name: "the domain may hold an address", file: "internal/ng/a.go", src: `package ng; import _ "net/netip"`},
		{name: "the domain may import pure standard packages", file: "internal/ng/a.go", src: `package ng; import _ "strings"`},
		{name: "a domain test may read its golden files", file: "internal/ng/a_test.go", src: `package ng; import _ "os"`},
		{name: "a domain test is still held to the stack", file: "internal/ng/a_test.go", src: `package ng; import _ "github.com/northgain/cli/internal/docker"`, want: "internal/ng/a_test.go: internal/ng may not import internal/docker"},
		{name: "the domain may not import the runner", file: "internal/ng/a.go", src: `package ng; import _ "github.com/northgain/cli/internal/command"`, want: "internal/ng/a.go: internal/ng may not import internal/command"},
		{name: "a test file behind a build tag is checked", file: "internal/agent/a_test.go", src: "//go:build docker\n\npackage agent; import _ \"github.com/northgain/cli/internal/docker\"", want: "internal/agent/a_test.go: internal/agent may not import internal/docker"},
		{name: "the program compiled in ng-base may not import ng", file: "internal/docker/image/activity/a.go", src: `package main; import _ "github.com/northgain/cli/internal/ng"`, want: "internal/docker/image/activity/a.go: internal/docker/image/activity may not import internal/ng"},
		{name: "wiring may import ng's source", file: "cmd/ng/a.go", src: `package main; import _ "github.com/northgain/cli"`},
		{name: "an adapter may not import ng's source", file: "internal/docker/a.go", src: `package docker; import _ "github.com/northgain/cli"`, want: "internal/docker/a.go: internal/docker may not import ."},
		{name: "ng's source may not import a module", file: "a.go", src: `package source; import _ "example.com/lib"`, want: "a.go: . may not import the module example.com/lib"},
		{name: "the repo's checks may import the runner", file: "a_test.go", src: `package source; import _ "github.com/northgain/cli/internal/command"`},
		{name: "a package the stack does not name is refused", file: "internal/extra/a.go", src: `package extra`, want: "internal/extra/a.go: internal/extra is not a package ARCHITECTURE.md names"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := check(t, fstest.MapFS{tt.file: {Data: []byte(tt.src)}})

			var want []string
			if tt.want != "" {
				want = []string{tt.want}
			}
			if !slices.Equal(got, want) {
				t.Errorf("violations = %q, want %q", got, want)
			}
		})
	}
}

func check(t *testing.T, tree fs.FS) []string {
	t.Helper()
	var violations []string
	err := fs.WalkDir(tree, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); name == "testdata" || strings.HasPrefix(name, "_") || (name != "." && strings.HasPrefix(name, ".")) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(file, ".go") {
			return nil
		}
		src, err := fs.ReadFile(tree, file)
		if err != nil {
			return fmt.Errorf("read source: %w", err)
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, src, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse imports: %w", err)
		}
		own, ok := layerOf(path.Dir(file))
		if !ok {
			violations = append(violations, fmt.Sprintf("%s: %s is not a package ARCHITECTURE.md names", file, path.Dir(file)))
			return nil
		}
		for _, spec := range parsed.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("unquote import in %s: %w", file, err)
			}
			testFile := strings.HasSuffix(file, "_test.go")
			if testFile {
				own.pure = false
				own.test = true
			}
			if reason := refuse(own, imported, testFile); reason != "" {
				violations = append(violations, file+": "+reason)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return violations
}

func layerOf(dir string) (layer, bool) {
	for _, l := range layers() {
		if within(dir, l.dir) {
			return l, true
		}
	}
	return layer{}, false
}

func refuse(own layer, imported string, testFile bool) string {
	dir, ok := strings.CutPrefix(imported, module+"/")
	if imported == module {
		dir, ok = root, true
	}
	if ok {
		allowed := own.internal
		if testFile {
			allowed = append(slices.Clone(allowed), own.testInternal...)
		}
		if within(dir, own.dir) || slices.ContainsFunc(allowed, func(a string) bool { return within(dir, a) }) {
			return ""
		}
		return fmt.Sprintf("%s may not import %s", own.dir, dir)
	}
	for owned, owner := range moduleOwners() {
		if within(imported, owned) && owner != own.dir && !own.test {
			return fmt.Sprintf("%s may not import the module %s, which only %s imports", own.dir, imported, owner)
		}
	}
	first, _, _ := strings.Cut(imported, "/")
	testModule := own.test && slices.Contains(testModules(), imported)
	if own.stdOnly && strings.Contains(first, ".") && !testModule {
		return fmt.Sprintf("%s may not import the module %s", own.dir, imported)
	}
	if own.pure && !slices.Contains(pureValues(), imported) && slices.ContainsFunc(impure(), func(io string) bool { return within(imported, io) }) {
		return fmt.Sprintf("%s does no I/O, so it may not import %s", own.dir, imported)
	}
	return ""
}

func within(dir, parent string) bool {
	return dir == parent || strings.HasPrefix(dir, parent+"/")
}
