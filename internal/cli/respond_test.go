package cli

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

func TestRespondDiagnosed_OnlyAnErrorStopsTheRun(t *testing.T) {
	stopped := errors.New("the run was stopped")
	tests := []struct {
		name     string
		severity ng.Severity
		wantCode int
	}{
		{name: "a warning alone succeeds", severity: ng.SeverityWarning, wantCode: exitOK},
		{name: "an error fails", severity: ng.SeverityError, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diagnostics := []ng.Diagnostic{{Severity: tt.severity, Summary: "summary", Detail: "detail"}}
			root := newRootCommand(App{})
			root.AddCommand(&cobra.Command{
				Use:  "diagnose",
				Args: noArgs,
				RunE: func(cmd *cobra.Command, _ []string) error {
					return respondDiagnosed(cmd, nil, diagnostics, false, stopped, func(out io.Writer) error {
						return writeText(out, "printed\n")
					})
				},
			})
			var stdout, stderr bytes.Buffer

			code := execute(t.Context(), root, []string{"diagnose"}, &stdout, &stderr)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d; stderr %q", code, tt.wantCode, stderr.String())
			}
			if stdout.String() != "printed\n" {
				t.Errorf("stdout = %q, want what the command printed", stdout.String())
			}
		})
	}
}
