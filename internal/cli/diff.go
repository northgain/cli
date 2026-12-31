package cli

import (
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

func newDiffCommand(diff agent.Diff) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "diff <name>",
		Short: "Print what an agent changed in each repo",
		Long: "Print, for each repo an agent clones, its commits on a branch or a detached HEAD and not on the remote's default branch, as git log -p prints them,\n" +
			"then the changes it has not committed, then the files git does not track.\n\n" +
			"A stopped agent is read from a copy, and is never started. The logins and tokens ng gave the agent are shown as [redacted].",
		Args: exactArgs("an agent's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := diff.Run(cmd.Context(), agent.DiffInput{Target: args[0]})
			return respondDiagnosed(cmd, err, false, result.Diagnostics, errNotRead, func(out io.Writer) error {
				if asJSON {
					return writeDiffJSON(out, result)
				}
				return writeText(out, diffText(result))
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the changes as JSON")
	return cmd
}

func diffText(result agent.DiffResult) string {
	var text strings.Builder
	for i, repo := range result.Repos {
		if i > 0 {
			text.WriteString("\n")
		}
		branch := repo.Default
		if branch == "" {
			branch = "its remote's default branch, which has none"
		}
		text.WriteString(repo.Repo.Name + "\n")
		writePart(&text, "Commits not on "+branch, repo.Commits)
		writePart(&text, "Not committed", repo.Uncommitted)
		untracked := repo.Untracked
		writePart(&text, "Not tracked", ng.DiffPart{Text: strings.Join(oneLineNames(untracked.Names), "\n"), Cut: untracked.Cut, Failed: untracked.Failed})
	}
	if len(result.Diagnostics) > 0 && text.Len() > 0 {
		text.WriteString("\n")
	}
	writeDiagnostics(&text, result.Diagnostics)
	return text.String()
}

// writePart writes a part of a repo's changes under its heading, saying when it is empty, cut, or could not be read.
func writePart(text *strings.Builder, heading string, part ng.DiffPart) {
	switch {
	case part.Failed != "":
		text.WriteString(heading + ": not read, " + part.Failed + "\n")
		return
	case part.Text == "":
		text.WriteString(heading + ": none\n")
		return
	}
	text.WriteString(heading + ":\n")
	writeIndented(text, part.Text)
	if part.Cut {
		text.WriteString("  … the rest was left out, past the size ng reads\n")
	}
}

type diffJSON struct {
	agentJSON
	Repos       []repoDiffJSON  `json:"repos"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

type repoDiffJSON struct {
	Repo        string        `json:"repo"`
	Default     string        `json:"default"`
	Commits     diffPartJSON  `json:"commits"`
	Uncommitted diffPartJSON  `json:"uncommitted"`
	Untracked   untrackedJSON `json:"untracked"`
}

type diffPartJSON struct {
	Text   string `json:"text"`
	Cut    bool   `json:"cut"`
	Failed string `json:"failed"`
}

type untrackedJSON struct {
	Names  []string `json:"names"`
	Cut    bool     `json:"cut"`
	Failed string   `json:"failed"`
}

func writeDiffJSON(out io.Writer, result agent.DiffResult) error {
	repos := make([]repoDiffJSON, 0, len(result.Repos))
	for _, repo := range result.Repos {
		repos = append(repos, repoDiffJSON{
			Repo:        repo.Repo.Name,
			Default:     repo.Default,
			Commits:     diffPartJSON(repo.Commits),
			Uncommitted: diffPartJSON(repo.Uncommitted),
			Untracked:   untrackedJSON{Names: orEmpty(repo.Untracked.Names), Cut: repo.Untracked.Cut, Failed: repo.Untracked.Failed},
		})
	}
	return writeJSON(out, diffJSON{agentJSON: newAgentJSON(result.Agent), Repos: repos, Diagnostics: orEmpty(result.Diagnostics)})
}

// oneLineNames quotes, as Go does, each name that holds a line end or a tab, so one name never reads as two.
func oneLineNames(names []string) []string {
	shown := make([]string, len(names))
	for i, name := range names {
		shown[i] = name
		if strings.ContainsAny(name, "\n\t") {
			shown[i] = strconv.Quote(name)
		}
	}
	return shown
}
