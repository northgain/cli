package ng

import "path/filepath"

// IsFileName reports whether name stays in the folder it is put in.
func IsFileName(name string) bool {
	return filepath.IsLocal(name) && filepath.Base(name) == name
}
