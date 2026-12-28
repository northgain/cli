package ng

import (
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDroppedPaths_ReadsOnlyTextThatIsWhollyAbsolutePaths(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{name: "one path", text: "/Users/nick/report.pdf", want: []string{"/Users/nick/report.pdf"}},
		{name: "the space a terminal adds after a drop", text: "/Users/nick/report.pdf ", want: []string{"/Users/nick/report.pdf"}},
		{name: "several, escaped as Terminal and iTerm2 write them", text: `/Users/nick/My\ Shot.png /tmp/a\(1\).txt`, want: []string{"/Users/nick/My Shot.png", "/tmp/a(1).txt"}},
		{name: "quoted", text: `'/Users/nick/My Shot.png' "/tmp/it's.txt"`, want: []string{"/Users/nick/My Shot.png", "/tmp/it's.txt"}},
		{name: "one on each line", text: "/a/one\n/a/two\r/a/three", want: []string{"/a/one", "/a/two", "/a/three"}},
		{name: "letters of any script", text: "/Users/nick/Résumé_日本.pdf", want: []string{"/Users/nick/Résumé_日本.pdf"}},
		{name: "a backslash in double quotes that escapes nothing", text: `"/Users/nick/a\b.txt" "/tmp/say \"hi\".txt"`, want: []string{`/Users/nick/a\b.txt`, `/tmp/say "hi".txt`}},
		{name: "a path the Mac would mount from another machine", text: "/net/evil.example/x"},
		{name: "a path under the servers of the network", text: "/Network/Servers/host/x"},
		{name: "a file whose name starts like one", text: "/network-notes.txt", want: []string{"/network-notes.txt"}},
		{name: "a sentence", text: "look at /Users/nick/report.pdf"},
		{name: "a path from home", text: "~/.ssh/id_ed25519"},
		{name: "a relative path", text: "report.pdf"},
		{name: "the root alone", text: "/"},
		{name: "a path that climbs", text: "/Users/nick/../root/secret"},
		{name: "a path with a slash at its end", text: "/Users/nick/"},
		{name: "a path with two slashes in a row", text: "/Users//nick"},
		{name: "a quote left open", text: "'/Users/nick/report.pdf"},
		{name: "an escape at the end", text: `/Users/nick/report\`},
		{name: "only blanks", text: " \n "},
		{name: "nothing", text: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := DroppedPaths(tt.text)

			if ok != (tt.want != nil) || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("DroppedPaths(%q) = %q, %t, want %q", tt.text, got, ok, tt.want)
			}
		})
	}
}

func TestPlanDrop_NamesEachFileInTheFolderOrRefusesTheDrop(t *testing.T) {
	file := func(path string, size int64) MacFile { return MacFile{Path: path, Size: size} }
	tests := []struct {
		name   string
		found  []MacFile
		want   []DropFile
		detail string
	}{
		{
			name:  "files keep their names",
			found: []MacFile{file("/Users/nick/report.pdf", 10), file("/tmp/shot.png", 20)},
			want:  []DropFile{{From: "/Users/nick/report.pdf", To: "/home/agent/drops/d/report.pdf"}, {From: "/tmp/shot.png", To: "/home/agent/drops/d/shot.png"}},
		},
		{
			name:  "two of one name are told apart",
			found: []MacFile{file("/a/shot.png", 1), file("/b/shot.png", 1), file("/c/.env", 1), file("/d/.env", 1)},
			want: []DropFile{
				{From: "/a/shot.png", To: "/home/agent/drops/d/shot.png"}, {From: "/b/shot.png", To: "/home/agent/drops/d/shot-2.png"},
				{From: "/c/.env", To: "/home/agent/drops/d/.env"}, {From: "/d/.env", To: "/home/agent/drops/d/.env-2"},
			},
		},
		{name: "a zip is a file", found: []MacFile{file("/a/src.zip", 5)}, want: []DropFile{{From: "/a/src.zip", To: "/home/agent/drops/d/src.zip"}}},
		{name: "a file of the largest size", found: []MacFile{file("/a/big.mov", MostDropped)}, want: []DropFile{{From: "/a/big.mov", To: "/home/agent/drops/d/big.mov"}}},
		{name: "a file over it", found: []MacFile{file("/a/ok.txt", 1), file("/a/big.mov", MostDropped+1)}, detail: "/a/big.mov is over 100 MB"},
		{name: "a folder", found: []MacFile{{Path: "/Users/nick/Downloads", Mode: fs.ModeDir}}, detail: "/Users/nick/Downloads is a folder"},
		{name: "a link", found: []MacFile{{Path: "/Users/nick/key", Mode: fs.ModeSymlink}}, detail: "/Users/nick/key is a link"},
		{name: "a device", found: []MacFile{{Path: "/dev/zero", Mode: fs.ModeDevice | fs.ModeCharDevice}}, detail: "/dev/zero is not a plain file"},
		{name: "a name with a control character", found: []MacFile{file("/a/b\nc", 1)}, detail: `"/a/b\nc" has a control character in its name`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := PlanDrop("/home/agent/drops/d", tt.found)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("files = %q, want %q", got, tt.want)
			}
			switch {
			case tt.detail == "" && refused != nil:
				t.Errorf("refused: %+v", *refused)
			case tt.detail != "" && (refused == nil || refused.Detail != tt.detail || refused.Reason != ReasonUnusable):
				t.Errorf("refused = %+v, want the detail %q", refused, tt.detail)
			}
		})
	}
}

func TestPastedPaths_EscapesWhatAShellWouldSplit(t *testing.T) {
	got := PastedPaths([]string{"/home/agent/drops/d/My Shot (1).png", "/home/agent/drops/d/it's;$x.txt", "/home/agent/drops/d/Résumé.pdf"})

	if want := `/home/agent/drops/d/My\ Shot\ \(1\).png /home/agent/drops/d/it\'s\;\$x.txt /home/agent/drops/d/Résumé.pdf`; got != want {
		t.Errorf("PastedPaths() = %s, want %s", got, want)
	}
	if read, ok := DroppedPaths(got); !ok || len(read) != 3 || read[1] != "/home/agent/drops/d/it's;$x.txt" {
		t.Errorf("DroppedPaths(PastedPaths()) = %q, want the paths back", read)
	}
}

func TestDropFolder_IsANewFolderUnderTheHomeForEachMoment(t *testing.T) {
	at := time.Date(2026, 12, 28, 10, 18, 4, 123456789, time.FixedZone("CET", 3600))

	got, next := DropFolder(at), DropFolder(at.Add(time.Nanosecond))

	if want := "/home/agent/drops/20261228-091804.123456789"; got != want {
		t.Errorf("DropFolder() = %s, want %s", got, want)
	}
	if next == got || !strings.HasPrefix(next, AgentHome+"/") {
		t.Errorf("DropFolder() a moment later = %s, want another folder under the home", next)
	}
}

func TestDropTooLarge_RefusesOnlyWhatIsOverTheLargestSize(t *testing.T) {
	if refused := DropTooLarge("the screenshot", MostDropped); refused != nil {
		t.Errorf("DropTooLarge() at the largest size = %+v, want nil", *refused)
	}
	refused := DropTooLarge("the screenshot", MostDropped+1)
	if refused == nil || refused.Reason != ReasonUnusable || wording(*refused) != "ng copies only plain files of up to 100 MB: the screenshot is over 100 MB" {
		t.Errorf("DropTooLarge() over it = %+v, want it refused", refused)
	}
}

func wording(d Diagnostic) string { return d.Summary + ": " + d.Detail }
