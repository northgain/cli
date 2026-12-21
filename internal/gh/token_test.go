package gh

import (
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
)

func TestToken_IsWhatGhPrintsForTheHost(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "gho_s3cret\n"}, nil)}

	token, err := New(runner).Token(t.Context(), "github.com")

	want := []string{"gh", "auth", "token", "--hostname", "github.com"}
	if err != nil || token.Reveal() != "gho_s3cret" || !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("Token() = %v, %v after %q, want gho_s3cret after %q", token, err, runner.Calls[0].Command(), want)
	}
}

func TestToken_FailsWithGhsReasonOrWhenItPrintsNone(t *testing.T) {
	tests := []struct {
		name   string
		result command.Result
		err    error
		want   string
	}{
		{
			name:   "gh signed in to no account for the host",
			result: command.Result{Stderr: "no oauth token found for example.com\n"},
			err:    &command.ExitError{Name: "gh", Code: 1},
			want:   "no oauth token found for example.com",
		},
		{
			name: "gh printed nothing",
			want: "gh printed none",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(tt.result, tt.err)}

			_, err := New(runner).Token(t.Context(), "example.com")

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Token() = %v, want an error saying %q", err, tt.want)
			}
		})
	}
}
