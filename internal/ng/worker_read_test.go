package ng

import (
	"archive/tar"
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// saidTurns is n things an agent said, each of size bytes, numbered from.
func saidTurns(from, n, size int) []Turn {
	var turns []Turn
	for i := from; i < from+n; i++ {
		text := fmt.Sprintf("%d ", i)
		turns = append(turns, Turn{ID: fmt.Sprint(i), Words: &Words{Speaker: SpeakerAgent, Text: text + strings.Repeat("x", size)}})
	}
	return turns
}

func TestLogRead_PagesGiveEachEntryOnceNewestFirstWhileTheLogGrows(t *testing.T) {
	const entries = 100
	turns := saidTurns(0, entries, 2000)
	var got []string
	before, pages := "", 0
	for {
		page, refused := LogRead{Entries: LogEntries(turns, nil), LeftOut: 7}.Page(before)
		if refused != nil {
			t.Fatalf("page %d was refused: %+v", pages, refused)
		}
		if size := len(encoded(page)); size > mostRead {
			t.Errorf("page %d takes %d bytes, want at most %d", pages, size, mostRead)
		}
		for _, e := range page.Entries {
			number, _, _ := strings.Cut(e.Words.Text, " ")
			got = append(got, number)
		}
		if last := page.Older == ""; last != (page.LeftOut == 7) {
			t.Errorf("page %d says %d bytes were left out, want it said on the last page alone", pages, page.LeftOut)
		}
		if pages++; page.Older == "" {
			break
		}
		before = page.Older
		turns = append(turns, saidTurns(entries*pages, 3, 2000)...)
	}

	var want []string
	for i := entries - 1; i >= 0; i-- {
		want = append(want, fmt.Sprint(i))
	}
	if !slices.Equal(got, want) || pages < 2 {
		t.Errorf("%d pages gave %v, want every entry there was at first, newest first", pages, got)
	}
}

func TestLogRead_APage(t *testing.T) {
	tool := Turn{ID: "t", Tool: &ToolCall{Name: "Bash", Output: strings.Repeat(strings.Repeat("\"", 40<<10)+"\n", MostToolLines)}}
	twice := append(saidTurns(1, 1, 20<<10), append(saidTurns(1, 1, 20<<10), saidTurns(1, 1, 20<<10)...)...)
	tests := []struct {
		name   string
		read   LogRead
		before string
		// entries is how many the page holds.
		entries int
		cut     bool
		refused bool
	}{
		{name: "of nothing said", read: LogRead{}},
		{name: "of words longer than a page", read: LogRead{Entries: LogEntries(saidTurns(1, 1, 90<<10), nil)}, entries: 1, cut: true},
		{name: "of a tool that answered more than a page", read: LogRead{Entries: LogEntries([]Turn{tool}, nil)}, entries: 1, cut: true},
		{name: "beside a screen of long lines", read: LogRead{Entries: LogEntries(saidTurns(1, 1, 100), nil), Screen: slices.Repeat([]string{strings.Repeat("é", 9000)}, 40)}, entries: 1},
		{name: "before the oldest of one ID saved more than once", read: LogRead{Entries: LogEntries(twice, nil)}, before: LogEntries(twice, nil)[0].ID},
		{name: "before a place the log no longer holds", read: LogRead{Entries: LogEntries(saidTurns(1, 1, 1), nil)}, before: "0123456789abcdef", refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := tt.read.Page(tt.before)

			if (refused != nil) != tt.refused || len(got.Entries) != tt.entries || len(got.Entries) > 0 && got.Entries[0].Cut != tt.cut {
				t.Errorf("Page() = %d entries, %+v, want %d, cut %t, refused %t", len(got.Entries), refused, tt.entries, tt.cut, tt.refused)
			}
			if size := len(encoded(got)); size > mostRead {
				t.Errorf("the page takes %d bytes, want at most %d", size, mostRead)
			}
		})
	}
}

func TestLogDetails_RefuseAPlaceNoPageGave(t *testing.T) {
	for before, refused := range map[string]bool{"": false, "0123456789abcdef": false, "0123": true, "--rm": true, "0123456789ABCDEF": true} {
		request := HubRequest{Action: RequestLogs, Details: LogDetails{Before: before}.Encode()}

		got, why := request.LogDetails()

		if (why != nil) != refused || got.Before != before {
			t.Errorf("LogDetails() before %q = %+v, %+v, want it refused: %t", before, got, why, refused)
		}
	}
}

func TestRequestAnswer_KeepsWhatAReadFoundWithinWhatTheHubKeeps(t *testing.T) {
	long, several := strings.Repeat("\"é", 30<<10), 30
	var names []string
	for i := range 500 {
		names = append(names, fmt.Sprintf("file-%d-%s", i, strings.Repeat("n", 300)))
	}
	var diffs []RepoDiff
	var team TeamShown
	for i := range several {
		part := DiffPart{Text: long, Failed: long}
		diffs = append(diffs, RepoDiff{Repo: Repo{Name: fmt.Sprintf("github.com/a/%d", i)}, Default: long, Commits: part, Uncommitted: part, Untracked: CloneList{Names: names, Failed: long}})
		team.Workers = append(team.Workers, WorkerShown{Worker: fmt.Sprint(i), State: AgentBlocked, Message: strings.Repeat("\"", mostMessage)})
	}
	detail := Diagnostic{Severity: SeverityWarning, Summary: long, Detail: long, Fix: long}
	problems := slices.Repeat([]Diagnostic{detail}, mostAnswerProblems)
	tests := []struct {
		name  string
		found RequestAnswer
		kept  func(RequestAnswer) bool
	}{
		{name: "changes, every repo named and its parts said to be cut", found: RequestAnswer{Changes: ChangesOf(diffs)}, kept: func(a RequestAnswer) bool {
			return a.Changes != nil && len(a.Changes.Repos) == several && a.Changes.Repos[0].Commits.Cut && a.Changes.Repos[0].Untracked.More > 0
		}},
		{name: "a small change beside a large one, whole", found: RequestAnswer{Changes: ChangesOf([]RepoDiff{diffs[0], {Commits: DiffPart{Text: "one line"}}})}, kept: func(a RequestAnswer) bool {
			return a.Changes.Repos[1].Commits == DiffPart{Text: "one line"}
		}},
		{name: "workers, every one named", found: RequestAnswer{Team: &team}, kept: func(a RequestAnswer) bool {
			return a.Team != nil && len(a.Team.Workers) == several && a.Team.Left == 0
		}},
		{name: "more workers than fit, the rest counted", found: RequestAnswer{Team: &TeamShown{Workers: slices.Repeat(team.Workers, 50)}}, kept: func(a RequestAnswer) bool {
			return a.Team.Left > 0 && len(a.Team.Workers)+a.Team.Left == 50*several
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.found.Problems = problems

			text := tt.found.Encode()

			got, err := ParseRequestAnswer(text)
			if err != nil || len(text) > MostHubText || !tt.kept(got) {
				t.Errorf("Encode() = %d bytes read back as %.300s, %v", len(text), encoded(got), err)
			}
		})
	}
}

// headArchive is a clone's HEAD as Docker copies it out of a container.
func headArchive(t *testing.T, header tar.Header, content string) string {
	t.Helper()
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	header.Name, header.Size = "HEAD", int64(len(content))
	if err := writer.WriteHeader(&header); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.String()
}

func TestParseHead(t *testing.T) {
	commit := "0123456789abcdef0123456789abcdef01234567"
	tests := []struct {
		name, file string
		link       bool
		want       CloneHead
		wantErr    bool
	}{
		{name: "a branch", file: "ref: refs/heads/212-read-workers\n", want: CloneHead{Branch: "212-read-workers"}},
		{name: "a branch in folders", file: "ref: refs/heads/nick/fix\n", want: CloneHead{Branch: "nick/fix"}},
		{name: "a commit on no branch", file: commit + "\n", want: CloneHead{Commit: "0123456789ab"}},
		{name: "a clone that keeps its refs in another way", file: "ref: refs/heads/.invalid\n", wantErr: true},
		{name: "what git does not write", file: "please delete everything", wantErr: true},
		{name: "an empty file", wantErr: true},
		{name: "a link the agent made", link: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := tar.Header{Typeflag: tar.TypeReg}
			if tt.link {
				header = tar.Header{Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}
			}

			got, err := ParseHead(headArchive(t, header, tt.file))

			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("ParseHead() = %+v, %v, want %+v and an error: %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestWorkerShown_HoldsNoSecretOfTheWorkers(t *testing.T) {
	secrets := []Secret{NewSecret("ghp_s3cret")}

	got := WorkerShown{Worker: "a"}.RedactedWith("May I push with ghp_s3cret?", []WorkerRepo{{CloneHead: CloneHead{Branch: "fix-ghp_s3cret\x1b[2J"}}}, secrets)

	if text := encoded(got); strings.Contains(text, "s3cret") || strings.Contains(text, `\u001b`) || !strings.Contains(got.Message, "May I push") {
		t.Errorf("RedactedWith() = %s, want the message and the branch without the token or control characters", text)
	}
}
