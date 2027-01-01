package ng

import (
	"slices"
	"strings"
	"testing"
)

func TestPlanUserStop_RecordsTheStopOfAWorkerAnOrchestratorCouldStart(t *testing.T) {
	own, _ := ownWorker()
	lead, old := own, own
	lead.Kind, old.Hub, old.HubToken = OrchestratorKind, "", TokenHash{}
	tests := []struct {
		name  string
		found Agent
		state ContainerState
		want  []EndAction
	}{
		{name: "a running worker, before it is stopped", found: own, state: ContainerRunning, want: []EndAction{RecordUserStop, StopContainer}},
		{name: "a worker its orchestrator stopped", found: own, state: ContainerStopped, want: []EndAction{RecordUserStop}},
		{name: "an orchestrator", found: lead, state: ContainerRunning, want: []EndAction{StopContainer}},
		{name: "a worker made before ng had a hub", found: old, state: ContainerRunning, want: []EndAction{StopContainer}},
		{name: "no agent", found: Agent{Target: "scratch"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, refused := PlanUserStop(tt.found, tt.state); refused != nil || !slices.Equal(got, tt.want) {
				t.Errorf("PlanUserStop() = %v, refused %+v; want %v", got, refused, tt.want)
			}
		})
	}
}

func TestEnded_RecordingTheUsersStopAloneStopsNothing(t *testing.T) {
	own, _ := ownWorker()
	if got := own.Ended(StopContainer, true, []EndAction{RecordUserStop}); !strings.Contains(got, "already stopped. An orchestrator it belongs to may not start it") {
		t.Errorf("Ended() = %q, want it already stopped, and what was recorded", got)
	}
}
