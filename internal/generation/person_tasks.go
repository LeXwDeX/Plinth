package generation

import "context"

// PersonTasksReader is implemented by the durable repository: which of owner's
// listed Tasks the person started themselves on a page (a board tool, another
// try, a retry), as the grant that admitted each Task recorded it (#1430).
type PersonTasksReader interface {
	PersonTasks(ctx context.Context, owner OwnerID, ids []TaskID) (map[TaskID]bool, error)
}

// PersonTasks reads which of owner's Tasks the person started themselves. A
// repository that does not record it, and a Task without a grant (an older
// one), answer nothing: the caller treats such a Task as not the person's.
func (m *Module) PersonTasks(ctx context.Context, owner OwnerID, ids []TaskID) (map[TaskID]bool, error) {
	reader, ok := m.repository.(PersonTasksReader)
	if !ok || owner == "" || len(ids) == 0 {
		return nil, nil
	}
	tasks, err := reader.PersonTasks(ctx, owner, ids)
	if err != nil {
		return nil, mapRepositoryError("person_tasks", err)
	}
	return tasks, nil
}
