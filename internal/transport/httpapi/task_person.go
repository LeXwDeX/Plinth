package httpapi

import (
	"context"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// withPersonStart sets started_by_person on the owner's detail of one task
// (#1430): the person started it themselves on a page (background removal,
// another try, a retry) and not the Agent, a plan or an external client. A
// refetch answers as the task it reads again, and an older task without a
// record says nothing. The list and the MCP results never carry it.
func (s *Server) withPersonStart(ctx context.Context, response *taskResponse, task generation.Task) {
	person, err := s.generation.PersonTasks(ctx, task.OwnerID, []generation.TaskID{task.ID})
	if err != nil {
		s.logger.Warn("read who started the task", "task_id", task.ID, "error", err)
		return
	}
	response.StartedByPerson = person[task.ID]
}
