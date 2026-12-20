package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// maxRepoFile keeps a repo from making ng hold a large file; ng reads only settings, which are far smaller.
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
	var paths, objects []string
	fields := strings.Split(strings.TrimSuffix(listed.Stdout, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		// Each file is ":<old mode> <new mode> <old object> <new object> <status>", then its path.
		about := strings.Fields(fields[i])
		if len(about) == 5 && (about[1] == "100644" || about[1] == "100755") {
			paths, objects = append(paths, fields[i+1]), append(objects, about[3])
		}
	}
	if len(objects) == 0 {
		return nil, nil
	}
	return c.readObjects(ctx, dir, paths, objects)
}

// readObjects reads every object in two runs of git: one to refuse a file too large before it is read, and one to read them all.
func (c CLI) readObjects(ctx context.Context, dir string, paths, objects []string) ([]ng.RepoFile, error) {
	input := strings.Join(objects, "\n") + "\n"
	sizes, err := c.runWithInput(ctx, input, "-C", dir, "cat-file", "--batch-check=%(objectsize)")
	if err != nil {
		return nil, failure("cat-file --batch-check", sizes, err)
	}
	lines := strings.Split(strings.TrimSuffix(sizes.Stdout, "\n"), "\n")
	if len(lines) != len(paths) {
		return nil, fmt.Errorf("git cat-file --batch-check: %d lines for %d files", len(lines), len(paths))
	}
	for i, line := range lines {
		size, err := strconv.Atoi(line)
		switch {
		case err != nil:
			// git prints the object and "missing" for one the mirror does not hold.
			return nil, fmt.Errorf("read %s: git cat-file says %q", paths[i], line)
		case size > maxRepoFile:
			return nil, fmt.Errorf("read %s: larger than %d bytes", paths[i], maxRepoFile)
		}
	}
	read, err := c.runWithInput(ctx, input, "-C", dir, "cat-file", "--batch=%(objectsize)")
	if err != nil {
		return nil, failure("cat-file --batch", read, err)
	}
	files := make([]ng.RepoFile, 0, len(paths))
	rest := read.Stdout
	for _, path := range paths {
		// Each object is its size on a line, then that many bytes, then a line end.
		header, after, _ := strings.Cut(rest, "\n")
		size, err := strconv.Atoi(header)
		if err != nil || size+1 > len(after) {
			return nil, fmt.Errorf("read %s: git cat-file printed less than it said", path)
		}
		files = append(files, ng.RepoFile{Path: path, Data: []byte(after[:size])})
		rest = after[size+1:]
	}
	return files, nil
}
