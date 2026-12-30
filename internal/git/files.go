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

// maxRepoFile keeps a repo from making ng hold a large file where ng looks for one by its name or a pattern.
const maxRepoFile = 64 << 10

// The modes git gives what a tree holds that is a file, and not a link or a submodule.
const (
	plainFile      = "100644"
	executableFile = "100755"
)

type treeFile struct {
	path   string
	mode   string
	object string
}

func (f treeFile) isFile() bool {
	return f.mode == plainFile || f.mode == executableFile
}

// ReadFiles reads each file the pathspecs match on the default branch of the mirror at dir.
// A link or a submodule is refused where a pathspec names it alone, since the caller would take it for missing, and passed over where a pattern matches it. Every file is read from the one commit, so a fetch while it reads changes nothing.
func (c CLI) ReadFiles(ctx context.Context, dir string, pathspecs ...string) ([]ng.RepoFile, error) {
	// An empty list would make git list every file.
	if len(pathspecs) == 0 {
		return nil, nil
	}
	listed, err := c.listFiles(ctx, dir, false, pathspecs...)
	if err != nil {
		return nil, err
	}
	for _, file := range listed {
		if !file.isFile() && slices.Contains(pathspecs, ng.LiteralPathspec(file.path)) {
			return nil, ng.NotAFile(file.path) //nolint:wrapcheck // it names the file
		}
	}
	listed = slices.DeleteFunc(listed, func(file treeFile) bool { return !file.isFile() })
	if len(listed) == 0 {
		return nil, nil
	}
	return c.readSmall(ctx, dir, listed)
}

// ReadFolder reads every file under folder, a path from the repo's root, on the default branch of the mirror at dir, each by its path in folder.
// Every file is read from the one commit and may be of any size. A link or a submodule is refused, since a build could not use it.
func (c CLI) ReadFolder(ctx context.Context, dir, folder string) (map[string]ng.ImageFile, error) {
	folder = strings.TrimSuffix(folder, "/")
	listed, err := c.listFiles(ctx, dir, true, ng.LiteralPathspec(folder))
	if err != nil {
		return nil, err
	}
	for _, file := range listed {
		if !file.isFile() {
			return nil, fmt.Errorf("read %s: %w", folder, ng.NotAFile(file.path))
		}
	}
	if len(listed) == 0 {
		return nil, fmt.Errorf("%s holds no file", folder)
	}
	read, err := c.readObjects(ctx, dir, listed)
	if err != nil {
		return nil, err
	}
	files := make(map[string]ng.ImageFile, len(read))
	for i, file := range read {
		files[strings.TrimPrefix(file.Path, folder+"/")] = ng.ImageFile{Text: string(file.Data), Executable: listed[i].mode == executableFile}
	}
	return files, nil
}

// listFiles lists what the pathspecs match on the default branch of the mirror at dir, all from one commit. A repo with no commits has no files.
// Unless whole, it refuses more than ng keeps of a run's output, so a pattern cannot match files without limit.
func (c CLI) listFiles(ctx context.Context, dir string, whole bool, pathspecs ...string) ([]treeFile, error) {
	result, err := c.run(ctx, "-C", dir, "rev-parse", "--verify", "--end-of-options", "HEAD^{commit}")
	if err != nil {
		failed := failure("rev-parse HEAD", result, err)
		refs, err := c.run(ctx, "-C", dir, "for-each-ref", "--count=1")
		if err == nil && refs.Stdout == "" {
			return nil, nil
		}
		return nil, failed
	}
	commit := strings.TrimSpace(result.Stdout)
	// ls-tree takes no glob, so the files are listed as what the commit adds to an empty tree.
	empty, err := c.run(ctx, "-C", dir, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return nil, failure("hash-object", empty, err)
	}
	args := slices.Concat([]string{"-C", dir, "diff-tree", "-r", "-z", "--no-renames", strings.TrimSpace(empty.Stdout), commit, "--"}, pathspecs)
	listed, err := c.runWithOptions(ctx, command.Options{KeepAll: whole}, args...)
	if err != nil {
		return nil, failure("diff-tree", listed, err)
	}
	// A listing as long as what ng keeps of it may have been cut short, and a file left off it would go unread without a word.
	if !whole && len(listed.Stdout) >= command.MaxCapture {
		return nil, fmt.Errorf("list %s in %s: more files match than ng can read", strings.Join(pathspecs, " "), dir)
	}
	var files []treeFile
	fields := strings.Split(strings.TrimSuffix(listed.Stdout, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		// Each file is ":<old mode> <new mode> <old object> <new object> <status>", then its path.
		about := strings.Fields(fields[i])
		if len(about) != 5 {
			return nil, fmt.Errorf("git diff-tree: cannot read %q", fields[i])
		}
		files = append(files, treeFile{path: fields[i+1], mode: about[1], object: about[3]})
	}
	return files, nil
}

// readSmall is readObjects refusing a file too large before any is read.
func (c CLI) readSmall(ctx context.Context, dir string, listed []treeFile) ([]ng.RepoFile, error) {
	sizes, err := c.runWithOptions(ctx, command.Options{Input: objectLines(listed)}, "-C", dir, "cat-file", "--batch-check=%(objectsize)")
	if err != nil {
		return nil, failure("cat-file --batch-check", sizes, err)
	}
	lines := strings.Split(strings.TrimSuffix(sizes.Stdout, "\n"), "\n")
	if len(lines) != len(listed) {
		return nil, fmt.Errorf("git cat-file --batch-check: %d lines for %d files", len(lines), len(listed))
	}
	for i, line := range lines {
		size, err := strconv.Atoi(line)
		switch {
		case err != nil:
			// git prints the object and "missing" for one the mirror does not hold.
			return nil, fmt.Errorf("read %s: git cat-file says %q", listed[i].path, line)
		case size > maxRepoFile:
			return nil, fmt.Errorf("read %s: larger than %d bytes", listed[i].path, maxRepoFile)
		}
	}
	return c.readObjects(ctx, dir, listed)
}

// readObjects reads every file in one run of git.
func (c CLI) readObjects(ctx context.Context, dir string, listed []treeFile) ([]ng.RepoFile, error) {
	read, err := c.runWithOptions(ctx, command.Options{Input: objectLines(listed), KeepAll: true}, "-C", dir, "cat-file", "--batch=%(objectsize)")
	if err != nil {
		return nil, failure("cat-file --batch", read, err)
	}
	files := make([]ng.RepoFile, 0, len(listed))
	rest := read.Stdout
	for _, file := range listed {
		// Each object is its size on a line, then that many bytes, then a line end.
		header, after, _ := strings.Cut(rest, "\n")
		size, err := strconv.Atoi(header)
		if err != nil || size+1 > len(after) {
			return nil, fmt.Errorf("read %s: git cat-file printed less than it said", file.path)
		}
		files = append(files, ng.RepoFile{Path: file.path, Data: []byte(after[:size])})
		rest = after[size+1:]
	}
	return files, nil
}

func objectLines(listed []treeFile) string {
	var lines strings.Builder
	for _, file := range listed {
		lines.WriteString(file.object + "\n")
	}
	return lines.String()
}
