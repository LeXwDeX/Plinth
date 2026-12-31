package generation_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// refusedDispatchAdapter waits in line, then takes a permit whose dispatch the
// upstream refuses, and reports the same private state as before the permit.
type refusedDispatchAdapter struct {
	checkpointingAdapter
	stale  bool
	rounds int
	seen   []string
}

const waitingState = `{"stage":"waiting"}`

func (a *refusedDispatchAdapter) Observe(ctx context.Context, request generation.ObserveRequest) (generation.Observation, error) {
	a.rounds++
	a.seen = append(a.seen, string(request.Opaque))
	waiting := generation.Observation{
		Job: &request.Job, Phase: generation.UpstreamRunning, Progress: 98, PollAfter: time.Millisecond,
		DedupeKey: "waiting", Opaque: json.RawMessage(waitingState),
	}
	if a.rounds != 2 {
		return waiting, nil
	}
	permit, err := generation.PrivateDispatchPermit(ctx, generation.DispatchIntent{Bytes: json.RawMessage(`{"stage":"dispatching"}`)})
	if err != nil {
		return generation.Observation{}, err
	}
	permit.Result = generation.DispatchResultNotDispatched
	waiting.Dispatch = permit
	if a.stale {
		waiting.Progress, waiting.DedupeKey = 97, "waiting-behind"
	}
	return waiting, nil
}

// A refused dispatch returns to the state before it, so its observation repeats
// the last one and the kernel drops it as a duplicate (or as stale). The permit
// had already stored the dispatch intent as the private state: dropping the
// observation must not leave that intent behind, or the next round reads a
// refused dispatch as one without an answer (#1436).
func TestRefusedDispatchInADroppedObservationRestoresPrivateState1436(t *testing.T) {
	t.Parallel()
	for name, stale := range map[string]bool{"duplicate": false, "stale": true} {
		t.Run(name, func(t *testing.T) {
			adapter := &refusedDispatchAdapter{stale: stale}
			h := newCheckpointHarness(t, adapter, filepath.Join(t.TempDir(), "dispatch.db"))
			h.submit(t)
			for range 10 {
				tripoCheckpointStep(t, h)
				if adapter.rounds == 3 {
					break
				}
			}
			if adapter.rounds != 3 || adapter.seen[1] != waitingState || adapter.seen[2] != waitingState {
				t.Fatalf("private state per round = %q", adapter.seen)
			}
		})
	}
}
