// Package launchd has macOS's launchd keep ng run going, with a LaunchAgent of the user's.
package launchd

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	launchctl = "launchctl"
	suffix    = ".plist"
	// notFound is how launchctl print exits for an agent that launchd does not have.
	notFound = 113
	// An ng run that is told to stop ends what it started first, and launchd kills it after 20 seconds.
	mostUnloading = 30 * time.Second
	// mostAnswering limits one launchctl, since ng hub stop holds the hub while it waits for one.
	mostAnswering = 30 * time.Second
	betweenLooks  = 200 * time.Millisecond
	// launchd reads a LaunchAgent only from a file that no one else may write.
	fileMode = 0o644
)

//go:embed agent.plist
var agentFile string

type runner interface {
	Run(ctx context.Context, name string, args ...string) (command.Result, error)
}

// CLI is the user's LaunchAgents, reached through their files and the launchctl program.
type CLI struct {
	runner runner
	where  ng.LaunchAgentPlace
}

// New is the LaunchAgents kept at where, which launchctl, started through r, loads.
func New(r runner, where ng.LaunchAgentPlace) CLI {
	return CLI{runner: r, where: where}
}

// Find reports how the agent's file stands, and whether launchd has the agent.
func (c CLI) Find(ctx context.Context, agent ng.LaunchAgent) (ng.LaunchAgentState, error) {
	wanted, err := render(agent)
	if err != nil {
		return ng.LaunchAgentState{}, err
	}
	found := ng.LaunchAgentState{File: ng.LaunchAgentCurrent}
	content, err := os.ReadFile(agent.File)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		found.File = ng.LaunchAgentMissing
	case err != nil:
		return ng.LaunchAgentState{}, fmt.Errorf("read the LaunchAgent: %w", err)
	case !bytes.Equal(content, wanted):
		found.File = ng.LaunchAgentOutdated
	}
	found.Loaded, err = c.loaded(ctx, agent.Label)
	return found, err
}

// Install writes the agent's file and has launchd load it, which starts its ng run.
// What is loaded goes before the file is written, so an install cut short never leaves the new file beside an older agent still loaded.
// It reports whether it wrote the file, which it may have when launchd then refused it.
func (c CLI) Install(ctx context.Context, agent ng.LaunchAgent) (wrote bool, err error) {
	content, err := render(agent)
	if err != nil {
		return false, err
	}
	if err := c.unload(ctx, agent.Label); err != nil {
		return false, err
	}
	if err := makeLog(agent.Log); err != nil {
		return false, err
	}
	if err := write(agent.File, content); err != nil {
		return false, err
	}
	result, err := c.launchctl(ctx, "bootstrap", c.where.Domain(), agent.File)
	if err != nil {
		return true, fmt.Errorf("launchctl bootstrap: %w", result.Explain(err))
	}
	return true, nil
}

// launchctl runs one launchctl for at most mostAnswering.
func (c CLI) launchctl(ctx context.Context, args ...string) (command.Result, error) {
	limited, cancel := context.WithTimeout(ctx, mostAnswering)
	defer cancel()
	return c.runner.Run(limited, launchctl, args...) //nolint:wrapcheck // the caller says what it asked for
}

// SearchPath is the PATH that the agent's installed file gives ng run, as folders, and empty when there is no file ng can read.
func (c CLI) SearchPath(agent ng.LaunchAgent) []string {
	return filepath.SplitList(read(agent.File).SearchPath)
}

// Start has launchd start the agent's ng run now, in place of one that runs.
func (c CLI) Start(ctx context.Context, agent ng.LaunchAgent) error {
	result, err := c.launchctl(ctx, "kickstart", "-k", c.where.Target(agent.Label))
	if err != nil {
		return fmt.Errorf("launchctl kickstart: %w", result.Explain(err))
	}
	return nil
}

// Remove has launchd stop the agent and forget it, then removes its log and its file. The file goes last, so what a removal cut short left is found again.
func (c CLI) Remove(ctx context.Context, agent ng.LaunchAgent) error {
	if err := c.unload(ctx, agent.Label); err != nil {
		return err
	}
	for _, file := range []string{agent.Log, agent.File} {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove the LaunchAgent: %w", err)
		}
	}
	return nil
}

// Installed is every ng's LaunchAgent this Mac has a file of. Beside an error, it is those launchd answered about.
func (c CLI) Installed(ctx context.Context) ([]ng.InstalledLaunchAgent, error) {
	entries, err := os.ReadDir(c.where.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("look for LaunchAgents: %w", err)
	}
	var (
		installed []ng.InstalledLaunchAgent
		unknown   error
	)
	for _, entry := range entries {
		label, isAgent := strings.CutSuffix(entry.Name(), suffix)
		if !isAgent || !ng.IsLaunchAgentLabel(label) {
			continue
		}
		loaded, err := c.loaded(ctx, label)
		if err != nil {
			unknown = errors.Join(unknown, err)
			continue
		}
		installed = append(installed, ng.InstalledLaunchAgent{Label: label, Program: read(filepath.Join(c.where.Dir, entry.Name())).Program, Loaded: loaded})
	}
	return installed, unknown
}

// loaded reads only how launchctl print exits, since what it prints is made for people and changes between releases of macOS.
// Any other failure is an error, so a LaunchAgent that launchd may still have is never taken for one that is gone.
func (c CLI) loaded(ctx context.Context, label string) (bool, error) {
	result, err := c.launchctl(ctx, "print", c.where.Target(label))
	var exit *command.ExitError
	switch {
	case err == nil:
		return true, nil
	// With no launchd, nothing is loaded.
	case errors.As(err, &exit) && exit.Code == notFound, errors.Is(err, command.ErrNotFound):
		return false, nil
	}
	return false, fmt.Errorf("ask launchd about %s: %w", label, result.Explain(err))
}

// unload has launchd stop the agent named label, and waits until it has, since launchctl returns before that.
// A bootout that failed is waited for too, as launchctl also fails one that another ng's is still doing.
func (c CLI) unload(ctx context.Context, label string) error {
	loaded, err := c.loaded(ctx, label)
	if err != nil || !loaded {
		return err
	}
	result, failed := c.launchctl(ctx, "bootout", c.where.Target(label))
	limit := time.After(mostUnloading)
	for {
		if loaded, err := c.loaded(ctx, label); err != nil || !loaded {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("launchctl bootout: %w", ctx.Err())
		case <-limit:
			if failed != nil {
				return fmt.Errorf("launchctl bootout: %w", result.Explain(failed))
			}
			return fmt.Errorf("launchctl bootout: launchd had not done it after %s", mostUnloading)
		case <-time.After(betweenLooks):
		}
	}
}

func render(agent ng.LaunchAgent) ([]byte, error) {
	if !filepath.IsAbs(agent.File) || !filepath.IsAbs(agent.Log) {
		return nil, errors.New("the home directory is not known, so neither is where LaunchAgents are kept")
	}
	parsed, err := template.New("agent.plist").Funcs(template.FuncMap{"xml": escaped}).Parse(agentFile)
	if err != nil {
		return nil, fmt.Errorf("read the LaunchAgent ng ships: %w", err)
	}
	var out bytes.Buffer
	if err := parsed.Execute(&out, agent); err != nil {
		return nil, fmt.Errorf("fill in the LaunchAgent: %w", err)
	}
	return out.Bytes(), nil
}

func escaped(text string) (string, error) {
	var out strings.Builder
	err := xml.EscapeText(&out, []byte(text))
	return out.String(), err
}

// read is the program and the PATH that a LaunchAgent's file holds, each empty when ng cannot read it there.
func read(file string) ng.LaunchAgent {
	content, err := os.ReadFile(file)
	if err != nil {
		return ng.LaunchAgent{}
	}
	var held struct {
		Arguments   []string `xml:"dict>array>string"`
		Environment []string `xml:"dict>dict>string"`
	}
	if err := xml.Unmarshal(content, &held); err != nil || len(held.Arguments) == 0 || len(held.Environment) == 0 {
		return ng.LaunchAgent{}
	}
	return ng.LaunchAgent{Program: held.Arguments[0], SearchPath: held.Environment[0]}
}

// makeLog makes the log before launchd does, which would let every user read it.
func makeLog(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("make the log: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("make the log: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("make the log: %w", err)
	}
	return nil
}

// write puts content at path in one step. config's writeTemporary does the same for ng's own files, and one adapter may not import another.
func write(path string, content []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("write the LaunchAgent: %w", err)
	}
	file, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write the LaunchAgent: %w", err)
	}
	_, err = file.Write(content)
	err = errors.Join(err, file.Chmod(fileMode), file.Close())
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("write the LaunchAgent: %w", errors.Join(err, os.Remove(file.Name())))
	}
	return nil
}
