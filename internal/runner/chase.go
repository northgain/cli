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

// Sightings keeps how agents were seen to stand, so that an ng run that is started again goes on from there.
type Sightings interface {
	Sightings(ctx context.Context, hub string) ([]ng.Sighting, error)
	SaveSightings(ctx context.Context, hub string, sightings []ng.Sighting) error
}

// saveSightingsEvery is how often sightings are saved while they grow. A report gives them in minutes.
const saveSightingsEvery = time.Minute

func (l *loop) chaseSnapshot() ng.ChaseSnapshot {
	// A time read from the clock counts on while the Mac sleeps, and one with its monotonic part may not, so time asleep would pass for time ng saw.
	return ng.ChaseSnapshot{Agents: l.agents, Unclosed: l.unclosed, Holds: l.holds, Sightings: l.sightings, Now: l.Now().Round(0)}
}

// readSightings takes over what the runner before this one saw. Without it a report says less and comes later.
func (l *loop) readSightings(ctx context.Context) {
	sightings, err := l.Sightings.Sightings(ctx, l.Hub.Container)
	l.failed(ofSightings, "ng run cannot read how agents stood before it started", err)
	l.sightings, l.savedSightings = sightings, slices.Clone(sightings)
}

func (l *loop) watchReceivers(ctx context.Context) {
	if !l.heard {
		return
	}
	found := l.chaseSnapshot()
	now := found.Now
	gap := lookAgain + lookAgain/2
	if l.sightingsSavedAt.IsZero() {
		// What the runner before this one saved last may be that old, and a restart takes a moment.
		gap = 2 * saveSightingsEvery
	}
	l.sightings = ng.WatchReceivers(l.Hub.Container, found, gap)
	if slices.Equal(l.sightings, l.savedSightings) || now.Sub(l.sightingsSavedAt) < saveSightingsEvery {
		return
	}
	err := l.Sightings.SaveSightings(ctx, l.Hub.Container, l.sightings)
	l.failed(ofSightings, "ng run cannot save how agents stand; trying again", err)
	l.sightingsSavedAt = now
	if err == nil {
		l.savedSightings = slices.Clone(l.sightings)
	}
}

// report has the hub tell of each message that was not closed in time. One that fails is planned again at the next look.
func (l *loop) report(ctx context.Context) {
	if l.reporting || !l.heard {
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
				l.Log.Info("had the hub report a message that was not closed", "message", m.ID, "from", m.From, "to", m.To)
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
