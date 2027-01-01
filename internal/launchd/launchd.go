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
	// An ng run that is told to stop ends what it started first, and launchd kills it after 20 seconds.
	mostUnloading = 30 * time.Second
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
	where  ng.LaunchAgents
}

// New is the LaunchAgents kept at where, which launchctl, started through r, loads.
func New(r runner, where ng.LaunchAgents) CLI {
	return CLI{runner: r, where: where}
}

// Find reports how the agent's file stands, and whether launchd has the agent. It leaves the rest of what is found to its caller.
func (c CLI) Find(ctx context.Context, agent ng.LaunchAgent) (ng.LaunchAgentFound, error) {
	wanted, err := render(agent)
	if err != nil {
		return ng.LaunchAgentFound{}, err
	}
	found := ng.LaunchAgentFound{File: ng.LaunchAgentCurrent}
	content, err := os.ReadFile(agent.File)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		found.File = ng.LaunchAgentMissing
	case err != nil:
		return ng.LaunchAgentFound{}, fmt.Errorf("read the LaunchAgent: %w", err)
	case !bytes.Equal(content, wanted):
		found.File = ng.LaunchAgentOutdated
	}
	found.Loaded, err = c.loaded(ctx, agent.Label)
	return found, err
}

// Install writes the agent's file and has launchd load it, which starts its ng run.
// What is loaded goes before the file is written, so an install cut short never leaves the new file beside an older agent still loaded.
func (c CLI) Install(ctx context.Context, agent ng.LaunchAgent) error {
	content, err := render(agent)
	if err != nil {
		return err
	}
	if err := c.unload(ctx, agent.Label); err != nil {
		return err
	}
	if err := makeLog(agent.Log); err != nil {
		return err
	}
	if err := write(agent.File, content); err != nil {
		return err
	}
	return c.do(ctx, agent.Label, true, "bootstrap", c.where.Domain(), agent.File)
}

// Start has launchd start the agent's ng run now, in place of one that runs.
func (c CLI) Start(ctx context.Context, agent ng.LaunchAgent) error {
	result, err := c.runner.Run(ctx, launchctl, "kickstart", "-k", c.where.Target(agent.Label))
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

// Installed is every build's LaunchAgent this Mac has a file of.
func (c CLI) Installed(ctx context.Context) ([]ng.InstalledLaunchAgent, error) {
	entries, err := os.ReadDir(c.where.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("look for LaunchAgents: %w", err)
	}
	var installed []ng.InstalledLaunchAgent
	for _, entry := range entries {
		label, isAgent := strings.CutSuffix(entry.Name(), suffix)
		if !isAgent || !ng.IsBuildLabel(label) {
			continue
		}
		loaded, err := c.loaded(ctx, label)
		if err != nil {
			return nil, err
		}
		installed = append(installed, ng.InstalledLaunchAgent{Label: label, Program: programIn(filepath.Join(c.where.Dir, entry.Name())), Loaded: loaded})
	}
	return installed, nil
}

// loaded reads only how launchctl print exits, since what it prints is made for people and changes between releases of macOS.
func (c CLI) loaded(ctx context.Context, label string) (bool, error) {
	result, err := c.runner.Run(ctx, launchctl, "print", c.where.Target(label))
	var exit *command.ExitError
	switch {
	case err == nil:
		return true, nil
	// With no launchd, nothing is loaded.
	case errors.As(err, &exit), errors.Is(err, command.ErrNotFound):
		return false, nil
	}
	return false, fmt.Errorf("ask launchd about %s: %w", label, result.Explain(err))
}

// unload has launchd stop the agent named label, and waits until it has, since launchctl returns before that.
func (c CLI) unload(ctx context.Context, label string) error {
	loaded, err := c.loaded(ctx, label)
	if err != nil || !loaded {
		return err
	}
	return c.do(ctx, label, false, "bootout", c.where.Target(label))
}

// do runs launchctl, and is done once the agent named label is loaded or not as wanted, since another ng may have got there first.
// Only an unload is waited for: one that launchctl refused is over at once.
func (c CLI) do(ctx context.Context, label string, wanted bool, args ...string) error {
	result, failed := c.runner.Run(ctx, launchctl, args...)
	limit := time.After(mostUnloading)
	for {
		loaded, err := c.loaded(ctx, label)
		switch {
		case err != nil:
			return err
		case loaded == wanted:
			return nil
		case wanted && failed != nil:
			return fmt.Errorf("launchctl %s: %w", args[0], result.Explain(failed))
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("launchctl %s: %w", args[0], ctx.Err())
		case <-limit:
			if failed != nil {
				return fmt.Errorf("launchctl %s: %w", args[0], result.Explain(failed))
			}
			return fmt.Errorf("launchctl %s: launchd had not done it after %s", args[0], mostUnloading)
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

// programIn is the program a LaunchAgent's file runs, and empty for a file ng cannot read as one.
func programIn(file string) string {
	content, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	var agent struct {
		Arguments []string `xml:"dict>array>string"`
	}
	if err := xml.Unmarshal(content, &agent); err != nil || len(agent.Arguments) == 0 {
		return ""
	}
	return agent.Arguments[0]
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
