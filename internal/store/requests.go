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

// AddRequest keeps what an orchestrator asked, waiting, and returns it as kept, or the request before it when the call is that one made again, as joinRequest says.
// One that waited ng.UntakenFor is withdrawn first. It deletes closed requests older than the audit keeps calls, and a closed read once no call can wait for it, since its answer may be long.
func (s *Store) AddRequest(ctx context.Context, request ng.HubRequest) (ng.HubRequest, error) {
	if err := checkRequest(request); err != nil {
		return ng.HubRequest{}, fmt.Errorf("keep a request from %s: %w", request.Orchestrator, err)
	}
	kept := request
	err := sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM requests WHERE state IN ('answered', 'withdrawn') AND (made_at < ? OR reads AND coalesce(answered_at, made_at) < ?)`,
			millis(request.MadeAt.Add(-ng.HubCallsKept)), millis(request.MadeAt.Add(-ng.AnswerKeptFor)))
		if err != nil {
			return fmt.Errorf("delete old ones: %w", err)
		}
		if err := withdrawUntaken(ctx, tx, request.MadeAt); err != nil {
			return err
		}
		reads := request.Action.Reads()
		if !reads {
			var joined bool
			kept, joined, err = joinRequest(ctx, tx, request)
			if err != nil || joined {
				return err
			}
		}
		var open int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM open_requests WHERE orchestrator_token = ? AND reads = ?`, request.OrchestratorToken[:], reads).Scan(&open); err != nil {
			return fmt.Errorf("count the open ones: %w", err)
		}
		if open >= request.Action.MostOpen() {
			return ng.ErrTooManyRequests
		}
		kept, _, err = scanRequest(tx.QueryRowContext(ctx, `
INSERT INTO requests (key, state, orchestrator, orchestrator_token, worker, action, reads, details, user_agreed, made_at, asked_at) VALUES (?, 'waiting', ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING `+requestColumns,
			request.Key, request.Orchestrator, request.OrchestratorToken[:], request.Worker, string(request.Action), reads, request.Details, request.UserAgreed, millis(request.MadeAt), millis(request.MadeAt)))
		return err
	})
	if err != nil {
		return ng.HubRequest{}, fmt.Errorf("keep a request from %s: %w", request.Orchestrator, err)
	}
	return kept, nil
}

// joinRequest has a call made again after its connection dropped ask for nothing twice: it joins the last request about the worker, as if made now, while that is open or its answer not heard.
// One that waits for the user is joined whatever was asked in between, so they are not asked twice.
func joinRequest(ctx context.Context, tx *sql.Tx, request ng.HubRequest) (ng.HubRequest, bool, error) {
	return scanRequest(tx.QueryRowContext(ctx, `
UPDATE requests SET made_at = ?1 WHERE id = (SELECT max(id) FROM requests WHERE orchestrator_token = ?2 AND worker = ?3 AND action = ?4 AND details = ?5 AND user_agreed = ?6 AND NOT reads AND (
	id IN (SELECT id FROM waiting_approvals) OR
	id = (SELECT max(id) FROM requests WHERE orchestrator_token = ?2 AND worker = ?3 AND state != 'withdrawn' AND NOT reads)
		AND (answered_at IS NULL OR NOT heard AND CASE WHEN told_as IS NULL THEN answered_at >= ?7 ELSE told_as IN (SELECT id FROM messages WHERE read_at IS NULL) END)))
RETURNING `+requestColumns,
		millis(request.MadeAt), request.OrchestratorToken[:], request.Worker, string(request.Action), request.Details, request.UserAgreed, millis(request.MadeAt.Add(-ng.AnswerKeptFor))))
}

func checkRequest(request ng.HubRequest) error {
	if err := request.Check(); err != nil {
		return err //nolint:wrapcheck // the caller says what it was doing
	}
	if request.OrchestratorToken.IsZero() {
		return errNoToken
	}
	if err := checkText(request.Orchestrator, request.Worker, request.Details); err != nil {
		return err
	}
	return checkTime(request.MadeAt)
}

// Request returns a request and its answer.
func (s *Store) Request(ctx context.Context, key string) (ng.HubRequest, bool, error) {
	request, found, err := scanRequest(s.db.QueryRowContext(ctx, `SELECT `+requestColumns+` FROM requests WHERE key = ?`, key))
	if err != nil {
		return ng.HubRequest{}, false, fmt.Errorf("find a request: %w", err)
	}
	return request, found, nil
}

// Starting reports whether the orchestrator of that token has an open request to start worker.
func (s *Store) Starting(ctx context.Context, orchestrator ng.TokenHash, worker string) (bool, error) {
	var starting bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM open_requests WHERE orchestrator_token = ? AND worker = ? AND action = ?)`,
		orchestrator[:], worker, string(ng.RequestStart)).Scan(&starting)
	if err != nil {
		return false, fmt.Errorf("look for a start of %s: %w", worker, err)
	}
	return starting, nil
}

// TakeRequest marks a waiting request taken, so it is never withdrawn, and returns it, one taken before too. With needsYes one not begun that does more than read waits for the user's yes.
// It finds none that is closed or unknown, or that waited ng.UntakenFor, which it withdraws, since whoever asked may have hung up.
func (s *Store) TakeRequest(ctx context.Context, key string, needsYes bool, at time.Time) (ng.HubRequest, bool, error) {
	var request ng.HubRequest
	var found bool
	err := checkTime(at)
	if err == nil {
		err = sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
			err := withdrawUntaken(ctx, tx, at)
			if err != nil {
				return err
			}
			request, found, err = scanRequest(tx.QueryRowContext(ctx, `UPDATE requests SET state = 'taken', needs_yes = needs_yes OR ? AND begun_at IS NULL AND NOT reads WHERE key = ? AND state IN ('waiting', 'taken')
RETURNING `+requestColumns, needsYes, key))
			return err
		})
	}
	if err != nil {
		return ng.HubRequest{}, false, fmt.Errorf("take a request: %w", err)
	}
	return request, found, nil
}

func withdrawUntaken(ctx context.Context, tx *sql.Tx, at time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE requests SET state = 'withdrawn' WHERE state = 'waiting' AND made_at < ?`, millis(at.Add(-ng.UntakenFor))); err != nil {
		return fmt.Errorf("withdraw those no one took: %w", err)
	}
	return nil
}

// WithdrawRequest closes a request that no ng run took, and reports false for any other.
func (s *Store) WithdrawRequest(ctx context.Context, key string) (bool, error) {
	withdrawn, err := changesOne(ctx, s.db, `UPDATE requests SET state = 'withdrawn' WHERE key = ? AND state = 'waiting'`, key)
	if err != nil {
		return false, fmt.Errorf("withdraw a request: %w", err)
	}
	return withdrawn, nil
}

// BeginRequest says how a taken request stands, and records that it is being carried out, and how it finds its worker, the first time. It finds none that is not taken.
// One that waited too long, for an ng run or for the user, is expired in place of begun, and one that lacks the user's yes is not begun either.
func (s *Store) BeginRequest(ctx context.Context, key string, run ng.WorkerRun, at time.Time) (ng.RequestStanding, bool, error) {
	var standing ng.RequestStanding
	var found bool
	err := checkTime(at)
	if err == nil {
		err = sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE requests SET begun_at = ?, last_run = ?, was_running = ? WHERE key = ? AND state = 'taken' AND begun_at IS NULL
	AND (NOT needs_yes OR approved_at IS NOT NULL) AND coalesce(approved_at, made_at) >= ?`,
				millis(at), ng.EncodeRun(run.Started), run.Running, key, millis(at.Add(-ng.MostHubCall)))
			if err != nil {
				return fmt.Errorf("mark it begun: %w", err)
			}
			standing, found, err = standingOf(ctx, tx, key, at)
			if standing.NeedsYes {
				// It is not begun, so it is planned from how its worker is now.
				standing.LastRun, standing.WasRunning = run.Started, run.Running
			}
			return err
		})
	}
	if err != nil {
		return ng.RequestStanding{}, false, fmt.Errorf("begin a request: %w", err)
	}
	return standing, found, nil
}

func standingOf(ctx context.Context, tx *sql.Tx, key string, at time.Time) (ng.RequestStanding, bool, error) {
	var standing ng.RequestStanding
	var ran string
	var token []byte
	err := tx.QueryRowContext(ctx, `
SELECT r.last_run, r.was_running, r.begun_at IS NULL AND (NOT r.needs_yes OR r.approved_at IS NOT NULL OR r.made_at < ?),
	r.needs_yes AND r.approved_at IS NULL, CASE WHEN r.approved_at IS NULL THEN '' ELSE r.shown END,
	EXISTS (SELECT 1 FROM agents AS a WHERE a.target = r.orchestrator AND a.token_hash = r.orchestrator_token AND a.role = ?),
	coalesce((SELECT o.orchestrator FROM worker_orchestrator AS o WHERE o.worker = r.worker), ''),
	(SELECT w.token_hash FROM agents AS w WHERE w.target = r.worker)
FROM requests AS r WHERE r.key = ? AND r.state = 'taken'`, millis(ng.OldestAnswerable(at)), string(ng.RoleOrchestrator), key).
		Scan(&ran, &standing.WasRunning, &standing.Expired, &standing.NeedsYes, &standing.Shown, &standing.Stands, &standing.Owner, &token)
	if errors.Is(err, sql.ErrNoRows) {
		return ng.RequestStanding{}, false, nil
	}
	if err != nil {
		return ng.RequestStanding{}, false, fmt.Errorf("read how it stands: %w", err)
	}
	copy(standing.WorkerToken[:], token)
	if standing.LastRun, err = ng.ParseRun(ran); err != nil {
		return ng.RequestStanding{}, false, fmt.Errorf("read when its worker ran: %w", err)
	}
	return standing, true, nil
}

// LinkWorker records worker as the one a taken request made, with the orchestrator that asked, in one transaction, so neither is ever there alone.
// It reports false, having changed nothing, when that orchestrator is gone or the worker has another. Done again, it changes nothing.
func (s *Store) LinkWorker(ctx context.Context, key string, token ng.TokenHash, at time.Time) (bool, error) {
	if token.IsZero() {
		return false, fmt.Errorf("link a worker: %w", errNoToken)
	}
	if err := checkTime(at); err != nil {
		return false, fmt.Errorf("link a worker: %w", err)
	}
	err := sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var worker, orchestrator string
		err := tx.QueryRowContext(ctx, `SELECT r.worker, r.orchestrator FROM requests AS r
JOIN agents AS a ON a.target = r.orchestrator AND a.token_hash = r.orchestrator_token AND a.role = ?
WHERE r.key = ? AND r.state = 'taken'`, string(ng.RoleOrchestrator), key).Scan(&worker, &orchestrator)
		if errors.Is(err, sql.ErrNoRows) {
			return ng.ErrNoSuchAgent
		}
		if err != nil {
			return fmt.Errorf("find who asked: %w", err)
		}
		if err := putAgent(ctx, tx, ng.HubAgent{Target: worker, Role: ng.RoleWorker, TokenHash: token}, at); err != nil {
			return err
		}
		return setOrchestrator(ctx, tx, worker, orchestrator)
	})
	if errors.Is(err, ng.ErrNoSuchAgent) || errors.Is(err, ng.ErrHasOrchestrator) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("link a worker: %w", err)
	}
	return true, nil
}

// AnswerRequest keeps ng's answer to a taken request, cut to what the store keeps, and reports whether it was kept.
// Only the first answer is kept, and a request that was not taken keeps none. One the user was asked about is told of in a message too.
func (s *Store) AnswerRequest(ctx context.Context, key, answer string, at time.Time) (bool, error) {
	if err := checkTime(at); err != nil {
		return false, fmt.Errorf("answer a request: %w", err)
	}
	var kept bool
	err := sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
		request, found, err := scanRequest(tx.QueryRowContext(ctx, `UPDATE requests SET state = 'answered', answer = ?, answered_at = ? WHERE key = ? AND state = 'taken'
RETURNING `+requestColumns, cut(answer), millis(at), key))
		if kept = found; err != nil || !found {
			return err
		}
		return tellClosed(ctx, tx, request, at)
	})
	if err != nil {
		return false, fmt.Errorf("answer a request: %w", err)
	}
	return kept, nil
}

// HearAnswer records that a call got the answer to a request, so AddRequest joins no later one to it.
// An answer told in a message too is heard by reading that, so until then no call asks the user anew.
func (s *Store) HearAnswer(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE requests SET heard = 1 WHERE key = ? AND state = 'answered' AND told_as IS NULL`, key); err != nil {
		return fmt.Errorf("record that an answer was heard: %w", err)
	}
	return nil
}

func changesOne(ctx context.Context, on querier, statement string, args ...any) (bool, error) {
	result, err := on.ExecContext(ctx, statement, args...)
	if err != nil {
		return false, err //nolint:wrapcheck // each caller says what it was doing
	}
	changed, err := result.RowsAffected()
	return changed == 1, err //nolint:wrapcheck // each caller says what it was doing
}

// requestColumns has in its approval the values of ng.ApprovalState.
const requestColumns = `key, orchestrator, orchestrator_token, worker, action, details, user_agreed, made_at, asked_at, state, answer, begun_at IS NOT NULL,
	CASE WHEN shown_at IS NULL THEN '' WHEN approved_at IS NULL THEN 'waiting' ELSE 'given' END`

func scanRequest(row interface{ Scan(into ...any) error }, more ...any) (ng.HubRequest, bool, error) {
	var request ng.HubRequest
	var token []byte
	var made, asked int64
	err := row.Scan(append([]any{&request.Key, &request.Orchestrator, &token, &request.Worker, &request.Action, &request.Details, &request.UserAgreed, &made, &asked, &request.State, &request.Answer, &request.Begun, &request.Approval}, more...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return ng.HubRequest{}, false, nil
	}
	if err != nil {
		return ng.HubRequest{}, false, fmt.Errorf("read a request: %w", err)
	}
	copy(request.OrchestratorToken[:], token)
	request.MadeAt, request.AskedAt = moment(made), moment(asked)
	return request, true, nil
}

func scanRequests(rows *sql.Rows, err error) ([]ng.HubRequest, error) {
	return scanRows(rows, err, func(rows *sql.Rows) (ng.HubRequest, error) {
		one, _, err := scanRequest(rows)
		return one, err
	})
}

// scanRows reads each row of a query with scan, and passes on why the query failed.
func scanRows[T any](rows *sql.Rows, err error, scan func(*sql.Rows) (T, error)) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var found []T
	for rows.Next() {
		one, err := scan(rows)
		if err != nil {
			return nil, err
		}
		found = append(found, one)
	}
	return found, rows.Err() //nolint:wrapcheck // each caller says what it was doing
}

func openRequests(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT key FROM open_requests ORDER BY id`)
	if err != nil {
		return nil, err //nolint:wrapcheck // WatchWork says what it was doing
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err //nolint:wrapcheck // WatchWork says what it was doing
		}
		keys = append(keys, key)
	}
	return keys, rows.Err() //nolint:wrapcheck // WatchWork says what it was doing
}
