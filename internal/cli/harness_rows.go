package cli

import (
	"strconv"

	"github.com/northgain/cli/internal/ng"
)

// loginRow is one row of a list of logins. Login is nil for a harness this ng does not support, whose providers it does not know.
type loginRow struct {
	Harness ng.HarnessFound
	Login   *ng.LoginFound
}

// loginRows is a row for each provider's login of each harness, and one row with no login for a harness this ng does not support.
func loginRows(harnesses []ng.HarnessFound) []loginRow {
	var rows []loginRow
	for _, harness := range harnesses {
		if !harness.Supported() {
			rows = append(rows, loginRow{Harness: harness})
			continue
		}
		for i := range harness.Logins {
			rows = append(rows, loginRow{Harness: harness, Login: &harness.Logins[i]})
		}
	}
	return rows
}

// defaultMark is a * for the default harness, and a space for any other, so a column of marks is always one character wide.
func defaultMark(harness ng.HarnessFound) string {
	if harness.Default {
		return "*"
	}
	return " "
}

// markDefault puts the default harness's mark after its name, for a list with no column for it.
func markDefault(name string, harness ng.HarnessFound) string {
	if harness.Default {
		return name + " " + defaultMark(harness)
	}
	return name
}

// notSupported is what every list shows for a harness this ng does not support.
const notSupported = "not supported by this ng"

// unsupportedID is the ID config.toml holds, quoted unless it is a plain ID, because a tab or line end in it would fake a row.
func unsupportedID(id string) string {
	if !ng.IsHarnessID(id) {
		return strconv.Quote(id)
	}
	return id
}

// shownName is how a list of harness names shows one: its name, or for a harness ng does not support, its ID.
func shownName(harness ng.HarnessFound) string {
	if !harness.Supported() {
		return unsupportedID(harness.ID)
	}
	return harness.Name
}
