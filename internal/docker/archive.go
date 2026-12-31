package docker

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// tarEntry is one header of an archive, and a file's content.
type tarEntry struct {
	header  *tar.Header
	content string
}

// tarOf writes entries, in order, as one archive, sizing each file by its content.
func tarOf(entries []tarEntry) (string, error) {
	var archive strings.Builder
	writer := tar.NewWriter(&archive)
	for _, entry := range entries {
		header := *entry.header
		if header.Typeflag == tar.TypeReg {
			header.Size = int64(len(entry.content))
		}
		if err := writer.WriteHeader(&header); err != nil {
			return "", fmt.Errorf("archive %s: %w", entry.header.Name, err)
		}
		if _, err := io.WriteString(writer, entry.content); err != nil {
			return "", fmt.Errorf("archive %s: %w", entry.header.Name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("archive: %w", err)
	}
	return archive.String(), nil
}

// keepWithin passes on the archive docker copied of folder, a path under the home, as an archive to extract in the home,
// with the folders above it first. It keeps only entries keep names, refuses a link that leaves the folder,
// and stops before the first file past most bytes.
func keepWithin(from io.Reader, to io.Writer, folder string, keep []string, most int64) (ng.Copied, error) {
	in, out := tar.NewReader(from), tar.NewWriter(to)
	above := path.Dir(folder)
	for _, parent := range foldersDown(above, map[string]bool{}) {
		header := owned(tar.TypeDir, parent+"/", 0o755)
		if err := out.WriteHeader(header); err != nil {
			return ng.Copied{}, fmt.Errorf("archive %s: %w", parent, err)
		}
	}
	base := path.Base(folder)
	var copied ng.Copied
	var used int64
	for {
		header, err := in.Next()
		switch {
		case errors.Is(err, io.EOF):
			return copied, closeArchive(out)
		case err != nil:
			return ng.Copied{}, fmt.Errorf("read docker's archive: %w", err)
		}
		inFolder, ok := entryIn(header.Name, base)
		switch {
		case !ok:
			return ng.Copied{}, fmt.Errorf("docker's archive of %s holds %q", folder, header.Name)
		case !kept(inFolder, keep) || !copiable(header.Typeflag):
			continue
		case header.Typeflag == tar.TypeSymlink && !linksWithin(inFolder, header.Linkname):
			return ng.Copied{}, fmt.Errorf("docker's archive of %s holds a link %q that leaves it", folder, inFolder)
		case header.Typeflag == tar.TypeReg && used+header.Size > most:
			copied.CutAt = inFolder
			return copied, closeArchive(out)
		}
		used += header.Size
		header.Name = path.Join(above, header.Name)
		if header.Typeflag == tar.TypeDir {
			header.Name += "/"
		}
		if err := out.WriteHeader(header); err != nil {
			return ng.Copied{}, fmt.Errorf("archive %s: %w", inFolder, err)
		}
		if _, err := io.Copy(out, in); err != nil {
			return ng.Copied{}, fmt.Errorf("archive %s: %w", inFolder, err)
		}
	}
}

// entryIn is name's path inside the folder docker named base in its archive, refusing one outside it.
func entryIn(name, base string) (string, bool) {
	clean := path.Clean(name)
	if clean == base {
		return "", true
	}
	inFolder, ok := strings.CutPrefix(clean, base+"/")
	return inFolder, ok && inFolder != ".." && !strings.HasPrefix(inFolder, "../")
}

// linksWithin reports whether a link at inFolder points at a path inside the folder.
func linksWithin(inFolder, target string) bool {
	if path.IsAbs(target) {
		return false
	}
	pointed := path.Join(path.Dir(inFolder), target)
	return pointed != ".." && !strings.HasPrefix(pointed, "../")
}

// kept reports whether keep names the entry at inFolder: the folder itself, an entry a keep starts, or every entry when keep is empty.
func kept(inFolder string, keep []string) bool {
	if inFolder == "" || len(keep) == 0 {
		return true
	}
	return slices.ContainsFunc(keep, func(prefix string) bool { return strings.HasPrefix(inFolder, prefix) })
}

// copiable is a folder, a file or a link: a device or a pipe in an agent's folder is left out.
func copiable(kind byte) bool {
	return kind == tar.TypeDir || kind == tar.TypeReg || kind == tar.TypeSymlink
}

func closeArchive(out *tar.Writer) error {
	if err := out.Close(); err != nil {
		return fmt.Errorf("archive: %w", err)
	}
	return nil
}
