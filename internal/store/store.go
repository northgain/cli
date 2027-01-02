// Package store keeps what the hub knows in a SQLite file, so the hub loses nothing when it restarts.
// Who may reach whom is ng.TeamPlace's rule. The store applies it, and closes what it closes, in the transaction that keeps or moves, so nothing slips between.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/sqlitefile"
)

var (
	errNotStore    = errors.New("the file is not the hub's store; move it aside and ng makes a new store")
	errNewerStore  = errors.New("the hub's store was written by a newer ng; upgrade ng")
	errNoToken     = errors.New("an agent's token is empty")
	errUnknownRole = errors.New("no such role")
	errNoTime      = errors.New("no time was given")
	errNotSent     = errors.New("an agent sends only a message or a question")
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
`,
			// SQLite adds a CHECK on two columns only by making the table again.
			`
CREATE TABLE messages_new (
	id INTEGER PRIMARY KEY,
	kind TEXT NOT NULL CHECK (kind IN ('message', 'question', 'answer')),
	answers INTEGER REFERENCES messages (id),
	sender TEXT NOT NULL,
	recipient TEXT NOT NULL,
	text TEXT NOT NULL,
	sent_at INTEGER NOT NULL,
	woken_at INTEGER,
	read_at INTEGER,
	acked_at INTEGER,
	CHECK ((kind = 'answer') = (answers IS NOT NULL))
) STRICT;
INSERT INTO messages_new (id, kind, answers, sender, recipient, text, sent_at, woken_at, read_at, acked_at)
	SELECT id, 'message', NULL, sender, recipient, text, sent_at, woken_at, read_at, acked_at FROM messages;
DROP TABLE messages;
ALTER TABLE messages_new RENAME TO messages;
CREATE INDEX messages_by_recipient ON messages (recipient);
CREATE UNIQUE INDEX messages_one_answer ON messages (answers) WHERE answers IS NOT NULL;
CREATE VIEW open_messages AS SELECT * FROM messages AS m WHERE CASE m.kind
	WHEN 'question' THEN NOT EXISTS (SELECT 1 FROM messages AS a WHERE a.answers = m.id)
	ELSE m.acked_at IS NULL
END;
`,
			// No ng made a request before this one, so the table is made again with nothing to keep.
			`
DROP TABLE requests;
CREATE TABLE requests (
	id INTEGER PRIMARY KEY,
	key TEXT NOT NULL UNIQUE,
	state TEXT NOT NULL CHECK (state IN ('waiting', 'taken', 'answered', 'withdrawn')),
	orchestrator TEXT NOT NULL,
	orchestrator_token BLOB NOT NULL,
	worker TEXT NOT NULL,
	action TEXT NOT NULL,
	details TEXT NOT NULL,
	made_at INTEGER NOT NULL,
	begun_at INTEGER,
	last_run TEXT NOT NULL DEFAULT '',
	answer TEXT NOT NULL DEFAULT '',
	answered_at INTEGER,
	heard INTEGER NOT NULL DEFAULT 0 CHECK (heard IN (0, 1)),
	CHECK ((state = 'answered') = (answered_at IS NOT NULL))
) STRICT;
CREATE VIEW open_requests AS SELECT * FROM requests WHERE state IN ('waiting', 'taken');
CREATE INDEX requests_by_state ON requests (state);
`,
			`
ALTER TABLE requests ADD COLUMN user_agreed INTEGER NOT NULL DEFAULT 0 CHECK (user_agreed IN (0, 1));
ALTER TABLE requests ADD COLUMN was_running INTEGER NOT NULL DEFAULT 0 CHECK (was_running IN (0, 1));
ALTER TABLE requests ADD COLUMN asked_at INTEGER NOT NULL DEFAULT 0;
`,
			`
ALTER TABLE messages ADD COLUMN chased_at INTEGER;
ALTER TABLE messages ADD COLUMN reported_at INTEGER;
`,
			`
ALTER TABLE requests ADD COLUMN reads INTEGER NOT NULL DEFAULT 0 CHECK (reads IN (0, 1));
`,
			// A question with acked_at was closed by the hub with no answer. No one is left to tell of one whose asker is gone.
			`
DROP VIEW open_messages;
CREATE VIEW open_messages AS SELECT * FROM messages AS m WHERE m.acked_at IS NULL
	AND NOT (m.kind = 'question' AND EXISTS (SELECT 1 FROM messages AS a WHERE a.answers = m.id));
UPDATE messages SET acked_at = sent_at WHERE id IN (SELECT id FROM open_messages WHERE kind = 'question' AND sender NOT IN (SELECT target FROM agents));
`,
			// needs_yes means it may not be begun before approved_at is set. shown is what the user was asked about at shown_at, and told_as the message that told who asked what came of it.
			`
ALTER TABLE requests ADD COLUMN needs_yes INTEGER NOT NULL DEFAULT 0 CHECK (needs_yes IN (0, 1));
ALTER TABLE requests ADD COLUMN shown TEXT NOT NULL DEFAULT '';
ALTER TABLE requests ADD COLUMN shown_at INTEGER;
ALTER TABLE requests ADD COLUMN approved_at INTEGER;
ALTER TABLE requests ADD COLUMN told_as INTEGER REFERENCES messages (id);
CREATE VIEW waiting_approvals AS SELECT * FROM requests WHERE state = 'taken' AND shown_at IS NOT NULL AND approved_at IS NULL;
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

// PutAgent records an agent by the hash of its token. A new token or role makes it a new agent, as if the old one had been removed at that time.
func (s *Store) PutAgent(ctx context.Context, agent ng.HubAgent, at time.Time) error {
	if agent.TokenHash.IsZero() {
		return fmt.Errorf("record agent %s: %w", agent.Target, errNoToken)
	}
	if !agent.Role.Known() {
		return fmt.Errorf("record agent %s: %w %q", agent.Target, errUnknownRole, agent.Role)
	}
	if err := checkText(agent.Target); err != nil {
		return fmt.Errorf("record agent %s: %w", agent.Target, err)
	}
	err := checkTime(at)
	if err == nil {
		err = sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error { return putAgent(ctx, tx, agent, at) })
	}
	if err != nil {
		return fmt.Errorf("record agent %s: %w", agent.Target, err)
	}
	return nil
}

func putAgent(ctx context.Context, tx *sql.Tx, agent ng.HubAgent, at time.Time) error {
	known, found, err := storedAgent(ctx, tx, agent.Target)
	if err != nil || known == agent {
		return err
	}
	if found {
		// Done while the name is no one's, so the new agent is never taken for the one that asked.
		if err := forgetAgent(ctx, tx, agent.Target, at); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO agents (target, role, token_hash) VALUES (?, ?, ?)`,
		agent.Target, string(agent.Role), agent.TokenHash[:])
	if err != nil {
		return fmt.Errorf("add it: %w", err)
	}
	return nil
}

// AgentByToken finds the agent a token was given to.
func (s *Store) AgentByToken(ctx context.Context, token ng.Secret) (ng.HubAgent, bool, error) {
	agent := ng.HubAgent{TokenHash: ng.HashToken(token)}
	err := s.db.QueryRowContext(ctx, `SELECT target, role FROM agents WHERE token_hash = ?`, agent.TokenHash[:]).
		Scan(&agent.Target, &agent.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return ng.HubAgent{}, false, nil
	}
	if err != nil {
		return ng.HubAgent{}, false, fmt.Errorf("find the agent of a token: %w", err)
	}
	return agent, true, nil
}

// RemoveAgent revokes an agent's token, and drops its links to its team. Its messages stay, but for the questions no one can answer now, which are closed at that time.
// It removes the agent only while it holds that token, so a token a start gave it since is kept.
func (s *Store) RemoveAgent(ctx context.Context, agent ng.HubAgent, at time.Time) error {
	err := checkTime(at)
	if err == nil {
		err = sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
			known, found, err := storedAgent(ctx, tx, agent.Target)
			if err != nil || !found || known.TokenHash != agent.TokenHash {
				return err
			}
			return forgetAgent(ctx, tx, agent.Target, at)
		})
	}
	if err != nil {
		return fmt.Errorf("remove agent %s: %w", agent.Target, err)
	}
	return nil
}

// Agents is every agent the hub knows, by target.
func (s *Store) Agents(ctx context.Context) ([]ng.HubAgent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT target, role, token_hash FROM agents ORDER BY target`)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var agents []ng.HubAgent
	for rows.Next() {
		var agent ng.HubAgent
		var hash []byte
		if err := rows.Scan(&agent.Target, &agent.Role, &hash); err != nil {
			return nil, fmt.Errorf("list agents: %w", err)
		}
		if agent.TokenHash, err = storedHash(agent.Target, hash); err != nil {
			return nil, fmt.Errorf("list agents: %w", err)
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	return agents, nil
}

func storedAgent(ctx context.Context, tx *sql.Tx, target string) (ng.HubAgent, bool, error) {
	agent := ng.HubAgent{Target: target}
	var hash []byte
	err := tx.QueryRowContext(ctx, `SELECT role, token_hash FROM agents WHERE target = ?`, target).Scan(&agent.Role, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ng.HubAgent{}, false, nil
	}
	if err == nil {
		agent.TokenHash, err = storedHash(target, hash)
	}
	if err != nil {
		return ng.HubAgent{}, false, fmt.Errorf("look for %s: %w", target, err)
	}
	return agent, true, nil
}

func storedHash(target string, stored []byte) (ng.TokenHash, error) {
	var hash ng.TokenHash
	if len(stored) != len(hash) {
		return hash, fmt.Errorf("%s has a token hash of %d bytes", target, len(stored))
	}
	copy(hash[:], stored)
	return hash, nil
}

// SetOrchestrator makes orchestrator the worker's orchestrator, and refuses with ng.ErrHasOrchestrator when it has another.
func (s *Store) SetOrchestrator(ctx context.Context, worker, orchestrator string) error {
	return setOrchestrator(ctx, s.db, worker, orchestrator)
}

// querier is the store's file, or one connection to it or transaction on it.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func setOrchestrator(ctx context.Context, on querier, worker, orchestrator string) error {
	// The update changes nothing; it is there so that RETURNING gives the stored orchestrator when the worker has one.
	var current string
	err := on.QueryRowContext(ctx, `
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

// OrchestratorOf returns the worker's orchestrator.
func (s *Store) OrchestratorOf(ctx context.Context, worker string) (string, bool, error) {
	return orchestratorOf(ctx, s.db, worker)
}

func orchestratorOf(ctx context.Context, on querier, worker string) (string, bool, error) {
	var orchestrator string
	err := on.QueryRowContext(ctx, `SELECT orchestrator FROM worker_orchestrator WHERE worker = ?`, worker).Scan(&orchestrator)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("find the orchestrator of worker %s: %w", worker, err)
	}
	return orchestrator, true, nil
}

// Workers is every worker that has an orchestrator, by target.
func (s *Store) Workers(ctx context.Context) ([]ng.HubWorker, error) {
	workers, err := ownedWorkers(ctx, s.db)
	if err != nil {
		return nil, fmt.Errorf("list whose each worker is: %w", err)
	}
	return workers, nil
}

func ownedWorkers(ctx context.Context, on querier) ([]ng.HubWorker, error) {
	rows, err := on.QueryContext(ctx, `SELECT a.target, a.role, a.token_hash, o.orchestrator
FROM worker_orchestrator AS o JOIN agents AS a ON a.target = o.worker ORDER BY a.target`)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller says what it was doing
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var workers []ng.HubWorker
	for rows.Next() {
		var worker ng.HubWorker
		var hash []byte
		if err := rows.Scan(&worker.Target, &worker.Role, &hash, &worker.Orchestrator); err != nil {
			return nil, err //nolint:wrapcheck // the caller says what it was doing
		}
		if worker.TokenHash, err = storedHash(worker.Target, hash); err != nil {
			return nil, err
		}
		workers = append(workers, worker)
	}
	return workers, rows.Err() //nolint:wrapcheck // the caller says what it was doing
}

// WorkersOf returns the orchestrator's workers, in order of their targets.
func (s *Store) WorkersOf(ctx context.Context, orchestrator string) ([]string, error) {
	return workersOf(ctx, s.db, orchestrator)
}

func workersOf(ctx context.Context, on querier, orchestrator string) ([]string, error) {
	rows, err := on.QueryContext(ctx, `SELECT worker FROM worker_orchestrator WHERE orchestrator = ? ORDER BY worker`, orchestrator)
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

// Send keeps a message or a question and returns its ID, or refuses, with ng.ErrNoSuchAgent, one to an agent its sender does not reach.
// It looks in the transaction that keeps it, so none lands once its recipient was moved. An answer is kept only by AnswerQuestion.
func (s *Store) Send(ctx context.Context, message ng.HubMessage) (int64, error) {
	if message.Kind != ng.MessagePlain && message.Kind != ng.MessageQuestion {
		return 0, fmt.Errorf("keep a message to %s: %w, not %q", message.To, errNotSent, message.Kind)
	}
	if err := checkMessage(message); err != nil {
		return 0, fmt.Errorf("keep a %s to %s: %w", message.Kind, message.To, err)
	}
	var id int64
	err := sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
		sender, receiver, err := placesOf(ctx, tx, message)
		if err != nil {
			return err
		}
		if !sender.Reaches(receiver) {
			return ng.ErrNoSuchAgent
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO messages (kind, sender, recipient, text, sent_at) VALUES (?, ?, ?, ?, ?) RETURNING id`,
			string(message.Kind), message.From, message.To, message.Text, millis(message.SentAt)).Scan(&id)
		return err //nolint:wrapcheck // the caller says what it was doing
	})
	if err != nil {
		return 0, fmt.Errorf("keep a %s to %s: %w", message.Kind, message.To, err)
	}
	return id, nil
}

// OpenQuestion returns the question of that ID when it was sent to recipient and is not yet answered.
func (s *Store) OpenQuestion(ctx context.Context, id int64, recipient string) (ng.HubMessage, bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+messageColumns+` FROM open_messages
WHERE id = ? AND recipient = ? AND kind = 'question'`, id, recipient)
	if err != nil {
		return ng.HubMessage{}, false, fmt.Errorf("find question %d: %w", id, err)
	}
	questions, _, err := scanMessages(rows, func(ng.HubMessage) bool { return true })
	if err != nil {
		return ng.HubMessage{}, false, fmt.Errorf("find question %d: %w", id, err)
	}
	if len(questions) == 0 {
		return ng.HubMessage{}, false, nil
	}
	return questions[0], true, nil
}

// AnswerQuestion keeps its recipient's answer to an open question, sent to its asker, and returns the answer's ID.
// It refuses anything else, and an asker out of reach, with ng.ErrNoOpenQuestion in the transaction that keeps it, so two answers never both land.
func (s *Store) AnswerQuestion(ctx context.Context, question int64, answer ng.HubMessage) (int64, error) {
	if err := checkMessage(answer); err != nil {
		return 0, fmt.Errorf("answer question %d: %w", question, err)
	}
	var id int64
	err := sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
		sender, receiver, err := placesOf(ctx, tx, answer)
		if err != nil {
			return err
		}
		if !sender.Reaches(receiver) {
			return ng.ErrNoOpenQuestion
		}
		err = tx.QueryRowContext(ctx, `
INSERT INTO messages (kind, answers, sender, recipient, text, sent_at)
SELECT 'answer', id, recipient, sender, ?, ? FROM open_messages
WHERE id = ? AND kind = 'question' AND recipient = ? AND sender = ?
RETURNING id`, answer.Text, millis(answer.SentAt), question, answer.From, answer.To).Scan(&id)
		return err //nolint:wrapcheck // the caller says what it was doing
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("answer question %d: %w", question, ng.ErrNoOpenQuestion)
	}
	if err != nil {
		return 0, fmt.Errorf("answer question %d: %w", question, err)
	}
	return id, nil
}

// OpenMessages returns the oldest open messages to recipient that fit in one look, by ng.FitsInbox, and whether more wait.
// It reads no row past the first that does not fit, and records at as when each it returns was first read.
func (s *Store) OpenMessages(ctx context.Context, recipient string, at time.Time) ([]ng.HubMessage, bool, error) {
	if err := checkTime(at); err != nil {
		return nil, false, fmt.Errorf("read the messages to %s: %w", recipient, err)
	}
	var kept []ng.HubMessage
	var more bool
	err := sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT `+messageColumns+` FROM open_messages WHERE recipient = ? ORDER BY id`, recipient)
		if err != nil {
			return fmt.Errorf("list them: %w", err)
		}
		sofar := 0
		kept, more, err = scanMessages(rows, func(next ng.HubMessage) bool {
			size := next.InboxSize()
			if !ng.FitsInbox(sofar, size) {
				return false
			}
			sofar += size
			return true
		})
		if err != nil {
			return err
		}
		if len(kept) == 0 {
			return nil
		}
		// What one look keeps is the oldest, so the last one's ID bounds them.
		_, err = tx.ExecContext(ctx, `UPDATE messages SET read_at = ?
WHERE read_at IS NULL AND id <= ? AND id IN (SELECT id FROM open_messages WHERE recipient = ?)`, millis(at), kept[len(kept)-1].ID, recipient)
		if err != nil {
			return fmt.Errorf("mark them read: %w", err)
		}
		for i := range kept {
			if kept[i].ReadAt.IsZero() {
				kept[i].ReadAt = moment(millis(at))
			}
		}
		return nil
	})
	if err != nil {
		return nil, false, fmt.Errorf("read the messages to %s: %w", recipient, err)
	}
	return kept, more, nil
}

// MarkWoken records that recipient was woken at for its open messages up to messages.Newest that it has not read,
// and once more for those up to messages.Chased, each marked only the first time.
func (s *Store) MarkWoken(ctx context.Context, recipient string, messages ng.WakeFor, at time.Time) error {
	err := checkTime(at)
	if err == nil {
		err = sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE messages SET woken_at = ?
WHERE id <= ? AND id IN (SELECT id FROM open_messages WHERE recipient = ? AND read_at IS NULL)`, millis(at), messages.Newest, recipient)
			if err != nil {
				return err //nolint:wrapcheck // the caller says what it was doing
			}
			_, err = tx.ExecContext(ctx, `UPDATE messages SET chased_at = ?
WHERE id <= ? AND chased_at IS NULL AND id IN (SELECT id FROM open_messages WHERE recipient = ?)`, millis(at), messages.Chased, recipient)
			return err //nolint:wrapcheck // the caller says what it was doing
		})
	}
	if err != nil {
		return fmt.Errorf("mark %s woken: %w", recipient, err)
	}
	return nil
}

// WatchWork calls show with every agent that has open messages it has not read, every message neither closed nor reported, up to ng.MostUnclosed to each agent, and every request not yet answered, at once and each time that changes,
// looking for a change every so often. It ends with ctx, or with show failing, and returns why.
func (s *Store) WatchWork(ctx context.Context, every time.Duration, show func(ng.HubWork) error) error {
	if err := s.watchWork(ctx, every, show); err != nil {
		return fmt.Errorf("watch the messages and requests: %w", err)
	}
	return nil
}

func (s *Store) watchWork(ctx context.Context, every time.Duration, show func(ng.HubWork) error) (err error) {
	// The version is of one connection: it says whether another one changed the file since.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err //nolint:wrapcheck // WatchWork says what it was doing
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	var shown ng.HubWork
	looked := int64(-1)
	look := time.NewTicker(every)
	defer look.Stop()
	for first := true; ; first = false {
		var version int64
		if err := conn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&version); err != nil {
			return err //nolint:wrapcheck // WatchWork says what it was doing
		}
		if version != looked {
			looked = version
			var work ng.HubWork
			if work.Pending, err = pendingMessages(ctx, conn); err != nil {
				return err
			}
			if work.Unclosed, err = unclosedMessages(ctx, conn); err != nil {
				return err
			}
			if work.Requests, err = openRequests(ctx, conn); err != nil {
				return err
			}
			// Read after the requests, so no request made since a worker was moved is shown beside whose it was before.
			if work.Workers, err = ownedWorkers(ctx, conn); err != nil {
				return err
			}
			if work.Approvals, err = waitingApprovals(ctx, conn); err != nil {
				return err
			}
			if first || !slices.Equal(work.Approvals, shown.Approvals) || !slices.Equal(work.Pending, shown.Pending) || !slices.Equal(work.Unclosed, shown.Unclosed) || !slices.Equal(work.Requests, shown.Requests) || !slices.Equal(work.Workers, shown.Workers) {
				shown = work
				if err := show(work); err != nil {
					return err
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck // WatchWork says what it was doing
		case <-look.C:
		}
	}
}

func pendingMessages(ctx context.Context, conn *sql.Conn) ([]ng.PendingMessages, error) {
	// SQLite takes the other columns from the row that has the max.
	rows, err := conn.QueryContext(ctx, `SELECT recipient, max(id), woken_at FROM open_messages WHERE read_at IS NULL GROUP BY recipient ORDER BY recipient`)
	if err != nil {
		return nil, err //nolint:wrapcheck // WatchWork says what it was doing
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var pending []ng.PendingMessages
	for rows.Next() {
		var one ng.PendingMessages
		var woken sql.NullInt64
		if err := rows.Scan(&one.Target, &one.Newest, &woken); err != nil {
			return nil, err //nolint:wrapcheck // WatchWork says what it was doing
		}
		one.WokenAt = momentIf(woken)
		pending = append(pending, one)
	}
	return pending, rows.Err() //nolint:wrapcheck // WatchWork says what it was doing
}

// Ack closes an open message, of any kind but a question, sent to recipient, and refuses anything else with ng.ErrNoOpenMessage.
func (s *Store) Ack(ctx context.Context, id int64, recipient string, at time.Time) error {
	if err := checkTime(at); err != nil {
		return fmt.Errorf("acknowledge message %d: %w", id, err)
	}
	acked, err := changesOne(ctx, s.db, `UPDATE messages SET acked_at = ?
WHERE id IN (SELECT id FROM open_messages WHERE id = ? AND recipient = ? AND kind != 'question')`, millis(at), id, recipient)
	if err != nil {
		return fmt.Errorf("acknowledge message %d: %w", id, err)
	}
	if !acked {
		return fmt.Errorf("acknowledge message %d: %w", id, ng.ErrNoOpenMessage)
	}
	return nil
}

const messageColumns = `id, kind, coalesce(answers, 0), sender, recipient, text, sent_at, woken_at, read_at, acked_at`

// scanMessages reads rows of messageColumns while keep takes each, and closes them. It reports whether keep refused one, which ends the reading.
func scanMessages(rows *sql.Rows, keep func(next ng.HubMessage) bool) ([]ng.HubMessage, bool, error) {
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var messages []ng.HubMessage
	for rows.Next() {
		var message ng.HubMessage
		var sent int64
		var woken, read, acked sql.NullInt64
		err := rows.Scan(&message.ID, &message.Kind, &message.Question, &message.From, &message.To, &message.Text, &sent, &woken, &read, &acked)
		if err != nil {
			return nil, false, fmt.Errorf("read a message: %w", err)
		}
		message.SentAt = moment(sent)
		message.WokenAt, message.ReadAt, message.AckedAt = momentIf(woken), momentIf(read), momentIf(acked)
		if !keep(message) {
			return messages, true, nil
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("read a message: %w", err)
	}
	return messages, false, nil
}

// checkMessage refuses a message with no time, or with a text longer than the store keeps.
func checkMessage(message ng.HubMessage) error {
	if err := checkTime(message.SentAt); err != nil {
		return err
	}
	return checkText(message.From, message.To, message.Text)
}

// Record adds a call to the audit, each text cut to what the store keeps, deletes calls older than the audit keeps, and returns its ID.
// The call's time is the hub's clock, so it says which calls are old.
func (s *Store) Record(ctx context.Context, call ng.HubCall) (int64, error) {
	if err := checkTime(call.At); err != nil {
		return 0, fmt.Errorf("audit a call to %s: %w", cut(call.Tool), err)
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
func (s *Store) Calls(ctx context.Context) ([]ng.AuditedCall, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, caller, tool, input, output FROM calls ORDER BY at, id`)
	if err != nil {
		return nil, fmt.Errorf("read the audit: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var calls []ng.AuditedCall
	for rows.Next() {
		var call ng.AuditedCall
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
	kept, _ := ng.CutBytes(text, ng.MostHubText)
	return kept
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
