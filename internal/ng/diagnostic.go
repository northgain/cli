// Package ng holds ng's domain: pure types and rules, with no I/O.
package ng

// Severity says whether a diagnostic stops the work.
type Severity string

// The severities a diagnostic can have.
const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Reason is why a diagnostic was raised. Code branches on it, never on the text.
type Reason string

// The reasons a diagnostic can carry.
const (
	ReasonNotFound         Reason = "NotFound"
	ReasonNotRunning       Reason = "NotRunning"
	ReasonNotAuthenticated Reason = "NotAuthenticated"
)

// Diagnostic is one problem as the user sees it: what is wrong, what was seen, and the command that fixes it.
type Diagnostic struct {
	Severity Severity
	Reason   Reason
	Summary  string
	Detail   string
	Fix      string
}
