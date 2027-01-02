package runner

import (
	"context"
	"slices"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Reports has the hub tell a message's sender and the orchestrator that it was not closed. Told again, it tells no one twice.
type Reports interface {
	ReportMessage(ctx context.Context, hub ng.Hub, id int64, text string) error
}

// Aways keeps when agents were seen stopped, blocked or not known, so that an ng run that is started again goes on from there.
type Aways interface {
	Aways(ctx context.Context, hub string) ([]ng.Away, error)
	SaveAways(ctx context.Context, hub string, aways []ng.Away) error
}

// saveAwaysEvery is how often the times agents are away are saved while they grow. A report gives them in minutes.
const saveAwaysEvery = time.Minute

func (l *loop) chaseSnapshot() ng.ChaseSnapshot {
	// A time read from the clock counts on while the Mac sleeps, and one with its monotonic part may not, so time asleep would pass for time ng saw.
	return ng.ChaseSnapshot{Agents: l.agents, Unclosed: l.unclosed, Holds: l.holds, Aways: l.aways, Now: l.Now().Round(0)}
}

// readAways takes over what the runner before this one saw. Without it a report says less, and the time ng was unsure of a receiver starts again.
func (l *loop) readAways(ctx context.Context) {
	aways, err := l.Aways.Aways(ctx, l.Hub.Container)
	l.failed(ofAways, "ng run cannot read when agents were stopped, blocked or not known before it started", err)
	l.aways, l.savedAways = aways, slices.Clone(aways)
}

func (l *loop) watchAway(ctx context.Context) {
	if !l.heard {
		return
	}
	found := l.chaseSnapshot()
	now := found.Now
	l.aways = ng.WatchAway(l.Hub.Container, found, lookAgain+lookAgain/2)
	if slices.Equal(l.aways, l.savedAways) || now.Sub(l.awaysSavedAt) < saveAwaysEvery {
		return
	}
	err := l.Aways.SaveAways(ctx, l.Hub.Container, l.aways)
	l.failed(ofAways, "ng run cannot save when agents are stopped, blocked or not known; trying again", err)
	l.awaysSavedAt = now
	if err == nil {
		l.savedAways = slices.Clone(l.aways)
	}
}

// report has the hub tell of each message that was not closed in time. One that fails is planned again at the next look.
func (l *loop) report(ctx context.Context) {
	if l.reporting {
		return
	}
	reports := ng.PlanReports(l.Hub.Container, l.chaseSnapshot())
	if len(reports) == 0 {
		return
	}
	l.reporting = true
	l.running.Go(func() {
		var failed error
		var told []ng.UnclosedMessage
		for _, report := range reports {
			if err := l.tellOf(ctx, report); err != nil {
				// One that always fails must not keep the others from being told.
				failed = err
				continue
			}
			told = append(told, report.Message)
		}
		l.tell(ctx, func() {
			l.reporting = false
			l.failed(ofReports, "the hub could not report a message that was not closed; trying again", failed)
			for _, m := range told {
				l.Log.Info("reported a message that was not closed", "message", m.ID, "from", m.From, "to", m.To)
			}
		})
	})
}

func (r Runner) tellOf(ctx context.Context, report ng.Report) error {
	text, err := report.Text()
	if err != nil {
		return err //nolint:wrapcheck // it names the message
	}
	ctx, cancel := context.WithTimeout(ctx, mostTelling)
	defer cancel()
	return r.Reports.ReportMessage(ctx, r.Hub, report.Message.ID, text) //nolint:wrapcheck // the adapter names the message
}
