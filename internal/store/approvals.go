package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/sqlitefile"
)

// ShowRequest records that the user is asked about a taken request that needs their yes, and shown, an ng.ApprovalDetails as JSON, is what they read.
// It changes nothing for a request shown before, so what the user reads never changes under them.
func (s *Store) ShowRequest(ctx context.Context, key, shown string, at time.Time) error {
	err := errors.Join(checkTime(at), checkText(shown))
	if err == nil {
		_, err = s.db.ExecContext(ctx, `UPDATE requests SET shown = ?, shown_at = ? WHERE key = ? AND state = 'taken' AND needs_yes AND shown_at IS NULL`, shown, millis(at), key)
	}
	if err != nil {
		return fmt.Errorf("show a request to the user: %w", err)
	}
	return nil
}

// Approvals is each request that waits for the user's yes, oldest first.
func (s *Store) Approvals(ctx context.Context) ([]ng.Approval, error) {
	waiting, err := waitingApprovals(ctx, s.db)
	if err != nil {
		return nil, fmt.Errorf("list the requests that wait for the user: %w", err)
	}
	return waiting, nil
}

func waitingApprovals(ctx context.Context, on querier) ([]ng.Approval, error) {
	rows, err := on.QueryContext(ctx, `SELECT `+requestColumns+`, shown FROM waiting_approvals ORDER BY id`)
	if err != nil {
		return nil, err //nolint:wrapcheck // each caller says what it was doing
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var waiting []ng.Approval
	for rows.Next() {
		var one ng.Approval
		if one.HubRequest, _, err = scanRequest(rows, &one.Shown); err != nil {
			return nil, err
		}
		waiting = append(waiting, one)
	}
	return waiting, rows.Err() //nolint:wrapcheck // each caller says what it was doing
}

// DecideRequest keeps the user's yes to a request that waits for it, or closes it with their no, and tells who asked.
// It reports false, having changed nothing, for a request that does not wait for them any more.
func (s *Store) DecideRequest(ctx context.Context, key string, yes bool, at time.Time) (bool, error) {
	var decided bool
	err := checkTime(at)
	if err == nil {
		err = sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
			set, args := `approved_at = ?`, []any{millis(at)}
			if !yes {
				set, args = `state = 'answered', answer = ?, answered_at = ?`, []any{ng.Declined().Encode(), millis(at)}
			}
			request, found, err := scanRequest(tx.QueryRowContext(ctx, `UPDATE requests SET `+set+` WHERE key = ? AND id IN (SELECT id FROM waiting_approvals) AND made_at >= ?
RETURNING `+requestColumns, append(args, key, millis(at.Add(-ng.UserAnswersWithin)))...))
			if decided = found; err != nil || !found || yes {
				return err
			}
			return tellClosed(ctx, tx, request, at)
		})
	}
	if err != nil {
		return false, fmt.Errorf("keep the user's answer to a request: %w", err)
	}
	return decided, nil
}

// tellClosed tells the orchestrator, once, what came of an answered request the user was asked about, since no call waits for that, unless it is gone.
func tellClosed(ctx context.Context, tx *sql.Tx, request ng.HubRequest, at time.Time) error {
	if request.Approval == "" {
		return nil
	}
	var told bool
	if err := tx.QueryRowContext(ctx, `SELECT told_as IS NOT NULL FROM requests WHERE key = ?`, request.Key).Scan(&told); err != nil || told {
		return err //nolint:wrapcheck // each caller says what it was doing
	}
	asker, found, err := storedAgent(ctx, tx, request.Orchestrator)
	if err != nil || !found || asker.TokenHash != request.OrchestratorToken {
		return err
	}
	answer, err := ng.ParseRequestAnswer(request.Answer)
	if err != nil {
		return fmt.Errorf("read the answer to tell: %w", err)
	}
	note, err := request.Closed(answer)
	if err != nil {
		return err //nolint:wrapcheck // each caller says what it was doing
	}
	if err := tell(ctx, tx, note, at); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE requests SET told_as = last_insert_rowid() WHERE key = ?`, request.Key); err != nil {
		return fmt.Errorf("record what it was told: %w", err)
	}
	return nil
}

// dropApprovals closes each request of a removed orchestrator that waits for the user, who has no one left to answer.
func dropApprovals(ctx context.Context, tx *sql.Tx, orchestrator string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE requests SET state = 'withdrawn' WHERE orchestrator = ? AND id IN (SELECT id FROM waiting_approvals)`, orchestrator); err != nil {
		return fmt.Errorf("close what it asked the user: %w", err)
	}
	return nil
}
