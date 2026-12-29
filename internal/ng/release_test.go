package ng

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	tests := []struct {
		name string
		text string
		want Version
		ok   bool
	}{
		{name: "a release", text: "v0.0.1", want: Version{0, 0, 1}, ok: true},
		{name: "numbers of several digits", text: "v12.305.40", want: Version{12, 305, 40}, ok: true},
		{name: "a build from source", text: "(devel)"},
		{name: "a build after a release, as Go stamps it", text: "v0.0.2-0.20261228101500-abcdef123456+dirty"},
		{name: "a pre-release", text: "v1.0.0-rc.1"},
		{name: "no v", text: "1.2.3"},
		{name: "two parts", text: "v1.2"},
		{name: "a leading zero", text: "v1.02.3"},
		{name: "a sign", text: "v1.+2.3"},
		{name: "empty", text: ""},
		{name: "unknown, as ng says with no build info", text: "unknown"},
		{name: "a number too large for an int", text: "v99999999999999999999.0.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseVersion(tt.text)

			if ok != tt.ok || got != tt.want {
				t.Errorf("ParseVersion(%q) = %v, %t, want %v, %t", tt.text, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestVersion_Compare(t *testing.T) {
	tests := []struct {
		name string
		a, b Version
		want int
	}{
		{name: "equal", a: Version{1, 2, 3}, b: Version{1, 2, 3}, want: 0},
		{name: "a patch is newer", a: Version{1, 2, 4}, b: Version{1, 2, 3}, want: 1},
		{name: "a minor beats a larger patch", a: Version{1, 3, 0}, b: Version{1, 2, 9}, want: 1},
		{name: "a major beats a larger minor", a: Version{1, 0, 0}, b: Version{0, 10, 0}, want: 1},
		{name: "numbers, not text: 10 is after 9", a: Version{0, 9, 0}, b: Version{0, 10, 0}, want: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.Compare(tt.b); got != tt.want {
				t.Errorf("%v.Compare(%v) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestRunningRelease(t *testing.T) {
	tests := []struct {
		name    string
		current string
		want    Version
		refused bool
	}{
		{name: "a release is the version it says", current: "v0.1.0", want: Version{0, 1, 0}},
		{name: "a build from source is refused", current: "(devel)", refused: true},
		{name: "a build after a release is refused", current: "v0.1.1-0.20261228101500-abcdef123456", refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := RunningRelease(tt.current)

			if got != tt.want || (refused != nil) != tt.refused {
				t.Fatalf("RunningRelease(%q) = %v, %+v, want %v and refused %t", tt.current, got, refused, tt.want, tt.refused)
			}
			if refused != nil && (refused.Severity != SeverityError || refused.Reason != ReasonUnusable || !strings.Contains(refused.Detail, tt.current)) {
				t.Errorf("refused = %+v, want an Unusable error naming %s", *refused, tt.current)
			}
		})
	}
}

func TestPlanUpdate(t *testing.T) {
	tests := []struct {
		name        string
		running     Version
		latest      string
		wantNewest  Version
		wantInstall bool
		wantRefused bool
	}{
		{name: "an older release installs the latest", running: Version{0, 0, 1}, latest: "v0.1.0", wantNewest: Version{0, 1, 0}, wantInstall: true},
		{name: "the latest release installs nothing", running: Version{0, 1, 0}, latest: "v0.1.0", wantNewest: Version{0, 1, 0}},
		{name: "a release newer than the latest installs nothing", running: Version{0, 2, 0}, latest: "v0.1.0", wantNewest: Version{0, 1, 0}},
		{name: "a latest release that is no version is refused", running: Version{0, 1, 0}, latest: "nightly", wantRefused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			newest, install, refused := PlanUpdate(tt.running, tt.latest)

			if newest != tt.wantNewest || install != tt.wantInstall || (refused != nil) != tt.wantRefused {
				t.Fatalf("PlanUpdate = %v, %t, %+v, want %v, %t and refused %t", newest, install, refused, tt.wantNewest, tt.wantInstall, tt.wantRefused)
			}
			if refused != nil && (refused.Severity != SeverityError || refused.Reason != ReasonUnusable) {
				t.Errorf("refused = %+v, want an Unusable error", *refused)
			}
		})
	}
}

func TestCheckDownload(t *testing.T) {
	binary := []byte("the new ng")
	sum := sha256.Sum256(binary)
	good := hex.EncodeToString(sum[:])
	tests := []struct {
		name      string
		checksums string
		refused   bool
	}{
		{name: "the sum shasum wrote matches", checksums: good + "  " + ReleaseBinary + "\n"},
		{name: "the line for the binary among others", checksums: strings.Repeat("0", 64) + "  other\n" + good + "  " + ReleaseBinary + "\n"},
		{name: "a sum in capitals matches", checksums: strings.ToUpper(good) + "  " + ReleaseBinary + "\n"},
		{name: "binary mode, as shasum -b marks it", checksums: good + " *" + ReleaseBinary + "\n"},
		{name: "another sum is refused", checksums: strings.Repeat("0", 64) + "  " + ReleaseBinary + "\n", refused: true},
		{name: "no line for the binary is refused", checksums: good + "  other\n", refused: true},
		{name: "a file whose name only ends with the binary's is refused", checksums: good + "  old-" + ReleaseBinary + "\n", refused: true},
		{name: "an empty file is refused", checksums: "", refused: true},
		{name: "two lines for the binary are refused", checksums: good + "  " + ReleaseBinary + "\n" + strings.Repeat("0", 64) + "  " + ReleaseBinary + "\n", refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refused := CheckDownload(binary, tt.checksums, Version{0, 1, 0})

			if (refused != nil) != tt.refused {
				t.Fatalf("refused = %+v, want refused %t", refused, tt.refused)
			}
			if refused != nil && (refused.Severity != SeverityError || refused.Reason != ReasonUnusable) {
				t.Errorf("refused = %+v, want an Unusable error", *refused)
			}
		})
	}
}

func TestCheckDownload_AMismatchNamesBothSums(t *testing.T) {
	binary := []byte("the new ng")
	sum := sha256.Sum256(binary)
	other := strings.Repeat("0", 64)

	refused := CheckDownload(binary, other+"  "+ReleaseBinary+"\n", Version{0, 1, 0})

	if refused == nil || !strings.Contains(refused.Detail, hex.EncodeToString(sum[:])) || !strings.Contains(refused.Detail, other) {
		t.Errorf("refused = %+v, want its detail to name both sums", refused)
	}
}

func TestCheckVersionSaid(t *testing.T) {
	tests := []struct {
		name    string
		said    string
		refused bool
	}{
		{name: "the release's own version is taken", said: "ng v0.2.0"},
		{name: "another version is refused", said: "ng v0.1.9", refused: true},
		{name: "a version line with more after it is refused", said: "ng v0.2.0 (devel)", refused: true},
		{name: "nothing printed is refused", said: "", refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refused := CheckVersionSaid(tt.said, Version{0, 2, 0})

			if (refused != nil) != tt.refused {
				t.Fatalf("refused = %+v, want refused %t", refused, tt.refused)
			}
			if refused != nil && (refused.Reason != ReasonUnusable || !strings.Contains(refused.Detail, "ng v0.2.0")) {
				t.Errorf("refused = %+v, want an Unusable error naming the version it should say", *refused)
			}
		})
	}
}

func TestCheckVersionSaid_ShowsWhatTheProgramSaidWithoutItsControlCharacters(t *testing.T) {
	refused := CheckVersionSaid("ng \x1b[2Jv9", Version{0, 2, 0})

	if refused == nil || strings.ContainsRune(refused.Detail, '\x1b') {
		t.Errorf("refused = %+v, want a detail with no escape character", refused)
	}
}

func TestVersionLine(t *testing.T) {
	if got := VersionLine("v0.1.0"); got != "ng v0.1.0" {
		t.Errorf("VersionLine = %q, want %q", got, "ng v0.1.0")
	}
}
