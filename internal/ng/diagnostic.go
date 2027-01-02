// Package ng holds ng's domain: pure types and rules, with no I/O.
package ng

import "slices"

// Severity says whether a diagnostic stops the work.
type Severity string

// The severities a diagnostic can have.
const (
	// SeverityError marks a diagnostic that stops the work.
	SeverityError Severity = "error"
	// SeverityWarning marks a diagnostic about something optional, which leaves the work possible.
	SeverityWarning Severity = "warning"
)

// Reason is why a diagnostic was raised. Code branches on it, never on the text.
type Reason string

// The reasons a diagnostic can carry.
const (
	ReasonNotFound         Reason = "NotFound"
	ReasonAlreadyExists    Reason = "AlreadyExists"
	ReasonNotRunning       Reason = "NotRunning"
	ReasonNotAuthenticated Reason = "NotAuthenticated"
	ReasonUnusable         Reason = "Unusable"
	ReasonOutdated         Reason = "Outdated"
	// ReasonTooLarge means a stopped agent holds more than ng copies to read it, so it is read only while it runs.
	ReasonTooLarge Reason = "TooLarge"
	// ReasonCheckFailed means ng could not find out, so the cause is not known.
	ReasonCheckFailed Reason = "CheckFailed"
	// ReasonListFailed means Docker answers, and still could not list the agents.
	ReasonListFailed Reason = "ListFailed"
	// The reasons an orchestrator may not start a worker of its own.
	ReasonLimitReached  Reason = "LimitReached"
	ReasonStoppedByUser Reason = "StoppedByUser"
	ReasonLosesWork     Reason = "LosesWork"
	// ReasonWaitsForUser means the user has to say yes to what an orchestrator asked, and ReasonDeclined that they said no.
	ReasonWaitsForUser Reason = "WaitsForUser"
	ReasonDeclined     Reason = "Declined"
	// The reasons an agent is not woken for a message it has.
	ReasonUnsentText     Reason = "UnsentText"
	ReasonPromptNotFound Reason = "PromptNotFound"
	ReasonScrolledBack   Reason = "ScrolledBack"
	ReasonWakeFailed     Reason = "WakeFailed"
)

// Diagnostic is one problem as the user sees it: what is wrong, what was seen, and the command that fixes it.
// Fix is empty when ng knows no command that would.
type Diagnostic struct {
	Severity Severity `json:"severity"`
	Reason   Reason   `json:"reason"`
	Summary  string   `json:"summary"`
	Detail   string   `json:"detail"`
	Fix      string   `json:"fix"`
}

// Stopped reports whether one of the diagnostics stopped the work.
func Stopped(diagnostics []Diagnostic) bool {
	_, stopped := StoppedBy(diagnostics)
	return stopped
}

// StoppedBy is the first error among a run's diagnostics, which stopped it, and stopped is false when there is none.
func StoppedBy(diagnostics []Diagnostic) (by Diagnostic, stopped bool) {
	at := slices.IndexFunc(diagnostics, func(d Diagnostic) bool { return d.Severity == SeverityError })
	if at < 0 {
		return Diagnostic{}, false
	}
	return diagnostics[at], true
}
