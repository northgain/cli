package ng

import "fmt"

// ShippedState is how a file ng ships compares to its copy on this Mac.
type ShippedState string

// The states a shipped file can be in. The zero value is ShippedMissing.
const (
	ShippedMissing ShippedState = ""
	ShippedCurrent ShippedState = "current"
	// ShippedOutdated means the file is one an older ng shipped, and the user never edited it.
	// A retired file in this state is one ng no longer ships.
	ShippedOutdated ShippedState = "outdated"
	// ShippedEdited means the user changed the file, so it is theirs and ng leaves it alone.
	ShippedEdited ShippedState = "edited"
)

// ShippedAction is what ng does to a file it ships.
type ShippedAction string

// The actions ng takes on a file it ships by itself.
const (
	// ShippedWrite writes a file that is missing.
	ShippedWrite ShippedAction = "write"
	// ShippedUpdate replaces a file an older ng wrote, and the user never edited, with the one ng ships now.
	ShippedUpdate ShippedAction = "update"
	// ShippedRemove removes a file an older ng wrote, and the user never edited, that ng no longer ships.
	ShippedRemove ShippedAction = "remove"
)

// KindSetupAction is the setup action that does what a says to a kind file, in the words setup reports.
// It panics on an action ng does not have, since that is a programmer error.
func (a ShippedAction) KindSetupAction() SetupAction {
	switch a {
	case ShippedWrite:
		return WriteKindFile
	case ShippedUpdate:
		return UpdateKindFile
	case ShippedRemove:
		return RemoveKindFile
	}
	panic(fmt.Sprintf("ng: no setup action for the shipped action %q", a))
}

// ShippedFile is one file ng ships for the user to edit, such as the worker's prompt or a tracker's script.
type ShippedFile struct {
	// Name is the file under the folder ng copies it to, written with slashes, such as worker/prompt.md under agents.
	Name  string
	Path  string
	State ShippedState
	// Retired means ng shipped the file once and ships it no more, so a copy the user never edited is removed.
	Retired bool
	// Problem says why ng cannot use the file, and is empty when it can.
	Problem string
	// Applied is what this run did to the file, and is empty when it did nothing.
	Applied ShippedAction
}

// Action is what ng does to the file by itself: it writes a missing one, updates an outdated one, and removes an outdated one it no longer ships.
// A file the user edited, or one ng cannot use, is left alone.
func (f ShippedFile) Action() (action ShippedAction, needed bool) {
	switch {
	case f.Problem != "" || f.Gone():
		return "", false
	case f.Retired && f.State == ShippedOutdated:
		return ShippedRemove, true
	case f.State == ShippedMissing:
		return ShippedWrite, true
	case f.State == ShippedOutdated:
		return ShippedUpdate, true
	}
	return "", false
}

// Gone reports whether the file is one ng no longer ships, and this Mac has no copy, so there is nothing to say of it.
func (f ShippedFile) Gone() bool {
	return f.Retired && f.State == ShippedMissing && f.Problem == ""
}
