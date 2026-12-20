package docker

import (
	"archive/tar"
	"fmt"
	"io"
	"strings"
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
