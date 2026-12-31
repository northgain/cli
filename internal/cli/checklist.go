package cli

import (
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// checklistText is the checklist, then every item that is not ok, warnings included, so the user sees each fix.
// allOK is its last line when nothing is open.
func checklistText(checks []ng.Check, color bool, allOK string) string {
	var text strings.Builder
	writeChecklist(&text, checks, color)
	for _, check := range ng.NotOK(checks) {
		text.WriteString("\n")
		writeDiagnostic(&text, check.Diagnostic)
	}
	if len(ng.OpenChecks(checks)) == 0 {
		text.WriteString("\n" + allOK + "\n")
	}
	return text.String()
}

func writeChecklist(text *strings.Builder, checks []ng.Check, color bool) {
	widths := map[string]int{}
	for _, check := range checks {
		widths[check.Group] = max(widths[check.Group], len(check.Name))
	}
	group := ""
	for _, check := range checks {
		indent := "  "
		if check.Group != "" {
			if check.Group != group {
				text.WriteString("  " + check.Group + "\n")
			}
			indent = "    "
		}
		group = check.Group
		width := widths[check.Group]
		switch {
		case check.State != ng.CheckOK:
			fmt.Fprintf(text, "%s%s %-*s   %s\n", indent, checkMark(false, color), width, check.Name, check.State)
		case check.Wrote != "":
			fmt.Fprintf(text, "%s%s %-*s   wrote %s\n", indent, checkMark(true, color), width, check.Name, check.Wrote)
		case check.Removed != "":
			fmt.Fprintf(text, "%s%s %-*s   removed %s, which ng no longer ships\n", indent, checkMark(true, color), width, check.Name, check.Removed)
		case len(check.LoggedIn) > 0:
			fmt.Fprintf(text, "%s%s %-*s   logged in to %s\n", indent, checkMark(true, color), width, check.Name, strings.Join(check.LoggedIn, ", "))
		case check.Default != "":
			fmt.Fprintf(text, "%s%s %-*s   %s\n", indent, checkMark(true, color), width, check.Name, unsupportedID(check.Default))
		default:
			text.WriteString(indent + checkMark(true, color) + " " + check.Name + "\n")
		}
	}
}

// checkJSON is one line of a checklist as JSON. Its diagnostic is there only when the line is not ok.
type checkJSON struct {
	Name       string         `json:"name"`
	Group      string         `json:"group,omitempty"`
	State      ng.CheckState  `json:"state"`
	LoggedIn   []string       `json:"logged_in,omitempty"`
	Wrote      string         `json:"wrote,omitempty"`
	Removed    string         `json:"removed,omitempty"`
	Default    string         `json:"default,omitempty"`
	Diagnostic *ng.Diagnostic `json:"diagnostic,omitempty"`
}

func newCheckJSON(check ng.Check) checkJSON {
	item := checkJSON{
		Name: check.Name, Group: check.Group, State: check.State,
		LoggedIn: check.LoggedIn, Wrote: check.Wrote, Removed: check.Removed, Default: check.Default,
	}
	if check.State != ng.CheckOK {
		item.Diagnostic = &check.Diagnostic
	}
	return item
}

// newChecksJSON is every line of a checklist as JSON, never null.
func newChecksJSON(checks []ng.Check) []checkJSON {
	items := make([]checkJSON, 0, len(checks))
	for _, check := range checks {
		items = append(items, newCheckJSON(check))
	}
	return items
}
