package sqlite

import (
	"slices"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// taskListOwnerClause is the owner condition of the public Task list. A list
// of unfinished Tasks alone (#1401) keeps the owner indexes out by the unary
// plus and leaves generation_tasks_ready, whose state column selects the few
// Tasks at work. By owner, SQLite reads the row of every Task the owner ever
// ran, past its large JSON columns, to learn the state.
func taskListOwnerClause(states []generation.TaskState) string {
	if len(states) > 0 && !slices.ContainsFunc(states, generation.TaskState.Terminal) {
		return "+owner_id = ?"
	}
	return "owner_id = ?"
}
