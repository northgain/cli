package message

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

// teams is a fake of the store's links between workers and orchestrators.
type teams struct {
	orchestrators map[string]string
	err           error
}

func (f teams) OrchestratorOf(_ context.Context, worker string) (string, bool, error) {
	orchestrator, ok := f.orchestrators[worker]
	return orchestrator, ok, f.err
}

func (f teams) WorkersOf(_ context.Context, orchestrator string) ([]string, error) {
	var workers []string
	for worker, o := range f.orchestrators {
		if o == orchestrator {
			workers = append(workers, worker)
		}
	}
	slices.Sort(workers)
	return workers, f.err
}

func twoTeams() teams {
	return teams{orchestrators: map[string]string{"301": "split-epic", "302": "split-epic", "303": "split-epic", "401": "other-epic"}}
}

func TestSiblings_NamesOnlyTheCallersTeam(t *testing.T) {
	tests := []struct {
		name   string
		caller ng.HubAgent
		want   SiblingsResult
	}{
		{name: "a worker gets its orchestrator and its other workers", caller: ng.HubAgent{Target: "302", Role: ng.RoleWorker},
			want: SiblingsResult{Orchestrator: "split-epic", Workers: []string{"301", "303"}}},
		{name: "an orchestrator gets its workers", caller: ng.HubAgent{Target: "split-epic", Role: ng.RoleOrchestrator},
			want: SiblingsResult{Workers: []string{"301", "302", "303"}}},
		{name: "a worker alone on its team", caller: ng.HubAgent{Target: "401", Role: ng.RoleWorker},
			want: SiblingsResult{Orchestrator: "other-epic"}},
		{name: "a worker with no orchestrator", caller: ng.HubAgent{Target: "501", Role: ng.RoleWorker},
			want: SiblingsResult{}},
		{name: "an orchestrator with no workers", caller: ng.HubAgent{Target: "idle-epic", Role: ng.RoleOrchestrator},
			want: SiblingsResult{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Siblings{Teams: twoTeams()}

			first, err := s.Run(t.Context(), SiblingsInput{Caller: tt.caller})
			if err != nil {
				t.Fatal(err)
			}
			second, err := s.Run(t.Context(), SiblingsInput{Caller: tt.caller})
			if err != nil {
				t.Fatal(err)
			}

			for _, got := range []SiblingsResult{first, second} {
				if got.Orchestrator != tt.want.Orchestrator || !slices.Equal(got.Workers, tt.want.Workers) {
					t.Errorf("Run = %+v, want %+v", got, tt.want)
				}
			}
		})
	}
}

func TestSiblings_PassesOnAStoreFailure(t *testing.T) {
	broken := errors.New("disk I/O error")
	s := Siblings{Teams: teams{err: broken}}

	_, err := s.Run(t.Context(), SiblingsInput{Caller: ng.HubAgent{Target: "split-epic", Role: ng.RoleOrchestrator}})

	if !errors.Is(err, broken) {
		t.Errorf("Run error = %v, want it to wrap %v", err, broken)
	}
}
