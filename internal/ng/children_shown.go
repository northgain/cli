package ng

// ChildrenShown is every ticket under an orchestrator's own, at any depth, for that orchestrator.
type ChildrenShown struct {
	Ticket   string       `json:"ticket"`
	Children []ChildShown `json:"children"`
	// Left is how many more there are, past what an answer holds, and LeftOpen how many of those are open.
	Left     int `json:"left,omitempty"`
	LeftOpen int `json:"left_open,omitempty"`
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
func ChildrenOf(ticket Ticket, children []TicketChild) *ChildrenShown {
	open := map[string]bool{}
	for _, child := range children {
		open[child.Ticket] = child.Open
	}
	shown := ChildrenShown{Ticket: ticket.String(), Children: make([]ChildShown, 0, len(children))}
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

// short leaves children out until the rest take at most mostRead. It keeps a closed one only beside every open one, since open ones are the work to do.
func (c ChildrenShown) short() ChildrenShown {
	all, left := c.Children, map[bool]int{true: c.LeftOpen, false: c.Left - c.LeftOpen}
	// The counts take the most room they can while the rest is measured.
	c.Children, c.Left, c.LeftOpen = []ChildShown{}, c.Left+len(all), c.LeftOpen+len(all)
	room, kept := mostRead-len(encoded(c)), make([]bool, len(all))
	for _, open := range []bool{true, false} {
		for i, child := range all {
			if child.Open != open {
				continue
			}
			size := len(encoded(child)) + 1
			if size > room || !open && left[true] > 0 {
				left[open]++
				continue
			}
			room, kept[i] = room-size, true
		}
	}
	for i, child := range all {
		if kept[i] {
			c.Children = append(c.Children, child)
		}
	}
	c.Left, c.LeftOpen = left[true]+left[false], left[true]
	return c
}

// OwnChildrenUnread says the tracker of an orchestrator's own ticket could not give its children, and whether that is because it is not installed, or may be since it is outdated, as seed says.
func OwnChildrenUnread(on TicketOn, seed *TrackerSeed, installed bool) Diagnostic {
	unread := childrenUnread(on)
	switch {
	case !installed:
		unread.Summary += ", since that tracker is not installed on the user's Mac"
	case TrackerOutdated(seed) != nil:
		unread.Summary += ", and that tracker is outdated on the user's Mac"
	}
	return unread
}

// OwnTrackerUnread is problem, which kept a start from telling whether its target is a ticket, as it is for an orchestrator whose ticket is known.
func OwnTrackerUnread(ticket Ticket, problem Diagnostic) Diagnostic {
	return Diagnostic{
		Severity: problem.Severity, Reason: problem.Reason, Summary: "ng could not read the tracker files of one repo or more, so it cannot ask for the children of " + ticket.String(),
		Detail: problem.Summary + ": " + problem.Detail,
	}
}

// NoTracker says that no tracker file defines the prefix of an orchestrator's own ticket any more.
func NoTracker(ticket Ticket) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError, Reason: ReasonNotFound, Summary: "No tracker file defines the prefix " + ticket.Prefix + " any more, so ng cannot ask for the children of " + ticket.String(),
		Fix: "tell the user, who can put the tracker file back",
	}
}
