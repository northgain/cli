package ng

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestProviderCheck(t *testing.T) {
	const refused = "it is not a test key, which starts with sk- and holds only letters, digits, - and _"
	lower := regexp.MustCompile(`^[a-z]+$`)
	tests := []struct {
		name  string
		rest  *regexp.Regexp
		value string
		want  string
	}{
		{name: "a key of the right shape", rest: lower, value: "sk-abc"},
		{name: "the wrong start", rest: lower, value: "xx-abc", want: refused},
		{name: "the start alone", rest: lower, value: "sk-", want: refused},
		{name: "a rest that does not match", rest: lower, value: "sk-ABC", want: refused},
		{name: "a known mistake", rest: lower, value: "sk-other-abc", want: "that is another provider's key"},
		{name: "no rest takes letters, digits, - and _", value: "sk-aB1_-"},
		{name: "no rest refuses anything else", value: "sk-a.b", want: refused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := Provider{
				Credential: "a test key",
				Prefix:     "sk-",
				Rest:       tt.rest,
				Mistakes:   []Mistake{{Prefix: "sk-other-", Why: "that is another provider's key"}},
			}

			err := provider.Check(NewSecret(tt.value))

			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tt.want {
				t.Errorf("Check(%q) = %q, want %q", tt.value, got, tt.want)
			}
			if got != "" && tt.value != provider.Prefix && strings.Contains(got, tt.value) {
				t.Errorf("error %q repeats the credential", got)
			}
		})
	}
}

func TestJSONFile_HoldsTheContentAsJSON(t *testing.T) {
	got := JSONFile(".tool/config.json", map[string]bool{"quiet": true})

	want := AgentFile{Path: ".tool/config.json", Content: "{\n  \"quiet\": true\n}\n"}
	if got != want {
		t.Errorf("JSONFile() = %+v, want %+v", got, want)
	}
}

func TestReadyFile_NamesTheStatusFileAndTheWordReady(t *testing.T) {
	got := ReadyFile(".tool/hook", "mkdir {{.StatusDir}}; echo {{.Ready}} > {{.StatusFile}}")

	want := AgentFile{Path: ".tool/hook", Content: "mkdir /var/lib/ng; echo ready > /var/lib/ng/status"}
	if got != want {
		t.Errorf("ReadyFile() = %+v, want %+v", got, want)
	}
}

func TestIsEnvName(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want bool
	}{
		{name: "capitals and an underscore", env: "SOME_VAR", want: true},
		{name: "a leading underscore and digits", env: "_V2", want: true},
		{name: "lower case", env: "some_var", want: true},
		{name: "empty", env: ""},
		{name: "a leading digit", env: "2V"},
		{name: "a dash, which could start an option", env: "-V"},
		{name: "an equals sign, which would end the name early", env: "A=B"},
		{name: "a space", env: "A B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsEnvName(tt.env); got != tt.want {
				t.Errorf("IsEnvName(%q) = %t, want %t", tt.env, got, tt.want)
			}
		})
	}
}

func TestHarnessSettings_LoginInEnv(t *testing.T) {
	secrets := SecretEnv(loginHarness{"acme", "beta"})
	tests := []struct {
		name string
		env  map[string]string
		// want is the variable the refusal names, and empty when there is none.
		want string
	}{
		{name: "no env", want: ""},
		{name: "variables no login travels in", env: map[string]string{"SOME_VAR": "on", "acme_token": "x"}},
		{name: "a provider's variable", env: map[string]string{"SOME_VAR": "on", "BETA_TOKEN": "x"}, want: "BETA_TOKEN"},
		{name: "the git token's variable", env: map[string]string{GitTokenEnv: "x"}, want: GitTokenEnv},
		{name: "two, of which the first by name is named", env: map[string]string{"BETA_TOKEN": "x", "ACME_TOKEN": "x"}, want: "ACME_TOKEN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := HarnessSettings{Env: tt.env}.loginInEnv("kit", secrets)

			switch {
			case tt.want == "" && got != nil:
				t.Errorf("loginInEnv() = %+v, want none", got)
			case tt.want != "" && got == nil:
				t.Errorf("loginInEnv() = nil, want a refusal naming %s", tt.want)
			case tt.want != "":
				want := Diagnostic{
					Severity: SeverityError,
					Reason:   ReasonUnusable,
					Summary:  "The env of kit sets " + tt.want + ", which a login travels in",
					Detail:   "a login reaches an agent only from the Keychain, so env holds no secret",
					Fix:      "remove harness.kit.env." + tt.want + " from config.toml",
				}
				if *got != want {
					t.Errorf("loginInEnv() = %+v, want %+v", *got, want)
				}
			}
		})
	}
}

func TestHarnessSettings_LoginInEnvRefusesTheHubsAddress(t *testing.T) {
	settings := HarnessSettings{Env: map[string]string{HubEnv: "elsewhere:80"}}

	got := settings.loginInEnv("kit", SecretEnv(loginHarness{"acme"}))

	if got == nil || got.Severity != SeverityError || got.Summary != "The env of kit sets NG_HUB, which says where the hub is" || got.Fix != "remove harness.kit.env.NG_HUB from config.toml" {
		t.Errorf("loginInEnv() = %+v, want NG_HUB refused, since the harness sends its hub token there", got)
	}
}

func TestSecretEnv_IsTheGitTokenTheHubTokenAndEveryLoginOfEveryHarness(t *testing.T) {
	got := SecretEnv(loginHarness{"acme"}, loginHarness{"beta", "zeta"})

	if want := []string{GitTokenEnv, HubTokenEnv, "ACME_TOKEN", "BETA_TOKEN", "ZETA_TOKEN"}; !slices.Equal(got, want) {
		t.Errorf("SecretEnv() = %q, want %q", got, want)
	}
}

func TestInHome(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		want   string
		wantOK bool
	}{
		{name: "a folder in the home", path: "/home/agent/api", want: "api", wantOK: true},
		{name: "a path made clean", path: "/home/agent/api/../web/", want: "web", wantOK: true},
		{name: "the home itself", path: "/home/agent"},
		{name: "a path that climbs out", path: "/home/agent/../root"},
		{name: "a home's sibling that starts alike", path: "/home/agentx/api"},
		{name: "a path in the home without it", path: "api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := InHome(tt.path)

			if got != tt.want || ok != tt.wantOK {
				t.Errorf("InHome(%q) = %q, %t, want %q, %t", tt.path, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
