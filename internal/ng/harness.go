package ng

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"time"
)

var (
	harnessID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	keyRest   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	envName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

const addHarness = "ng harness add "

// noSuchHarness says ng has no harness by an ID that the settings file or the user gave.
func noSuchHarness(id string) string {
	return fmt.Sprintf("ng has no harness named %q", id)
}

// IsHarnessID reports whether id has the shape of a harness ID, which is written into config.toml as it is.
func IsHarnessID(id string) bool {
	return harnessID.MatchString(id)
}

// Harness is a coding agent program that ng runs agents with, and the providers it logs in to.
type Harness interface {
	// ID names the harness in config.toml and in the Keychain, and never changes.
	ID() string
	// Name is how the harness is shown to the user.
	Name() string
	// Providers is each model provider the harness can log in to.
	Providers() []Provider
	// Install is the Dockerfile lines that put one pinned version of the harness in the agent image.
	Install() string
	// Launch is how the harness runs in a new agent's container.
	Launch(input LaunchInput) Launch
	// Conversation is where the harness saves the conversation of an agent that runs in dir, and how ng reads it.
	Conversation(dir string) Conversation
	// Prompt is what the harness's prompt holds and was not sent, read from its screen as captured with its styles.
	Prompt(screen string) Prompt
	// StashKey sets a draft aside until the next prompt is sent, and is empty when the harness can lose or send one. Launch binds it.
	StashKey() Key
}

// AgentHome is the home of the user every agent runs as, in its container.
const AgentHome = "/home/agent"

// InHome is a full path in an agent's container as a path under AgentHome, and whether it is one: the home itself is not.
func InHome(full string) (string, bool) {
	inHome, ok := strings.CutPrefix(path.Clean(full), AgentHome+"/")
	if !ok {
		return "", false
	}
	return inHome, ok
}

// StatusFile is where a harness writes how far it got, from its own hook or plugin. It writes HarnessReady once it is up.
// The file outlives a stop, so a start removes it before it waits for the harness.
// Its folder is root's and sticky, so the agent can replace the file but never remove the folder.
const StatusFile = "/var/lib/ng/status"

// TicketStartedFile is there once a start told the tracker work on the agent's ticket has begun, so no later start tells it again.
// It sits beside StatusFile, and outlives a stop as it does.
const TicketStartedFile = "/var/lib/ng/ticket-started"

// CameUpFile is there once a start resumes a harness that came up before, so a resume cut short is resumed again and never started afresh.
// It sits beside StatusFile, and outlives a stop as it does.
const CameUpFile = "/var/lib/ng/came-up"

// ActivityFile is where ng-base's activity program saves what the harness signals it is doing, as an Activity in JSON.
// It outlives a stop, and has a folder of its own, because each change replaces it and a start copies StatusFile's folder whole.
const ActivityFile = "/var/lib/ng-activity/activity"

// AgentStatus is what an agent's container holds of how far its harness and its ticket got.
type AgentStatus struct {
	// Harness is what the harness last wrote to StatusFile, and is empty when it wrote nothing.
	Harness string
	// SaidAt is when it wrote that, and zero when it wrote nothing.
	SaidAt time.Time
	// CameUp means CameUpFile is there.
	CameUp bool
	// TicketStarted means TicketStartedFile is there.
	TicketStarted bool
}

// LaunchInput is what a harness is told about the agent it runs.
type LaunchInput struct {
	// Model is passed to the harness as it is. Empty means the harness's own default.
	Model string
	// Prompt is the text of the agent's kind.
	Prompt string
	// Dir is where the harness runs, a folder under AgentHome and never AgentHome itself.
	Dir string
	// Args follow every flag ng passes the harness, when it starts and when it resumes.
	Args []string
	// HasHubToken means the container holds its hub's address in HubEnv and its own token in HubTokenEnv, so the harness connects to the hub.
	// A harness's config names both variables, so the token is in no file.
	HasHubToken bool
	// Opening is the first message the harness is sent as it starts, and never as it resumes. It is empty for an agent that waits for the user to say what its work is.
	Opening string
}

//go:embed opening.txt
var opening string

// Opening is the first message sent to the harness of an agent that already has its work: one fixed line, never the work's text.
func Opening() string {
	return strings.TrimSpace(opening)
}

// Launch is how a harness runs in an agent's container.
// It holds no credential: each one reaches the harness in the variable its provider's Env names.
type Launch struct {
	// Dir is the folder both commands run in, the one the harness's files are written for.
	Dir string
	// Start runs the harness for the first time.
	Start []string
	// Resume runs the harness on the conversation it had, and runs it fresh when it had none.
	Resume []string
	// Env is set in the harness's own process, under what the settings file sets there. It holds no secret.
	Env map[string]string
	// Files are written once, when the agent is created.
	Files []AgentFile
}

// AgentFile is a file in an agent's home.
type AgentFile struct {
	// Path is under AgentHome, written with slashes.
	Path    string
	Content string
}

// Provider is a model provider a harness logs in to, and the credential the user makes for it. ng never runs the harness to log in.
type Provider struct {
	// ID names the provider in the Keychain, and never changes.
	ID string
	// Env names the environment variable that carries the credential into an agent.
	Env string
	// Directions says how the user makes the credential, as lines to show them.
	Directions string
	// Credential is what the credential is, as the user is told it: "an API key for openai".
	Credential string
	// Prefix starts every credential, and Rest matches all that follows it. A nil Rest takes one or more letters, digits, - and _.
	Prefix string
	Rest   *regexp.Regexp
	// Mistakes are credentials of another kind that Prefix and Rest would let through.
	Mistakes []Mistake
	// LoginCheck proves, from inside an agent, that the provider accepts the credential.
	LoginCheck LoginCheck
}

// Mistake is a credential of the wrong kind, told apart by how it starts.
type Mistake struct {
	Prefix string
	// Why tells the user what they pasted instead.
	Why string
}

// Check says why credential is not one the provider takes, and is nil when it is. It never repeats the credential.
func (p Provider) Check(credential Secret) error {
	value := credential.Reveal()
	for _, mistake := range p.Mistakes {
		if strings.HasPrefix(value, mistake.Prefix) {
			return errors.New(mistake.Why)
		}
	}
	pattern := p.Rest
	if pattern == nil {
		pattern = keyRest
	}
	rest, found := strings.CutPrefix(value, p.Prefix)
	if !found || !pattern.MatchString(rest) {
		return fmt.Errorf("it is not %s, which starts with %s and holds only letters, digits, - and _", p.Credential, p.Prefix)
	}
	return nil
}

// JSONFile is the file at filePath that holds content as JSON, which a harness reads as its own config.
// It panics on content JSON cannot hold, which only a harness's own code can pass.
func JSONFile(filePath string, content any) AgentFile {
	text, err := json.MarshalIndent(content, "", "  ")
	if err != nil {
		panic(fmt.Sprintf("ng: %s cannot be written as JSON: %v", filePath, err))
	}
	return AgentFile{Path: filePath, Content: string(text) + "\n"}
}

// ReadyFile is the file at filePath that makes a harness write HarnessReady to StatusFile once it is up.
// text is the harness's own hook or plugin, a template that names {{.StatusFile}}, {{.StatusDir}} and {{.Ready}}.
// It panics on a template that cannot be filled, which only a harness's own code can pass.
func ReadyFile(filePath, text string) AgentFile {
	status := map[string]string{"StatusFile": StatusFile, "StatusDir": path.Dir(StatusFile), "Ready": string(HarnessReady)}
	content, err := fill(filePath, text, status, nil)
	if err != nil {
		panic(fmt.Sprintf("ng: %s cannot be filled: %v", filePath, err))
	}
	return AgentFile{Path: filePath, Content: content}
}

// fill fills the placeholders of text, a Go template named name, from data, once check, when it is not nil, accepts the parsed template.
// A placeholder data lacks is an error: a struct's own fields already fail, and missingkey makes a map's fail too.
func fill(name, text string, data any, check func(*template.Template) error) (string, error) {
	parsed, err := template.New(name).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err //nolint:wrapcheck // the template's error names the file and the line
	}
	if check != nil {
		if err := check(parsed); err != nil {
			return "", err
		}
	}
	filled := capped{limit: maxFilled}
	if err := parsed.Execute(&filled, data); err != nil {
		return "", err //nolint:wrapcheck // the template's error names the file and the line
	}
	return filled.String(), nil
}

// maxFilled keeps a template from a repo, which may loop, from filling the Mac's memory; ng's own fill far less.
const maxFilled = 256 << 10

var errTooLong = errors.New("it fills to more than 256 KiB")

// capped is a builder that fails once it would hold more than limit bytes.
type capped struct {
	strings.Builder
	limit int
}

func (c *capped) Write(p []byte) (int, error) {
	if c.Len()+len(p) > c.limit {
		return 0, errTooLong
	}
	return c.Builder.Write(p) //nolint:wrapcheck // a Builder never fails, so there is nothing to wrap
}

// HarnessIDs is the ID of each harness, in order.
func HarnessIDs(harnesses []Harness) []string {
	ids := make([]string, 0, len(harnesses))
	for _, h := range harnesses {
		ids = append(ids, h.ID())
	}
	return ids
}

// FindHarness returns the harness with the ID id.
func FindHarness(harnesses []Harness, id string) (Harness, bool) {
	for _, h := range harnesses {
		if h.ID() == id {
			return h, true
		}
	}
	return nil, false
}

// ProviderIDs is the ID of each of harness's providers.
func ProviderIDs(harness Harness) []string {
	var ids []string
	for _, p := range harness.Providers() {
		ids = append(ids, p.ID)
	}
	return ids
}

// FindProvider returns harness's provider with the ID id.
func FindProvider(harness Harness, id string) (Provider, bool) {
	for _, p := range harness.Providers() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// LoginAccount names the Keychain entry that holds a harness's login to one provider.
func LoginAccount(harness, provider string) string {
	return harness + "." + provider
}

// IsEnvName reports whether name can name an environment variable, so that NAME=value never reads as an option or ends the name early.
func IsEnvName(name string) bool {
	return envName.MatchString(name)
}

// HasNUL reports whether text holds a NUL, which no process's arguments or environment can.
func HasNUL(text string) bool {
	return strings.Contains(text, "\x00")
}

// HarnessSettings is what the settings file says about one harness, for every agent of it.
type HarnessSettings struct {
	// DefaultModel is empty when the harness picks its own model.
	DefaultModel string
	// Args follow every flag ng passes the harness.
	Args []string
	// Env is set in the harness's own process. It holds no secret.
	Env map[string]string
}

// refusedEnv refuses an env that sets a variable a secret travels in, one of secrets, or HubEnv, naming the first by name.
// A login's variable set in the harness's process would replace the Keychain's login there while ng's login check still tested the container's.
func (s HarnessSettings) refusedEnv(id string, secrets []string) *Diagnostic {
	for _, name := range slices.Sorted(maps.Keys(s.Env)) {
		var holds, why string
		switch {
		case name == HubEnv:
			holds, why = "which says where the hub is", "the harness would send its hub token there"
		case slices.Contains(secrets, name):
			holds, why = "which a login travels in", "a login reaches an agent only from the Keychain, so env holds no secret"
		default:
			continue
		}
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "The env of " + id + " sets " + name + ", " + holds,
			Detail:   why,
			Fix:      "remove harness." + id + ".env." + name + " from config.toml",
		}
	}
	return nil
}

// HarnessRun is one run of a harness in an agent's container.
type HarnessRun struct {
	// Dir is the folder it runs in.
	Dir string
	// Command is its launch's Start or Resume.
	Command []string
	// Env is set in its process, over its container's.
	Env map[string]string
}

// SecretEnv is every variable ng gives an agent a secret in: the git token, the hub token, and each login of each harness.
func SecretEnv(harnesses ...Harness) []string {
	names := []string{GitTokenEnv, HubTokenEnv}
	for _, harness := range harnesses {
		for _, provider := range harness.Providers() {
			names = append(names, provider.Env)
		}
	}
	return names
}
