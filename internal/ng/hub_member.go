package ng

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"time"
)

// HubTokenEnv is the variable that holds an agent's own token for the hub, which the hub knows it by.
const HubTokenEnv = "NG_HUB_TOKEN"

// HubEnv is the variable that holds the address and port of the agent's hub, which its firewall lets it reach.
const HubEnv = "NG_HUB"

// HubServer is what each harness calls the hub among its MCP servers, unlike any name a repo's own config is likely to give one.
const HubServer = "ng-hub"

// MostHubCall is how long a harness waits for one hub tool. A tool may start an agent, whose images may have to be built first.
const MostHubCall = time.Hour

// TokenHash is all ng keeps of an agent's hub token outside its container. A token is long and random, so one fast hash keeps it from being read back.
type TokenHash [sha256.Size]byte

// HashToken is the hash of an agent's hub token.
func HashToken(token Secret) TokenHash {
	return sha256.Sum256([]byte(token.Reveal()))
}

// String is the hash in lowercase hex, as a label and the hub's commands carry it.
func (h TokenHash) String() string {
	return hex.EncodeToString(h[:])
}

// IsZero reports whether no token was hashed, as for an agent made before ng had a hub.
func (h TokenHash) IsZero() bool {
	return h == TokenHash{}
}

// ParseTokenHash reads what String writes, and nothing else.
func ParseTokenHash(text string) (TokenHash, bool) {
	var h TokenHash
	if len(text) != hex.EncodedLen(len(h)) {
		return TokenHash{}, false
	}
	if _, err := hex.Decode(h[:], []byte(text)); err != nil || h.String() != text {
		return TokenHash{}, false
	}
	return h, true
}

// MarshalText writes the hash as ParseTokenHash reads it.
func (h TokenHash) MarshalText() ([]byte, error) {
	return []byte(h.String()), nil
}

// UnmarshalText reads the hash as ParseTokenHash does.
func (h *TokenHash) UnmarshalText(text []byte) error {
	parsed, ok := ParseTokenHash(string(text))
	if !ok {
		return errors.New("a token's hash is 64 lowercase hex digits")
	}
	*h = parsed
	return nil
}

// HubMembers is what this ng's hub knows of agents, and the agents Docker holds that were made to reach it.
type HubMembers struct {
	Known []HubAgent
	Made  []HubAgent
	// Running is every agent of Made whose container runs.
	Running []Agent
}

// Plan is which agents the hub is to know, and which it is to forget: one whose container is gone, or one made again with another token or role.
func (m HubMembers) Plan() (join, leave []HubAgent) {
	for _, made := range m.Made {
		if !slices.Contains(m.Known, made) {
			join = append(join, made)
		}
	}
	for _, known := range m.Known {
		if !slices.Contains(m.Made, known) {
			leave = append(leave, known)
		}
	}
	return join, leave
}

// differ reports whether the hub knows other agents than Docker holds for it.
func (m HubMembers) differ() bool {
	join, leave := m.Plan()
	return len(join) > 0 || len(leave) > 0
}

// HubMembersOf is what this hub knows, beside every agent among containers made to reach it, each in the role its kind gives it.
func (h Hub) HubMembersOf(known []HubAgent, containers []AgentContainer) HubMembers {
	members := HubMembers{Known: known}
	for _, c := range containers {
		agent, ok := AgentFromLabels(c.Labels)
		if !ok || agent.Container() != c.Name || !agent.Reaches(h.Container) {
			continue
		}
		members.Made = append(members.Made, agent.HubAgent())
		if c.State == ContainerRunning {
			members.Running = append(members.Running, agent)
		}
	}
	return members
}

// JoinedLate warns of an agent the hub is told of while its container already runs, and is nil for any other.
// Its harness may have been refused by the hub, or found none, and may not try again until it is started again.
func (m HubMembers) JoinedLate(joined HubAgent) *Diagnostic {
	i := slices.IndexFunc(m.Running, func(a Agent) bool { return a.HubAgent() == joined })
	if i < 0 {
		return nil
	}
	agent := m.Running[i]
	return &Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonOutdated,
		Summary:  "The harness of " + agent.Named() + " may have started without the hub's tools",
		Detail:   "The hub did not know the agent until now, and a harness may not try the hub again until it is started again.",
		Fix:      agent.StopCommand() + ", then " + agent.StartCommand(),
	}
}

// joinHub makes the agent known to this ng's hub when the hub was down or does not know it, and has the hub forget any agent whose container is gone.
// An agent made before ng had a hub, or for another ng's, is only warned of: its token was set when its container was made.
func (p StartPlan) joinHub(found StartSnapshot) StartPlan {
	creates := slices.Contains(p.Actions, CreateContainer)
	if problem := p.Agent.cannotJoin(found.Hub); !creates && problem != nil {
		p.Warnings = append(p.Warnings, *problem)
		return p
	}
	// A new agent is always synced, so a hub ng cannot tell yet is warned of. Only an agent already made needs what the hub knows.
	if !creates && !found.HubDown {
		if !found.HubRead {
			return StartPlan{Agent: p.Agent, ReadHubMembers: true}
		}
		if found.HubMembers == nil || !found.HubMembers.differ() {
			return p
		}
	}
	p.Actions = insertAfterLast(p.Actions, []StartAction{BuildBaseImage, BuildKindImage, CreateNetwork, EnsureHub, CreateContainer}, SyncHub)
	return p
}

// HubAgent is what a hub knows of the agent: its target, the role its kind gives it, and its token's hash.
func (a Agent) HubAgent() HubAgent {
	return HubAgent{Target: a.Target, Role: RoleOf(a.Kind), TokenHash: a.HubToken}
}

// Reaches reports whether the agent was made to reach hub, with a token of its own.
func (a Agent) Reaches(hub string) bool {
	return a.Hub == hub && a.HasHubToken()
}

// HasHubToken reports whether the agent was made with a token for a hub, this ng's or another's.
func (a Agent) HasHubToken() bool {
	return !a.HubToken.IsZero()
}

func (a Agent) cannotJoin(hub string) *Diagnostic {
	switch {
	case !a.HasHubToken():
		return &Diagnostic{
			Severity: SeverityWarning,
			Reason:   ReasonOutdated,
			Summary:  a.Named() + " was made before ng had a hub, so it cannot reach it",
			Detail:   "An agent's token for the hub is set when its container is made. It works as before without the hub.",
			Fix:      a.RemoveCommand() + ", then " + a.StartCommand(),
		}
	case a.Hub != hub:
		return &Diagnostic{
			Severity: SeverityWarning,
			Reason:   ReasonOutdated,
			Summary:  a.Named() + " reaches the hub " + Printable(a.Hub) + ", not this ng's " + hub,
			Detail:   "Another ng made it, and makes it known to its own hub.",
			Fix:      a.RemoveCommand() + ", then " + a.StartCommand(),
		}
	}
	return nil
}

// Unjoinable is why ng can neither ask nor change what the hub knows, and nil when the hub is Joinable.
func (h Hub) Unjoinable(c HubContainer) *Diagnostic {
	if h.Joinable(c) {
		return nil
	}
	why := Diagnostic{Reason: ReasonNotRunning, Summary: "The hub cannot be asked", Fix: "ng hub status"}
	if problem := h.Report(c).Problem; problem != nil {
		why = *problem
	}
	why.Severity = SeverityError
	return &why
}

// Joinable reports whether the hub's container runs this ng's image, so ng may change which agents it knows. One still starting may.
func (h Hub) Joinable(c HubContainer) bool {
	return c.State == ContainerRunning && c.Image == h.Image.Tag()
}
