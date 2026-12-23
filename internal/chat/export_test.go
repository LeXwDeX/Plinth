package chat

import "context"

// RunWorkerForTest runs one queue worker with ctx handed to the turn as it is:
// Run would wrap it, and start the scanner next to the workers (#1201).
func (orchestrator *Orchestrator) RunWorkerForTest(ctx context.Context) {
	orchestrator.runWorker(ctx)
}
