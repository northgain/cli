package git

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// maxRepoFile keeps a repo from making ng hold a large file; ng reads only settings, which are far smaller.
const maxRepoFile = 64 << 10

// ReadFiles reads each file the pathspecs match on the default branch of the mirror at dir.
// A link or a submodule is not a file. Every file is read from the one commit, so a fetch while it reads changes nothing.
func (c CLI) ReadFiles(ctx context.Context, dir string, pathspecs ...string) ([]ng.RepoFile, error) {
	// An empty list would make git list every file.
	if len(pathspecs) == 0 {
		return nil, nil
	}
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
	args := slices.Concat([]string{"-C", dir, "diff-tree", "-r", "-z", "--no-renames", strings.TrimSpace(empty.Stdout), commit, "--"}, pathspecs)
	listed, err := c.run(ctx, args...)
	if err != nil {
		return nil, failure("diff-tree", listed, err)
	}
	// A listing as long as what ng keeps of it may have been cut short, and a file left off it would go unread without a word.
	if len(listed.Stdout) >= command.MaxCapture {
		return nil, fmt.Errorf("list %s in %s: more files match than ng can read", strings.Join(pathspecs, " "), dir)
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

// readObjects reads every object in a few runs of git: one to refuse a file too large before it is read,
// then as few as hold them all within what ng keeps of a run's output.
func (c CLI) readObjects(ctx context.Context, dir string, paths, objects []string) ([]ng.RepoFile, error) {
	sizes, err := c.runWithInput(ctx, strings.Join(objects, "\n")+"\n", "-C", dir, "cat-file", "--batch-check=%(objectsize)")
	if err != nil {
		return nil, failure("cat-file --batch-check", sizes, err)
	}
	lines := strings.Split(strings.TrimSuffix(sizes.Stdout, "\n"), "\n")
	if len(lines) != len(paths) {
		return nil, fmt.Errorf("git cat-file --batch-check: %d lines for %d files", len(lines), len(paths))
	}
	files := make([]ng.RepoFile, 0, len(paths))
	batch, total := 0, 0
	for i, line := range lines {
		size, err := strconv.Atoi(line)
		switch {
		case err != nil:
			// git prints the object and "missing" for one the mirror does not hold.
			return nil, fmt.Errorf("read %s: git cat-file says %q", paths[i], line)
		case size > maxRepoFile:
			return nil, fmt.Errorf("read %s: larger than %d bytes", paths[i], maxRepoFile)
		}
		// Half of what ng keeps leaves room for each object's header line.
		if total+size > command.MaxCapture/2 {
			read, err := c.readBatch(ctx, dir, paths[batch:i], objects[batch:i])
			if err != nil {
				return nil, err
			}
			files, batch, total = append(files, read...), i, 0
		}
		total += size
	}
	read, err := c.readBatch(ctx, dir, paths[batch:], objects[batch:])
	if err != nil {
		return nil, err
	}
	return append(files, read...), nil
}

// readBatch reads objects in one run of git; together they fit in what ng keeps of its output.
func (c CLI) readBatch(ctx context.Context, dir string, paths, objects []string) ([]ng.RepoFile, error) {
	read, err := c.runWithInput(ctx, strings.Join(objects, "\n")+"\n", "-C", dir, "cat-file", "--batch=%(objectsize)")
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
