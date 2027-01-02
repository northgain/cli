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

// unclosedMessages leaves out the hub's own messages once chased, since nothing more is done for them.
// They are counted apart from agents' messages, so that they never keep one of those from being told of.
func unclosedMessages(ctx context.Context, conn *sql.Conn) ([]ng.UnclosedMessage, error) {
	rows, err := conn.QueryContext(ctx, `
SELECT id, kind, sender, recipient, sent_at, read_at IS NOT NULL, chased_at FROM (
	SELECT *, row_number() OVER (PARTITION BY recipient, sender = ?1 ORDER BY id) AS place FROM open_messages
	WHERE reported_at IS NULL AND (sender != ?1 OR chased_at IS NULL)
) WHERE place <= ?2 ORDER BY id`, ng.HubSender, ng.MostUnclosed)
	if err != nil {
		return nil, err //nolint:wrapcheck // WatchWork says what it was doing
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports what went wrong while reading
	var unclosed []ng.UnclosedMessage
	for rows.Next() {
		var one ng.UnclosedMessage
		var sent int64
		var chased sql.NullInt64
		if err := rows.Scan(&one.ID, &one.Kind, &one.From, &one.To, &sent, &one.Read, &chased); err != nil {
			return nil, err //nolint:wrapcheck // WatchWork says what it was doing
		}
		one.SentAt, one.ChasedAt = moment(sent), momentIf(chased)
		unclosed = append(unclosed, one)
	}
	return unclosed, rows.Err() //nolint:wrapcheck // WatchWork says what it was doing
}

// ReportMessage sends text from the hub to the sender of an open message and to the orchestrator, and marks the message reported, in one transaction.
// A message that is closed or was reported is left as it is, so a report made again tells no one twice.
func (s *Store) ReportMessage(ctx context.Context, id int64, text string, at time.Time) error {
	err := errors.Join(checkTime(at), checkText(text))
	if err == nil {
		err = sqlitefile.InTx(ctx, s.db, func(tx *sql.Tx) error { return reportMessage(ctx, tx, id, text, at) })
	}
	if err != nil {
		return fmt.Errorf("report message %d: %w", id, err)
	}
	return nil
}

func reportMessage(ctx context.Context, tx *sql.Tx, id int64, text string, at time.Time) error {
	var sender, recipient string
	err := tx.QueryRowContext(ctx, `UPDATE messages SET reported_at = ?
WHERE reported_at IS NULL AND id IN (SELECT id FROM open_messages WHERE id = ? AND sender != ?)
RETURNING sender, recipient`, millis(at), id, ng.HubSender).Scan(&sender, &recipient)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mark it reported: %w", err)
	}
	team, err := reportTeam(ctx, tx, sender, recipient)
	if err != nil {
		return err
	}
	for _, target := range team.Told() {
		if err := tell(ctx, tx, ng.HubNote{To: target, Text: text}, at); err != nil {
			return err
		}
	}
	return nil
}

// tell sends one agent a message from the hub itself.
func tell(ctx context.Context, tx *sql.Tx, note ng.HubNote, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO messages (kind, sender, recipient, text, sent_at) VALUES (?, ?, ?, ?, ?)`,
		string(ng.MessagePlain), ng.HubSender, note.To, note.Text, millis(at))
	if err != nil {
		return fmt.Errorf("tell %s: %w", note.To, err)
	}
	return nil
}

func reportTeam(ctx context.Context, tx *sql.Tx, sender, recipient string) (ng.ReportTeam, error) {
	team := ng.ReportTeam{Receiver: recipient}
	err := tx.QueryRowContext(ctx, `SELECT
	coalesce((SELECT target FROM agents WHERE target = ?1), ''),
	coalesce((SELECT role FROM agents WHERE target = ?1), ''),
	coalesce((SELECT orchestrator FROM worker_orchestrator WHERE worker = ?1), ''),
	coalesce((SELECT orchestrator FROM worker_orchestrator WHERE worker = ?2), '')`, sender, recipient).
		Scan(&team.Sender, &team.SenderRole, &team.SenderLead, &team.ReceiverLead)
	if err != nil {
		return ng.ReportTeam{}, fmt.Errorf("find who to tell: %w", err)
	}
	return team, nil
}
