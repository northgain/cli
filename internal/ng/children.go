package ng

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// TicketChild is one ticket under another, at any depth, as a tracker's script says of it.
// Ticket, Parent and each of Blockers are a ticket of the root's prefix, or the https address of an item the tracker has elsewhere.
type TicketChild struct {
	Ticket   string
	Title    string
	Open     bool
	Parent   string
	Blockers []string
}

type childReply struct {
	Ticket   *string   `json:"ticket"`
	Title    *string   `json:"title"`
	Open     *bool     `json:"open"`
	Parent   *string   `json:"parent"`
	Blockers *[]string `json:"blockers"`
}

type childrenReply struct {
	Children *[]childReply `json:"children"`
}

// ParseChildrenReply reads what a tracker's script prints for children of root: one JSON object whose children is every ticket under root.
// Each reference is checked, since an orchestrator is handed them, and the whole is checked to be one tree under root. An error completes "the reply".
func ParseChildrenReply(root Ticket, reply []byte) ([]TicketChild, error) {
	var got childrenReply
	if err := decodeReply(reply, &got); err != nil {
		return nil, err
	}
	if got.Children == nil {
		return nil, errors.New("has no children")
	}
	children := make([]TicketChild, 0, len(*got.Children))
	listed := map[string]bool{}
	for _, entry := range *got.Children {
		child, err := entry.child(root)
		if err != nil {
			return nil, err
		}
		switch {
		case child.Ticket == root.String():
			return nil, fmt.Errorf("lists %s as its own child", root)
		case listed[child.Ticket]:
			return nil, fmt.Errorf("lists %s twice", child.Ticket)
		}
		listed[child.Ticket] = true
		children = append(children, child)
	}
	for _, child := range children {
		if child.Parent != root.String() && !listed[child.Parent] {
			return nil, fmt.Errorf("says %s has the parent %s, which it does not list", child.Ticket, child.Parent)
		}
	}
	return children, nil
}

func (r childReply) child(root Ticket) (TicketChild, error) {
	if r.Ticket == nil {
		return TicketChild{}, errors.New("has a child with no ticket")
	}
	ticket := *r.Ticket
	if err := checkChildRef(root, ticket); err != nil {
		return TicketChild{}, err
	}
	switch {
	case r.Title == nil:
		return TicketChild{}, fmt.Errorf("says %s has no title", ticket)
	case strings.TrimSpace(*r.Title) == "":
		return TicketChild{}, fmt.Errorf("says %s has an empty title", ticket)
	case r.Open == nil:
		return TicketChild{}, fmt.Errorf("says %s has no open", ticket)
	case r.Parent == nil:
		return TicketChild{}, fmt.Errorf("says %s has no parent", ticket)
	case r.Blockers == nil:
		return TicketChild{}, fmt.Errorf("says %s has no blockers", ticket)
	}
	refs := append([]string{*r.Parent}, *r.Blockers...)
	for _, ref := range refs {
		if err := checkChildRef(root, ref); err != nil {
			return TicketChild{}, err
		}
	}
	// The title comes from whoever wrote the ticket, and must not drive the terminal it is shown on.
	return TicketChild{Ticket: ticket, Title: safeTitle(*r.Title), Open: *r.Open, Parent: *r.Parent, Blockers: *r.Blockers}, nil
}

// checkChildRef refuses a reference that is neither a ticket of root's prefix nor an https address that holds no credentials, space or control character.
func checkChildRef(root Ticket, ref string) error {
	if ticket, ok := ParseTicket(ref); ok && ticket.Prefix == root.Prefix {
		return nil
	}
	refused := fmt.Errorf("names %q, which is neither a ticket of %s nor an https address", ref, root.Prefix)
	rest, https := strings.CutPrefix(ref, "https://")
	host, _, _ := strings.Cut(rest, "/")
	if !https || host == "" || CheckAddress(ref) != nil ||
		strings.ContainsFunc(ref, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return refused
	}
	return nil
}

// KindPick is the kind ng picks for a new agent on a ticket named with no kind, and why: how many of its direct children are open.
type KindPick struct {
	Ticket Ticket
	Kind   string
	Open   int
}

// PickKind picks an orchestrator for a ticket with an open direct child, and a worker for one with none.
func PickKind(ticket Ticket, children []TicketChild) KindPick {
	pick := KindPick{Ticket: ticket, Kind: WorkerKind}
	for _, child := range children {
		if child.Open && child.Parent == ticket.String() {
			pick.Open++
		}
	}
	if pick.Open > 0 {
		pick.Kind = OrchestratorKind
	}
	return pick
}

// OpenChildren says how many direct children of the ticket are open, as "3 open child tickets".
func (p KindPick) OpenChildren() string {
	switch p.Open {
	case 0:
		return "no open child tickets"
	case 1:
		return "1 open child ticket"
	}
	return strconv.Itoa(p.Open) + " open child tickets"
}

// Words says which kind was picked and why, and for an orchestrator how to start a worker instead.
func (p KindPick) Words() string {
	article := "a"
	if p.Kind == OrchestratorKind {
		article = "an"
	}
	words := p.Ticket.String() + " has " + p.OpenChildren() + ", so this starts " + article + " " + p.Kind + "."
	if p.Kind == OrchestratorKind {
		words += " To start a worker instead: " + Agent{Target: p.Ticket.String(), Kind: WorkerKind}.StartCommand()
	}
	return words
}

// NeedsKind refuses a start on a name that names no kind, since ng picks a kind only for a ticket.
// A target in a ticket's shape is a name only because no tracker file defines its prefix, and it says so.
func NeedsKind(target string) Diagnostic {
	var why string
	if shaped, ok := ParseTicket(target); ok {
		why = "no tracker file defines the prefix " + shaped.Prefix
	}
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  target + " is a name, and a name needs its kind",
		Detail:   why,
		Fix:      "ng start <kind> " + target,
	}
}

// ChildrenUnread stops a start whose ticket's children could not be read, so its kind cannot be picked, saying how to name the kind,
// and how to give the script the children command when seed says it may lack it.
func ChildrenUnread(on TicketOn, seed *TrackerSeed) Diagnostic {
	target := on.Ticket.String()
	fix := "name the kind: " + Agent{Target: target, Kind: WorkerKind}.StartCommand() + " or " + Agent{Target: target, Kind: OrchestratorKind}.StartCommand()
	switch {
	case seed == nil:
		fix += ", or add the children command to the " + on.Tracker.Tracker + " tracker's script"
	case seed.State() == SeedOutdated:
		fix += ", or update the tracker: " + installTrackerFix
	case seed.State() == SeedEdited:
		fix += ", or add the children command to the script you edited in " + seed.Dir
	}
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonCheckFailed,
		Summary:  on.Tracker.Tracker + " could not give the children of " + target + ", so ng cannot pick the agent's kind",
		Fix:      fix,
	}
}
