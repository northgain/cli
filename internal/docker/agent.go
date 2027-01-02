package docker

import (
	"archive/tar"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	// agentUID is the uid the Dockerfile gives ng.AgentUser.
	agentUID = 1000
	// sealedLine is what ng-boot logs once nothing of the agent's can undo the sandbox.
	sealedLine = "ng-boot: the sandbox is sealed"
	// harnessSession names ng.HarnessSession exactly, and harnessPane the pane it shows.
	harnessSession = "=" + ng.HarnessSession
	harnessPane    = harnessSession + ":"
	// tmuxPath is named in full: the agent can write to its own PATH.
	tmuxPath = "/usr/bin/tmux"
	// statusFolder is copied out whole, because docker cp fails on a file that is not there and the folder always is.
	statusFolder = "/var/lib/ng"
	// mostStatus is more than any status a harness writes, so a file the agent filled is not read whole.
	mostStatus = 64
	// mostStatusCopies is more than one start needs, since a harness renames its status into place once.
	mostStatusCopies = 3
	// mostActivity holds the longest message a harness may send, however JSON escapes it.
	mostActivity = 16 << 10
	shPath       = "/bin/sh"
	touchPath    = "/usr/bin/touch"
	rmPath       = "/usr/bin/rm"
	gitPath      = "/usr/bin/git"
	envPath      = "/usr/bin/env"
	// loginScript writes loginMissing for a login the container lacks, so it is told apart from one the provider refuses.
	// curl's -q comes first so it ignores ~/.curlrc, which the agent could fill to print or redirect the login.
	loginScript  = `/usr/bin/printenv "$1" >/dev/null || { echo ` + loginMissing + `; exit 0; }; shift; exec /usr/bin/curl -q "$@"`
	loginMissing = "missing"
	// loginTimeout bounds each provider's answer, and a start may check several in turn.
	loginTimeout = 10 * time.Second
	// clonePath is the script that clones a repo from its mirror.
	clonePath = "/usr/local/lib/ng/clone"
)

// containerCapabilities are what ng-boot needs to apply the firewall and become the agent, all dropped before the harness runs,
// and KILL, which lets the init pass a stop on to the agent's session, so the container exits cleanly.
func containerCapabilities() []string {
	return []string{"NET_ADMIN", "SETUID", "SETGID", "SETPCAP", "KILL"}
}

type namedEntry struct {
	Name string
}

type containerDetail struct {
	Name    string
	Created time.Time
	State   struct {
		Status    string
		StartedAt time.Time
		ExitCode  int
		// Health is nil for a container whose image has no health check.
		Health *struct {
			Status string
		}
	}
	Config struct {
		Image  string
		Labels map[string]string
	}
}

type versionDetail struct {
	Server *struct {
		Arch string
	}
}

// ServerArch is the architecture of Docker's server, as Docker names it, such as arm64.
func (c CLI) ServerArch(ctx context.Context) (string, error) {
	found, err := list[versionDetail](ctx, c.runner, "version")
	switch {
	case err != nil:
		return "", fmt.Errorf("read docker's version: %w", err)
	case len(found) != 1 || found[0].Server == nil || found[0].Server.Arch == "":
		return "", errors.New("read docker's version: it names no server architecture")
	}
	return found[0].Server.Arch, nil
}

// NetworkExists reports whether Docker holds a network named name that ng made.
func (c CLI) NetworkExists(ctx context.Context, name string) (bool, error) {
	return c.holds(ctx, "network", name, ng.ImageLabels())
}

// CreateNetwork makes a network named name, labelled as ng's, and is done when another ng made it first.
func (c CLI) CreateNetwork(ctx context.Context, name string) error {
	return c.create(ctx, "network", name, ng.ImageLabels())
}

func (c CLI) holds(ctx context.Context, kind, name string, labels map[string]string) (bool, error) {
	args := slices.Concat([]string{kind, "ls", "--filter", "name=" + name}, labelFilters(labels))
	found, err := list[namedEntry](ctx, c.runner, args...)
	if err != nil {
		return false, fmt.Errorf("list %ss: %w", kind, err)
	}
	// Docker's name filter also matches a name that only holds this one.
	return slices.ContainsFunc(found, func(n namedEntry) bool { return n.Name == name }), nil
}

// create is done when another ng made the object first.
func (c CLI) create(ctx context.Context, kind, name string, labels map[string]string) error {
	args := slices.Concat([]string{kind, "create"}, labelArgs(labels), []string{name})
	result, err := c.runner.Run(ctx, "docker", args...)
	return settled(ctx, result, err, "create "+kind+" "+name, func() (bool, error) { return c.holds(ctx, kind, name, labels) })
}

// settled is nil when a docker command succeeded, or failed because another ng got there first, as done reports.
func settled(ctx context.Context, result command.Result, err error, doing string, done func() (bool, error)) error {
	if err == nil {
		return nil
	}
	if ctx.Err() == nil {
		if there, checkErr := done(); checkErr == nil && there {
			return nil
		}
	}
	return fmt.Errorf("%s: %w", doing, result.Explain(err))
}

// FindAgent finds the container of the agent named target by its labels and its name.
// The state is ng.ContainerMissing when there is none.
// Every later command reaches the container by its name, so a labelled container under another name is not the agent's.
func (c CLI) FindAgent(ctx context.Context, target string) (ng.AgentContainer, error) {
	filters := slices.Concat([]string{"--filter", "name=^" + ng.Agent{Target: target}.Container() + "$"}, labelFilters(ng.AgentSelector(target)))
	found, err := c.containers(ctx, filters)
	switch {
	case err != nil:
		return ng.AgentContainer{}, fmt.Errorf("find agent %s: %w", target, err)
	case len(found) == 0:
		return ng.AgentContainer{State: ng.ContainerMissing}, nil
	case len(found) > 1:
		return ng.AgentContainer{}, fmt.Errorf("find agent %s: %d containers are labelled as it", target, len(found))
	}
	return found[0], nil
}

// ListAgents describes every container labelled as ng's, every hub's too, in one list and one inspect.
func (c CLI) ListAgents(ctx context.Context) ([]ng.AgentContainer, error) {
	filters := labelFilters(ng.ImageLabels())
	found, err := c.containers(ctx, filters)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	return found, nil
}

// containers lists the containers filterArgs match, an agent's, a hub's or a service's, then describes them all in one inspect.
func (c CLI) containers(ctx context.Context, filterArgs []string) ([]ng.AgentContainer, error) {
	found, err := list[containerEntry](ctx, c.runner, slices.Concat([]string{"container", "ls", "--all"}, filterArgs)...)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	inspect := []string{"container", "inspect"}
	for _, entry := range found {
		inspect = append(inspect, entry.ID)
	}
	details, err := list[containerDetail](ctx, c.runner, inspect...)
	if err != nil && ctx.Err() == nil {
		// A container removed between the list and the inspect fails the inspect of them all, so each is inspected alone.
		details, err = c.inspectEach(ctx, found)
	}
	if err != nil {
		return nil, err
	}
	containers := make([]ng.AgentContainer, 0, len(details))
	for _, detail := range details {
		containers = append(containers, ng.AgentContainer{
			Name:     strings.TrimPrefix(detail.Name, "/"),
			Labels:   detail.Config.Labels,
			State:    containerState(detail.State.Status),
			ExitCode: detail.State.ExitCode,
			Created:  detail.Created,
			Started:  detail.State.StartedAt,
			Image:    detail.Config.Image,
			Health:   detail.health(),
		})
	}
	return containers, nil
}

// inspectEach leaves out a container a list no longer shows, so one removed meanwhile hides no other.
func (c CLI) inspectEach(ctx context.Context, found []containerEntry) ([]containerDetail, error) {
	var details []containerDetail
	for _, entry := range found {
		detail, err := c.inspect(ctx, entry.ID)
		if err == nil {
			details = append(details, detail)
			continue
		}
		still, listErr := list[containerEntry](ctx, c.runner, "container", "ls", "--all", "--filter", "id="+entry.ID)
		if listErr != nil || len(still) > 0 {
			return nil, err
		}
	}
	return details, nil
}

func (c CLI) inspect(ctx context.Context, container string) (containerDetail, error) {
	details, err := list[containerDetail](ctx, c.runner, "container", "inspect", container)
	switch {
	case err != nil:
		return containerDetail{}, fmt.Errorf("inspect %s: %w", container, err)
	case len(details) != 1:
		return containerDetail{}, fmt.Errorf("inspect %s: docker described it %d times", container, len(details))
	}
	return details[0], nil
}

// containerState keeps a state other than running, created and exited as Docker names it, so the plan can refuse it.
func containerState(status string) ng.ContainerState {
	switch status {
	case "running":
		return ng.ContainerRunning
	case "created", "exited":
		return ng.ContainerStopped
	}
	return ng.ContainerState(status)
}

// CreateContainer makes the agent's container, sealed as the sandbox needs, and is done when its container is already there.
// Each login reaches Docker by its variable's name, so no value is ever an argument.
func (c CLI) CreateContainer(ctx context.Context, spec ng.ContainerSpec) error {
	name := spec.Agent.Container()
	args := append(sealed{Name: name, Network: spec.Network, Capabilities: containerCapabilities(), Memory: spec.Memory, PIDs: spec.PIDs}.create(),
		// Boot checks the firewall blocks the Mac by this name, which not every Docker defines.
		"--add-host", "host.docker.internal:host-gateway",
	)
	args = append(args, labelArgs(spec.Agent.Labels())...)
	// The hub's address is no secret, and boot opens the firewall to it alone.
	args = append(args, "--env", ng.HubEnv+"="+spec.Hub.String(), "--env", ng.HubTokenEnv)
	secrets := map[string]command.Secret{ng.HubTokenEnv: spec.HubToken}
	for _, variable := range slices.Sorted(maps.Keys(spec.Logins)) {
		args = append(args, "--env", variable)
		secrets[variable] = spec.Logins[variable]
	}
	for _, clone := range spec.Agent.Clones() {
		mount, err := readOnlyMount(clone.Repo.Mirror(spec.MirrorsDir), clone.Mirror)
		if err != nil {
			return fmt.Errorf("create %s: %w", name, err)
		}
		args = append(args, "--mount", mount)
	}
	if spec.Agent.HasRepo() {
		args = append(args, "--env", ng.GitTokenEnv)
		secrets[ng.GitTokenEnv] = spec.GitToken
	}
	args = append(args, spec.Image)
	result, err := c.runner.RunWithOptions(ctx, command.Options{Secrets: secrets}, "docker", args...)
	return settled(ctx, result, err, "create "+name, func() (bool, error) {
		container, err := c.FindAgent(ctx, spec.Agent.Target)
		return container.State != ng.ContainerMissing, err
	})
}

// ngCreate is the start of docker container create for every container of ng's, on network with no new privileges.
func ngCreate(name, network string) []string {
	return []string{
		"container", "create", "--name", name,
		// An image that is gone, such as a kind's older one another start removed, fails here and is never pulled from a registry.
		"--pull", "never",
		"--security-opt", "no-new-privileges",
		"--network", network,
	}
}

// sealed is a container whose image ng builds: every capability dropped but Capabilities, and memory and processes bounded.
type sealed struct {
	Name         string
	Network      string
	Capabilities []string
	Memory       string
	PIDs         int
}

// create is ngCreate's arguments for the container, sealed.
func (s sealed) create() []string {
	args := append(ngCreate(s.Name, s.Network), "--init", "--cap-drop", "ALL")
	for _, capability := range s.Capabilities {
		args = append(args, "--cap-add", capability)
	}
	return append(args, "--memory", s.Memory, "--pids-limit", strconv.Itoa(s.PIDs))
}

// readOnlyMount is docker's --mount of the folder source on this Mac at target, read-only.
func readOnlyMount(source, target string) (string, error) {
	if !filepath.IsAbs(source) {
		return "", fmt.Errorf("mount %s: it is not a full path", source)
	}
	return mountValue(source, "type=bind", "source="+source, "target="+target, "readonly")
}

// volumeMount is docker's --mount of the volume named volume at target.
func volumeMount(volume, target string) (string, error) {
	return mountValue(volume, "type=volume", "source="+volume, "target="+target)
}

// mountValue is the value of docker's --mount of source. It is a line of CSV, so a comma or a quote in a path stays in the path.
func mountValue(source string, fields ...string) (string, error) {
	var line strings.Builder
	writer := csv.NewWriter(&line)
	if err := writer.Write(fields); err != nil {
		return "", fmt.Errorf("mount %s: %w", source, err)
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return "", fmt.Errorf("mount %s: %w", source, err)
	}
	return strings.TrimSuffix(line.String(), "\n"), nil
}

// CloneRepo makes the clone from the mirror the container was made with, as the agent, on the remote's default branch,
// passing each line it writes to output. It does nothing when the clone is already made.
func (c CLI) CloneRepo(ctx context.Context, container string, clone ng.Clone, output func(string)) error {
	opts := command.Options{Output: func(line command.Line) { output(line.Text) }}
	args := asAgent(container, clonePath, clone.Mirror, clone.Dir, clone.Repo.Remote(), clone.Repo.Site)
	if result, err := c.runner.RunWithOptions(ctx, opts, "docker", args...); err != nil {
		return fmt.Errorf("clone %s in %s: %w", clone.Repo.Name, container, result.Explain(err))
	}
	return nil
}

// Boot starts the container and passes each line ng-boot logs to output, until it says the sandbox is sealed.
// It reports false, with boot's last line, when the container stopped first.
func (c CLI) Boot(ctx context.Context, container string, output func(string)) (sealed bool, last string, err error) {
	if err := c.StartContainer(ctx, container); err != nil {
		return false, "", err
	}
	detail, err := c.inspect(ctx, container)
	if err != nil {
		return false, "", fmt.Errorf("start %s: %w", container, err)
	}
	// Docker's own clock times the start and the log alike, so no line of this boot is missed and none of an earlier one is read.
	following, stop := context.WithCancel(ctx)
	defer stop()
	opts := command.Options{Output: func(line command.Line) {
		if sealed {
			return
		}
		output(line.Text)
		last = line.Text
		if line.Text == sealedLine {
			sealed = true
			stop()
		}
	}}
	result, err := c.runner.RunWithOptions(following, opts, "docker", "container", "logs", "--follow", "--since", detail.State.StartedAt.Format(time.RFC3339Nano), container)
	switch {
	case sealed:
		return true, last, nil
	case err != nil:
		return false, "", fmt.Errorf("follow the boot of %s: %w", container, result.Explain(err))
	}
	return false, last, nil
}

// StartContainer starts the container, and is done when it already runs.
func (c CLI) StartContainer(ctx context.Context, container string) error {
	if result, err := c.runner.Run(ctx, "docker", "container", "start", container); err != nil {
		return fmt.Errorf("start %s: %w", container, result.Explain(err))
	}
	return nil
}

// StopContainer stops the container and keeps it, and is done when it is already stopped or gone.
func (c CLI) StopContainer(ctx context.Context, container string) error {
	result, err := c.runner.Run(ctx, "docker", "container", "stop", container)
	return settled(ctx, result, err, "stop "+container, func() (bool, error) {
		runs, err := c.containerRuns(ctx, container)
		return !runs, err
	})
}

// RemoveContainer removes the container whether it runs or not, and is done when it is already gone.
func (c CLI) RemoveContainer(ctx context.Context, container string) error {
	result, err := c.runner.Run(ctx, "docker", "container", "rm", "--force", container)
	return settled(ctx, result, err, "remove "+container, func() (bool, error) {
		there, err := c.containerNamed(ctx, container)
		return !there, err
	})
}

func (c CLI) containerNamed(ctx context.Context, name string) (bool, error) {
	return c.listsContainer(ctx, name, "--all")
}

func (c CLI) containerRuns(ctx context.Context, name string) (bool, error) {
	return c.listsContainer(ctx, name)
}

// listsContainer reports whether docker container ls, given flags, lists a container named name.
func (c CLI) listsContainer(ctx context.Context, name string, flags ...string) (bool, error) {
	args := slices.Concat([]string{"container", "ls", "--filter", "name=^" + name + "$"}, flags)
	found, err := list[containerEntry](ctx, c.runner, args...)
	if err != nil {
		return false, fmt.Errorf("list containers: %w", err)
	}
	return slices.ContainsFunc(found, func(entry containerEntry) bool { return entry.Names == name }), nil
}

// WriteHome writes files into the agent's home, and makes dir, all owned by the agent. dir is under ng.AgentHome.
// They reach Docker as an archive on standard input, so nothing is written to the Mac.
func (c CLI) WriteHome(ctx context.Context, container, dir string, files []ng.AgentFile) error {
	archive, err := homeArchive(dir, files)
	if err != nil {
		return fmt.Errorf("write the home of %s: %w", container, err)
	}
	result, err := c.runner.RunWithOptions(ctx, command.Options{Input: archive}, "docker", "container", "cp", "--archive", "-", container+":"+ng.AgentHome)
	if err != nil {
		return fmt.Errorf("write the home of %s: %w", container, result.Explain(err))
	}
	return nil
}

// homeArchive holds dir, files, and every folder above them under the home, each once and before what it holds.
func homeArchive(dir string, files []ng.AgentFile) (string, error) {
	inHome, ok := ng.InHome(dir)
	if !ok {
		return "", fmt.Errorf("%s is not a folder under %s", dir, ng.AgentHome)
	}
	var entries []tarEntry
	written := map[string]bool{}
	folder := func(name string) {
		for _, parent := range foldersDown(name, written) {
			entries = append(entries, tarEntry{header: owned(tar.TypeDir, parent+"/", 0o755)})
		}
	}
	folder(inHome)
	for _, file := range files {
		name, err := underHome(file.Path)
		if err != nil {
			return "", err
		}
		folder(path.Dir(name))
		entries = append(entries, tarEntry{header: owned(tar.TypeReg, name, 0o644), content: file.Content})
	}
	return tarOf(entries)
}

// foldersDown is each folder from the top of a path in the home down to name itself, leaving out and then marking those already written.
func foldersDown(name string, written map[string]bool) []string {
	var parents []string
	for ; name != "." && !written[name]; name = path.Dir(name) {
		parents = append(parents, name)
	}
	slices.Reverse(parents)
	for _, parent := range parents {
		written[parent] = true
	}
	return parents
}

// underHome refuses a path that would leave the home, which only a harness's own code can give.
func underHome(name string) (string, error) {
	clean := path.Clean(name)
	if name == "" || path.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%q is not a path under %s", name, ng.AgentHome)
	}
	return clean, nil
}

func owned(kind byte, name string, mode int64) *tar.Header {
	return &tar.Header{Typeflag: kind, Name: name, Mode: mode, Uid: agentUID, Gid: agentUID, ModTime: time.Unix(0, 0), Format: tar.FormatPAX}
}

func asAgent(container string, command ...string) []string {
	return asAgentWith(nil, container, command...)
}

// asAgentWith is the arguments of docker that run command in container as the agent, with flags for docker container exec.
// asAgent is the form with no flags.
func asAgentWith(flags []string, container string, command ...string) []string {
	return slices.Concat([]string{"container", "exec", "--user", ng.AgentUser}, flags, []string{container}, command)
}

// StartHarness runs the harness through ng-harness, which starts it in the harness's tmux session as the agent.
// The env goes through env and not exec's --env, because the session's processes take the environment of boot's tmux server, not of the exec.
func (c CLI) StartHarness(ctx context.Context, container string, run ng.HarnessRun) error {
	harness := []string{"ng-harness"}
	if len(run.Env) > 0 {
		harness = append(harness, envPath)
		for _, name := range slices.Sorted(maps.Keys(run.Env)) {
			harness = append(harness, name+"="+run.Env[name])
		}
	}
	args := asAgentWith([]string{"--workdir", run.Dir}, container, append(harness, run.Command...)...)
	if result, err := c.runner.Run(ctx, "docker", args...); err != nil {
		return fmt.Errorf("start the harness in %s: %w", container, result.Explain(err))
	}
	return nil
}

// HarnessRuns reports whether the harness's tmux session is there, which it is for as long as the harness runs.
// A container that does not run has no harness running.
func (c CLI) HarnessRuns(ctx context.Context, container string) (bool, error) {
	result, err := c.runner.Run(ctx, "docker", asAgent(container, tmuxPath, "has-session", "-t", harnessSession)...)
	var exit *command.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit) && exit.Code == 1:
		return false, nil
	}
	return false, fmt.Errorf("look for the harness in %s: %w", container, result.Explain(err))
}

// AgentStatus is what the harness last wrote to ng.StatusFile, and whether ng.CameUpFile and ng.TicketStartedFile are there, read in one copy of their folder.
// It reads a container that does not run too.
func (c CLI) AgentStatus(ctx context.Context, container string) (ng.AgentStatus, error) {
	for copies := 1; ; copies++ {
		result, err := c.runner.Run(ctx, "docker", "container", "cp", container+":"+statusFolder, "-")
		if err != nil {
			return ng.AgentStatus{}, fmt.Errorf("read the status of %s: %w", container, result.Explain(err))
		}
		status, err := parseStatus(result.Stdout)
		// Docker cuts the archive, and still succeeds, when a file is renamed during the copy. One ng cut at its own limit is cut each time.
		cutByDocker := errors.Is(err, io.ErrUnexpectedEOF) && len(result.Stdout) < command.MaxCapture
		if cutByDocker && copies < mostStatusCopies {
			continue
		}
		if err != nil {
			return ng.AgentStatus{}, fmt.Errorf("read the status of %s: %w", container, err)
		}
		return status, nil
	}
}

func parseStatus(folder string) (ng.AgentStatus, error) {
	inFolder := func(file string) string { return path.Join(path.Base(statusFolder), path.Base(file)) }
	var status ng.AgentStatus
	archive := tar.NewReader(strings.NewReader(folder))
	for {
		header, err := archive.Next()
		switch {
		case errors.Is(err, io.EOF):
			return status, nil
		case err != nil:
			return ng.AgentStatus{}, err //nolint:wrapcheck // the caller names the container
		case header.Typeflag != tar.TypeReg:
			continue
		case header.Name == inFolder(ng.TicketStartedFile):
			status.TicketStarted = true
		case header.Name == inFolder(ng.CameUpFile):
			status.CameUp = true
		case header.Name == inFolder(ng.StatusFile):
			written, err := io.ReadAll(io.LimitReader(archive, mostStatus))
			if err != nil {
				return ng.AgentStatus{}, err //nolint:wrapcheck // the caller names the container
			}
			status.Harness, status.SaidAt = strings.TrimSpace(string(written)), header.ModTime
		}
	}
}

// Activity is what ng.ActivityFile says a running agent is doing, and is empty when there is no such file.
// It reads that one file from inside the container: the agent can make its folder huge, and Docker finishes a copy no one waits for any more.
func (c CLI) Activity(ctx context.Context, container string) (ng.Activity, error) {
	script := `if [ -f "$1" ]; then exec /usr/bin/head -c "$2" "$1"; fi`
	result, err := c.runner.Run(ctx, "docker", asAgent(container, shPath, "-c", script, "sh", ng.ActivityFile, strconv.Itoa(mostActivity))...)
	if err != nil {
		return ng.Activity{}, fmt.Errorf("read what %s is doing: %w", container, result.Explain(err))
	}
	return ng.ParseActivity([]byte(result.Stdout)), nil
}

// WatchAgents calls changed each time a container of ng's may have changed, until ctx ends or Docker does. It always returns why it ended.
func (c CLI) WatchAgents(ctx context.Context, changed func()) error {
	// Since the start of time, so Docker tells again of what happened just before, and nothing is missed between a list and this.
	args := []string{"events", "--since", "1", "--format", "{{.Action}}", "--filter", "type=container"}
	// Not every event, since each command ng runs in a container is one too. Docker matches health_status to each of its answers.
	for _, event := range []string{"create", "start", "die", "destroy", "pause", "unpause", "health_status"} {
		args = append(args, "--filter", "event="+event)
	}
	opts := command.Options{Output: func(command.Line) { changed() }}
	return fmt.Errorf("watch the agents: %w", c.watch(ctx, opts, append(args, labelFilters(ng.ImageLabels())...)))
}

// WatchActivity calls changed once it watches ng.ActivityFile in container, and each time the file is replaced, until ctx ends or the container stops.
// It always returns why it ended.
func (c CLI) WatchActivity(ctx context.Context, container string, changed func()) error {
	// Docker leaves a command running in the container when its client dies, so tail ends with a cat that ends with its input, which ng holds.
	// The agent can write the file, so none of it leaves the container: only a line once tail's heading says it watches, and tail's notice of each new file.
	// Without --max-unchanged-stats tail looks for a new file only at every fifth of its looks.
	script := `exec 3<&0; /usr/bin/cat <&3 >/dev/null 2>&1 & /usr/bin/tail --pid=$! -v -F -c 0 -s 0.2 --max-unchanged-stats=1 "$1" 3<&- | { /usr/bin/head -c 1 >/dev/null; echo watching; exec /usr/bin/cat >/dev/null; }; kill $! 2>/dev/null`
	args := asAgentWith([]string{"--interactive"}, container, shPath, "-c", script, "sh", ng.ActivityFile)
	opts := command.Options{HoldInput: true, Output: func(command.Line) { changed() }}
	return fmt.Errorf("watch %s: %w", container, c.watch(ctx, opts, args))
}

// watch never returns nil, since a watch has no end of its own.
func (c CLI) watch(ctx context.Context, opts command.Options, args []string) error {
	result, err := c.runner.RunWithOptions(ctx, opts, "docker", args...)
	if err == nil {
		err = errors.New("docker stopped watching")
	}
	return result.Explain(err) //nolint:wrapcheck // the caller says what it watched
}

// MarkTicketStarted makes ng.TicketStartedFile, which outlives a stop, so no later start tells the tracker again.
func (c CLI) MarkTicketStarted(ctx context.Context, container string) error {
	result, err := c.runner.Run(ctx, "docker", asAgent(container, touchPath, ng.TicketStartedFile)...)
	if err != nil {
		return fmt.Errorf("record that the ticket of %s was started: %w", container, result.Explain(err))
	}
	return nil
}

// SetGitIdentity sets the name and email the agent commits with in its global git config, replacing any it set itself.
// Each value follows --, so one that starts with - cannot read as an option.
func (c CLI) SetGitIdentity(ctx context.Context, container string, identity ng.GitIdentity) error {
	for _, setting := range [][2]string{{ng.GitNameKey, identity.Name}, {ng.GitEmailKey, identity.Email}} {
		args := asAgent(container, gitPath, "config", "--global", "--replace-all", "--", setting[0], setting[1])
		if result, err := c.runner.Run(ctx, "docker", args...); err != nil {
			return fmt.Errorf("set %s in %s: %w", setting[0], container, result.Explain(err))
		}
	}
	return nil
}

// ClearStatus removes ng.StatusFile, which outlives a stop, so only what the harness writes next counts.
// For a harness that cameUp it makes ng.CameUpFile first, so that is never forgotten.
func (c CLI) ClearStatus(ctx context.Context, container string, cameUp bool) error {
	if cameUp {
		if result, err := c.runner.Run(ctx, "docker", asAgent(container, touchPath, ng.CameUpFile)...); err != nil {
			return fmt.Errorf("record that the harness of %s came up before: %w", container, result.Explain(err))
		}
	}
	result, err := c.runner.Run(ctx, "docker", asAgent(container, rmPath, "-f", ng.StatusFile)...)
	if err != nil {
		return fmt.Errorf("clear the status of %s: %w", container, result.Explain(err))
	}
	return nil
}

// Screen is the last lines the harness shows, with the blank ones below them left out.
// Joined, a line tmux wrapped at the window's edge is one line again, as the harness wrote it.
func (c CLI) Screen(ctx context.Context, container string, look ng.ScreenLook) (string, error) {
	capture := []string{tmuxPath, "capture-pane", "-p", "-t", harnessPane}
	if look.Joined {
		capture = append(capture, "-J")
	}
	if look.Styled {
		capture = append(capture, "-e")
	}
	result, err := c.runner.Run(ctx, "docker", asAgent(container, capture...)...)
	if err != nil {
		return "", fmt.Errorf("read the screen of %s: %w", container, result.Explain(err))
	}
	shown := strings.Split(strings.TrimRight(result.Stdout, " \n"), "\n")
	return strings.Join(shown[max(0, len(shown)-look.Lines):], "\n"), nil
}

// CheckLogin asks provider, from inside the container as the agent, whether it accepts the login the container holds.
// The credential stays in the container's environment: curl reads it from there itself, so it is never an argument.
func (c CLI) CheckLogin(ctx context.Context, container string, provider ng.Provider) (ng.LoginReply, error) {
	check := provider.LoginCheck
	args := asAgent(container, shPath, "-c", loginScript, "sh", provider.Env,
		"--silent", "--show-error", "--output", "/dev/null", "--write-out", "%{http_code}",
		"--max-time", strconv.Itoa(int(loginTimeout.Seconds())),
		"--variable", "%"+provider.Env,
		"--expand-header", check.Header+": "+check.Scheme+"{{"+provider.Env+"}}",
	)
	for _, header := range check.Fixed {
		args = append(args, "--header", header)
	}
	result, err := c.runner.Run(ctx, "docker", append(args, check.URL)...)
	answer := strings.TrimSpace(result.Stdout)
	status, parseErr := strconv.Atoi(answer)
	var exit *command.ExitError
	switch {
	case err == nil && answer == loginMissing:
		return ng.LoginReply{Missing: true}, nil
	case err == nil && parseErr == nil:
		return ng.LoginReply{Status: status}, nil
	// curl writes 000 when no answer came, and exits with why.
	case errors.As(err, &exit) && answer == "000":
		return ng.LoginReply{Saw: result.Complaint(exit)}, nil
	case err == nil:
		// What curl wrote is the agent's to shape, so none of it is repeated.
		err = errors.New("curl wrote something other than a status")
	}
	return ng.LoginReply{}, fmt.Errorf("check the %s login in %s: %w", provider.ID, container, result.Explain(err))
}

func (d containerDetail) health() ng.ContainerHealth {
	if d.State.Health == nil {
		return ng.HealthNone
	}
	return ng.ContainerHealth(d.State.Health.Status)
}
