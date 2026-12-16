package config

import (
	"maps"
	"os"
	"reflect"
	"strings"
	"testing"
)

const skillPath = "../../skills/ng-setup/SKILL.md"

func TestSkill_ListsExactlyTheKeysNgKnows(t *testing.T) {
	want := map[string]string{}
	for field := range reflect.TypeFor[settings]().Fields() {
		name := field.Tag.Get("toml")
		if !known(name) {
			t.Errorf("settings has the key %q, which known refuses", name)
		}
		want[name] = field.Type.Kind().String()
	}

	got := skillKeys(t)

	if !maps.Equal(got, want) {
		t.Errorf("%s lists the keys %v, want %v, the keys and types of settings", skillPath, got, want)
	}
}

// skillKeys returns the type the skill gives each key in its table.
func skillKeys(t *testing.T) map[string]string {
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
	keys := map[string]string{}
	for row := range strings.Lines(table) {
		cells := strings.Split(row, "|")
		if len(cells) < 4 || !strings.HasPrefix(strings.TrimSpace(cells[1]), "`") {
			continue
		}
		keys[strings.Trim(strings.TrimSpace(cells[1]), "`")] = strings.TrimSpace(cells[2])
	}
	return keys
}
