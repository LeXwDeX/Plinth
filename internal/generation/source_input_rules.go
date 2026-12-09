package generation

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// maxSourceLineage bounds how many Tasks a source_input_rules entry that
// declares `through` follows back from the source (#1017). A longer lineage is
// treated as unreadable.
const maxSourceLineage = 16

// sourceInputRefusal applies a task parameter's source_input_rules (#294, #1017)
// to the Task that would be its source; request is the step's own input. A rule
// that matches refuses the dependency with the rule's Schema message as a
// UserFacing refusal, so it is said before anything is submitted or paid, in the
// requester's language.
//
// A rule without `through` reads the frozen input of the source Task itself, and
// a source whose frozen input cannot be read is not blocked by it: the upstream
// stays the authority for it. A rule with `through` reads the lineage the source
// belongs to (what a Retexture kept of the mesh it textured is a fact of the
// Tasks before it) and errs the other way: a lineage it cannot read is refused,
// because the Schema's reason says the fact could not be confirmed.
func (m *Module) sourceInputRefusal(ctx context.Context, parameter Parameter, source Task, request map[string]any) error {
	if len(parameter.SourceInputRules) == 0 {
		return nil
	}
	var frozen map[string]any
	readable := json.Unmarshal(source.Input, &frozen) == nil
	for _, rule := range parameter.SourceInputRules {
		refused := false
		if rule.Through != nil {
			var err error
			if refused, err = m.lineageRefused(ctx, rule, source, request); err != nil {
				return err
			}
		} else {
			refused = readable && rule.Refuses(frozen, request)
		}
		if refused {
			return &Error{
				Code: ErrInvalidInput, Operation: "resolve_task_dependencies",
				Detail: rule.Message, UserFacing: true, DetailTemplate: rule.Message,
			}
		}
	}
	return nil
}

// lineageRefused judges a rule that declares `through` (see schema.SourceThrough):
// it applies to a source made by one of the declared steps, and holds when any
// Task of the lineage meets the source conditions or the lineage cannot be read.
// A failure to load a Task for a reason other than "not found" is returned, not
// judged: it says nothing about the lineage and a retry can succeed.
func (m *Module) lineageRefused(ctx context.Context, rule schema.SourceInputRule, source Task, request map[string]any) (bool, error) {
	through := rule.Through
	if !slices.Contains(through.Offerings, source.Offering.ID) || !rule.RequestHolds(request) {
		return false, nil
	}
	current := source
	for hop := 0; hop <= maxSourceLineage; hop++ {
		var frozen map[string]any
		if json.Unmarshal(current.Input, &frozen) != nil {
			return true, nil
		}
		if rule.SourceHolds(frozen) {
			return true, nil
		}
		// The first Task made by another step decides the mesh: it was judged
		// above and ends the lineage.
		if !slices.Contains(through.Offerings, current.Offering.ID) {
			return false, nil
		}
		raw, present := frozen[through.Parameter]
		if !present || raw == nil || raw == "" {
			// Made from a file or a link, not from a Task: nothing before it.
			return false, nil
		}
		next, named := raw.(string)
		if !named {
			// A source reference that is not a Task ID cannot be read.
			return true, nil
		}
		aggregate, err := m.repository.Load(ctx, TaskID(next))
		if errors.Is(err, RepositoryNotFound) {
			return true, nil
		}
		if err != nil {
			return false, mapRepositoryError("resolve_task_dependencies", err)
		}
		if aggregate.Task.ID != TaskID(next) || aggregate.Task.OwnerID != current.OwnerID {
			return true, nil
		}
		current = aggregate.Task
	}
	return true, nil
}
