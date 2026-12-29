package ng

import "testing"

func TestStopped(t *testing.T) {
	warning := Diagnostic{Severity: SeverityWarning}
	failure := Diagnostic{Severity: SeverityError}
	tests := []struct {
		name        string
		diagnostics []Diagnostic
		want        bool
	}{
		{name: "none did not stop the work", want: false},
		{name: "a warning alone did not stop the work", diagnostics: []Diagnostic{warning}, want: false},
		{name: "an error stopped the work", diagnostics: []Diagnostic{warning, failure}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Stopped(tt.diagnostics); got != tt.want {
				t.Errorf("Stopped = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStoppedBy_IsTheFirstErrorWhateverWarningsCameBefore(t *testing.T) {
	warning := Diagnostic{Severity: SeverityWarning, Summary: "warned"}
	first, second := Diagnostic{Severity: SeverityError, Summary: "first"}, Diagnostic{Severity: SeverityError, Summary: "second"}

	if got, stopped := StoppedBy([]Diagnostic{warning, first, second}); !stopped || got.Summary != "first" {
		t.Errorf("StoppedBy = %q, %t, want first, true", got.Summary, stopped)
	}
	if _, stopped := StoppedBy([]Diagnostic{warning}); stopped {
		t.Error("a warning alone stopped the run")
	}
}
