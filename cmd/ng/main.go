// Command ng is NorthGain's engineering CLI.
package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"
	"time"

	source "github.com/northgain/cli"
	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/brain"
	"github.com/northgain/cli/internal/checkout"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/clipboard"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/gh"
	"github.com/northgain/cli/internal/git"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/harness/opencode"
	"github.com/northgain/cli/internal/hub"
	"github.com/northgain/cli/internal/install"
	"github.com/northgain/cli/internal/keychain"
	"github.com/northgain/cli/internal/launchd"
	"github.com/northgain/cli/internal/lock"
	"github.com/northgain/cli/internal/macfile"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/release"
	"github.com/northgain/cli/internal/runner"
	"github.com/northgain/cli/internal/screen"
	"github.com/northgain/cli/internal/service"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/store"
	"github.com/northgain/cli/internal/tracker"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// The first signal cancels; handing signals back lets a second one kill a command that will not stop.
	context.AfterFunc(ctx, stop)

	// Only setup, the brain, the repos and the agents need the home directory, so a Mac with none still runs every other command.
	home, configDir, stateDir, locksDir, mirrorsDir := "", "", "", "", ""
	if found, err := os.UserHomeDir(); err == nil {
		home, configDir, stateDir = found, filepath.Join(found, ".config", "ng"), filepath.Join(found, ".local", "state", "ng")
		locksDir, mirrorsDir = filepath.Join(stateDir, "locks"), filepath.Join(found, ".cache", "ng", "repos")
	}
	processes := command.Runner{}
	files := config.New(configDir, ng.HarnessIDs(harnesses()))
	keys := keychain.New(processes)
	engine := docker.New(processes)
	gitCLI := git.New(processes)
	locks := lock.New(locksDir)
	mirrors := setup.Mirrors{Git: gitCLI, Locks: locks, Dir: mirrorsDir}
	ready := setup.Setup{
		Machine: setup.Machine{Config: files, Keychain: keys, Harnesses: harnesses()},
		Mirrors: mirrors,
		Kinds:   files.Kinds(),
		Docker:  engine,
		GitHub:  gh.New(processes),
	}
	// Settings ng cannot read stop only the commands that need them, which report the problem.
	brainSettings, brainSettingsErr := files.Brain(ctx, home)
	brainCommands := cli.Brain{
		Sync:    brain.Sync{Git: gitCLI},
		Repo:    brainSettings.Repo,
		Dir:     brainSettings.Dir,
		Problem: brainSettingsErr,
	}
	term := os.Getenv("TERM")
	color := cli.WantsColor(os.Getenv("NO_COLOR"), term, cli.IsTerminal(os.Stdout))
	var (
		terminal *os.File
		attachTo command.Terminal
	)
	if cli.IsTerminal(os.Stdin) && cli.IsTerminal(os.Stdout) {
		terminal, attachTo = os.Stdin, command.Terminal{In: os.Stdin, Out: os.Stdout}
	}
	releases, running, binary := release.New(), version(), install.New(processes)
	thisHub := ng.HubFor(running, docker.HubImage(source.Files(), running))
	place := ng.LaunchAgentPlace{Dir: filepath.Join(home, "Library", "LaunchAgents"), Logs: filepath.Join(stateDir, "logs"), UID: os.Getuid()}
	launchdCLI := launchd.New(processes, place)
	program, err := binary.Path(ctx)
	if err != nil {
		// Setup reports a LaunchAgent with no program.
		program = ""
	}
	launchAgents := agent.LaunchAgents{Place: place, Own: withSearchPath(place.For(thisHub.Line, program), launchdCLI, home), Launchd: launchdCLI}
	ready.KeepRunning = setup.KeepRunning{LaunchAgent: launchAgents.Own, Hub: thisHub.Container, Launchd: launchdCLI, Locks: locks}
	hubs := agent.Hubs{
		Hub:   thisHub,
		Locks: locks, Images: engine, Containers: engine, Store: engine, Networks: engine, Members: engine, LaunchAgents: launchAgents,
	}
	state := config.NewState(stateDir)
	agents := agent.List{Containers: engine, Approvals: engine, Waking: agent.Waking{Hub: hubs.Hub, Locks: locks, Holds: state, Log: launchAgents.Own.Log}}
	stopAgent := agent.Stop{Locks: locks, Containers: engine, Requests: engine, Hub: hubs.Hub, UserStops: state, Now: time.Now}
	start := newStart(engine, files, keys, startDirs{Config: configDir, Locks: locks, Mirrors: mirrorsDir, State: state}, hubs)
	reading := agent.Reading{Kinds: files, Containers: engine, Readers: engine, Cleanup: engine, Inspector: engine, Requests: engine, Hub: hubs.Hub, Harnesses: harnesses(), Now: time.Now}
	removeAgent := agent.Remove{Locks: locks, Reading: reading, Hubs: hubs, Requests: engine, UserStops: state}
	logs, diff := agent.Logs{Reading: reading, Screens: engine}, agent.Diff{Reading: reading}
	workers := agent.Workers{List: agents, Heads: engine, Secrets: engine, Settings: files, Starts: locks, Requests: engine, Hub: hubs.Hub, Harnesses: harnesses()}
	children := agent.Children{Containers: engine, Settings: files, Tickets: start.Tickets, Requests: engine, Hub: hubs.Hub}
	decide := agent.Decide{Hub: hubs.Hub, Containers: engine, Approvals: engine, Runner: locks, Now: time.Now}
	hand := agent.Hand{Locks: locks, Kinds: files, Containers: engine, Hubs: hubs, Teams: engine}
	// A folder that is gone stops only ng check; ng service looks in "." in its place.
	workDir, workDirErr := os.Getwd()
	if workDirErr != nil {
		workDirErr = fmt.Errorf("find the folder ng runs in: %w", workDirErr)
	}
	services := newServices(serviceParts{Engine: engine, Files: files, Locks: locks, Git: gitCLI, Dir: cmp.Or(workDir, ".")})
	attach := func(terminal docker.Terminal) agent.Attach {
		return agent.Attach{Kinds: files, Containers: engine, Status: engine, Terminal: terminal}
	}
	app := cli.App{
		Stdout: os.Stdout, Stderr: os.Stderr, Version: running, Color: color, Terminal: terminal,
		Setup: ready, Repos: setup.Repos{Config: files, Mirrors: mirrors}, Seeds: files.Trackers(), Brain: brainCommands, Start: start,
		Attach:   attach(docker.NewTerminal(processes, attachTo, cli.ShowsFullColor(os.Getenv("COLORTERM")))),
		Logs:     logs,
		Diff:     diff,
		List:     agents,
		Stop:     stopAgent,
		Remove:   removeAgent,
		Hand:     hand,
		Decide:   decide,
		Services: services,
		Update:   setup.Update{Releases: releases, Binary: binary},
		Hub: cli.Hub{
			Status: agent.HubStatus{Hub: hubs.Hub, Containers: engine, LaunchAgents: launchAgents},
			Stop:   agent.HubStop{Hubs: hubs},
			Logs:   agent.HubLogs{Hub: hubs.Hub, Logs: engine},
			Serve: func(ctx context.Context, in cli.HubServeInput, serving func(string)) error {
				return serveHub(ctx, in, running, serving)
			},
			Ping: hub.Ping,
			Open: openHubStore,
		},
		Runner: func(ctx context.Context, says func()) error {
			program, err := binary.Running(ctx)
			if err != nil {
				return err //nolint:wrapcheck // the adapter says what it looked at
			}
			return runner.Runner{
				Hub:   hubs.Hub,
				Watch: agent.Watch{List: agent.List{Containers: engine, Waking: agent.Waking{Hub: hubs.Hub}}, Changes: engine},
				Wake:  agent.Wake{Terminals: engine, Harnesses: harnesses(), Messages: engine, Secrets: engine, Hub: hubs.Hub}, Work: engine,
				Start: start, Stop: stopAgent, Remove: removeAgent, Workers: workers, Logs: logs, Diff: diff, Children: children, Requests: engine,
				Reports: engine, Locks: locks, Holds: state, Sightings: state, Program: program, Settings: files, Log: slog.New(slog.NewTextHandler(os.Stderr, nil)), Now: time.Now,
			}.Run(ctx, says)
		},
		Checkouts: cli.Checkouts{Check: checkout.Check{Tree: macfile.Files{}, Settings: files, Trackers: files, Git: gitCLI}, Dir: workDir, Problem: workDirErr},
	}
	if terminal != nil && !cli.IsDumbTerminal(term) {
		pasteboard := clipboard.New(processes)
		app.Live = screen.Screen{
			Watch: agent.Watch{List: agents, Changes: engine, Settings: files, Teams: engine}, LastLines: agent.LastLines{Screens: engine},
			Attach: func(terminal *os.File) agent.Attach {
				return attach(docker.NewScreenTerminal(processes, terminal))
			},
			Paste:       agent.Paste{Files: macfile.Files{}, Drops: engine, Now: time.Now},
			Screenshot:  agent.Screenshot{Clipboard: pasteboard, Drops: engine, Now: time.Now},
			Copy:        agent.Copy{Files: macfile.Files{}, Clipboard: pasteboard},
			Choices:     agent.Choices{Settings: files, Kinds: files, Harnesses: harnesses()},
			PickKind:    agent.PickKind{Settings: files, Tickets: start.Tickets},
			Start:       start,
			Stop:        stopAgent,
			Remove:      removeAgent,
			Hand:        hand,
			Decide:      decide,
			CheckUpdate: setup.CheckUpdate{Releases: releases}, Version: running,
			ReadLayout: setup.ReadLayout{Layouts: state}, SaveLayout: setup.SaveLayout{Layouts: state},
			In: os.Stdin, Out: os.Stdout, Now: time.Now,
		}.Run
	}
	code := app.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

// withSearchPath is the LaunchAgent own, whose ng run finds the docker that the installed one finds, or else this terminal's.
// A terminal whose PATH lacks docker, or has another first, so never changes one that works.
func withSearchPath(own ng.LaunchAgent, installed launchd.CLI, home string) ng.LaunchAgent {
	engine, err := command.Find("docker", installed.SearchPath(own)...)
	if err != nil {
		engine = ""
	}
	own.SearchPath = ng.LaunchAgentSearchPath(home, engine)
	return own
}

// withStore opens the hub's store in the file at path while use runs, and closes it once use returns.
func withStore(ctx context.Context, path string, use func(*store.Store) error) (err error) {
	opened, err := store.Open(ctx, path)
	if err != nil {
		return err //nolint:wrapcheck // the store names its file and what went wrong
	}
	defer func() { err = errors.Join(err, opened.Close()) }()
	return use(opened)
}

// openHubStore opens the hub's store for the commands ng runs in the hub's container.
func openHubStore(ctx context.Context, path string, use func(cli.HubStore) error) error {
	return withStore(ctx, path, func(agents *store.Store) error { return use(agents) })
}

func serveHub(ctx context.Context, in cli.HubServeInput, version string, serving func(string)) error {
	return withStore(ctx, in.Store, func(agents *store.Store) error {
		log := slog.New(slog.NewTextHandler(os.Stderr, nil))
		return hub.New(agents, version, log).Serve(ctx, in.Listen, serving)
	})
}

func harnesses() []ng.Harness {
	return []ng.Harness{claudecode.Harness{}, opencode.Harness{}}
}

// startDirs are where a start works: ng's config folder, the locks, the repos' mirrors folder and ng's state.
type startDirs struct {
	Config, Mirrors string
	Locks           lock.Dir
	State           config.State
}

func newStart(engine docker.CLI, files config.Files, keys agent.Keychain, dirs startDirs, hubs agent.Hubs) agent.Start {
	runner := command.Runner{}
	return agent.Start{
		Settings: files, Kinds: files, Keychain: keys, Locks: dirs.Locks,
		Base: docker.BaseImage(installs()), Images: engine, Docker: engine, Containers: engine, Sandbox: engine, Status: engine,
		Harnesses: harnesses(),
		Tickets: agent.Tickets{
			Mirrors: agent.Mirrors{Git: git.New(runner), Locks: dirs.Locks, Dir: dirs.Mirrors}, Files: files, Trackers: tracker.New(runner, dirs.Config), Seeds: files.Trackers(), Tokens: gh.New(runner),
		},
		Apps: files, Hubs: hubs, HubTokens: hubTokens{}, Requests: engine, Secrets: engine,
		Reservations: dirs.Locks, UserStops: dirs.State,
	}
}

// hubTokens makes each new agent's token for the hub: random, and long enough that its hash alone is safe to keep.
type hubTokens struct{}

func (hubTokens) NewHubToken() ng.Secret {
	return ng.NewSecret(rand.Text())
}

// installs is each harness's Dockerfile lines, in order, for ng-base.
func installs() []string {
	var lines []string
	for _, h := range harnesses() {
		lines = append(lines, h.Install())
	}
	return lines
}

// stamped is the version of the ng that made the hub's image, which its build passes to the linker, as go build in a container knows none.
var stamped string //nolint:gochecknoglobals // only the linker sets it, and -X needs a package variable

func version() string {
	if stamped != "" {
		return stamped
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return info.Main.Version
}

// serviceParts is what the service commands are built from.
type serviceParts struct {
	Engine docker.CLI
	Files  config.Files
	Locks  lock.Dir
	Git    git.CLI
	// Dir is the folder whose repo the commands act on, and look for services' folders in and below.
	Dir string
}

func newServices(p serviceParts) cli.ServiceCommands {
	services := service.Services{Locks: p.Locks, Docker: p.Engine, Containers: p.Engine, Inside: p.Engine, Users: p.Engine}
	checkout := service.Checkout{Tree: macfile.Files{}, Settings: p.Files, Git: p.Git}
	return cli.ServiceCommands{
		Dir:     p.Dir,
		Start:   service.Start{Checkout: checkout, Services: services},
		Stop:    service.Stop{Checkout: checkout, Services: services},
		Restart: service.Restart{Checkout: checkout, Services: services},
	}
}
