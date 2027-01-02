// Package agent starts, stops and removes agents.
package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/northgain/cli/internal/ng"
)

const (
	// defaultPoll is how often a start looks at the harness's status while it waits for it.
	defaultPoll = 250 * time.Millisecond
	// screenLines is how much of the harness's screen a start that timed out shows, and an agent's log ends with.
	screenLines = 40
	// cleanupTimeout bounds removing the container after Ctrl-C, which no longer has the run's context to end it.
	cleanupTimeout = 30 * time.Second
	// defaultBootLimit is far more than boot's checks take, each of which gives up after five seconds.
	defaultBootLimit = time.Minute
	// defaultMarkLimit bounds recording that the tracker was told, which no longer has the run's context to end it.
	defaultMarkLimit = 10 * time.Second
	// defaultCloneLimit is far more than copying a mirror and fetching what it lacks takes, so only a stalled fetch reaches it.
	defaultCloneLimit = 10 * time.Minute
)

// Settings is ng's settings file.
type Settings interface {
	Agents(ctx context.Context) (ng.AgentSettings, error)
}

// Kinds is the kinds of agent on this Mac and built into ng.
type Kinds interface {
	KindNames(ctx context.Context) ([]string, error)
	// KindFile reports false when this Mac has no such file of the kind, and its Path is where it looked.
	KindFile(ctx context.Context, kind, name string) (file ng.KindFile, found bool, err error)
	// KindFolder reads every file in the kind's folder on this Mac, each by its path there.
	KindFolder(ctx context.Context, kind string) (map[string]ng.ImageFile, error)
	// BuiltInKindFile reports false when ng builds no such file of the kind in.
	BuiltInKindFile(kind, name string) (file ng.KindFile, found bool, err error)
	// CheckKindSettings says what is wrong with an agent.toml ng cannot use.
	CheckKindSettings(file ng.KindFile) error
}

// Keychain holds each login under the account ng.LoginAccount names.
type Keychain interface {
	Get(ctx context.Context, account string) (secret ng.Secret, stored bool, err error)
}

// Locks holds one lock for each agent.
type Locks interface {
	// Take reports false when another ng holds the agent's lock. Closing what it returns releases it.
	Take(ctx context.Context, target string) (release io.Closer, taken bool, err error)
}

// Reservations holds each start of a worker for an orchestrator, across every ng on this Mac.
type Reservations interface {
	// ReserveWorker hands count every worker whose start is so held, while no other ng counts. Closing what it returns ends the start.
	ReserveWorker(ctx context.Context, target string, count func(starting []string) error) (io.Closer, error)
}

// Images is the images agents run on: ng-base, and each kind's own built on it.
type Images interface {
	ImageExists(ctx context.Context, image ng.Image) (bool, error)
	BuildImage(ctx context.Context, image ng.Image, output func(string)) error
	RemoveOlderImages(ctx context.Context, image ng.Image) error
}

// Docker is what a start asks of Docker itself.
type Docker interface {
	ServerArch(ctx context.Context) (string, error)
}

// HubTokens makes each new agent's own token for the hub.
type HubTokens interface {
	NewHubToken() ng.Secret
}

// Containers is the agents' containers.
type Containers interface {
	// FindAgent's container is ng.ContainerMissing when the agent has none.
	FindAgent(ctx context.Context, target string) (ng.AgentContainer, error)
	CreateContainer(ctx context.Context, spec ng.ContainerSpec) error
	// Boot reports false, with boot's last line, when the container stopped before the sandbox was sealed.
	Boot(ctx context.Context, container string, output func(string)) (sealed bool, last string, err error)
	StopContainer(ctx context.Context, container string) error
	RemoveContainer(ctx context.Context, container string) error
}

// Sandbox is what a start changes inside an agent's container, as the agent.
type Sandbox interface {
	// SetGitIdentity sets the name and email the agent commits with in its global git config.
	SetGitIdentity(ctx context.Context, container string, identity ng.GitIdentity) error
	// CloneRepo makes the clone, on its default branch, from the mirror the container was made with, and does nothing when it is already made.
	CloneRepo(ctx context.Context, container string, clone ng.Clone, output func(string)) error
	WriteHome(ctx context.Context, container, dir string, files []ng.AgentFile) error
	StartHarness(ctx context.Context, container string, run ng.HarnessRun) error
	// ClearStatus forgets that the harness is ready, and records that it came up before when cameUp.
	ClearStatus(ctx context.Context, container string, cameUp bool) error
	MarkTicketStarted(ctx context.Context, container string) error
}

// Status is what a start reads of the harness in an agent's container.
type Status interface {
	HarnessRuns(ctx context.Context, container string) (bool, error)
	AgentStatus(ctx context.Context, container string) (ng.AgentStatus, error)
	Screens
	CheckLogin(ctx context.Context, container string, provider ng.Provider) (ng.LoginReply, error)
}

// Progress is told each step of a start as it runs.
type Progress interface {
	// Picked is told the kind picked from the ticket's children, and why, before the start plans its steps.
	Picked(pick ng.KindPick)
	// Planned is told the plan before its first step.
	Planned(plan ng.StartPlan)
	Began(action ng.StartAction)
	// Output is a line a step's process wrote.
	Output(line string)
	Ended(action ng.StartAction)
}

// Start starts an agent: it builds what is missing, boots the sandbox and starts the harness, then waits for it to be ready.
type Start struct {
	Settings Settings
	Kinds    Kinds
	Keychain Keychain
	Locks    Locks
	// Base is the ng-base this ng builds.
	Base       ng.Image
	Images     Images
	Docker     Docker
	Containers Containers
	Sandbox    Sandbox
	Status     Status
	Harnesses  []ng.Harness
	Tickets    Tickets
	// Apps reads the app.toml of each app in the repos a new agent clones.
	Apps AppFiles
	// Hubs is this ng's hub, which a start brings up before the agent that will reach it.
	Hubs      Hubs
	HubTokens HubTokens
	// Requests is asked only for an orchestrator's request.
	Requests Requests
	// Reservations keep orchestrators' starts to the limit on workers that run at once.
	Reservations Reservations
	UserStops    UserStops
	// Secrets are what ng gave the agent, taken out of what a start that failed shows of it.
	Secrets GivenSecrets
	// Poll is how often the start looks for the harness's status while it waits. Zero means every quarter second.
	Poll time.Duration
	// BootLimit is how long the sandbox may take to be sealed. Zero means a minute.
	BootLimit time.Duration
	// MarkLimit is how long recording that the tracker was told may take. Zero means ten seconds.
	MarkLimit time.Duration
	// CloneLimit is how long an agent may take to clone each repo. Zero means ten minutes.
	CloneLimit time.Duration
}

// StartInput is the agent asked for, and who is told how its start goes.
type StartInput struct {
	Request ng.StartRequest
	// Progress may be nil.
	Progress Progress
}

// StartResult is the agent a start ended with, and is filled in as far as the run got when Run returns an error.
type StartResult struct {
	Agent ng.Agent
	// Actions is what the plan held, and is empty when the start had nothing to do.
	Actions []ng.StartAction
	// Created means this run made the agent's container.
	Created bool
	// Picked is the kind picked from the ticket's children, and why, and is nil when the kind was named or the agent exists.
	Picked *ng.KindPick
	// Prompt is the prompt for a harness started afresh, and is the zero KindFile when the start reached none.
	Prompt ng.KindFile
	// Running means the harness came up and is kept, even when a diagnostic after it failed the start.
	Running bool
	// Diagnostics is why the start stopped, and any warning on the way. The start failed when one is an error.
	Diagnostics []ng.Diagnostic
}

// Failed reports whether a diagnostic stopped the start.
func (r StartResult) Failed() bool {
	return ng.Stopped(r.Diagnostics)
}

// Run plans the start from what Docker holds, under the agent's lock, then applies the plan.
// Ctrl-C removes a container this run planned to create, so a cancelled start leaves no login in a container.
func (s Start) Run(ctx context.Context, in StartInput) (result StartResult, err error) {
	asked := in.Request
	if refused := asked.Check(); refused != nil {
		return StartResult{Diagnostics: []ng.Diagnostic{*refused}}, nil
	}
	settings, wanted, err := readSettings(ctx, s.Settings, s.Harnesses)
	if err != nil {
		return StartResult{}, err
	}
	release, refused, err := lockAgent(ctx, s.Locks, asked.Target)
	if err != nil || refused != nil {
		return StartResult{Diagnostics: listed(refused)}, err
	}
	defer unlock(release, &err)

	found, err := s.snapshot(ctx, asked)
	defer func() {
		if found.Container != ng.ContainerMissing || result.Created {
			err = s.withoutSecrets(ctx, asked.Target, result.Diagnostics, err)
		}
	}()
	if err != nil {
		return StartResult{}, err
	}
	if asked.For != nil {
		if found.Standing, err = begin(ctx, s.Requests, s.Hubs.Hub, *asked.For, ng.WorkerRun{Started: found.LastRun, Running: found.Container.Up()}); err != nil {
			return StartResult{}, err
		}
		reserved, reserveErr := s.reserve(ctx, asked.Target, func(workers ng.RunningWorkers) bool {
			found.Workers = workers
			return ng.PlanStart(asked, wanted, found).Refused == nil
		})
		if reserveErr != nil {
			return StartResult{}, reserveErr
		}
		defer unlock(reserved, &err)
	}
	var problems []ng.Diagnostic
	hub, down, hubLeft, err := s.Hubs.down(ctx)
	found.HubDown, found.Network = down, hub.Network
	if err != nil {
		if ctx.Err() != nil {
			return StartResult{}, fmt.Errorf("look at the hub: %w", ctx.Err())
		}
		problems = append(problems, hubFailed(err))
	}
	problems = append(problems, listed(hubLeft)...)
	// A plan asks for what is costly or needed only by some agents, the ticket, the mirrors, this Mac's git identity and what the hub knows, and is made again once it is read.
	// Each is asked for once, so the loop ends.
	plan := ng.PlanStart(asked, wanted, found)
	for plan.Reads() {
		if (plan.ReadGitIdentity && found.GitIdentity != nil) || (plan.ReadTicket != ng.ReadNoTicket && found.Lookup != nil) ||
			(len(plan.ReadMirrors) > 0 && found.MirrorsRead) || (plan.ReadChildren != nil && found.ChildrenRead) ||
			(plan.ReadHubMembers && found.HubRead) {
			return StartResult{Diagnostics: problems}, errors.New("plan: the start asked again for what it had read")
		}
		if plan.ReadHubMembers {
			var unread *ng.Diagnostic
			if found.HubMembers, unread, err = s.readMembers(ctx, hub.Container); err != nil {
				return StartResult{Diagnostics: problems}, err
			}
			problems = append(problems, listed(unread)...)
			found.HubRead = true
			plan = ng.PlanStart(asked, wanted, found)
			continue
		}
		if len(plan.ReadMirrors) > 0 {
			more, err := s.Tickets.freshenAll(ctx, plan.ReadMirrors)
			if problems = append(problems, more...); err != nil || ng.Stopped(problems) {
				return StartResult{Diagnostics: problems}, err
			}
			found.MirrorsRead = true
			plan = ng.PlanStart(asked, wanted, found)
			continue
		}
		if plan.ReadGitIdentity {
			identity, err := s.Tickets.Git.Identity(ctx)
			if err != nil {
				return StartResult{Diagnostics: problems}, fmt.Errorf("read the git identity: %w", err)
			}
			found.GitIdentity = &identity
			plan = ng.PlanStart(asked, wanted, found)
			continue
		}
		if plan.ReadChildren != nil {
			var seed *ng.TrackerSeed
			if found.Lookup != nil {
				seed = found.Lookup.Seed
			}
			children, refused, err := s.Tickets.children(ctx, *plan.ReadChildren, seed)
			if problems = append(problems, listed(refused)...); err != nil || refused != nil {
				return StartResult{Diagnostics: problems}, err
			}
			found.Children, found.ChildrenRead = children, true
			plan = ng.PlanStart(asked, wanted, found)
			continue
		}
		lookup, more, err := s.Tickets.find(ctx, asked.Target, settings.File.Repos, plan.ReadTicket)
		if plan.ReadTicket == ng.ReadTicketTracker {
			lookup, more, err = unread(ctx, lookup, more, err)
		}
		if problems = append(problems, more...); err != nil || ng.Stopped(problems) {
			return StartResult{Diagnostics: problems}, err
		}
		found.Lookup = &lookup
		plan = ng.PlanStart(asked, wanted, found)
	}
	if plan.Refused != nil {
		result = StartResult{Diagnostics: append(problems, *plan.Refused)}
		if plan.Abandoned {
			s.removeMade(ctx, plan.Agent, &result)
		}
		return result, nil
	}
	progress := in.Progress
	if progress == nil {
		progress = silent{}
	}
	// The pick is told before the start changes anything; a plan refused after picking says only why it was refused.
	if plan.Picked != nil {
		progress.Picked(*plan.Picked)
	}
	result = StartResult{Agent: plan.Agent, Actions: plan.Actions, Picked: plan.Picked, Diagnostics: append(problems, plan.Warnings...)}
	if len(plan.Actions) == 0 {
		return result, nil
	}
	// An agent keeps the services it was made with, so only a new one reads what its repos' apps use.
	if slices.Contains(plan.Actions, ng.CreateContainer) {
		if refused, err := s.checkApps(ctx, plan.Agent.Repos); err != nil || len(refused) > 0 {
			return StartResult{Diagnostics: append(problems, refused...)}, err
		}
	}
	// A harness started afresh is handed its kind's prompt; one resumed already has it, so its kind may be gone.
	var prompt string
	image := s.Base
	if slices.Contains(plan.Actions, ng.StartHarness) {
		files, refused, err := s.findKindFiles(ctx, plan)
		if err != nil || refused != nil {
			return StartResult{Diagnostics: append(problems, listed(refused)...)}, err
		}
		if result.Prompt, refused, err = s.checkedPrompt(ctx, plan.Agent, files); err != nil || refused != nil {
			return StartResult{Diagnostics: append(problems, listed(refused)...)}, err
		}
		if prompt, refused = plan.Agent.Prompt(result.Prompt, plan.Details); refused != nil {
			return StartResult{Diagnostics: append(problems, *refused)}, nil
		}
		if asked.Instruction != "" {
			prompt = ng.WithInstruction(prompt, asked.Instruction)
		}
		// Only the plan says which repo may hold the kind's Dockerfile, so its image is looked for now, then the start is planned again.
		if dockerfile, has := files.Nearest(ng.Dockerfile); has {
			if image, refused, err = s.kindImage(ctx, plan.Agent, dockerfile); err != nil || refused != nil {
				return StartResult{Diagnostics: append(problems, listed(refused)...)}, err
			}
			found.KindImage = true
			if found.KindImageBuilt, err = s.Images.ImageExists(ctx, image); err != nil {
				return StartResult{Diagnostics: problems}, fmt.Errorf("look for the image of %s: %w", plan.Agent.Kind, err)
			}
			plan = ng.PlanStart(asked, wanted, found)
			result.Actions = plan.Actions
		}
	}
	run := starting{
		Start:    s,
		plan:     plan,
		image:    image,
		ready:    settings.Ready,
		progress: progress,
		request:  asked.For, instructed: asked.Instruction != "",
	}
	// A ready agent on a harness ng no longer has is only given its git identity, so it has no harness to launch.
	if harness, has := ng.FindHarness(s.Harnesses, plan.Agent.Harness); has {
		run.harness, run.env = harness, settings.Harness[harness.ID()].Env
	}
	if slices.Contains(plan.Actions, ng.CreateContainer) {
		spec, problems, specErr := s.containerSpec(ctx, run.harness, plan.Agent, image, settings)
		result.Diagnostics = append(result.Diagnostics, problems...)
		if specErr != nil || ng.Stopped(problems) {
			return result, specErr
		}
		run.spec, result.Agent = spec, spec.Agent
	}
	// A missing login or token refuses the start by now, so the user is never asked about one that cannot go on.
	if asked.For != nil && plan.NeedsYes() {
		if refused, err := approve(ctx, s.Requests, s.Hubs.Hub, approval{*asked.For, *found.Standing, plan.Shown(*asked.For, found)}); err != nil || refused != nil {
			return StartResult{Diagnostics: append(problems, listed(refused)...)}, err
		}
	}
	// A new agent has its hub token only once its spec is made, so the harness is launched after it.
	if run.harness != nil {
		launch := ng.LaunchInput{
			Model: plan.Agent.Model, Prompt: prompt, Dir: plan.Agent.Dir(), Args: settings.Harness[run.harness.ID()].Args,
			HasHubToken: result.Agent.HasHubToken(),
		}
		if asked.HasWork(plan.Agent) {
			launch.Opening = ng.Opening()
		}
		run.launch = run.harness.Launch(launch)
	}
	run.progress.Planned(plan)
	cameUp, err := run.apply(ctx, &result)
	result.Running = cameUp || !slices.Contains(plan.Actions, ng.WaitForReady)
	// An agent that came up is the user's, whenever Ctrl-C arrives.
	if ctx.Err() == nil || cameUp || (err == nil && !result.Failed()) {
		return result, err
	}
	// A step may end quietly as its process is killed, so the cancel itself is what the run reports.
	if err == nil {
		err = fmt.Errorf("apply: %w", ctx.Err())
	}
	if slices.Contains(plan.Actions, ng.CreateContainer) {
		s.removeMade(ctx, plan.Agent, &result)
	}
	return result, err
}

func (s Start) checkedPrompt(ctx context.Context, agent ng.Agent, found ng.KindFilesFound) (ng.KindFile, *ng.Diagnostic, error) {
	known, err := s.Kinds.KindNames(ctx)
	if err != nil {
		return ng.KindFile{}, nil, fmt.Errorf("list kinds: %w", err)
	}
	if err := agent.CheckKind(known, found); err != nil {
		return ng.KindFile{}, nil, err //nolint:wrapcheck // it already says what was wrong with the name
	}
	// A kind needs no agent.toml.
	if settings, ok := found.Nearest(ng.KindSettingsName); ok {
		if err := s.Kinds.CheckKindSettings(settings); err != nil {
			return ng.KindFile{}, settings.Unusable(err), nil
		}
	}
	if prompt, ok := found.Nearest(ng.PromptName); ok {
		return prompt, nil, nil
	}
	return ng.KindFile{}, &ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotFound,
		Summary:  "ng has no prompt for the kind " + agent.Kind,
		Detail:   "neither the agent's main repo, this Mac nor ng has a " + ng.PromptName + " for " + agent.Kind,
		Fix:      "write " + found.MacDir + ng.PromptName,
	}, nil
}

// findKindFiles finds every copy of each file of the agent's kind. Only a new agent's image is built, so only its start looks for a Dockerfile.
func (s Start) findKindFiles(ctx context.Context, plan ng.StartPlan) (ng.KindFilesFound, *ng.Diagnostic, error) {
	names := ng.KindFileNames()
	if !slices.Contains(plan.Actions, ng.CreateContainer) {
		names = slices.DeleteFunc(names, func(name string) bool { return name == ng.Dockerfile })
	}
	kind := plan.Agent.Kind
	main, _ := plan.Agent.MainRepo()
	found := ng.KindFilesFound{Repo: main, Dirs: plan.KindDirs, Mac: map[string]ng.KindFile{}, BuiltIn: map[string]ng.KindFile{}}
	var refused *ng.Diagnostic
	var err error
	if found.Read, refused, err = s.Tickets.readKindFiles(ctx, plan, names); err != nil || refused != nil {
		return ng.KindFilesFound{}, refused, err
	}
	for _, name := range names {
		mac, onMac, err := s.Kinds.KindFile(ctx, kind, name)
		if err != nil {
			return ng.KindFilesFound{}, nil, err //nolint:wrapcheck // Kinds says which kind it was reading
		}
		found.MacDir = strings.TrimSuffix(mac.Path, name)
		if onMac {
			found.Mac[name] = mac
		}
		builtIn, built, err := s.Kinds.BuiltInKindFile(kind, name)
		if err != nil {
			return ng.KindFilesFound{}, nil, err //nolint:wrapcheck // Kinds says which kind it was reading
		}
		if built {
			found.BuiltIn[name] = builtIn
		}
	}
	return found, nil, nil
}

// withoutSecrets takes the secrets of the agent, which can make a program in its container answer with one, out of err and every detail of problems.
// What they are is unknown once the container is gone, so then what was said is left out whole.
func (s Start) withoutSecrets(ctx context.Context, target string, problems []ng.Diagnostic, err error) error {
	if err == nil && !slices.ContainsFunc(problems, func(d ng.Diagnostic) bool { return d.Detail != "" }) {
		return nil
	}
	reading, cancel := context.WithTimeout(context.WithoutCancel(ctx), mostReading)
	defer cancel()
	secrets, secretsErr := s.Secrets.GivenSecrets(reading, ng.Agent{Target: target}.Container(), ng.SecretEnv(s.Harnesses...))
	unknown := ""
	if secretsErr != nil {
		unknown = "what was said is left out, since ng could not read the agent's secrets to take out of it: " + ng.Printable(secretsErr.Error())
	}
	for i, problem := range problems {
		switch {
		case problem.Detail == "":
		case unknown != "":
			problems[i].Detail = unknown
		default:
			problems[i].Detail = ng.Redact(problem.Detail, secrets)
		}
	}
	switch {
	case err == nil || unknown == "":
		return redacted(err, secrets)
	case ctx.Err() != nil:
		return redactedError{err: err, text: "apply: " + ctx.Err().Error()}
	}
	return redactedError{err: err, text: "start " + target + ": " + unknown}
}

var errNotStarting = errors.New("the start is refused")

// reserve counts the workers, and holds this start among them until it ends, when Docker lists the worker if it runs.
// One that starts says no to holds no place, so it never keeps another start from its own.
func (s Start) reserve(ctx context.Context, target string, starts func(ng.RunningWorkers) bool) (io.Closer, error) {
	reserved, err := s.Reservations.ReserveWorker(ctx, target, func(starting []string) error {
		containers, err := s.Hubs.Members.ListAgents(ctx)
		if err != nil {
			return err //nolint:wrapcheck // the adapter says what it was doing
		}
		if !starts(ng.CountWorkers(target, containers, starting)) {
			return errNotStarting
		}
		return nil
	})
	if errors.Is(err, errNotStarting) {
		return io.NopCloser(nil), nil
	}
	if err != nil {
		return nil, fmt.Errorf("count the workers that run: %w", err)
	}
	return reserved, nil
}

func (s Start) snapshot(ctx context.Context, asked ng.StartRequest) (ng.StartSnapshot, error) {
	var found ng.StartSnapshot
	var err error
	target := asked.Target
	if found.BaseImage, err = s.Images.ImageExists(ctx, s.Base); err != nil {
		return ng.StartSnapshot{}, fmt.Errorf("snapshot: %w", err)
	}
	if !found.BaseImage {
		if found.ServerArch, err = s.Docker.ServerArch(ctx); err != nil {
			return ng.StartSnapshot{}, fmt.Errorf("snapshot: %w", err)
		}
	}
	found.Hub = s.Hubs.Hub.Container
	if found.UserStop, err = userStopOf(ctx, s.UserStops, target); err != nil {
		return ng.StartSnapshot{}, err
	}
	existing, labelled, held, err := findAgent(ctx, s.Containers, target)
	if err != nil {
		return ng.StartSnapshot{}, fmt.Errorf("snapshot: %w", err)
	}
	state := held.State
	found.Container, found.LastRun = state, held.Started
	if state == ng.ContainerMissing {
		return found, nil
	}
	// Labels that are not an agent's leave Existing empty, and the plan refuses it.
	if labelled {
		found.Existing = existing
	}
	container := ng.Agent{Target: target}.Container()
	status, err := s.Status.AgentStatus(ctx, container)
	if err != nil {
		return found, fmt.Errorf("snapshot: %w", err)
	}
	found.TicketStarted = status.TicketStarted
	runs := false
	if state == ng.ContainerRunning {
		if runs, err = s.Status.HarnessRuns(ctx, container); err != nil {
			return found, fmt.Errorf("snapshot: %w", err)
		}
	}
	found.Harness = ng.HarnessStateOf(status, runs, found.LastRun)
	return found, nil
}

func (s Start) kindImage(ctx context.Context, agent ng.Agent, dockerfile ng.KindFile) (ng.Image, *ng.Diagnostic, error) {
	var files map[string]ng.ImageFile
	var err error
	if dockerfile.InRepo() {
		files, err = s.Tickets.readKindFolder(ctx, dockerfile)
	} else {
		files, err = s.Kinds.KindFolder(ctx, agent.Kind)
	}
	refused, err := failedWith(ctx, err, ng.Diagnostic{
		Severity: ng.SeverityError,
		Summary:  "ng could not read the folder of " + dockerfile.Where() + ", which its image is built from",
	})
	if err != nil || refused != nil {
		return ng.Image{}, refused, err
	}
	image, refused := ng.KindImage(agent.Kind, dockerfile, files, s.Base)
	return image, refused, nil
}

// readSettings reads what starting an agent needs of the settings file, which must exist.
func readSettings(ctx context.Context, from Settings, harnesses []ng.Harness) (ng.AgentSettings, ng.StartSettings, error) {
	settings, err := from.Agents(ctx)
	if err != nil {
		return ng.AgentSettings{}, ng.StartSettings{}, fmt.Errorf("read config: %w", err)
	}
	if err := settings.File.Require(); err != nil {
		return ng.AgentSettings{}, ng.StartSettings{}, err //nolint:wrapcheck // it already says what to run
	}
	return settings, startSettings(settings, harnesses), nil
}

func startSettings(settings ng.AgentSettings, harnesses []ng.Harness) ng.StartSettings {
	return ng.StartSettings{
		DefaultHarness: settings.File.DefaultHarness,
		Supported:      ng.HarnessIDs(harnesses),
		Added:          settings.File.Harnesses,
		Harness:        settings.Harness,
		Secrets:        secretVariables(harnesses),
		Repos:          settings.File.Repos,
		DefaultRepos:   settings.File.DefaultRepos,
		Git:            settings.Git,
		MaxWorkers:     settings.MaxWorkers,
	}
}

// containerSpec is the container a new agent is made in, with every credential it gets, read before anything is made.
func (s Start) containerSpec(ctx context.Context, harness ng.Harness, agent ng.Agent, image ng.Image, settings ng.AgentSettings) (ng.ContainerSpec, []ng.Diagnostic, error) {
	logins, problems, err := s.logins(ctx, harness, agent)
	if err != nil || ng.Stopped(problems) {
		return ng.ContainerSpec{}, problems, err
	}
	token := s.HubTokens.NewHubToken()
	agent.HubToken = ng.HashToken(token)
	agent.StashKey = harness.StashKey()
	spec := ng.ContainerSpec{Agent: agent, Image: image.Tag(), Memory: settings.Memory, PIDs: settings.PIDs, Logins: logins, HubToken: token}
	if !agent.HasRepo() {
		return spec, problems, nil
	}
	// The plan refuses repos on more than one server, so one token does for them all.
	token, refused, err := s.Tickets.token(ctx, agent.Repos[0])
	if err != nil || refused != nil {
		return ng.ContainerSpec{}, append(problems, listed(refused)...), err
	}
	spec.MirrorsDir, spec.GitToken = s.Tickets.Dir, token
	return spec, problems, nil
}

// logins is every well-formed stored login of the harness, each under its provider's variable, and what an agent could not use of the rest.
func (s Start) logins(ctx context.Context, harness ng.Harness, agent ng.Agent) (map[string]ng.Secret, []ng.Diagnostic, error) {
	logins := map[string]ng.Secret{}
	found := ng.HarnessFound{ID: harness.ID(), Name: harness.Name()}
	for _, provider := range harness.Providers() {
		secret, stored, err := s.Keychain.Get(ctx, ng.LoginAccount(harness.ID(), provider.ID))
		if err != nil {
			return nil, nil, fmt.Errorf("read the login to %s: %w", provider.ID, err)
		}
		login := ng.JudgeLogin(provider, secret, stored)
		if login.Credential == ng.CredentialStored {
			logins[provider.Env] = secret
		}
		found.Logins = append(found.Logins, login)
	}
	return logins, agent.LoginProblems(found), nil
}

// removeMade removes the container of a start that will not go on, if it got as far as making one, and never one that lacks the agent's labels.
// One it cannot remove still holds a login, so whoever asked is told.
func (s Start) removeMade(ctx context.Context, agent ng.Agent, result *StartResult) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	container, err := s.Containers.FindAgent(cleanup, agent.Target)
	if err == nil && container.State != ng.ContainerMissing {
		err = s.Containers.RemoveContainer(cleanup, agent.Container())
	}
	if err != nil {
		result.Diagnostics = append(result.Diagnostics, ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonCheckFailed,
			Summary:  "The container of " + agent.Named() + " may still be there, holding a login",
			Detail:   err.Error(),
			Fix:      agent.RemoveCommand(),
		})
	}
}

// starting is one start's apply: its plan, and what the plan's steps need.
type starting struct {
	Start
	plan    ng.StartPlan
	harness ng.Harness
	launch  ng.Launch
	// env is set in the harness's process, each time it is started.
	env      map[string]string
	image    ng.Image
	spec     ng.ContainerSpec
	ready    time.Duration
	progress Progress
	// request is the orchestrator's the start is for, and is nil for a start of the user's.
	request *ng.HubRequest
	// instructed means the prompt holds the request's first instruction.
	instructed bool
}

// apply reports cameUp once the harness was ready, so a step after it that fails or is cancelled keeps the agent.
func (r starting) apply(ctx context.Context, result *StartResult) (cameUp bool, err error) {
	container := r.plan.Agent.Container()
	for _, action := range r.plan.Actions {
		if err := ctx.Err(); err != nil {
			return cameUp, fmt.Errorf("apply: %w", err)
		}
		r.progress.Began(action)
		stopped, err := r.step(ctx, action, container, result)
		r.progress.Ended(action)
		if err != nil {
			return cameUp, fmt.Errorf("apply: %w", err)
		}
		if stopped {
			return cameUp, nil
		}
		cameUp = cameUp || action == ng.WaitForReady
	}
	return cameUp, nil
}

// step runs one action, and reports true when a diagnostic it added ends the start.
func (r starting) step(ctx context.Context, action ng.StartAction, container string, result *StartResult) (stopped bool, err error) {
	switch action {
	case ng.ForgetStop:
		left, err := failedWith(ctx, r.UserStops.ForgetUserStop(ctx, r.plan.Agent.Target), ng.Diagnostic{
			Severity: ng.SeverityWarning,
			Summary:  "ng could not forget that the user once stopped " + r.plan.Agent.Named() + ", so an orchestrator it belongs to may not start it",
			Fix:      r.plan.Agent.StartCommand(),
		})
		if left != nil && r.request != nil {
			// It names a folder on the user's Mac, which an agent is not shown.
			left.Detail = ""
		}
		result.Diagnostics = append(result.Diagnostics, listed(left)...)
		return false, err
	case ng.StopFirst:
		return false, r.Containers.StopContainer(ctx, container) //nolint:wrapcheck // the adapter names the container
	case ng.BuildBaseImage:
		return false, r.build(ctx, r.Base, result)
	case ng.BuildKindImage:
		return false, r.build(ctx, r.image, result)
	case ng.CreateNetwork:
		return false, r.Hubs.network(ctx)
	case ng.EnsureHub:
		problems, err := r.Hubs.ensure(ctx, r.progress.Output)
		result.Diagnostics = append(result.Diagnostics, problems...)
		if err := ctx.Err(); err != nil {
			return false, fmt.Errorf("bring up the hub: %w", err)
		}
		if err != nil {
			result.Diagnostics = append(result.Diagnostics, hubFailed(err))
		}
		return false, nil
	case ng.CreateContainer:
		// Another start of the same kind may have removed this image as older since the snapshot.
		there, err := r.Images.ImageExists(ctx, r.image)
		if err == nil && !there {
			err = r.Images.BuildImage(ctx, r.image, r.progress.Output)
		}
		if err != nil {
			return false, fmt.Errorf("build %s: %w", r.image.Repository, err)
		}
		err = r.Hubs.onNetwork(ctx, func(hub netip.AddrPort) error {
			r.spec.Network, r.spec.Hub = r.Hubs.Hub.Network, hub
			return r.Containers.CreateContainer(ctx, r.spec)
		})
		if err != nil {
			return false, err
		}
		result.Created = true
	case ng.SyncHub:
		return false, r.syncHub(ctx, result)
	case ng.LinkWorker:
		return r.linkWorker(ctx, result)
	case ng.StartContainer:
		return r.boot(ctx, container, result)
	case ng.SetGitIdentity:
		return false, r.setGitIdentity(ctx, container, result)
	case ng.CloneRepo:
		return r.clone(ctx, container, result)
	case ng.StartHarness:
		return false, r.startHarness(ctx, container, true, result)
	case ng.ResumeHarness:
		return false, r.startHarness(ctx, container, false, result)
	case ng.WaitForReady:
		return r.waitForReady(ctx, container, result)
	case ng.CheckLogin:
		return r.checkLogin(ctx, container, result)
	case ng.StartTicket:
		return false, r.startTicket(ctx, container, result)
	}
	return false, nil
}

// setGitIdentity only warns when git in the agent cannot be set: the agent runs whatever it commits as, and the next start sets it again.
func (r starting) setGitIdentity(ctx context.Context, container string, result *StartResult) error {
	failed, err := failedWith(ctx, r.Sandbox.SetGitIdentity(ctx, container, r.plan.GitIdentity), ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Summary:  r.plan.Agent.Named() + " may not commit as " + r.plan.GitIdentity.String(),
		Fix:      r.plan.Agent.StartCommand(),
	})
	if failed != nil {
		result.Diagnostics = append(result.Diagnostics, *failed)
	}
	return err
}

// startTicket only warns when the tracker cannot be told: the agent is ready and works whatever the tracker shows, and the next start tells it.
// Once it is told, the agent's container records it, so no later start tells it again.
func (r starting) startTicket(ctx context.Context, container string, result *StartResult) error {
	on := r.plan.Ticket
	if r.plan.Outdated != nil {
		result.Diagnostics = append(result.Diagnostics, *r.plan.Outdated)
	}
	err := r.Tickets.Trackers.Start(ctx, on.Tracker, on.Ticket)
	notTold := ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Summary:  r.plan.Agent.Named() + " is running, but " + on.Tracker.Tracker + " was not told work on " + on.Ticket.String() + " has begun",
		Fix:      r.plan.Agent.TellAgain(),
	}
	if errors.Is(err, ng.ErrTrackerNotInstalled) {
		notInstalled := ng.TrackerNotInstalled(on.Tracker.Tracker)
		notTold.Reason, notTold.Fix = notInstalled.Reason, notInstalled.Fix+", then "+r.plan.Agent.StartCommand()
	}
	failed, err := failedWith(ctx, err, notTold)
	if failed == nil && err == nil {
		// The tracker was told, so a Ctrl-C now must not keep it from being recorded.
		marking, _, cancel := withLimit(context.WithoutCancel(ctx), r.MarkLimit, defaultMarkLimit)
		defer cancel()
		failed, err = failedWith(ctx, r.Sandbox.MarkTicketStarted(marking, container), ng.Diagnostic{
			Severity: ng.SeverityWarning,
			Summary:  on.Tracker.Tracker + " was told work on " + on.Ticket.String() + " has begun, but the next start of " + r.plan.Agent.Named() + " may tell it again",
		})
	}
	if failed != nil {
		result.Diagnostics = append(result.Diagnostics, *failed)
	}
	return err
}

// unread moves what kept a start that only tells the tracker from reading the tracker files into its lookup, for the plan to warn of,
// so no tracker file ng cannot read stops an agent that works whatever the tracker shows.
func unread(ctx context.Context, lookup ng.TicketLookup, problems []ng.Diagnostic, err error) (ng.TicketLookup, []ng.Diagnostic, error) {
	failed, err := failedWith(ctx, err, ng.Diagnostic{Severity: ng.SeverityError, Summary: "The tracker files could not be read"})
	if err != nil {
		return lookup, problems, err
	}
	if failed != nil {
		problems = append(problems, *failed)
	}
	var kept []ng.Diagnostic
	for _, problem := range problems {
		if problem.Severity == ng.SeverityError {
			lookup.Unread = append(lookup.Unread, problem)
		} else {
			kept = append(kept, problem)
		}
	}
	return lookup, kept, nil
}

// build builds image, then removes its older ones, which only warns when it cannot.
func (r starting) build(ctx context.Context, image ng.Image, result *StartResult) error {
	if err := r.Images.BuildImage(ctx, image, r.progress.Output); err != nil {
		return fmt.Errorf("build %s: %w", image.Repository, err)
	}
	if err := r.Images.RemoveOlderImages(ctx, image); err != nil && ctx.Err() == nil {
		result.Diagnostics = append(result.Diagnostics, ng.Diagnostic{
			Severity: ng.SeverityWarning,
			Reason:   ng.ReasonCheckFailed,
			Summary:  "Older " + image.Repository + " images could not all be removed",
			Detail:   err.Error(),
		})
	}
	return nil
}

// boot starts the sandbox, and gives up on one that is not sealed in time.
func (r starting) boot(ctx context.Context, container string, result *StartResult) (stopped bool, err error) {
	booting, limit, cancel := withLimit(ctx, r.BootLimit, defaultBootLimit)
	defer cancel()
	sealed, last, err := r.Containers.Boot(booting, container, r.progress.Output)
	switch {
	case sealed:
		return false, nil
	case gaveUp(ctx, booting):
		result.Diagnostics = append(result.Diagnostics, r.notRunning("The sandbox of "+r.plan.Agent.Named()+" was not sealed after "+seconds(limit),
			orNothing(ng.Printable(last), "boot wrote nothing")))
		return true, nil
	case err != nil:
		return false, err //nolint:wrapcheck // the adapter names the container
	}
	result.Diagnostics = append(result.Diagnostics, r.notRunning("The sandbox of "+r.plan.Agent.Named()+" stopped before it was sealed",
		orNothing(ng.Printable(last), "boot wrote nothing")))
	return true, nil
}

// clone makes each of the agent's clones, and gives up on one that is not done in time.
func (r starting) clone(ctx context.Context, container string, result *StartResult) (stopped bool, err error) {
	for _, clone := range r.plan.Agent.Clones() {
		if stopped, err := r.cloneOne(ctx, container, clone, result); stopped || err != nil {
			return stopped, err
		}
	}
	return false, nil
}

func (r starting) cloneOne(ctx context.Context, container string, clone ng.Clone, result *StartResult) (stopped bool, err error) {
	cloning, limit, cancel := withLimit(ctx, r.CloneLimit, defaultCloneLimit)
	defer cancel()
	err = r.Sandbox.CloneRepo(cloning, container, clone, r.progress.Output)
	switch {
	case err == nil:
		return false, nil
	case gaveUp(ctx, cloning):
		err = errors.New("it was given up on after " + seconds(limit))
	case ctx.Err() != nil:
		return false, err
	}
	summary := "The code of " + r.plan.Agent.Named() + " could not be cloned"
	if len(r.plan.Agent.Repos) > 1 {
		summary = clone.Repo.Name + " could not be cloned for " + r.plan.Agent.Named()
	}
	result.Diagnostics = append(result.Diagnostics, r.notRunning(summary, ng.Printable(err.Error())))
	return true, nil
}

// withLimit is ctx ended after limit, or after fallback when limit is zero, and the limit it ends after.
func withLimit(ctx context.Context, limit, fallback time.Duration) (context.Context, time.Duration, context.CancelFunc) {
	if limit == 0 {
		limit = fallback
	}
	limited, cancel := context.WithTimeout(ctx, limit)
	return limited, limit, cancel
}

// gaveUp reports whether limited ended at its own limit, not because ctx, the run it is part of, was cancelled.
func gaveUp(ctx, limited context.Context) bool {
	return limited.Err() != nil && ctx.Err() == nil
}

// startHarness leaves a harness that already runs alone, as one still coming up does.
// A harness started afresh gets its files first, so a start that stopped before writing them is finished by the next.
func (r starting) startHarness(ctx context.Context, container string, afresh bool, result *StartResult) error {
	runs, err := r.Status.HarnessRuns(ctx, container)
	if runs && afresh && r.instructed {
		result.Diagnostics = append(result.Diagnostics, ng.MayLackInstruction(r.plan.Agent))
	}
	if err != nil || runs {
		return err //nolint:wrapcheck // the adapter names the container
	}
	command := r.launch.Resume
	if afresh {
		command = r.launch.Start
		if err := r.Sandbox.WriteHome(ctx, container, r.launch.Dir, r.launch.Files); err != nil {
			return err //nolint:wrapcheck // the adapter names the container
		}
	}
	if err := r.Sandbox.ClearStatus(ctx, container, !afresh); err != nil {
		return err //nolint:wrapcheck // the adapter names the container
	}
	env := map[string]string{}
	maps.Copy(env, r.launch.Env)
	maps.Copy(env, r.env)
	return r.Sandbox.StartHarness(ctx, container, ng.HarnessRun{Dir: r.launch.Dir, Command: command, Env: env}) //nolint:wrapcheck // the adapter names the container
}

// waitForReady counts only what the harness itself writes, and stops early when the harness quits.
func (r starting) waitForReady(ctx context.Context, container string, result *StartResult) (stopped bool, err error) {
	waiting, cancel := context.WithTimeout(ctx, r.ready)
	defer cancel()
	poll := r.Poll
	if poll == 0 {
		poll = defaultPoll
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		status, err := r.Status.AgentStatus(waiting, container)
		if err == nil && status.Harness == string(ng.HarnessReady) {
			return false, nil
		}
		runs := false
		if err == nil {
			runs, err = r.Status.HarnessRuns(waiting, container)
		}
		switch {
		case waiting.Err() != nil && ctx.Err() == nil:
			result.Diagnostics = append(result.Diagnostics, r.notReady(ctx, container))
			return true, nil
		case err != nil:
			return false, err //nolint:wrapcheck // the adapter names the container
		case !runs:
			result.Diagnostics = append(result.Diagnostics, r.notRunning(r.plan.Agent.Harness+" quit before it was ready",
				"its tmux session ended, so "+container+" stopped"))
			return true, nil
		}
		select {
		case <-waiting.Done():
		case <-ticker.C:
		}
	}
}

// checkLogin asks every provider the agent may use about its login, so one run reports each login that is refused.
// The container is kept whatever the providers say: the harness is up, and the user may still want its conversation.
func (r starting) checkLogin(ctx context.Context, container string, result *StartResult) (stopped bool, err error) {
	providers, named := ng.CheckedLogins(r.harness, r.plan.Agent.Model)
	for _, provider := range providers {
		reply, err := r.Status.CheckLogin(ctx, container, provider)
		switch {
		case err != nil && ctx.Err() != nil:
			return false, err //nolint:wrapcheck // the adapter names the container and the provider
		case err != nil:
			result.Diagnostics = append(result.Diagnostics, ng.CheckFailed(r.harness, provider, err.Error()))
			continue
		}
		if problem := r.plan.Agent.LoginProblem(r.harness, provider, reply, named); problem != nil {
			result.Diagnostics = append(result.Diagnostics, *problem)
		}
	}
	return ng.Stopped(result.Diagnostics), nil
}

// notReady shows the harness's screen, which says what it waits for: a question, a login, an error.
func (r starting) notReady(ctx context.Context, container string) ng.Diagnostic {
	lines, err := lastLines(ctx, r.Status, screenRead{container: container, most: screenLines})
	screen := strings.Join(lines, "\n")
	if err != nil {
		screen = ng.Printable("its screen could not be read: " + err.Error())
	}
	return r.notRunning(r.plan.Agent.Harness+" was not ready after "+seconds(r.ready), orNothing(screen, "its screen is empty"))
}

// notRunning is a start that stopped short of a ready harness. Its fix removes a container this run made, and starts again one that holds a conversation.
func (r starting) notRunning(summary, detail string) ng.Diagnostic {
	stopped := r.plan.Agent.NotRunning(summary, detail)
	if slices.Contains(r.plan.Actions, ng.CreateContainer) {
		stopped.Fix = r.plan.Agent.RemoveCommand()
	}
	return stopped
}

func seconds(d time.Duration) string {
	return strconv.Itoa(int(d.Seconds())) + " s"
}

func orNothing(text, nothing string) string {
	if text == "" {
		return nothing
	}
	return text
}

type silent struct{}

func (silent) Picked(ng.KindPick)   {}
func (silent) Planned(ng.StartPlan) {}
func (silent) Began(ng.StartAction) {}
func (silent) Output(string)        {}
func (silent) Ended(ng.StartAction) {}

// secretVariables is the variables an agent of each harness gets its secrets in, by harness ID.
func secretVariables(harnesses []ng.Harness) map[string][]string {
	variables := make(map[string][]string, len(harnesses))
	for _, harness := range harnesses {
		variables[harness.ID()] = ng.SecretEnv(harness)
	}
	return variables
}

// readMembers is what the hub knows and the agents made to reach it. One that cannot be read is a warning, and the start makes no agent known.
func (s Start) readMembers(ctx context.Context, hub ng.HubContainer) (*ng.HubMembers, *ng.Diagnostic, error) {
	members, err := s.Hubs.members(ctx, hub)
	unread, err := failedWith(ctx, err, ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Summary:  "ng could not read which agents the hub knows",
		Fix:      "ng hub logs",
	})
	return members, unread, err
}

// syncHub only warns when the hub cannot be told: the agent works without it, and the next start makes it known.
// A harness the hub was missing for, or refused, may not try it again until it is started again.
func (r starting) syncHub(ctx context.Context, result *StartResult) error {
	synced, late, err := r.Hubs.sync(ctx)
	result.Diagnostics = append(result.Diagnostics, late...)
	failed, err := warnUnless(ctx, synced, err, ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonNotRunning,
		Summary:  "ng could not make sure the hub knows " + r.plan.Agent.Named() + ", so it may not reach the hub yet",
		Detail:   "The hub is not running as this ng's.",
		Fix:      "ng hub status to see why, then " + r.plan.Agent.StopCommand() + ", then " + r.plan.Agent.StartCommand(),
	})
	if failed != nil {
		result.Diagnostics = append(result.Diagnostics, *failed)
	}
	return err
}

// linkWorker gives the worker to the orchestrator that asked, before it can run. One the hub refuses it is no one's, so what this start made of it is removed.
func (r starting) linkWorker(ctx context.Context, result *StartResult) (stopped bool, err error) {
	linked, err := r.Hubs.link(ctx, r.request.Key, result.Agent)
	if err != nil || linked {
		return false, err
	}
	result.Diagnostics = append(result.Diagnostics, ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotFound,
		Summary:  r.plan.Agent.Named() + " could not be given to " + r.request.Orchestrator + ", so ng did not start it: the orchestrator is gone, or the worker has another one",
	})
	if slices.Contains(r.plan.Actions, ng.StartHarness) {
		r.removeMade(ctx, r.plan.Agent, result)
	}
	return true, nil
}
