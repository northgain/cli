package cli

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// newHubRequestAnswerCommand keeps the answer to a request, read from its input. One already answered keeps the answer it has, so it can be run again.
func newHubRequestAnswerCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	return requestStep(open, "answer", "Answer a request with what the input holds", func(cmd *cobra.Command, requests HubRequests, key string) error {
		answer, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), ng.MostHubText+1))
		if err != nil {
			return fmt.Errorf("read the answer: %w", err)
		}
		if _, err := ng.ParseRequestAnswer(string(answer)); err != nil {
			return fmt.Errorf("read the answer: %w", err)
		}
		_, err = requests.AnswerRequest(cmd.Context(), key, string(answer), now())
		return err //nolint:wrapcheck // the store says what it was doing
	})
}
