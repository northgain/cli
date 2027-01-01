package ng

import (
	"slices"
	"strings"
	"testing"
)

// loginHarness is a harness with the providers named, each refusing a credential with 401.
type loginHarness []string

func (loginHarness) ID() string                       { return "kit" }
func (loginHarness) Name() string                     { return "Kit" }
func (loginHarness) Install() string                  { return "" }
func (loginHarness) Launch(LaunchInput) Launch        { return Launch{} }
func (loginHarness) Conversation(string) Conversation { return Conversation{} }
func (loginHarness) Prompt(string) Prompt             { return Prompt{} }
func (loginHarness) StashKey() Key                    { return "" }
func (h loginHarness) Providers() []Provider {
	var providers []Provider
	for _, id := range h {
		providers = append(providers, Provider{ID: id, Env: strings.ToUpper(id) + "_TOKEN", LoginCheck: LoginCheck{Refused: []int{401}}})
	}
	return providers
}

func TestCheckedLogins(t *testing.T) {
	tests := []struct {
		name      string
		harness   loginHarness
		model     string
		want      []string
		wantNamed bool
	}{
		{name: "a harness with one provider names it, whatever the model", harness: loginHarness{"acme"}, model: "small", want: []string{"acme"}, wantNamed: true},
		{name: "a model before a slash names its provider", harness: loginHarness{"acme", "beta"}, model: "beta/large", want: []string{"beta"}, wantNamed: true},
		{name: "no model checks every provider", harness: loginHarness{"acme", "beta"}, want: []string{"acme", "beta"}},
		{name: "a model with no provider checks every provider", harness: loginHarness{"acme", "beta"}, model: "large", want: []string{"acme", "beta"}},
		{name: "a model naming a provider the harness lacks checks every provider", harness: loginHarness{"acme", "beta"}, model: "gamma/large", want: []string{"acme", "beta"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			providers, named := CheckedLogins(tt.harness, tt.model)

			var got []string
			for _, p := range providers {
				got = append(got, p.ID)
			}
			if !slices.Equal(got, tt.want) || named != tt.wantNamed {
				t.Errorf("CheckedLogins() = %q, %t, want %q, %t", got, named, tt.want, tt.wantNamed)
			}
		})
	}
}

func TestAgentLoginProblem(t *testing.T) {
	alice := Agent{Target: "alice", Kind: "worker"}
	again := "worker alice keeps the logins it was made with: after logging in, remove it with ng rm alice and start it again"
	tests := []struct {
		name    string
		harness loginHarness
		reply   LoginReply
		named   bool
		want    *Diagnostic
	}{
		{name: "an accepted login is no problem", harness: loginHarness{"acme"}, reply: LoginReply{Status: 200}, named: true},
		{
			name: "a refused login fails the start, naming the harness and the provider", harness: loginHarness{"acme"}, reply: LoginReply{Status: 401}, named: true,
			want: &Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "The acme login of Kit was refused", Detail: "acme answered 401; " + again, Fix: "ng harness login kit",
			},
		},
		{
			name: "a harness with several providers names the provider to log in to", harness: loginHarness{"acme", "beta"}, reply: LoginReply{Status: 401},
			want: &Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "The acme login of Kit was refused", Detail: "acme answered 401; " + again, Fix: "ng harness login kit acme",
			},
		},
		{
			name: "a missing login the model needs fails the start", harness: loginHarness{"acme", "beta"}, reply: LoginReply{Missing: true}, named: true,
			want: &Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "worker alice has no acme login for Kit, which its model needs", Detail: again, Fix: "ng harness login kit acme",
			},
		},
		{name: "a missing login the model may not need is no problem", harness: loginHarness{"acme", "beta"}, reply: LoginReply{Missing: true}},
		{
			name: "no answer is a warning that says why", harness: loginHarness{"acme"}, reply: LoginReply{Saw: "curl: (6) Could not resolve host"}, named: true,
			want: &Diagnostic{
				Severity: SeverityWarning, Reason: ReasonCheckFailed,
				Summary: "The acme login of Kit could not be checked", Detail: "curl: (6) Could not resolve host, so the agent may work once acme can be reached",
			},
		},
		{
			name: "what curl said is shown without its control characters", harness: loginHarness{"acme"}, reply: LoginReply{Saw: "curl: \x1b[2Jfailed"}, named: true,
			want: &Diagnostic{
				Severity: SeverityWarning, Reason: ReasonCheckFailed,
				Summary: "The acme login of Kit could not be checked", Detail: "curl: [2Jfailed, so the agent may work once acme can be reached",
			},
		},
		{
			name: "a status the provider does not refuse with is a warning", harness: loginHarness{"acme"}, reply: LoginReply{Status: 403}, named: true,
			want: &Diagnostic{
				Severity: SeverityWarning, Reason: ReasonCheckFailed,
				Summary: "The acme login of Kit could not be checked", Detail: "acme answered 403, so the agent may still work",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := tt.harness.Providers()[0]

			got := alice.LoginProblem(tt.harness, provider, tt.reply, tt.named)

			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Errorf("LoginProblem() = %+v,\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestAgent_LoginProblems(t *testing.T) {
	good := LoginFound{Provider: "acme", Credential: CredentialStored}
	bad := LoginFound{Provider: "zeta", Credential: CredentialMalformed, Problem: "too short"}
	none := LoginFound{Provider: "zeta"}
	tests := []struct {
		name   string
		model  string
		logins []LoginFound
		want   []Diagnostic
	}{
		{name: "a good login alone is no problem", logins: []LoginFound{good}},
		{name: "a missing login the model does not need is no problem", model: "acme/large", logins: []LoginFound{good, none}},
		{
			name: "no login is an error saying there is none", logins: []LoginFound{{Provider: "acme"}},
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake is not logged in", Detail: "the Keychain holds no Fake login", Fix: "ng harness login fake",
			}},
		},
		{
			name: "a malformed login with no good one is an error naming it and its login", logins: []LoginFound{{Provider: "acme"}, bad},
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake zeta login is malformed", Detail: "too short", Fix: "ng harness login fake zeta",
			}},
		},
		{
			name: "a malformed login beside a good one is a warning that the agent is made without it", logins: []LoginFound{good, bad},
			want: []Diagnostic{{
				Severity: SeverityWarning, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake zeta login is malformed",
				Detail:  "too short; the agent is made without it, and gets it only once removed and started again",
				Fix:     "ng harness login fake zeta",
			}},
		},
		{
			name: "a malformed login the model needs is an error, even beside a good one", model: "zeta/large", logins: []LoginFound{good, bad},
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake zeta login is malformed", Detail: "too short; the agent's model needs it", Fix: "ng harness login fake zeta",
			}},
		},
		{
			name: "a missing login the model needs is named, even beside a malformed one", model: "zeta/large",
			logins: []LoginFound{{Provider: "acme", Credential: CredentialMalformed, Problem: "too short"}, none},
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "worker scratch has no zeta login for Fake, which its model needs",
				Detail:  "the Keychain holds no Fake zeta login", Fix: "ng harness login fake zeta",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent := Agent{Target: "scratch", Kind: "worker", Harness: "fake", Model: tt.model}

			got := agent.LoginProblems(HarnessFound{ID: "fake", Name: "Fake", Logins: tt.logins})

			if !slices.Equal(got, tt.want) {
				t.Errorf("LoginProblems = %+v, want %+v", got, tt.want)
			}
		})
	}
}
