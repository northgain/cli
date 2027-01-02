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

// HandWorker moves a worker as over says, in one transaction that also refuses every request still open about it from any other orchestrator,
// closes the questions the move leaves without an answer, and tells the worker and each orchestrator.
// It reports false, having changed nothing, when the worker or an orchestrator is not as over says. Done again, it changes nothing and tells no one.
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
		if known, err := knows(ctx, tx, one); err != nil || !known {
			return false, err
		}
	}
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT orchestrator FROM worker_orchestrator WHERE worker = ?`, over.Worker.Target).Scan(&owner)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("find its orchestrator: %w", err)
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
	return true, closeUnanswerable(ctx, tx, over.Worker.Target, at)
}

func knows(ctx context.Context, tx *sql.Tx, agent ng.HubAgent) (bool, error) {
	var known bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM agents WHERE target = ? AND role = ? AND token_hash = ?)`,
		agent.Target, string(agent.Role), agent.TokenHash[:]).Scan(&known)
	if err != nil {
		return false, fmt.Errorf("look for %s: %w", agent.Target, err)
	}
	return known, nil
}

// refuseRequests answers each open request about the worker, a start that made it and has not ended too, which could otherwise link it again.
// They count as heard, so the same request made once the worker is handed back is carried out anew.
func refuseRequests(ctx context.Context, tx *sql.Tx, over ng.Handover, at time.Time) error {
	refusal := ng.RequestAnswer{Problems: []ng.Diagnostic{*ng.NotYourWorker(over.Worker.Target)}}.Encode()
	_, err := tx.ExecContext(ctx, `UPDATE requests SET state = 'answered', answer = ?, answered_at = ?, heard = 1
WHERE worker = ? AND orchestrator != ? AND id IN (SELECT id FROM open_requests)`, refusal, millis(at), over.Worker.Target, over.To.Target)
	if err != nil {
		return fmt.Errorf("refuse the requests still open about it: %w", err)
	}
	return nil
}

// closeUnanswerable closes each open question from or to agent whose asker is gone, or is out of its recipient's reach as message.Siblings finds it,
// and tells an asker that is still there. One to an agent that is gone is left open.
func closeUnanswerable(ctx context.Context, tx *sql.Tx, agent string, at time.Time) error {
	rows, err := tx.QueryContext(ctx, `
WITH team AS (
	SELECT a.target, CASE a.role WHEN ?1 THEN a.target ELSE o.orchestrator END AS lead
	FROM agents AS a LEFT JOIN worker_orchestrator AS o ON o.worker = a.target
)
UPDATE messages SET acked_at = ?2 WHERE id IN (
	SELECT q.id FROM open_messages AS q LEFT JOIN team AS asker ON asker.target = q.sender LEFT JOIN team AS asked ON asked.target = q.recipient
	WHERE q.kind = 'question' AND ?3 IN (q.sender, q.recipient) AND (asker.target IS NULL OR asked.target IS NOT NULL AND (asker.lead IS NULL OR asker.lead IS NOT asked.lead))
)
RETURNING id, sender, recipient, sender IN (SELECT target FROM agents)`, string(ng.RoleOrchestrator), millis(at), agent)
	if err != nil {
		return fmt.Errorf("close the questions no one can answer: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var notes []ng.HubNote
	for rows.Next() {
		var id int64
		var asker, recipient string
		var there bool
		if err := rows.Scan(&id, &asker, &recipient, &there); err != nil {
			return fmt.Errorf("close the questions no one can answer: %w", err)
		}
		if !there {
			continue
		}
		note, err := ng.QuestionClosed(id, asker, recipient)
		if err != nil {
			return err //nolint:wrapcheck // the caller says what it was doing
		}
		notes = append(notes, note)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("close the questions no one can answer: %w", err)
	}
	for _, note := range notes {
		if err := tell(ctx, tx, note, at); err != nil {
			return err
		}
	}
	return nil
}
