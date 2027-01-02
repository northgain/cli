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

// Aways keeps when agents were seen stopped or blocked, so that an ng run that is started again can still say so.
type Aways interface {
	Aways(ctx context.Context, hub string) ([]ng.Away, error)
	SaveAways(ctx context.Context, hub string, aways []ng.Away) error
}

// saveAwaysEvery is how often the times agents are away are saved while they grow. A report gives them in minutes.
const saveAwaysEvery = time.Minute

// readAways takes over what the runner before this one saw. Without it a report only says less.
func (l *loop) readAways(ctx context.Context) {
	aways, err := l.Aways.Aways(ctx, l.Hub.Container)
	l.failed(ofAways, "ng run cannot read when agents were stopped or blocked before it started", err)
	l.aways, l.savedAways = aways, slices.Clone(aways)
}

// watchAway looks at which receivers of an open message are away, once the hub said which are open.
func (l *loop) watchAway(ctx context.Context) {
	if !l.heard {
		return
	}
	now := l.Now()
	l.aways = ng.WatchAway(l.Hub.Container, l.aways, l.agents, l.unclosed, now)
	if slices.Equal(l.aways, l.savedAways) || now.Sub(l.awaysSavedAt) < saveAwaysEvery {
		return
	}
	err := l.Aways.SaveAways(ctx, l.Hub.Container, l.aways)
	l.failed(ofAways, "ng run cannot save when agents are stopped or blocked; trying again", err)
	l.awaysSavedAt = now
	if err == nil {
		l.savedAways = slices.Clone(l.aways)
	}
}

// report has the hub tell of each message that was not closed in time, one after another beside the loop. One that fails is planned again at the next look.
func (l *loop) report(ctx context.Context) {
	if l.reporting {
		return
	}
	reports := ng.PlanReports(l.Hub.Container, ng.ReportSnapshot{Agents: l.agents, Unclosed: l.unclosed, Holds: l.holds, Aways: l.aways, Now: l.Now()})
	if len(reports) == 0 {
		return
	}
	l.reporting = true
	l.running.Go(func() {
		var failed error
		var told []ng.UnclosedMessage
		for _, report := range reports {
			if failed = l.tellOf(ctx, report); failed != nil {
				break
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
