package hub

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// mostPinging is less than the time the hub's health check gives a ping.
const mostPinging = 4 * time.Second

// Ping asks the hub at address whether it answers, with a token no agent has.
// The hub refuses it only once its store says whose a token is, so a refusal proves the hub and its store both answer.
func Ping(ctx context.Context, address string) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+address+"/", http.NoBody)
	if err != nil {
		return fmt.Errorf("ask the hub at %s: %w", address, err)
	}
	req.Header.Set("Authorization", "Bearer "+rand.Text())
	resp, err := (&http.Client{Timeout: mostPinging}).Do(req)
	if err != nil {
		return fmt.Errorf("ask the hub at %s: %w", address, err)
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusUnauthorized {
		return fmt.Errorf("ask the hub at %s: it answered %s, not that the token is no agent's", address, resp.Status)
	}
	return nil
}
