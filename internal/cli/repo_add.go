package cli

import (
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

// errRepoNotAdded ends an add a diagnostic refused; the diagnostic already said why.
var errRepoNotAdded = errors.New("the repo was not added")

func newRepoAddCommand(add setup.AddRepo) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "add <url>",
		Short: "Add a repo agents work on, and keep a mirror of it",
		Long: "Add a repo agents work on, and keep a mirror of it.\n\n" +
			"The url is the repo's https or ssh address. Both addresses of one repo name the same repo.\n" +
			"The first run makes a mirror of the repo under ~/.cache/ng/repos, then adds a [[repos]] table to config.toml.\n" +
			"A repo already added is not added again: its mirror is fetched, or made when it is missing.\n" +
			"The address never holds a password or token; git's credential helper supplies them.",
		Args: exactArgs("a repo's url", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := add.Run(cmd.Context(), setup.AddRepoInput{URL: args[0]})
			// A mirror made before the config file failed is still said, so the user knows what is on disk.
			return respondDiagnosedAfter(cmd, err, len(result.Actions) > 0, result.Diagnostics, errRepoNotAdded, func(out io.Writer) error {
				if asJSON {
					return writeRepoAddJSON(out, result)
				}
				return writeText(out, repoAddText(result))
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
	return cmd
}

// repoAddText says what the run did, in the order it did it.
func repoAddText(result setup.AddRepoResult) string {
	var text strings.Builder
	writeDiagnostics(&text, result.Diagnostics)
	name := result.Repo.Name
	if result.WasListed {
		text.WriteString(name + " is already added.\n")
	}
	for _, action := range result.Actions {
		switch action {
		case ng.MirrorRepo:
			text.WriteString("Mirrored " + name + " into " + result.Mirror + "\n")
		case ng.FetchRepo:
			text.WriteString("Fetched " + name + " into " + result.Mirror + "\n")
		case ng.ListRepo:
			text.WriteString("Added " + name + ".\n")
		}
	}
	return text.String()
}

type repoAddJSON struct {
	Repo   string `json:"repo"`
	URL    string `json:"url"`
	Mirror string `json:"mirror"`
	// Added means this run listed the repo in config.toml, and AlreadyAdded that it was listed before.
	Added        bool            `json:"added"`
	AlreadyAdded bool            `json:"already_added"`
	Mirrored     bool            `json:"mirrored"`
	Fetched      bool            `json:"fetched"`
	Diagnostics  []ng.Diagnostic `json:"diagnostics"`
}

func writeRepoAddJSON(out io.Writer, result setup.AddRepoResult) error {
	return writeJSON(out, repoAddJSON{
		Repo:         result.Repo.Name,
		URL:          result.Repo.URL,
		Mirror:       result.Mirror,
		Added:        result.Did(ng.ListRepo),
		AlreadyAdded: result.WasListed,
		Mirrored:     result.Did(ng.MirrorRepo),
		Fetched:      result.Did(ng.FetchRepo),
		Diagnostics:  orEmpty(result.Diagnostics),
	})
}
