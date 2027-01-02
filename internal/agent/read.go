package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/northgain/cli/internal/ng"
)

const (
	// readTimeout bounds one read: a conversation's, or one repo's changes.
	readTimeout = 20 * time.Second
	// copyTimeout bounds copying what one read needs into a reader.
	copyTimeout = time.Minute
	// mostCopyBytes is the most a reader is given to read: a saved conversation, or a repo with its history.
	mostCopyBytes = 512 << 20
	// mostPrinted is the most bytes a read prints, below what ng keeps of a process's output.
	mostPrinted = 768 << 10
)

// Readers runs a read in an agent, or in a container made from its image only to read, so a stopped agent is never started.
type Readers interface {
	Read(ctx context.Context, spec ng.ReadSpec) (string, error)
	CreateReader(ctx context.Context, spec ng.ReaderSpec) error
	CopyIn(ctx context.Context, spec ng.CopySpec) (ng.Copied, error)
	RunReader(ctx context.Context, name string) (string, error)
}

// ReaderCleanup finds an agent's readers by their labels and removes them, so no copy of what ng read of it stays behind.
type ReaderCleanup interface {
	Readers(ctx context.Context, labels map[string]string) ([]ng.Reader, error)
	RemoveReader(ctx context.Context, name string) error
}

// Inspector reads what an agent's container holds that a read needs: the secrets ng gave it, and the image it was made from.
type Inspector interface {
	GivenSecrets
	ImageOf(ctx context.Context, container string) (string, error)
}

// Reading is what Logs, Diff and Remove share: finding the agent, the secrets to redact, and running a read in it or in a reader.
type Reading struct {
	Kinds      Kinds
	Containers Containers
	Readers    Readers
	Cleanup    ReaderCleanup
	Inspector  Inspector
	// Requests and Hub are used only for an orchestrator's request.
	Requests Requests
	Hub      ng.Hub
	// Harnesses is every harness ng supports, each of whose logins is redacted.
	Harnesses []ng.Harness
	// Now is the time, which tells a reader an ng that ended left behind.
	Now func() time.Time
}

// readTarget is an agent found to read, how to read it, the secrets to take out of what it prints, and, read in a reader, its image.
type readTarget struct {
	agent   ng.Agent
	route   ng.ReadRoute
	secrets []ng.Secret
	image   string
}

// find is the agent named target and how to read it, or the diagnostic that says why it cannot be read.
// request is the orchestrator's that asks to read its worker, and nil for a read of the user's.
func (r Reading) find(ctx context.Context, target string, request *ng.HubRequest) (readTarget, []ng.Diagnostic, error) {
	if request != nil {
		return r.findFor(ctx, *request)
	}
	found, state, refused, err := findLabelled(ctx, r.Kinds, r.Containers, target)
	if err != nil || refused != nil {
		return readTarget{}, listed(refused), err
	}
	return r.prepare(ctx, found, state)
}

// findFor takes no lock, so a read never waits behind a long start of its worker. refuseReplaced makes up for it once the read is done.
func (r Reading) findFor(ctx context.Context, request ng.HubRequest) (readTarget, []ng.Diagnostic, error) {
	found, _, container, err := findAgent(ctx, r.Containers, request.Worker)
	if err != nil {
		return readTarget{}, nil, err
	}
	standing, err := begin(ctx, r.Requests, r.Hub, request, ng.WorkerRun{Started: container.Started, Running: container.State.Up()})
	if err != nil {
		return readTarget{}, nil, err
	}
	if refused := standing.Refused(request, found, container.State != ng.ContainerMissing); refused != nil {
		return readTarget{}, listed(refused), nil
	}
	return r.prepare(ctx, found, container.State)
}

// refuseReplaced refuses what request read of its worker when another agent took the worker's name meanwhile, since it may be that one's.
// One the user took back meanwhile needs no look here: the hub refused the request as the worker moved, and keeps no second answer.
// A read of the user's, whose request is nil, and one that found no agent to read hold nothing to refuse.
func (r Reading) refuseReplaced(ctx context.Context, request *ng.HubRequest, read ng.Agent) (*ng.Diagnostic, error) {
	if request == nil || read.Target == "" {
		return nil, nil
	}
	now, _, _, err := findAgent(ctx, r.Containers, request.Worker)
	if err != nil {
		return nil, err
	}
	if now.HubToken != read.HubToken {
		return ng.NotYourWorker(request.Worker), nil
	}
	return nil, nil
}

// prepare is how to read an agent that was found, or the diagnostic that says why it cannot be read.
// For one read in a reader it also removes the readers an ng that ended left behind, once for the whole run.
func (r Reading) prepare(ctx context.Context, found ng.Agent, state ng.ContainerState) (readTarget, []ng.Diagnostic, error) {
	route, refused := ng.ReadRouteOf(found, state)
	if refused != nil {
		return readTarget{}, listed(refused), nil
	}
	secrets, err := r.Inspector.GivenSecrets(ctx, found.Container(), ng.SecretEnv(r.Harnesses...))
	if err != nil {
		return readTarget{}, nil, err //nolint:wrapcheck // the adapter names the container
	}
	read := readTarget{agent: found, route: route, secrets: secrets}
	if route == ng.ReadInAgent {
		return read, nil, nil
	}
	if read.image, err = r.Inspector.ImageOf(ctx, found.Container()); err != nil {
		return readTarget{}, nil, err //nolint:wrapcheck // the adapter names the container
	}
	stale := func(reader ng.Reader) bool { return ng.ReaderStale(reader.Created, r.Now()) }
	return read, removeReaders(ctx, r.Cleanup, read.agent, read.secrets, stale), nil
}

// toCopy is the folder a reader needs, what of it to keep, and whether a read may still run on a copy cut short.
type toCopy struct {
	folder string
	keep   []string
	// mayCut says whether a read still runs on a copy cut at a path, as a repo's does while its history is whole; nil runs none.
	mayCut func(cutAt string) bool
	// tooLarge names what is too large, in the diagnostic of a copy cut where no read can run.
	tooLarge string
}

// run runs read in the agent, or copies into a reader and runs it there, and returns what it printed and where the copy was cut.
// A copy cut where no read can run is a diagnostic that stops the read. A reader is removed once read, also when ctx was cancelled.
// Every error has the agent's secrets replaced, since what a read prints when it fails may hold them.
func (r Reading) run(ctx context.Context, found readTarget, read ng.ReadSpec, copying toCopy) (printed, cutAt string, diagnostics []ng.Diagnostic, err error) {
	defer func() { err = redacted(err, found.secrets) }()
	if found.route == ng.ReadInAgent {
		readCtx, cancel := context.WithTimeout(ctx, readTimeout)
		defer cancel()
		printed, err = r.Readers.Read(readCtx, read)
		return printed, "", nil, err //nolint:wrapcheck // the adapter names the container
	}
	suffix, err := readerSuffix()
	if err != nil {
		return "", "", nil, err
	}
	name := found.agent.ReaderContainer(suffix)
	// A create that failed may still have made the reader, so it is removed whatever happens next.
	defer func() {
		diagnostics = append(diagnostics, removeReader(ctx, r.Cleanup, found.agent, found.secrets, name)...)
	}()
	spec := ng.ReaderSpec{Name: name, Image: found.image, Labels: found.agent.ReaderLabels(), Dir: read.Dir, Command: read.Command}
	if err := r.Readers.CreateReader(ctx, spec); err != nil {
		return "", "", nil, err //nolint:wrapcheck // the adapter names the reader
	}
	copyCtx, cancel := context.WithTimeout(ctx, copyTimeout)
	defer cancel()
	left, err := r.Readers.CopyIn(copyCtx, ng.CopySpec{
		From: found.agent.Container(), To: name, Folder: copying.folder, Keep: copying.keep, Most: mostCopyBytes,
	})
	switch {
	case err != nil:
		return "", "", nil, err //nolint:wrapcheck // the adapter names the containers
	case left.CutAt != "" && (copying.mayCut == nil || !copying.mayCut(left.CutAt)):
		return "", "", []ng.Diagnostic{tooLargeToCopy(found.agent, ng.SeverityError, "The "+copying.tooLarge+" of "+found.agent.Named()+" is too large to read while it is stopped")}, nil
	}
	readCtx, cancelRead := context.WithTimeout(ctx, readTimeout)
	defer cancelRead()
	printed, err = r.Readers.RunReader(readCtx, name)
	return printed, left.CutAt, nil, err //nolint:wrapcheck // the adapter names the reader
}

// notCopied is why the files of a clone whose copy was cut are not known: those past the limit are missing from the reader, so git would count them as deleted.
const notCopied = "its files are too large to copy while the agent is stopped"

type cloneOutput struct {
	printed string
	// filesCut means the clone's history was copied whole and its files were not.
	filesCut bool
	// unread is why the clone could not be read, and nil when it was.
	unread *ng.Diagnostic
	// warnings is what else went wrong, such as a reader left behind.
	warnings []ng.Diagnostic
}

func (r Reading) clone(ctx context.Context, found readTarget, clone ng.Clone, command []string) cloneOutput {
	unread := func(detail string) *ng.Diagnostic {
		problem := repoUnread(clone, detail)
		return &problem
	}
	folder, ok := ng.InHome(clone.Dir)
	if !ok {
		return cloneOutput{unread: unread(clone.Dir + " is not in the agent's home")}
	}
	read := ng.ReadSpec{Container: found.agent.Container(), Dir: clone.Dir, Command: command}
	copying := toCopy{folder: folder, mayCut: ng.HistoryCopied, tooLarge: "history of " + clone.Repo.Name}
	printed, cutAt, diagnostics, err := r.run(ctx, found, read, copying)
	result := cloneOutput{printed: printed, filesCut: cutAt != "", warnings: diagnostics}
	switch cannot := lacksProgram(found.agent, "repos", err); {
	case cannot != nil:
		result.unread = cannot
	case err != nil:
		result.unread = unread(err.Error())
	default:
		if stopped, failed := ng.StoppedBy(diagnostics); failed {
			result.unread = &stopped
			result.warnings = slices.DeleteFunc(diagnostics, func(d ng.Diagnostic) bool { return d.Severity == ng.SeverityError })
		}
	}
	return result
}

func repoUnread(clone ng.Clone, detail string) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "ng could not read the changes in " + clone.Repo.Name,
		Detail:   detail,
	}
}

// removeReaders removes each reader of agent that picked chooses, each with a context of its own,
// so a run cancelled with Ctrl-C leaves no copy of the agent behind.
func removeReaders(ctx context.Context, cleanup ReaderCleanup, agent ng.Agent, secrets []ng.Secret, picked func(ng.Reader) bool) []ng.Diagnostic {
	readers, err := cleanup.Readers(ctx, agent.ReaderLabels())
	if err != nil {
		return []ng.Diagnostic{{
			Severity: ng.SeverityWarning,
			Reason:   ng.ReasonListFailed,
			Summary:  "ng could not look for readers of " + agent.Named() + " an earlier ng left behind",
			Detail:   ng.Redact(err.Error(), secrets),
		}}
	}
	var diagnostics []ng.Diagnostic
	for _, reader := range readers {
		if picked(reader) {
			diagnostics = append(diagnostics, removeReader(ctx, cleanup, agent, secrets, reader.Name)...)
		}
	}
	return diagnostics
}

func removeReader(ctx context.Context, cleanup ReaderCleanup, agent ng.Agent, secrets []ng.Secret, name string) []ng.Diagnostic {
	removing, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := cleanup.RemoveReader(removing, name); err != nil {
		return []ng.Diagnostic{{
			Severity: ng.SeverityWarning,
			Reason:   ng.ReasonCheckFailed,
			Summary:  name + " may still be there, holding a copy of what ng read of " + agent.Named(),
			Detail:   ng.Redact(err.Error(), secrets),
			Fix:      "docker container rm --force " + name,
		}}
	}
	return nil
}

// redactedError is an error whose words have an agent's secrets replaced, and that still matches what it wraps.
type redactedError struct {
	err  error
	text string
}

func (e redactedError) Error() string { return e.text }
func (e redactedError) Unwrap() error { return e.err }

func redacted(err error, secrets []ng.Secret) error {
	if err == nil {
		return nil
	}
	return redactedError{err: err, text: ng.Redact(err.Error(), secrets)}
}

// readerSuffix tells apart readers made at once, by this ng or another.
func readerSuffix() (string, error) {
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("name a reader: %w", err)
	}
	return hex.EncodeToString(random), nil
}

// lacksProgram is the diagnostic for a read that failed because the agent's image lacks a program it needs, and nil for any other failure.
func lacksProgram(agent ng.Agent, what string, err error) *ng.Diagnostic {
	if !errors.Is(err, ng.ErrLacksProgram) {
		return nil
	}
	cannot := agent.CannotRead(what)
	return &cannot
}

// tooLargeToCopy says a stopped agent holds more than ng copies to read it, and that a start reads it in place.
func tooLargeToCopy(agent ng.Agent, severity ng.Severity, summary string) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: severity,
		Reason:   ng.ReasonTooLarge,
		Summary:  summary,
		Detail:   "a stopped agent is read from a copy, and ng copies at most " + strconv.Itoa(mostCopyBytes>>20) + " MiB",
		Fix:      agent.StartCommand() + ", then run this again",
	}
}
