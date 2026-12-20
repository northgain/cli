package docker

import (
	"maps"
	"slices"
)

// labelArgs is the arguments that put every label in labels on what Docker makes.
func labelArgs(labels map[string]string) []string {
	return labelPairs("--label", "", labels)
}

// labelFilters is the arguments that match only what carries every label in labels.
func labelFilters(labels map[string]string) []string {
	return labelPairs("--filter", "label=", labels)
}

// labelPairs is flag before each label, as prefix then name=value, in the order of their names.
func labelPairs(flag, prefix string, labels map[string]string) []string {
	args := make([]string, 0, 2*len(labels))
	for _, name := range slices.Sorted(maps.Keys(labels)) {
		args = append(args, flag, prefix+name+"="+labels[name])
	}
	return args
}
