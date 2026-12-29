package ng

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The files every release of ng holds, as scripts/deploy publishes them.
const (
	// ReleaseBinary is ng for a Mac with Apple silicon.
	ReleaseBinary = "ng-darwin-arm64"
	// ReleaseChecksums holds the SHA-256 of ReleaseBinary, as shasum -a 256 writes it.
	ReleaseChecksums = "checksums.txt"
)

// Version is a release of ng, written vMAJOR.MINOR.PATCH.
type Version struct {
	Major, Minor, Patch int
}

var releaseVersion = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// ParseVersion reads a release's version, and is false for anything else: a build from source, or a pre-release.
func ParseVersion(text string) (Version, bool) {
	parts := releaseVersion.FindStringSubmatch(text)
	if parts == nil {
		return Version{}, false
	}
	var numbers [3]int
	for i, part := range parts[1:] {
		n, err := strconv.Atoi(part)
		if err != nil {
			return Version{}, false
		}
		numbers[i] = n
	}
	return Version{Major: numbers[0], Minor: numbers[1], Patch: numbers[2]}, true
}

func (v Version) String() string {
	return fmt.Sprintf("v%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Compare is -1 when v is older than other, 0 when they are the same release, and 1 when v is newer.
func (v Version) Compare(other Version) int {
	return cmp.Or(cmp.Compare(v.Major, other.Major), cmp.Compare(v.Minor, other.Minor), cmp.Compare(v.Patch, other.Patch))
}

// VersionLine is what ng version prints for version.
func VersionLine(version string) string {
	return "ng " + version
}

// RunningRelease is the release the running ng is, whose version is current.
// It refuses a build that is not a release, which a developer made and ng update must not overwrite.
func RunningRelease(current string) (Version, *Diagnostic) {
	running, ok := ParseVersion(current)
	if !ok {
		return Version{}, &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "This ng was built from source, so ng update leaves it as it is",
			Detail:   "ng version says " + current + ", which is not a release such as v1.2.3",
		}
	}
	return running, nil
}

// PlanUpdate reads the latest release's tag, and decides whether ng update installs it over the running one.
func PlanUpdate(running Version, latest string) (newest Version, install bool, refused *Diagnostic) {
	newest, ok := ParseVersion(latest)
	if !ok {
		return Version{}, false, &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "The latest release of ng is not a version ng update knows",
			Detail:   "its tag is " + latest + ", not a release such as v1.2.3",
		}
	}
	return newest, newest.Compare(running) > 0, nil
}

// CheckVersionSaid refuses a downloaded program whose ng version, said, is not that of the release it came from.
func CheckVersionSaid(said string, release Version) *Diagnostic {
	if said == VersionLine(release.String()) {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "The download of ng " + release.String() + " says it is another version, so ng update leaves ng as it is",
		Detail:   "ng version says " + Printable(said) + ", not " + VersionLine(release.String()),
	}
}

// CheckDownload refuses a binary whose SHA-256 is not the one the release's checksums file gives it.
func CheckDownload(binary []byte, checksums string, release Version) *Diagnostic {
	version := release.String()
	sum := sha256.Sum256(binary)
	got := hex.EncodeToString(sum[:])
	want, found := checksumOf(checksums, ReleaseBinary)
	switch {
	case !found:
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "The release of ng " + version + " gives no one checksum for " + ReleaseBinary,
			Detail:   ReleaseChecksums + " has no line, or more than one, for " + ReleaseBinary,
		}
	case !strings.EqualFold(got, want):
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "The download of ng " + version + " does not match its checksum",
			Detail:   "its SHA-256 is " + got + ", and " + ReleaseChecksums + " says " + want,
			Fix:      "ng update",
		}
	}
	return nil
}

// checksumOf finds the one sum shasum wrote for file, which it marks with a space for text mode or a star for binary.
func checksumOf(checksums, file string) (string, bool) {
	var sums []string
	for line := range strings.Lines(checksums) {
		sum, marked, ok := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		if ok && marked != "" && (marked[0] == ' ' || marked[0] == '*') && marked[1:] == file {
			sums = append(sums, sum)
		}
	}
	if len(sums) != 1 {
		return "", false
	}
	return sums[0], true
}
