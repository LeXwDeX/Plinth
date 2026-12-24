package modeldelivery

import (
	"context"
	"errors"
	"fmt"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// DeletedChargeReader is the optional kernel read of a session's deleted Tasks
// that were, or may have been, charged (#1345).
type DeletedChargeReader interface {
	DeletedChargedTasks(context.Context, generation.OwnerID, string, []generation.OfferingID) ([]generation.Task, error)
}

// holdAutoPayments marks as charged the formats that the platform must not pay
// for by itself though the format list still offers them (#1345): those an
// unfinished plan of several steps converts, and those a conversion the person
// deleted was, or may have been, charged for. Only the automatic completion
// reads it; what a person sees and starts does not change.
func (s *Service) holdAutoPayments(ctx context.Context, v *view) error {
	if v.task.SessionID == "" {
		return nil
	}
	plans, err := s.plans.ListBySource(ctx, v.task.OwnerID, v.task.SessionID, v.task.ID)
	if err != nil {
		return fmt.Errorf("列出多步处理计划: %w", err)
	}
	for _, plan := range plans {
		// A one-step plan holds its formats itself. One whose step the person
		// canceled is given up; its canceled Task says what it may have cost.
		if len(plan.Steps) < 2 || !activePlan(plan) || plan.Failure == processing.ReasonTaskCanceled {
			continue
		}
		for _, step := range plan.Steps {
			if step.State == processing.Succeeded || step.State == processing.Skipped {
				continue
			}
			v.markCharged(s.requestedConversion(step.OfferingID, step.Input))
		}
	}
	reader, ok := s.gateway.(DeletedChargeReader)
	if !ok {
		return nil
	}
	deleted, err := reader.DeletedChargedTasks(ctx, v.task.OwnerID, v.task.SessionID, s.conversionOfferingIDs())
	if err != nil {
		return fmt.Errorf("读取已删除的格式转换任务: %w", err)
	}
	for _, task := range deleted {
		if s.sameConversionSource(task, v.task) {
			v.markCharged(s.withoutLeftOut(s.convertedFormats(task), task.Offering, task.Input))
		}
	}
	return nil
}

// requestedConversion lists the formats a step's declared conversion was asked
// for; none when the step is no declared conversion.
func (s *Service) requestedConversion(id generation.OfferingID, input []byte) []string {
	formats := s.convertedFormats(generation.Task{Offering: generation.Offering{ID: id}, Input: input})
	if offering, exists := s.gateway.Offering(id); exists {
		return s.withoutLeftOut(formats, offering, input)
	}
	return formats
}

// CheckAutomaticStep is the processing.DeliveryCheck of the plans the automatic
// completion made (#1345). Between the plan and its submission a run started by
// a person or the Agent may have delivered the formats, or have been charged
// for them, so the rules the plan was made under are read again without it.
func (s *Service) CheckAutomaticStep(ctx context.Context, plan processing.Plan) (processing.DeliveryVerdict, error) {
	format, conversion := s.completionFormat(plan)
	if !conversion || !s.paidRoute(plan.Steps[0].OfferingID) {
		return processing.DeliverySubmit, nil
	}
	task, err := s.gateway.GetScoped(ctx, generation.OwnTasks(plan.OwnerID), plan.SourceTaskID)
	if generation.IsCode(err, generation.ErrNotFound) {
		return processing.DeliveryDrop, nil
	}
	if err != nil {
		return processing.DeliveryWait, wrap("read automatic step source", err)
	}
	others := *s
	others.plans = plansWithout{Plans: s.plans, id: plan.ID}
	v := others.resolve(ctx, task)
	if err := errors.Join(v.err, v.chargeErr); err != nil {
		return processing.DeliveryWait, err
	}
	if err := others.holdAutoPayments(ctx, &v); err != nil {
		return processing.DeliveryWait, err
	}
	missing := map[string]bool{}
	for _, id := range s.missingFormats(v) {
		missing[id] = true
	}
	owed, running := false, false
	for _, id := range s.requestedFormats(plan, format) {
		_, active := v.active[id]
		_, unknown := v.unknown[id]
		if active || unknown || missing[id] && v.charged[id] {
			return processing.DeliveryDrop, nil
		}
		_, converting := v.inFlight[id]
		owed, running = owed || missing[id], running || converting
	}
	switch {
	case running:
		return processing.DeliveryWait, nil
	case owed:
		return processing.DeliverySubmit, nil
	}
	return processing.DeliveryDrop, nil
}

// paidRoute reports whether a run of the Offering may spend: every declared
// conversion except the free routes.
func (s *Service) paidRoute(id generation.OfferingID) bool {
	for _, conversion := range s.schema.Conversions {
		if conversion.OfferingID == string(id) && conversion.Auto == catalog.ConversionAutoFree {
			return false
		}
	}
	return true
}

// plansWithout reads the plans as if one of them did not exist.
type plansWithout struct {
	Plans
	id string
}

func (p plansWithout) Get(ctx context.Context, owner generation.OwnerID, id string) (processing.Plan, error) {
	if id == p.id {
		return processing.Plan{}, processing.ErrMissing
	}
	return p.Plans.Get(ctx, owner, id)
}

func (p plansWithout) ListBySource(ctx context.Context, owner generation.OwnerID, session string, source generation.TaskID) ([]processing.Plan, error) {
	plans, err := p.Plans.ListBySource(ctx, owner, session, source)
	kept := make([]processing.Plan, 0, len(plans))
	for _, plan := range plans {
		if plan.ID != p.id {
			kept = append(kept, plan)
		}
	}
	return kept, err
}
