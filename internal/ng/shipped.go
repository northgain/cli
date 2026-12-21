package ng

// ShippedState is how a file ng ships compares to its copy on this Mac.
type ShippedState string

// The states a shipped file can be in. The zero value is ShippedMissing.
const (
	ShippedMissing ShippedState = ""
	ShippedCurrent ShippedState = "current"
	// ShippedOutdated means the file is one an older ng shipped, and the user never edited it.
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
)

// KindSetupAction is the setup action that does what a says to a kind file, in the words setup reports.
func (a ShippedAction) KindSetupAction() SetupAction {
	if a == ShippedUpdate {
		return UpdateKindFile
	}
	return WriteKindFile
}

// ShippedFile is one file ng ships for the user to edit, such as the worker's prompt or a tracker's script.
type ShippedFile struct {
	// Name is the file under the folder ng copies it to, written with slashes, such as worker/prompt.md under agents.
	Name  string
	Path  string
	State ShippedState
	// Problem says why ng cannot use the file, and is empty when it can.
	Problem string
	// Applied is what this run did to the file, and is empty when it did nothing.
	Applied ShippedAction
}

// Action is what ng does to the file by itself: it writes a missing one and updates an outdated one.
// A file the user edited, or one ng cannot use, is left alone.
func (f ShippedFile) Action() (action ShippedAction, needed bool) {
	switch {
	case f.Problem != "":
		return "", false
	case f.State == ShippedMissing:
		return ShippedWrite, true
	case f.State == ShippedOutdated:
		return ShippedUpdate, true
	}
	return "", false
}
