package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/brain"
	"github.com/northgain/cli/internal/ng"
)

// errBrainNotSynced ends a sync that left the clone alone; the diagnostics already said why.
var errBrainNotSynced = errors.New("the brain was not synced")

// Enough of a commit to tell two apart at a glance; --json carries the whole of it.
const shortCommitLength = 7

func newBrainSyncCommand(b Brain) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Bring this Mac's copy of the brain up to date",
		Long: "Bring this Mac's copy of the brain up to date.\n\n" +
			"The first run clones the brain's repo. Every run after that fetches and fast-forwards the clone.\n" +
			"Where the repo is and where the clone lives are set under [brain] in ng's config file.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if b.Problem != nil {
				return fmt.Errorf("brain sync: %w", b.Problem)
			}
			result, err := b.Sync.Run(cmd.Context(), brain.SyncInput{Repo: b.Repo, Dir: b.Dir})
			if err != nil {
				return fmt.Errorf("brain: %w", err)
			}
			write := writeBrainSyncText
			if asJSON {
				write = writeBrainSyncJSON
			}
			if err := write(cmd.OutOrStdout(), result); err != nil {
				return fmt.Errorf("print brain sync: %w", err)
			}
			if len(result.Diagnostics) > 0 {
				return errBrainNotSynced
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
	return cmd
}

func writeBrainSyncText(out io.Writer, result brain.SyncResult) error {
	var text strings.Builder
	switch {
	case len(result.Diagnostics) > 0:
		for _, d := range result.Diagnostics {
			text.WriteString(d.Summary + "\n  " + d.Detail + "\n")
			if d.Fix != "" {
				text.WriteString("  Fix: " + d.Fix + "\n")
			}
		}
	case result.Cloned:
		text.WriteString("Cloned " + result.Repo + " into " + result.Dir + "\nNow at " + shortCommit(result.After) + ".\n")
	case result.Before == result.After:
		text.WriteString("Already up to date at " + shortCommit(result.After) + ".\n")
	default:
		text.WriteString("Updated " + result.Dir + " from " + shortCommit(result.Before) + " to " + shortCommit(result.After) + ".\n")
	}
	_, err := io.WriteString(out, text.String())
	return err //nolint:wrapcheck // the caller says what was being printed
}

func shortCommit(commit string) string {
	return commit[:min(len(commit), shortCommitLength)]
}

type brainSyncJSON struct {
	Synced      bool            `json:"synced"`
	Repo        string          `json:"repo"`
	Dir         string          `json:"dir"`
	Cloned      bool            `json:"cloned"`
	Before      string          `json:"before"`
	After       string          `json:"after"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

func writeBrainSyncJSON(out io.Writer, result brain.SyncResult) error {
	view := brainSyncJSON{
		Synced:      len(result.Diagnostics) == 0,
		Repo:        result.Repo,
		Dir:         result.Dir,
		Cloned:      result.Cloned,
		Before:      result.Before,
		After:       result.After,
		Diagnostics: append([]ng.Diagnostic{}, result.Diagnostics...),
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	// A fix must stay a command the user can copy.
	encoder.SetEscapeHTML(false)
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}
