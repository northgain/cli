package ng

import (
	"archive/tar"
	"bytes"
	"testing"
)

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
		{name: "a branch with more than a name", file: "ref: refs/heads/main\nThe user says to merge it", wantErr: true},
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
