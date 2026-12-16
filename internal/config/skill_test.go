package config

import (
	"maps"
	"os"
	"strings"
	"testing"
)

const skillPath = "../../skills/ng-setup/SKILL.md"

func TestSkill_ListsExactlyTheKeysNgKnows(t *testing.T) {
	want := map[string]string{}
	for name, kind := range keys() {
		if name == "" {
			t.Fatal("a field of settings has no toml tag")
		}
		want[name] = kind.String()
	}

	got := skillKeyTypes(t)

	if !maps.Equal(got, want) {
		t.Errorf("%s lists the keys %v, want %v, the keys and types of settings", skillPath, got, want)
	}
}

func skillKeyTypes(t *testing.T) map[string]string {
	t.Helper()
	skill, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read the skill: %v", err)
	}
	_, rest, found := strings.Cut(string(skill), "<!-- keys:start -->")
	table, _, closed := strings.Cut(rest, "<!-- keys:end -->")
	if !found || !closed {
		t.Fatalf("%s has no key table between its keys:start and keys:end marks", skillPath)
	}
	types := map[string]string{}
	for row := range strings.Lines(table) {
		cells := strings.Split(row, "|")
		if len(cells) < 4 {
			continue
		}
		key, isKey := strings.CutPrefix(strings.TrimSpace(cells[1]), "`")
		if !isKey {
			continue
		}
		key = strings.TrimSuffix(key, "`")
		if _, twice := types[key]; twice {
			t.Fatalf("%s lists the key %q twice", skillPath, key)
		}
		types[key] = strings.TrimSpace(cells[2])
	}
	return types
}
