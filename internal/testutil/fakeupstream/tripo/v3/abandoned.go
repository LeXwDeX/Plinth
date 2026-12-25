package tripov3

import "time"

// abandonedAfter is how long after its last contact (creation or poll) a job
// nobody polls is taken to have ended by itself. A real job runs to its end
// whether or not anyone asks about it, while a fake job advances only when it is
// polled: a task the platform cancelled, and so stopped polling, would hold its
// place in the pool until the fake restarts.
//
// The value is constructed: the official pages name no job duration. It is far
// above the interval Plinth polls at (2 seconds), so a job that is being polled
// never loses its place however many running polls the fake is configured with.
const abandonedAfter = 2 * time.Minute

// endedLocked reports whether the job no longer runs on the account: a poll
// answered its terminal status, or nobody has asked about it for abandonedAfter.
// The second case changes no poll answer: a late poll continues the usual
// sequence, and while that sequence is unfinished the job counts as running
// again. The caller holds handler.mu.
func (t *task) endedLocked(now time.Time) bool {
	return t.done || now.Sub(t.lastContact) >= abandonedAfter
}
