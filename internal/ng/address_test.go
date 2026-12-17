package ng

import "testing"

func TestWithoutCredentials(t *testing.T) {
	tests := []struct {
		name    string
		address string
		want    string
	}{
		{name: "a plain URL", address: "https://example.test/brain.git", want: "https://example.test/brain.git"},
		{name: "a password", address: "https://dev:hunter2@example.test/brain.git", want: "https://example.test/brain.git"},
		{name: "a token", address: "https://ghp_abc123@example.test/brain.git", want: "https://example.test/brain.git"},
		{name: "a password no URL parser accepts", address: "https://dev:hunter2^@example.test/brain.git", want: "https://example.test/brain.git"},
		{name: "a password that holds a slash", address: "https://dev:hunter2/x@example.test/brain.git", want: "https://example.test/brain.git"},
		{name: "a password over ftp", address: "ftp://dev:hunter2@example.test/brain.git", want: "ftp://example.test/brain.git"},
		{name: "a password over an ssh URL", address: "ssh://dev:hunter2@example.test/brain.git", want: "ssh://example.test/brain.git"},
		{name: "a password and no scheme", address: "dev:hunter2@example.test/brain.git", want: "example.test/brain.git"},
		{name: "a user name over an ssh URL", address: "ssh://git@example.test/team/brain.git", want: "ssh://git@example.test/team/brain.git"},
		{name: "a user name over ssh", address: "git@example.test:team/brain.git", want: "git@example.test:team/brain.git"},
		{name: "a path on this Mac with an @", address: "/srv/git/b@d.git", want: "/srv/git/b@d.git"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := WithoutCredentials(tt.address); got != tt.want {
				t.Errorf("WithoutCredentials(%q) = %q, want %q", tt.address, got, tt.want)
			}
		})
	}
}
