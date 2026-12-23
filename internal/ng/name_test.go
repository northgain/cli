package ng

import "testing"

func TestNameError_SaysWhichNamesItTakes(t *testing.T) {
	tests := []struct {
		name string
		err  NameError
		want string
	}{
		{name: "a wrong name", err: NameError{What: "an added harness", Name: "two", Valid: []string{"one", "many"}}, want: `"two" is not an added harness: pick from one, many`},
		{name: "no name", err: NameError{What: "an added harness", Valid: []string{"one"}}, want: "name an added harness: pick from one"},
		{name: "none to pick from", err: NameError{What: "an added harness", Name: "one", Empty: "none is added: run ng setup"}, want: `"one" is not an added harness, and none is added: run ng setup`},
		{name: "none to pick from and nothing to say", err: NameError{What: "a kind", Name: "one"}, want: `"one" is not a kind`},
		{name: "a name looked for in several places", err: NameError{What: "a kind", Name: "two", Valid: []string{"one"}, Looked: []string{"/a/", "ng"}}, want: `"two" is not a kind: pick from one; ng looked in /a/, ng`},
		{name: "a name that is not a plain ID is quoted", err: NameError{What: "an added harness", Name: "two", Valid: []string{"one", "a\x1b[2Jb"}}, want: `"two" is not an added harness: pick from one, "a\x1b[2Jb"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrintable_KeepsLinesAndTabsAndDropsEveryOtherControl(t *testing.T) {
	got := Printable("one\ttwo\nthree\x1b]0;title\x07\x1b[2J\x7f\u009b\u202eend ✓")

	if want := "one\ttwo\nthree]0;title[2Jend ✓"; got != want {
		t.Errorf("Printable() = %q, want %q", got, want)
	}
}
