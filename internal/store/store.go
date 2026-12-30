// Package store keeps what the hub knows in a SQLite file, so the hub loses nothing when it restarts.
// It stores and reads; what may be stored, and who may read it, the hub decides.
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

const (
	// mostText is the most bytes of one text the store keeps.
	mostText = 64 << 10
	// callsKept is how long the audit keeps a call.
	callsKept = 30 * 24 * time.Hour
)

var (
	errNotStore   = errors.New("the file is not the hub's store")
	errNewerStore = errors.New("the hub's store was written by a newer ng; upgrade ng")
	errNoToken    = errors.New("an agent's token is empty")
)

// schema is the store's tables. Its application id is "nghb" in ASCII. A change to the tables is a new upgrade at the end, never an edit of one that shipped.
func schema() sqlitefile.Schema {
	return sqlitefile.Schema{
		ApplicationID: 0x6e676862,
		Upgrades: []string{`
CREATE TABLE agents (
	target TEXT PRIMARY KEY,
	role TEXT NOT NULL,
	token_hash BLOB NOT NULL UNIQUE
) STRICT;
CREATE TABLE orchestrators (
	worker TEXT PRIMARY KEY REFERENCES agents (target) ON DELETE CASCADE,
	orchestrator TEXT NOT NULL REFERENCES agents (target) ON DELETE CASCADE
) STRICT;
CREATE TABLE messages (
	id INTEGER PRIMARY KEY,
	sender TEXT NOT NULL,
	recipient TEXT NOT NULL REFERENCES agents (target) ON DELETE CASCADE,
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
		Foreign: errNotStore,
		Newer:   errNewerStore,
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
		return nil, fmt.Errorf("open the hub's store %s: %w", path, err)
	}
	return &Store{db: db}, nil
}

// Close releases the store's file.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("close the hub's store: %w", err)
	}
	return nil
}

// PutAgent records an agent and its token, replacing the token it had, so only the newest finds it.
func (s *Store) PutAgent(ctx context.Context, agent ng.HubAgent, token ng.Secret) error {
	if token.Reveal() == "" {
		return fmt.Errorf("record agent %s: %w", agent.Target, errNoToken)
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO agents (target, role, token_hash) VALUES (?, ?, ?)
ON CONFLICT (target) DO UPDATE SET role = excluded.role, token_hash = excluded.token_hash`,
		agent.Target, string(agent.Role), hash(token))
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

// RemoveAgent forgets an agent: its token, its orchestrator, the workers it orchestrates and the messages sent to it.
func (s *Store) RemoveAgent(ctx context.Context, target string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM agents WHERE target = ?`, target); err != nil {
		return fmt.Errorf("remove agent %s: %w", target, err)
	}
	return nil
}

// SetOrchestrator makes orchestrator the worker's orchestrator, and refuses with ng.ErrHasOrchestrator when it has another.
func (s *Store) SetOrchestrator(ctx context.Context, worker, orchestrator string) error {
	// The worker is its row's key, so it has one orchestrator at most, and RETURNING says which in the same statement.
	var current string
	err := s.db.QueryRowContext(ctx, `
INSERT INTO orchestrators (worker, orchestrator) VALUES (?, ?)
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
	if _, err := s.db.ExecContext(ctx, `DELETE FROM orchestrators WHERE worker = ?`, worker); err != nil {
		return fmt.Errorf("take worker %s from its orchestrator: %w", worker, err)
	}
	return nil
}

// OrchestratorOf returns the worker's orchestrator.
func (s *Store) OrchestratorOf(ctx context.Context, worker string) (string, bool, error) {
	var orchestrator string
	err := s.db.QueryRowContext(ctx, `SELECT orchestrator FROM orchestrators WHERE worker = ?`, worker).Scan(&orchestrator)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("find the orchestrator of worker %s: %w", worker, err)
	}
	return orchestrator, true, nil
}

// Send keeps a message to an agent the store knows, and returns its ID. Only its sender, recipient, text and time are read.
func (s *Store) Send(ctx context.Context, message ng.Message) (int64, error) {
	if len(message.Text) > mostText {
		return 0, fmt.Errorf("keep a message to %s: %w", message.To, ng.ErrTextTooLong)
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO messages (sender, recipient, text, sent_at) VALUES (?, ?, ?, ?)`,
		message.From, message.To, message.Text, millis(message.SentAt))
	if err != nil {
		return 0, fmt.Errorf("keep a message to %s: %w", message.To, err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("keep a message to %s: %w", message.To, err)
	}
	return id, nil
}

// Mark records when a step happened to a message. The first time is kept, and a message that is gone is left alone.
func (s *Store) Mark(ctx context.Context, id int64, step ng.MessageStep, at time.Time) error {
	var statement string
	switch step {
	case ng.MessageWoken:
		statement = `UPDATE messages SET woken_at = coalesce(woken_at, ?) WHERE id = ?`
	case ng.MessageRead:
		statement = `UPDATE messages SET read_at = coalesce(read_at, ?) WHERE id = ?`
	case ng.MessageAcked:
		statement = `UPDATE messages SET acked_at = coalesce(acked_at, ?) WHERE id = ?`
	default:
		panic(fmt.Sprintf("no message step %d", step))
	}
	if _, err := s.db.ExecContext(ctx, statement, millis(at), id); err != nil {
		return fmt.Errorf("mark message %d: %w", id, err)
	}
	return nil
}

// Messages returns the messages sent to an agent, oldest first.
func (s *Store) Messages(ctx context.Context, recipient string) ([]ng.Message, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, sender, recipient, text, sent_at, woken_at, read_at, acked_at
FROM messages WHERE recipient = ? ORDER BY id`, recipient)
	if err != nil {
		return nil, fmt.Errorf("read the messages to %s: %w", recipient, err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var messages []ng.Message
	for rows.Next() {
		var message ng.Message
		var sent int64
		var woken, read, acked sql.NullInt64
		if err := rows.Scan(&message.ID, &message.From, &message.To, &message.Text, &sent, &woken, &read, &acked); err != nil {
			return nil, fmt.Errorf("read the messages to %s: %w", recipient, err)
		}
		message.SentAt = time.UnixMilli(sent).UTC()
		message.WokenAt, message.ReadAt, message.AckedAt = moment(woken), moment(read), moment(acked)
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the messages to %s: %w", recipient, err)
	}
	return messages, nil
}

// AddRequest keeps what an orchestrator asked, and returns its ID. Its answer is kept by Answer.
func (s *Store) AddRequest(ctx context.Context, request ng.Request) (int64, error) {
	if len(request.Details) > mostText {
		return 0, fmt.Errorf("keep a request from %s: %w", request.Orchestrator, ng.ErrTextTooLong)
	}
	result, err := s.db.ExecContext(ctx, `
INSERT INTO requests (orchestrator, worker, action, details, made_at) VALUES (?, ?, ?, ?, ?)`,
		request.Orchestrator, request.Worker, string(request.Action), request.Details, millis(request.MadeAt))
	if err != nil {
		return 0, fmt.Errorf("keep a request from %s: %w", request.Orchestrator, err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("keep a request from %s: %w", request.Orchestrator, err)
	}
	return id, nil
}

// Answer keeps ng's answer to a request. The first answer is kept.
func (s *Store) Answer(ctx context.Context, id int64, answer string, at time.Time) error {
	if len(answer) > mostText {
		return fmt.Errorf("answer request %d: %w", id, ng.ErrTextTooLong)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE requests SET answer = ?, answered_at = ? WHERE id = ? AND answered_at IS NULL`,
		answer, millis(at), id)
	if err != nil {
		return fmt.Errorf("answer request %d: %w", id, err)
	}
	return nil
}

// Request returns a request and its answer.
func (s *Store) Request(ctx context.Context, id int64) (ng.Request, bool, error) {
	request := ng.Request{ID: id}
	var made int64
	var answered sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
SELECT orchestrator, worker, action, details, made_at, answer, answered_at FROM requests WHERE id = ?`, id).
		Scan(&request.Orchestrator, &request.Worker, &request.Action, &request.Details, &made, &request.Answer, &answered)
	if errors.Is(err, sql.ErrNoRows) {
		return ng.Request{}, false, nil
	}
	if err != nil {
		return ng.Request{}, false, fmt.Errorf("read request %d: %w", id, err)
	}
	request.MadeAt = time.UnixMilli(made).UTC()
	request.AnsweredAt = moment(answered)
	return request, true, nil
}

// Record adds a call to the audit, its input and output cut to what the store keeps, and deletes calls older than the audit keeps.
func (s *Store) Record(ctx context.Context, call ng.HubCall) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO calls (at, caller, tool, input, output) VALUES (?, ?, ?, ?, ?)`,
		millis(call.At), call.Caller, call.Tool, cut(call.Input), cut(call.Output))
	if err != nil {
		return fmt.Errorf("audit a call to %s: %w", call.Tool, err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM calls WHERE at < ?`, millis(call.At.Add(-callsKept))); err != nil {
		return fmt.Errorf("delete calls older than the audit keeps: %w", err)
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
		call.At = time.UnixMilli(at).UTC()
		calls = append(calls, call)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the audit: %w", err)
	}
	return calls, nil
}

// cut shortens text to what the store keeps, never splitting a character.
func cut(text string) string {
	if len(text) <= mostText {
		return text
	}
	end := mostText
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

// millis is how the store keeps a time, to the millisecond; a zero time is kept as none.
func millis(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixMilli()
}

func moment(stored sql.NullInt64) time.Time {
	if !stored.Valid {
		return time.Time{}
	}
	return time.UnixMilli(stored.Int64).UTC()
}
