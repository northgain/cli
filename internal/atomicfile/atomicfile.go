// Package atomicfile writes a file whole, so an ng that ends part way never leaves half of one. It does not guard against a loss of power.
package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Write puts a file with data and mode at path, in place of anything there. It leaves nothing behind when it fails.
func Write(path string, data []byte, mode fs.FileMode) error {
	staged, err := Stage(path, data, mode)
	if err != nil {
		return err
	}
	if err := os.Rename(staged, path); err != nil {
		return errors.Join(err, os.Remove(staged))
	}
	return nil
}

// Stage writes data to a new hidden file beside path and returns its name, so the caller can move it into place in one step.
// It leaves nothing behind when it fails.
func Stage(path string, data []byte, mode fs.FileMode) (string, error) {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return "", err //nolint:wrapcheck // the caller says what was being written
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Chmod(mode), file.Close()); err != nil {
		return "", errors.Join(err, os.Remove(file.Name()))
	}
	return file.Name(), nil
}
