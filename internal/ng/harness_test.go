package ng

import (
	"regexp"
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

	want := AgentFile{Path: ".tool/hook", Content: "mkdir /home/agent/.ng; echo ready > /home/agent/.ng/status"}
	if got != want {
		t.Errorf("ReadyFile() = %+v, want %+v", got, want)
	}
}
