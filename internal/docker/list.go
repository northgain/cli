package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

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
			// The line is left out: an inspect's line holds the container's environment, and with it a login.
			return nil, fmt.Errorf("parse docker's output: %w", err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
