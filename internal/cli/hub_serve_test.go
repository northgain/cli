package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestRun_HubServe(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		serveErr error

		wantCode  int
		wantServe *HubServeInput
	}{
		{name: "it says where it listens, then that it stopped", args: []string{"hub", "serve", "--store", "/data/hub.db"},
			wantCode: exitOK, wantServe: &HubServeInput{Listen: defaultHubAddress(), Store: "/data/hub.db"}},
		{name: "it listens where it is told", args: []string{"hub", "serve", "--store", "/data/hub.db", "--listen", "127.0.0.1:9000"},
			wantCode: exitOK, wantServe: &HubServeInput{Listen: "127.0.0.1:9000", Store: "/data/hub.db"}},
		{name: "a hub that cannot serve fails saying why", args: []string{"hub", "serve", "--store", "/data/hub.db"},
			serveErr: errors.New("listen tcp 127.0.0.1:7878: bind: address already in use"), wantCode: exitError,
			wantServe: &HubServeInput{Listen: defaultHubAddress(), Store: "/data/hub.db"}},
		{name: "it needs a store", args: []string{"hub", "serve"}, wantCode: exitError},
		{name: "it takes no argument", args: []string{"hub", "serve", "now", "--store", "/data/hub.db"}, wantCode: exitError},
		{name: "hub with no subcommand prints its help", args: []string{"hub"}, wantCode: exitOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var served *HubServeInput
			serve := func(_ context.Context, in HubServeInput, serving func(string)) error {
				served = &in
				if tt.serveErr != nil {
					return tt.serveErr
				}
				serving("127.0.0.1:7878")
				return nil
			}
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Hub: Hub{Serve: serve}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if (served == nil) != (tt.wantServe == nil) || (served != nil && *served != *tt.wantServe) {
				t.Errorf("served %+v, want %+v", served, tt.wantServe)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
