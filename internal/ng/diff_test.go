package ng

import (
	"reflect"
	"testing"
)

func TestHistoryCopied(t *testing.T) {
	tests := []struct {
		name  string
		cutAt string
		want  bool
	}{
		{name: "nothing cut", cutAt: "", want: true},
		{name: "a file after the history", cutAt: "src/big.bin", want: true},
		{name: "a folder named after .git, after it", cutAt: ".github/big.bin", want: true},
		{name: "a file in the history", cutAt: ".git/objects/pack/big.pack", want: false},
		{name: "the history itself", cutAt: ".git", want: false},
		{name: "a folder before the history", cutAt: ".cache/big.bin", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HistoryCopied(tt.cutAt); got != tt.want {
				t.Errorf("HistoryCopied(%q) = %t, want %t", tt.cutAt, got, tt.want)
			}
		})
	}
}

func TestRepoDiff_RedactedReplacesEachSecretAndTheStartOfOneACutLeft(t *testing.T) {
	secrets := secretsOf([]string{"ghp_s3cret"})
	diff := RepoDiff{
		Default:     "main",
		Commits:     DiffPart{Text: "token ghp_s3cret\nthen ghp_s3", Cut: true},
		Uncommitted: DiffPart{Text: "ends with g", Failed: "git said ghp_s3cret"},
		Untracked:   Untracked{Names: []string{"ghp_s3cret.txt", "ok.txt"}},
	}

	got := diff.Redacted(secrets)

	if got.Commits.Text != "token [redacted]\nthen " {
		t.Errorf("Commits = %q, want the secret replaced and the start of one cut off", got.Commits.Text)
	}
	if got.Uncommitted.Text != "ends with g" || got.Uncommitted.Failed != "git said [redacted]" {
		t.Errorf("Uncommitted = %+v, want text not cut left whole, and what git said redacted", got.Uncommitted)
	}
	if !reflect.DeepEqual(got.Untracked.Names, []string{"[redacted].txt", "ok.txt"}) {
		t.Errorf("Untracked = %q, want each name redacted", got.Untracked.Names)
	}
}
