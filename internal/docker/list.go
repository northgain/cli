package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// list runs a docker list command with --format '{{json .}}' and parses each line it prints as a T.
func list[T any](ctx context.Context, r runner, args ...string) ([]T, error) {
	result, err := r.Run(ctx, "docker", append(args, "--format", "{{json .}}")...)
	if err != nil {
		return nil, result.Explain(err) //nolint:wrapcheck // each caller says what it listed
	}
	var entries []T
	for line := range strings.Lines(result.Stdout) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var entry T
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			return nil, fmt.Errorf("parse %q: %w", strings.TrimSpace(line), err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
