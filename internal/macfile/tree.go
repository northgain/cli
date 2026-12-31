package macfile

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

const (
	// gitDir is the folder, or for a worktree the file, at the top of a checkout.
	gitDir = ".git"

	notFollowed = "it is a link, which is not followed"
)

// NgFiles reads every file of every .ng folder below root, by the checkout it is in: the nearest folder holding .git, or root.
// It follows no link below root, leaves out each folder ng.SkipsFolder names, and goes on past a place it cannot read, which it lists.
func (f Files) NgFiles(ctx context.Context, root string) (ng.CheckoutsFound, error) {
	// The folder ng runs in may be reached through a link, which the walk would not enter.
	walked, err := realPath(root)
	if err != nil {
		return ng.CheckoutsFound{}, err
	}
	// root is a checkout whether or not it holds .git; every other checkout holds one.
	checkouts := map[string]bool{".": true}
	files := map[string][]ng.RepoFile{}
	var unread []ng.Unread
	err = filepath.WalkDir(walked, func(at string, entry fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr //nolint:wrapcheck // NgFiles wraps what the walk hands back
		}
		if err != nil && at == walked {
			return err
		}
		rel, relErr := filepath.Rel(walked, at)
		if relErr != nil {
			return relErr //nolint:wrapcheck // NgFiles wraps what the walk hands back
		}
		rel = filepath.ToSlash(rel)
		isLink := entry != nil && entry.Type()&fs.ModeSymlink != 0
		switch {
		case err != nil:
			unread = append(unread, notRead(rel, checkouts, err.Error()))
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
		case entry.IsDir() && ng.SkipsFolder(rel):
			return fs.SkipDir
		case entry.IsDir():
			if isCheckout(at) {
				checkouts[rel] = true
			}
		case isLink && ng.InNg(rel):
			unread = append(unread, notRead(rel, checkouts, notFollowed))
		case !ng.UnderNg(rel):
		default:
			data, err := f.Read(ctx, at, ng.MostNgFile)
			if err != nil {
				unread = append(unread, notRead(rel, checkouts, err.Error()))
				return nil
			}
			dir, inside := checkoutOf(rel, checkouts)
			files[dir] = append(files[dir], ng.RepoFile{Path: inside, Data: []byte(data)})
		}
		return nil
	})
	if err != nil {
		return ng.CheckoutsFound{}, fmt.Errorf("walk: %w", err)
	}
	found := ng.CheckoutsFound{Unread: unread}
	for _, u := range unread {
		if _, listed := files[u.Repo.Name]; !listed && ng.InNg(path.Join(u.Repo.Name, u.Path)) {
			files[u.Repo.Name] = nil
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(files)) {
		top := filepath.Join(walked, filepath.FromSlash(dir))
		if dir == "." {
			top = checkoutAbove(walked)
		}
		found.Checkouts = append(found.Checkouts, ng.CheckoutFiles{RepoFiles: ng.RepoFiles{Repo: ng.Repo{Name: dir}, Files: files[dir]}, Top: top})
	}
	return found, nil
}

// CheckoutTop is the top of the checkout dir is in: dir or the nearest folder above it that holds .git. It is empty when dir is in none.
func (Files) CheckoutTop(_ context.Context, dir string) (string, error) {
	followed, err := realPath(dir)
	if err != nil {
		return "", err
	}
	return checkoutAbove(followed), nil
}

// realPath is dir from the root of the disk, with every link in it followed, so the folders above it are the ones it is in.
func realPath(dir string) (string, error) {
	followed, err := filepath.EvalSymlinks(dir)
	if err == nil {
		followed, err = filepath.Abs(followed)
	}
	if err != nil {
		return "", fmt.Errorf("find %s: %w", dir, err)
	}
	return followed, nil
}

func checkoutAbove(dir string) string {
	for !isCheckout(dir) {
		above := filepath.Dir(dir)
		if above == dir {
			return ""
		}
		dir = above
	}
	return dir
}

// isCheckout reports whether dir is the top of a checkout. A .git that cannot be looked at is taken as none.
func isCheckout(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, gitDir))
	return err == nil
}

// checkoutOf splits a path from the root at the nearest of checkouts above it, into the checkout and the path inside it. The walk lists a folder before what it holds, so each is known by then.
func checkoutOf(rel string, checkouts map[string]bool) (dir, inside string) {
	dir = path.Dir(rel)
	for !checkouts[dir] {
		dir = path.Dir(dir)
	}
	if dir == "." {
		return dir, rel
	}
	return dir, strings.TrimPrefix(rel, dir+"/")
}

func notRead(rel string, checkouts map[string]bool, why string) ng.Unread {
	dir, inside := checkoutOf(rel, checkouts)
	return ng.Unread{Repo: ng.Repo{Name: dir}, Path: inside, Why: why}
}
