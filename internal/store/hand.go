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

// HandWorker moves a worker as over says, refuses the requests and closes the questions that end with it, and tells each agent, in one transaction.
// It reports false, having changed nothing, when an agent is not as over says. Done again, it changes nothing and tells no one.
func (s *Store) HandWorker(ctx context.Context, over ng.Handover, at time.Time) (bool, error) {
	var moved bool
	err := checkTime(at)
	if err == nil {
		err = sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
			moved, err = handWorker(ctx, tx, over, at)
			return err
		})
	}
	if err != nil {
		return false, fmt.Errorf("hand over worker %s: %w", over.Worker.Target, err)
	}
	return moved, nil
}

func handWorker(ctx context.Context, tx *sql.Tx, over ng.Handover, at time.Time) (bool, error) {
	for _, one := range []ng.HubAgent{over.Worker, over.To} {
		if one == (ng.HubAgent{}) {
			continue
		}
		if known, found, err := storedAgent(ctx, tx, one.Target); err != nil || !found || known != one {
			return false, err
		}
	}
	owner, _, err := orchestratorOf(ctx, tx, over.Worker.Target)
	if err != nil {
		return false, err
	}
	switch owner {
	case over.To.Target:
		return true, nil
	case over.From:
	default:
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM worker_orchestrator WHERE worker = ?`, over.Worker.Target); err != nil {
		return false, fmt.Errorf("take it from its orchestrator: %w", err)
	}
	if over.To.Target != "" {
		if err := setOrchestrator(ctx, tx, over.Worker.Target, over.To.Target); err != nil {
			return false, err
		}
	}
	if err := refuseRequests(ctx, tx, over, at); err != nil {
		return false, err
	}
	notes, err := over.Notes()
	if err != nil {
		return false, err //nolint:wrapcheck // HandWorker says what it was doing
	}
	for _, note := range notes {
		if _, err := tell(ctx, tx, note, at); err != nil {
			return false, err
		}
	}
	return true, settleOutOfReach(ctx, tx, []string{over.Worker.Target}, at)
}

// refuseRequests refuses each request about the worker whose answer no one heard, an unfinished start of it too, which could otherwise link it again,
// and each read of all its old orchestrator's workers. Who asked is told of each the user was asked about. They count as heard, so the same request made once the worker is handed back is carried out anew.
func refuseRequests(ctx context.Context, tx *sql.Tx, over ng.Handover, at time.Time) error {
	const refuse = `UPDATE requests SET state = 'answered', answer = ?, answered_at = ?, heard = 1
WHERE (id IN (SELECT id FROM open_requests) OR state = 'answered' AND NOT heard) AND `
	const begun = `(begun_at IS NOT NULL AND NOT reads)`
	worker := over.Worker.Target
	for _, one := range []struct {
		problem *ng.Diagnostic
		which   string
		args    []any
	}{
		{ng.NotYourWorker(worker), `worker = ? AND orchestrator != ? AND NOT ` + begun, []any{worker, over.To.Target}},
		{ng.LostMidRequest(worker), `worker = ? AND orchestrator != ? AND ` + begun, []any{worker, over.To.Target}},
		{ng.WorkersChanged(), `action = ? AND orchestrator = ?`, []any{string(ng.RequestWorkers), over.From}},
	} {
		answer := ng.RequestAnswer{Problems: []ng.Diagnostic{*one.problem}}.Encode()
		refused, err := scanRequests(tx.QueryContext(ctx, refuse+one.which+` RETURNING `+requestColumns, append([]any{answer, millis(at)}, one.args...)...))
		if err != nil {
			return fmt.Errorf("refuse the requests still open about it: %w", err)
		}
		for _, request := range refused {
			if err := tellClosed(ctx, tx, request, at); err != nil {
				return err
			}
		}
	}
	return nil
}

// forgetAgent deletes an agent, and with it its link to its orchestrator and to its workers, who can then no longer reach one another.
func forgetAgent(ctx context.Context, tx *sql.Tx, target string, at time.Time) error {
	left, err := workersOf(ctx, tx, target)
	if err != nil {
		return err
	}
	if err := dropApprovals(ctx, tx, target, at); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM agents WHERE target = ?`, target); err != nil {
		return fmt.Errorf("forget it: %w", err)
	}
	return settleOutOfReach(ctx, tx, append(left, target), at)
}

// settleOutOfReach closes each open question from or to one of moved that can no longer be answered, and tells its asker.
func settleOutOfReach(ctx context.Context, tx *sql.Tx, moved []string, at time.Time) error {
	for _, target := range moved {
		open, err := questionsAround(ctx, tx, target)
		if err != nil {
			return fmt.Errorf("list the open questions of %s: %w", target, err)
		}
		for _, question := range open {
			if err := settle(ctx, tx, question, at); err != nil {
				return err
			}
		}
	}
	return nil
}

func settle(ctx context.Context, tx *sql.Tx, question ng.HubMessage, at time.Time) error {
	asker, receiver, err := placesOf(ctx, tx, question)
	if err != nil || !ng.Unanswerable(asker, receiver) {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET acked_at = ? WHERE id = ?`, millis(at), question.ID); err != nil {
		return fmt.Errorf("close question %d: %w", question.ID, err)
	}
	if asker.Target == "" {
		return nil
	}
	note, err := ng.QuestionClosed(question.ID, question.From, question.To)
	if err != nil {
		return err //nolint:wrapcheck // the caller says what it was doing
	}
	_, err = tell(ctx, tx, note, at)
	return err
}

// questionsAround is each open question from or to target, without its text.
func questionsAround(ctx context.Context, tx *sql.Tx, target string) ([]ng.HubMessage, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, sender, recipient FROM open_messages WHERE kind = 'question' AND ? IN (sender, recipient) ORDER BY id`, target)
	if err != nil {
		return nil, err //nolint:wrapcheck // settleOutOfReach says what it was doing
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var open []ng.HubMessage
	for rows.Next() {
		var question ng.HubMessage
		if err := rows.Scan(&question.ID, &question.From, &question.To); err != nil {
			return nil, err //nolint:wrapcheck // settleOutOfReach says what it was doing
		}
		open = append(open, question)
	}
	return open, rows.Err() //nolint:wrapcheck // settleOutOfReach says what it was doing
}

// placesOf is where the sender and the recipient of a message are. An agent the hub does not know is in no place.
func placesOf(ctx context.Context, tx *sql.Tx, message ng.HubMessage) (sender, receiver ng.TeamPlace, err error) {
	for target, place := range map[string]*ng.TeamPlace{message.From: &sender, message.To: &receiver} {
		err := tx.QueryRowContext(ctx, `SELECT a.target, a.role, coalesce(o.orchestrator, '')
FROM agents AS a LEFT JOIN worker_orchestrator AS o ON o.worker = a.target WHERE a.target = ?`, target).Scan(&place.Target, &place.Role, &place.Orchestrator)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return ng.TeamPlace{}, ng.TeamPlace{}, fmt.Errorf("find the team of %s: %w", target, err)
		}
	}
	return sender, receiver, nil
}
