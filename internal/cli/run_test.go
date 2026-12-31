package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestRun_Run(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		runErr   error
		wantCode int
	}{
		{name: "it says it runs, and a stop is no failure", args: []string{"run"}, wantCode: exitOK},
		{name: "a second one is refused", args: []string{"run"}, runErr: errors.New("ng run is already running, and only one runs at a time"), wantCode: exitError},
		{name: "it takes no argument", args: []string{"run", "now"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			run := func(ctx context.Context, running func()) error {
				if tt.runErr != nil {
					return tt.runErr
				}
				running()
				stop()
				return ctx.Err()
			}
			var stdout, stderr bytes.Buffer

			code := App{Stdout: &stdout, Stderr: &stderr, Runner: run}.Run(ctx, tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
