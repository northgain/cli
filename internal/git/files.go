package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// maxRepoFile is the largest file ReadFiles reads; ng reads only settings, which are far smaller.
const maxRepoFile = 64 << 10

// ReadFiles reads each file the pathspec matches on the default branch of the mirror at dir.
// A link or a submodule is not a file. Every file is read from the one commit, so a fetch while it reads changes nothing.
func (c CLI) ReadFiles(ctx context.Context, dir, pathspec string) ([]ng.RepoFile, error) {
	result, err := c.run(ctx, "-C", dir, "rev-parse", "--verify", "--end-of-options", "HEAD^{commit}")
	if err != nil {
		return nil, failure("rev-parse HEAD", result, err)
	}
	commit := strings.TrimSpace(result.Stdout)
	// ls-tree takes no glob, so the files are listed as what the commit adds to an empty tree.
	empty, err := c.run(ctx, "-C", dir, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return nil, failure("hash-object", empty, err)
	}
	listed, err := c.run(ctx, "-C", dir, "diff-tree", "-r", "-z", "--no-renames", strings.TrimSpace(empty.Stdout), commit, "--", pathspec)
	if err != nil {
		return nil, failure("diff-tree", listed, err)
	}
	var files []ng.RepoFile
	fields := strings.Split(strings.TrimSuffix(listed.Stdout, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		// Each file is ":<old mode> <new mode> <old object> <new object> <status>", then its path.
		about, path := strings.Fields(fields[i]), fields[i+1]
		if len(about) != 5 || (about[1] != "100644" && about[1] != "100755") {
			continue
		}
		blob, err := c.run(ctx, "-C", dir, "cat-file", "blob", about[3])
		if err != nil {
			return nil, failure("cat-file", blob, err)
		}
		if len(blob.Stdout) > maxRepoFile {
			return nil, fmt.Errorf("read %s: larger than %d bytes", path, maxRepoFile)
		}
		files = append(files, ng.RepoFile{Path: path, Data: []byte(blob.Stdout)})
	}
	return files, nil
}
