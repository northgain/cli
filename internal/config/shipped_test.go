package config

import (
	"slices"
	"testing"
)

// A file on a user's Mac is updated only when its hash is in the list, so the list must hold every text ng ever shipped.
func TestShipped_EveryFileHasItsHashListed(t *testing.T) {
	files := New(t.TempDir(), nil)
	for _, folder := range []string{kindsDir, "trackers"} {
		names, err := files.shippedNames(folder)
		if err != nil {
			t.Fatal(err)
		}
		listed, err := files.shippedHashes(folder)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			current, err := shippedTree.ReadFile(folder + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if hash := hashOf(current); !slices.Contains(listed[name], hash) {
				t.Errorf("%s/%s changed: add the line %q to %s/%s, and never take a line out of it", folder, name, hash+"  "+name, folder, shippedHashesName)
			}
		}
	}
}
