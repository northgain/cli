package message

import (
	"context"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Mailbox keeps the messages agents send one another, and closes each only for its recipient.
type Mailbox interface {
	Send(ctx context.Context, message ng.HubMessage) (int64, error)
	OpenQuestion(ctx context.Context, id int64, recipient string) (ng.HubMessage, bool, error)
	AnswerQuestion(ctx context.Context, question int64, answer ng.HubMessage) (int64, error)
	OpenMessages(ctx context.Context, recipient string, at time.Time) ([]ng.HubMessage, error)
	Ack(ctx context.Context, id int64, recipient string, at time.Time) error
}

// reaches reports whether the caller may reach target, by the team Siblings finds.
func reaches(ctx context.Context, teams Teams, caller ng.HubAgent, target string) (bool, error) {
	team, err := Siblings{Teams: teams}.Run(ctx, SiblingsInput{Caller: caller})
	if err != nil {
		return false, err
	}
	return team.Reaches(target), nil
}
