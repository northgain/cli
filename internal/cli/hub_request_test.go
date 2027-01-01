package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func TestRun_HubRequests(t *testing.T) {
	request := agenttest.Asked(ng.RequestStart)
	other := strings.Repeat("f", len(request.Key))
	hash := ng.HashToken(ng.NewSecret("a token")).String()
	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "take prints the request", args: []string{"take", request.Key}, wantCode: exitOK},
		{name: "take of one that is not open fails", args: []string{"take", other}, wantCode: exitError},
		{name: "take refuses what is no key", args: []string{"take", "--", "--store"}, wantCode: exitError},
		{name: "begin prints how it stands", args: []string{"begin", request.Key, "--last-run", "2027-01-01T09:00:00.000000001Z", "--running"}, wantCode: exitOK},
		{name: "begin of one that is not open fails", args: []string{"begin", other}, wantCode: exitError},
		{name: "begin refuses what is no time", args: []string{"begin", request.Key, "--last-run", "yesterday"}, wantCode: exitError},
		{name: "link says the worker is linked", args: []string{"link", request.Key, "--token-hash", hash}, wantCode: exitOK},
		{name: "link says the hub refused", args: []string{"link", other, "--token-hash", hash}, wantCode: exitOK},
		{name: "link needs a hash", args: []string{"link", request.Key}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &hubStore{request: request}
			var stdout, stderr bytes.Buffer
			app := hubApp(&stdout, &stderr, &agenttest.Docker{}, &agenttest.Hubs{}, agenttest.Hub(), ngtest.KeptGoing())
			app.Hub.Open = store.open

			code := app.Run(t.Context(), append([]string{"hub", "request", tt.args[0], "--store", "/data/hub.db"}, tt.args[1:]...))

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestHubRequestAnswer_KeepsOnlyAnAnswerItCanRead(t *testing.T) {
	answer := ng.RequestAnswer{Said: "Started worker scratch."}.Encode()
	for input, want := range map[string]string{answer: answer, "": "", `{"said":1}`: ""} {
		store := &hubStore{request: agenttest.Asked(ng.RequestStart)}
		cmd := newHubRequestAnswerCommand(store.open, func() time.Time { return time.Unix(1, 0) })
		cmd.SetArgs([]string{store.request.Key, "--store", "/data/hub.db"})
		cmd.SetIn(strings.NewReader(input))
		cmd.SilenceErrors, cmd.SilenceUsage = true, true

		err := cmd.ExecuteContext(t.Context())

		if (err != nil) != (want == "") || store.request.Answer != want {
			t.Errorf("answering with %q = %v, keeping %q, want %q", input, err, store.request.Answer, want)
		}
	}
}
