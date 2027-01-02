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
		if err := tell(ctx, tx, note, at); err != nil {
			return false, err
		}
	}
	return true, settleOutOfReach(ctx, tx, []string{over.Worker.Target}, at)
}

// refuseRequests answers each open request about the worker, an unfinished start of it too, which could otherwise link it again, and each read of all its old orchestrator's workers.
// They count as heard, so the same request made once the worker is handed back is carried out anew.
func refuseRequests(ctx context.Context, tx *sql.Tx, over ng.Handover, at time.Time) error {
	const refuse = `UPDATE requests SET state = 'answered', answer = ?, answered_at = ?, heard = 1 WHERE id IN (SELECT id FROM open_requests) AND `
	_, err := tx.ExecContext(ctx, refuse+`worker = ? AND orchestrator != ?`,
		ng.RequestAnswer{Problems: []ng.Diagnostic{*ng.NotYourWorker(over.Worker.Target)}}.Encode(), millis(at), over.Worker.Target, over.To.Target)
	if err != nil {
		return fmt.Errorf("refuse the requests still open about it: %w", err)
	}
	_, err = tx.ExecContext(ctx, refuse+`action = ? AND orchestrator = ?`,
		ng.RequestAnswer{Problems: []ng.Diagnostic{ng.WorkersChanged()}}.Encode(), millis(at), string(ng.RequestWorkers), over.From)
	if err != nil {
		return fmt.Errorf("refuse the reads of %s's workers: %w", over.From, err)
	}
	return nil
}

// forgetAgent deletes an agent, and with it its link to its orchestrator and to its workers, who can then no longer reach one another.
func forgetAgent(ctx context.Context, tx *sql.Tx, target string, at time.Time) error {
	left, err := workersOf(ctx, tx, target)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM agents WHERE target = ?`, target); err != nil {
		return fmt.Errorf("forget it: %w", err)
	}
	return settleOutOfReach(ctx, tx, append(left, target), at)
}

// settleOutOfReach closes each open question from or to one of moved that can no longer be answered, and tells its asker.
// Any other open message between two out of reach is never reported, since a report says how its receiver is doing.
func settleOutOfReach(ctx context.Context, tx *sql.Tx, moved []string, at time.Time) error {
	for _, target := range moved {
		open, err := openAround(ctx, tx, target)
		if err != nil {
			return fmt.Errorf("list the open messages of %s: %w", target, err)
		}
		for _, message := range open {
			if err := settle(ctx, tx, message, at); err != nil {
				return err
			}
		}
	}
	return nil
}

func settle(ctx context.Context, tx *sql.Tx, message ng.HubMessage, at time.Time) error {
	sender, receiver, err := placesOf(ctx, tx, message)
	if err != nil || !ng.Unanswerable(sender, receiver) {
		return err
	}
	if message.Kind != ng.MessageQuestion {
		if sender.Target == "" {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET reported_at = ? WHERE id = ? AND reported_at IS NULL`, millis(at), message.ID); err != nil {
			return fmt.Errorf("leave message %d unreported: %w", message.ID, err)
		}
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET acked_at = ? WHERE id = ?`, millis(at), message.ID); err != nil {
		return fmt.Errorf("close question %d: %w", message.ID, err)
	}
	if sender.Target == "" {
		return nil
	}
	note, err := ng.QuestionClosed(message.ID, message.From, message.To)
	if err != nil {
		return err //nolint:wrapcheck // the caller says what it was doing
	}
	return tell(ctx, tx, note, at)
}

// openAround is each open message from or to target but the hub's own, without its text.
func openAround(ctx context.Context, tx *sql.Tx, target string) ([]ng.HubMessage, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, kind, sender, recipient FROM open_messages WHERE ?1 IN (sender, recipient) AND sender != ?2 ORDER BY id`, target, ng.HubSender)
	if err != nil {
		return nil, err //nolint:wrapcheck // settleOutOfReach says what it was doing
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var open []ng.HubMessage
	for rows.Next() {
		var message ng.HubMessage
		if err := rows.Scan(&message.ID, &message.Kind, &message.From, &message.To); err != nil {
			return nil, err //nolint:wrapcheck // settleOutOfReach says what it was doing
		}
		open = append(open, message)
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
