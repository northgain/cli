package ng

import "slices"

// TicketChildren is every ticket under an orchestrator's own, at any depth, for that orchestrator.
type TicketChildren struct {
	Ticket   string       `json:"ticket"`
	Children []ChildShown `json:"children"`
	// Left is how many more there are, past what an answer holds.
	Left int `json:"left,omitempty"`
}

// ChildShown is one ticket under an orchestrator's, and what it waits for, which a closed one never does.
type ChildShown struct {
	Ticket string `json:"ticket"`
	Title  string `json:"title"`
	Open   bool   `json:"open"`
	Parent string `json:"parent"`
	// WaitsFor is its blockers under the same ticket that are open.
	WaitsFor []string `json:"waits_for,omitempty"`
	// MayWaitFor is its blockers elsewhere, of which a tracker's reply does not say whether they are open.
	MayWaitFor []string `json:"may_wait_for,omitempty"`
}

// ChildrenOf is children, in their tracker's order, as an answer holds them.
func ChildrenOf(ticket Ticket, children []TicketChild) *TicketChildren {
	open := map[string]bool{}
	for _, child := range children {
		open[child.Ticket] = child.Open
	}
	shown := TicketChildren{Ticket: ticket.String(), Children: make([]ChildShown, 0, len(children))}
	for _, child := range children {
		one := ChildShown{Ticket: child.Ticket, Title: child.Title, Open: child.Open, Parent: child.Parent}
		for _, blocker := range child.Blockers {
			isOpen, listed := open[blocker]
			switch {
			case !child.Open:
			case !listed:
				one.MayWaitFor = append(one.MayWaitFor, blocker)
			case isOpen:
				one.WaitsFor = append(one.WaitsFor, blocker)
			}
		}
		shown.Children = append(shown.Children, one)
	}
	return &shown
}

// short leaves children out until the rest take at most mostRead, the closed ones first, since those need no work.
func (c TicketChildren) short() TicketChildren {
	all := c.Children
	c.Children = []ChildShown{}
	room, kept := mostRead-len(encoded(c)), make([]bool, len(all))
	for _, open := range []bool{true, false} {
		for i, child := range all {
			if size := len(encoded(child)) + 1; child.Open == open && size <= room {
				room, kept[i] = room-size, true
			}
		}
	}
	for i, child := range all {
		if kept[i] {
			c.Children = append(c.Children, child)
		}
	}
	c.Left += len(all) - len(c.Children)
	return c
}

// OwnChildrenUnread says the tracker of an orchestrator's own ticket could not give its children. seed is that tracker as ng ships it, and nil for one ng ships not.
func OwnChildrenUnread(on TicketOn, seed *TrackerSeed) Diagnostic {
	unread := Diagnostic{Severity: SeverityError, Reason: ReasonCheckFailed, Summary: on.Tracker.Tracker + " could not give the children of " + on.Ticket.String()}
	if seed != nil && slices.Contains([]SeedState{SeedOutdated, SeedNotInstalled}, seed.State()) {
		unread.Summary += ", and that tracker is " + string(seed.State()) + " on the user's Mac"
	}
	return unread
}

// NoTracker says that no tracker file defines the prefix of an orchestrator's own ticket any more.
func NoTracker(ticket Ticket) Diagnostic {
	return Diagnostic{
		Severity: SeverityError, Reason: ReasonNotFound, Summary: "No tracker file defines the prefix " + ticket.Prefix + " any more, so ng cannot ask for the children of " + ticket.String(),
		Fix: "tell the user, who can put the tracker file back",
	}
}
