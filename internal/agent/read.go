package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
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
	RemoveReader(ctx context.Context, name string) error
}

// ReaderList finds readers by their labels.
type ReaderList interface {
	Readers(ctx context.Context, labels map[string]string) ([]ng.Reader, error)
}

// Secrets reads the values of the variables ng gave an agent its secrets in.
type Secrets interface {
	GivenSecrets(ctx context.Context, container string, names []string) ([]ng.Secret, error)
}

// reading is what Logs and Diff share: finding the agent, the secrets to redact, and running a read in it or in a reader.
type reading struct {
	Kinds      Kinds
	Containers Containers
	Readers    Readers
	ReaderList ReaderList
	Secrets    Secrets
	// Harnesses is every harness ng supports, each of whose logins is redacted.
	Harnesses []ng.Harness
	// Now is the time, which tells a reader an ng that ended left behind.
	Now func() time.Time
}

// readable is an agent found to read, how to read it, and the secrets to take out of what it prints.
type readable struct {
	agent   ng.Agent
	route   ng.ReadRoute
	secrets []ng.Secret
}

// find is the agent named target and how to read it, or the diagnostic that says why it cannot be read.
func (r reading) find(ctx context.Context, target string) (readable, *ng.Diagnostic, error) {
	found, state, refused, err := findLabelled(ctx, r.Kinds, r.Containers, target)
	if err != nil || refused != nil {
		return readable{}, refused, err
	}
	route, refused := ng.ReadRouteOf(found, state)
	if refused != nil {
		return readable{}, refused, nil
	}
	secrets, err := r.Secrets.GivenSecrets(ctx, found.Container(), ng.SecretEnv(r.Harnesses...))
	if err != nil {
		return readable{}, nil, err //nolint:wrapcheck // the adapter names the container
	}
	return readable{agent: found, route: route, secrets: secrets}, nil, nil
}

// copied is a folder a reader needs, and what to say when the copy left some of it out.
type copied struct {
	folder string
	keep   []string
}

// run runs read in the agent, or copies folder into a reader and runs it there, and returns what it printed and what the copy left out.
// A reader is removed once read, also when ctx was cancelled; one that could not be is a diagnostic.
func (r reading) run(ctx context.Context, found readable, read ng.ReadSpec, folder copied) (printed string, left ng.Copied, diagnostics []ng.Diagnostic, err error) {
	if found.route == ng.ReadInAgent {
		reading, cancel := context.WithTimeout(ctx, readTimeout)
		defer cancel()
		printed, err = r.Readers.Read(reading, read)
		return printed, ng.Copied{}, nil, err //nolint:wrapcheck // the adapter names the container
	}
	diagnostics = r.removeStale(ctx, found.agent)
	suffix, err := readerSuffix()
	if err != nil {
		return "", ng.Copied{}, diagnostics, err
	}
	name := found.agent.ReaderContainer(suffix)
	// A create that failed may still have made the reader, so it is removed whatever happens next.
	defer func() { diagnostics = append(diagnostics, r.remove(ctx, found.agent, name)...) }()
	spec := ng.ReaderSpec{Agent: found.agent.Container(), Name: name, Labels: found.agent.ReaderLabels(), Read: read}
	if err := r.Readers.CreateReader(ctx, spec); err != nil {
		return "", ng.Copied{}, diagnostics, err //nolint:wrapcheck // the adapter names the reader
	}
	copying, cancel := context.WithTimeout(ctx, copyTimeout)
	defer cancel()
	left, err = r.Readers.CopyIn(copying, ng.CopySpec{
		From: found.agent.Container(), To: name, Folder: folder.folder, Keep: folder.keep, Most: mostCopyBytes,
	})
	if err != nil || left.CutAt != "" && !folder.cutAllowed(left) {
		return "", left, diagnostics, err //nolint:wrapcheck // the adapter names the containers
	}
	reading, cancelRead := context.WithTimeout(ctx, readTimeout)
	defer cancelRead()
	printed, err = r.Readers.RunReader(reading, name)
	return printed, left, diagnostics, err //nolint:wrapcheck // the adapter names the reader
}

// cutAllowed reports whether a read can still run on a copy cut where left says. Only a repo's working tree may be cut.
func (c copied) cutAllowed(left ng.Copied) bool {
	return c.keep == nil && !ng.InGit(left.CutAt)
}

// remove removes the reader, with a context of its own, so a read cancelled with Ctrl-C leaves no copy of the agent behind.
func (r reading) remove(ctx context.Context, agent ng.Agent, name string) []ng.Diagnostic {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := r.Readers.RemoveReader(cleanup, name); err != nil {
		return []ng.Diagnostic{readerLeft(agent, name, err)}
	}
	return nil
}

// removeStale removes the readers of agent an ng that ended left behind, which hold a copy of what it read.
func (r reading) removeStale(ctx context.Context, agent ng.Agent) []ng.Diagnostic {
	readers, err := r.ReaderList.Readers(ctx, agent.ReaderLabels())
	if err != nil {
		return []ng.Diagnostic{{Severity: ng.SeverityWarning, Reason: ng.ReasonListFailed, Summary: "ng could not look for readers of " + agent.Named() + " an earlier ng left behind", Detail: err.Error()}}
	}
	var diagnostics []ng.Diagnostic
	for _, reader := range readers {
		if ng.ReaderStale(reader.Created, r.Now()) {
			diagnostics = append(diagnostics, r.remove(ctx, agent, reader.Name)...)
		}
	}
	return diagnostics
}

func readerLeft(agent ng.Agent, name string, err error) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  name + " may still be there, holding a copy of what ng read of " + agent.Named(),
		Detail:   err.Error(),
		Fix:      "docker container rm --force " + name,
	}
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

// copyLimit says why what a stopped agent holds may be too large to read.
func copyLimit() string {
	return "a stopped agent is read from a copy, and ng copies at most " + strconv.Itoa(mostCopyBytes>>20) + " MiB"
}
