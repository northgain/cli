// Package store keeps what the hub knows in a SQLite file, so the hub loses nothing when it restarts.
// It stores and reads; who may store or read what, the hub decides.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/sqlitefile"
)

var (
	errNotStore      = errors.New("the file is not the hub's store; move it aside and ng makes a new store")
	errNewerStore    = errors.New("the hub's store was written by a newer ng; upgrade ng")
	errNoToken       = errors.New("an agent's token is empty")
	errUnknownAction = errors.New("no such action")
	errUnknownRole   = errors.New("no such role")
	errNoTime        = errors.New("no time was given")
	errAnswerTooSoon = errors.New("a call's answer is recorded by RecordAnswer, once it has one")
)

// schema is the store's tables. Its application id is "nghb" in ASCII.
func schema() sqlitefile.Schema {
	return sqlitefile.Schema{
		ApplicationID: 0x6e676862,
		Upgrades: []string{`
CREATE TABLE agents (
	target TEXT PRIMARY KEY,
	role TEXT NOT NULL,
	token_hash BLOB NOT NULL UNIQUE
) STRICT;
CREATE TABLE worker_orchestrator (
	worker TEXT PRIMARY KEY REFERENCES agents (target) ON DELETE CASCADE,
	orchestrator TEXT NOT NULL REFERENCES agents (target) ON DELETE CASCADE
) STRICT;
CREATE TABLE messages (
	id INTEGER PRIMARY KEY,
	sender TEXT NOT NULL,
	recipient TEXT NOT NULL,
	text TEXT NOT NULL,
	sent_at INTEGER NOT NULL,
	woken_at INTEGER,
	read_at INTEGER,
	acked_at INTEGER
) STRICT;
CREATE INDEX messages_by_recipient ON messages (recipient);
CREATE TABLE requests (
	id INTEGER PRIMARY KEY,
	orchestrator TEXT NOT NULL,
	worker TEXT NOT NULL,
	action TEXT NOT NULL,
	details TEXT NOT NULL,
	made_at INTEGER NOT NULL,
	answer TEXT NOT NULL DEFAULT '',
	answered_at INTEGER
) STRICT;
CREATE TABLE calls (
	id INTEGER PRIMARY KEY,
	at INTEGER NOT NULL,
	caller TEXT NOT NULL,
	tool TEXT NOT NULL,
	input TEXT NOT NULL,
	output TEXT NOT NULL
) STRICT;
CREATE INDEX calls_by_time ON calls (at);
`},
	}
}

// Store is the hub's open store. Close it when done.
type Store struct {
	db *sql.DB
}

// Open opens the store at path, creating it when it is missing and upgrading one an older ng wrote.
func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sqlitefile.Open(ctx, path, schema())
	if err != nil {
		return nil, fmt.Errorf("open the hub's store %s: %w", path, explain(err))
	}
	return &Store{db: db}, nil
}

// explain puts what sqlitefile refused in the store's words.
func explain(err error) error {
	switch {
	case errors.Is(err, sqlitefile.ErrForeign):
		return fmt.Errorf("%w: %w", errNotStore, err)
	case errors.Is(err, sqlitefile.ErrNewer):
		return fmt.Errorf("%w: %w", errNewerStore, err)
	}
	return err
}

// Close releases the store's file.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("close the hub's store: %w", err)
	}
	return nil
}

// PutAgent records an agent and its token. A new token or role makes it a new agent, with no orchestrator and no workers.
func (s *Store) PutAgent(ctx context.Context, agent ng.HubAgent, token ng.Secret) error {
	if token.Reveal() == "" {
		return fmt.Errorf("record agent %s: %w", agent.Target, errNoToken)
	}
	if !agent.Role.Known() {
		return fmt.Errorf("record agent %s: %w %q", agent.Target, errUnknownRole, agent.Role)
	}
	if err := checkText(agent.Target); err != nil {
		return fmt.Errorf("record agent %s: %w", agent.Target, err)
	}
	err := sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
		// Deleting the row takes its orchestrator and its workers with it; a rerun with the same token deletes nothing.
		_, err := tx.ExecContext(ctx, `DELETE FROM agents WHERE target = ? AND (role != ? OR token_hash != ?)`,
			agent.Target, string(agent.Role), hash(token))
		if err != nil {
			return fmt.Errorf("forget the agent it replaces: %w", err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO agents (target, role, token_hash) VALUES (?, ?, ?) ON CONFLICT (target) DO NOTHING`,
			agent.Target, string(agent.Role), hash(token))
		if err != nil {
			return fmt.Errorf("add it: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("record agent %s: %w", agent.Target, err)
	}
	return nil
}

// hash is all the store keeps of a token. A token is long and random, so one fast hash is enough to keep it from being read back.
func hash(token ng.Secret) []byte {
	sum := sha256.Sum256([]byte(token.Reveal()))
	return sum[:]
}

// AgentByToken finds the agent a token was given to.
func (s *Store) AgentByToken(ctx context.Context, token ng.Secret) (ng.HubAgent, bool, error) {
	var agent ng.HubAgent
	err := s.db.QueryRowContext(ctx, `SELECT target, role FROM agents WHERE token_hash = ?`, hash(token)).
		Scan(&agent.Target, &agent.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return ng.HubAgent{}, false, nil
	}
	if err != nil {
		return ng.HubAgent{}, false, fmt.Errorf("find the agent of a token: %w", err)
	}
	return agent, true, nil
}

// RemoveAgent revokes an agent's token, and drops its link to its orchestrator and to its workers. Its messages stay.
func (s *Store) RemoveAgent(ctx context.Context, target string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM agents WHERE target = ?`, target); err != nil {
		return fmt.Errorf("remove agent %s: %w", target, err)
	}
	return nil
}

// SetOrchestrator makes orchestrator the worker's orchestrator, and refuses with ng.ErrHasOrchestrator when it has another.
func (s *Store) SetOrchestrator(ctx context.Context, worker, orchestrator string) error {
	// The update changes nothing; it is there so that RETURNING gives the stored orchestrator when the worker has one.
	var current string
	err := s.db.QueryRowContext(ctx, `
INSERT INTO worker_orchestrator (worker, orchestrator) VALUES (?, ?)
ON CONFLICT (worker) DO UPDATE SET worker = excluded.worker
RETURNING orchestrator`, worker, orchestrator).Scan(&current)
	if err != nil {
		return fmt.Errorf("give worker %s to orchestrator %s: %w", worker, orchestrator, err)
	}
	if current != orchestrator {
		return fmt.Errorf("give worker %s to orchestrator %s: %w", worker, orchestrator, ng.ErrHasOrchestrator)
	}
	return nil
}

// ClearOrchestrator leaves the worker with no orchestrator.
func (s *Store) ClearOrchestrator(ctx context.Context, worker string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM worker_orchestrator WHERE worker = ?`, worker); err != nil {
		return fmt.Errorf("take worker %s from its orchestrator: %w", worker, err)
	}
	return nil
}

// OrchestratorOf returns the worker's orchestrator.
func (s *Store) OrchestratorOf(ctx context.Context, worker string) (string, bool, error) {
	var orchestrator string
	err := s.db.QueryRowContext(ctx, `SELECT orchestrator FROM worker_orchestrator WHERE worker = ?`, worker).Scan(&orchestrator)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("find the orchestrator of worker %s: %w", worker, err)
	}
	return orchestrator, true, nil
}

// WorkersOf returns the orchestrator's workers, in order of their targets.
func (s *Store) WorkersOf(ctx context.Context, orchestrator string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT worker FROM worker_orchestrator WHERE orchestrator = ? ORDER BY worker`, orchestrator)
	if err != nil {
		return nil, fmt.Errorf("list the workers of orchestrator %s: %w", orchestrator, err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var workers []string
	for rows.Next() {
		var worker string
		if err := rows.Scan(&worker); err != nil {
			return nil, fmt.Errorf("list the workers of orchestrator %s: %w", orchestrator, err)
		}
		workers = append(workers, worker)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list the workers of orchestrator %s: %w", orchestrator, err)
	}
	return workers, nil
}

// Send keeps a message and returns its ID. Only its sender, recipient, text and time are read.
func (s *Store) Send(ctx context.Context, message ng.HubMessage) (int64, error) {
	if err := checkTime(message.SentAt); err != nil {
		return 0, fmt.Errorf("keep a message to %s: %w", message.To, err)
	}
	if err := checkText(message.From, message.To, message.Text); err != nil {
		return 0, fmt.Errorf("keep a message to %s: %w", message.To, err)
	}
	id, err := s.insert(ctx, `INSERT INTO messages (sender, recipient, text, sent_at) VALUES (?, ?, ?, ?)`,
		message.From, message.To, message.Text, millis(message.SentAt))
	if err != nil {
		return 0, fmt.Errorf("keep a message to %s: %w", message.To, err)
	}
	return id, nil
}

// MarkWoken records when the message's recipient was woken for it. The first time is kept, and a message that is gone is left alone.
func (s *Store) MarkWoken(ctx context.Context, id int64, at time.Time) error {
	return s.mark(ctx, `UPDATE messages SET woken_at = coalesce(woken_at, ?) WHERE id = ?`, id, at)
}

// MarkRead records when the message was read. The first time is kept, and a message that is gone is left alone.
func (s *Store) MarkRead(ctx context.Context, id int64, at time.Time) error {
	return s.mark(ctx, `UPDATE messages SET read_at = coalesce(read_at, ?) WHERE id = ?`, id, at)
}

// MarkAcked records when the message was acknowledged. The first time is kept, and a message that is gone is left alone.
func (s *Store) MarkAcked(ctx context.Context, id int64, at time.Time) error {
	return s.mark(ctx, `UPDATE messages SET acked_at = coalesce(acked_at, ?) WHERE id = ?`, id, at)
}

func (s *Store) mark(ctx context.Context, statement string, id int64, at time.Time) error {
	if err := checkTime(at); err != nil {
		return fmt.Errorf("mark message %d: %w", id, err)
	}
	if _, err := s.db.ExecContext(ctx, statement, millis(at), id); err != nil {
		return fmt.Errorf("mark message %d: %w", id, err)
	}
	return nil
}

// Messages returns the messages sent to an agent, oldest first.
func (s *Store) Messages(ctx context.Context, recipient string) ([]ng.HubMessage, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, sender, recipient, text, sent_at, woken_at, read_at, acked_at
FROM messages WHERE recipient = ? ORDER BY id`, recipient)
	if err != nil {
		return nil, fmt.Errorf("read the messages to %s: %w", recipient, err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var messages []ng.HubMessage
	for rows.Next() {
		var message ng.HubMessage
		var sent int64
		var woken, read, acked sql.NullInt64
		if err := rows.Scan(&message.ID, &message.From, &message.To, &message.Text, &sent, &woken, &read, &acked); err != nil {
			return nil, fmt.Errorf("read the messages to %s: %w", recipient, err)
		}
		message.SentAt = moment(sent)
		message.WokenAt, message.ReadAt, message.AckedAt = momentIf(woken), momentIf(read), momentIf(acked)
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the messages to %s: %w", recipient, err)
	}
	return messages, nil
}

// AddRequest keeps what an orchestrator asked, and returns its ID. Its answer is kept by Answer.
func (s *Store) AddRequest(ctx context.Context, request ng.HubRequest) (int64, error) {
	if !request.Action.Known() {
		return 0, fmt.Errorf("keep a request from %s: %w %q", request.Orchestrator, errUnknownAction, request.Action)
	}
	if err := checkText(request.Orchestrator, request.Worker, request.Details); err != nil {
		return 0, fmt.Errorf("keep a request from %s: %w", request.Orchestrator, err)
	}
	if err := checkTime(request.MadeAt); err != nil {
		return 0, fmt.Errorf("keep a request from %s: %w", request.Orchestrator, err)
	}
	id, err := s.insert(ctx, `INSERT INTO requests (orchestrator, worker, action, details, made_at) VALUES (?, ?, ?, ?, ?)`,
		request.Orchestrator, request.Worker, string(request.Action), request.Details, millis(request.MadeAt))
	if err != nil {
		return 0, fmt.Errorf("keep a request from %s: %w", request.Orchestrator, err)
	}
	return id, nil
}

// Answer keeps ng's answer to a request, cut to what the store keeps, and reports whether it was kept.
// Only the first answer is kept, and a request that does not exist keeps none.
func (s *Store) Answer(ctx context.Context, id int64, answer string, at time.Time) (bool, error) {
	if err := checkTime(at); err != nil {
		return false, fmt.Errorf("answer request %d: %w", id, err)
	}
	result, err := s.db.ExecContext(ctx, `UPDATE requests SET answer = ?, answered_at = ? WHERE id = ? AND answered_at IS NULL`,
		cut(answer), millis(at), id)
	if err != nil {
		return false, fmt.Errorf("answer request %d: %w", id, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("answer request %d: %w", id, err)
	}
	return changed == 1, nil
}

// Request returns a request and its answer.
func (s *Store) Request(ctx context.Context, id int64) (ng.HubRequest, bool, error) {
	request := ng.HubRequest{ID: id}
	var made int64
	var answered sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
SELECT orchestrator, worker, action, details, made_at, answer, answered_at FROM requests WHERE id = ?`, id).
		Scan(&request.Orchestrator, &request.Worker, &request.Action, &request.Details, &made, &request.Answer, &answered)
	if errors.Is(err, sql.ErrNoRows) {
		return ng.HubRequest{}, false, nil
	}
	if err != nil {
		return ng.HubRequest{}, false, fmt.Errorf("read request %d: %w", id, err)
	}
	request.MadeAt = moment(made)
	request.AnsweredAt = momentIf(answered)
	return request, true, nil
}

// Record adds a call to the audit, each text cut to what the store keeps, deletes calls older than the audit keeps, and returns its ID.
// It refuses an output, which RecordAnswer adds once the call is answered.
// The call's time is the hub's clock, so it says which calls are old.
func (s *Store) Record(ctx context.Context, call ng.HubCall) (int64, error) {
	if err := checkTime(call.At); err != nil {
		return 0, fmt.Errorf("audit a call to %s: %w", cut(call.Tool), err)
	}
	if call.Output != "" {
		return 0, fmt.Errorf("audit a call to %s: %w", cut(call.Tool), errAnswerTooSoon)
	}
	var id int64
	err := sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO calls (at, caller, tool, input, output) VALUES (?, ?, ?, ?, '') RETURNING id`,
			millis(call.At), cut(call.Caller), cut(call.Tool), cut(call.Input)).Scan(&id)
		if err != nil {
			return fmt.Errorf("add it: %w", err)
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM calls WHERE at < ?`, millis(call.At.Add(-ng.HubCallsKept)))
		if err != nil {
			return fmt.Errorf("delete calls older than the audit keeps: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("audit a call to %s: %w", cut(call.Tool), err)
	}
	return id, nil
}

// RecordAnswer keeps what the hub answered a call Record added, cut to what the store keeps.
func (s *Store) RecordAnswer(ctx context.Context, id int64, output string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE calls SET output = ? WHERE id = ?`, cut(output), id); err != nil {
		return fmt.Errorf("audit the answer to call %d: %w", id, err)
	}
	return nil
}

// Calls returns the audit, oldest first.
func (s *Store) Calls(ctx context.Context) ([]ng.HubCall, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, caller, tool, input, output FROM calls ORDER BY at, id`)
	if err != nil {
		return nil, fmt.Errorf("read the audit: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var calls []ng.HubCall
	for rows.Next() {
		var call ng.HubCall
		var at int64
		if err := rows.Scan(&at, &call.Caller, &call.Tool, &call.Input, &call.Output); err != nil {
			return nil, fmt.Errorf("read the audit: %w", err)
		}
		call.At = moment(at)
		calls = append(calls, call)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the audit: %w", err)
	}
	return calls, nil
}

func (s *Store) insert(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.db.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read the new row's ID: %w", err)
	}
	return id, nil
}

// checkText refuses a text an agent gave that is longer than the store keeps.
func checkText(texts ...string) error {
	for _, text := range texts {
		if len(text) > ng.MostHubText {
			return ng.ErrTextTooLong
		}
	}
	return nil
}

// cut shortens a text ng wrote to what the store keeps, never splitting a character.
func cut(text string) string {
	if len(text) <= ng.MostHubText {
		return text
	}
	end := ng.MostHubText
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

// checkTime refuses a zero time, which the store would read back as a step that never happened.
func checkTime(t time.Time) error {
	if t.IsZero() {
		return errNoTime
	}
	return nil
}

// millis is how the store keeps a time, to the millisecond.
func millis(t time.Time) int64 {
	return t.UnixMilli()
}

func moment(stored int64) time.Time {
	return time.UnixMilli(stored).UTC()
}

func momentIf(stored sql.NullInt64) time.Time {
	if !stored.Valid {
		return time.Time{}
	}
	return moment(stored.Int64)
}
