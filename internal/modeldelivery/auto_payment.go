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

// holdAutoPayments adds what the platform must not pay for by itself though the
// format list still offers it (#1345): the formats an unfinished plan of several
// steps converts read as in flight until that plan ends, and those a conversion
// the person deleted, or ended without its record (#1432), was, or may have been,
// charged for read as charged. Only
// the automatic completion reads it; what a person sees and starts does not
// change.
func (s *Service) holdAutoPayments(ctx context.Context, v *view) error {
	if v.task.SessionID == "" {
		return nil
	}
	plans, err := s.plans.ListBySource(ctx, v.task.OwnerID, v.task.SessionID, v.task.ID)
	if err != nil {
		return fmt.Errorf("列出多步处理计划: %w", err)
	}
	for _, plan := range plans {
		// A step the person ended without its Task's record may have been charged,
		// and no Task is left to say so (#1432). A one-step plan says it itself.
		if len(plan.Steps) > 1 && plan.State == processing.Failed && plan.Failure == processing.ReasonEndedUnverified {
			if step, converts := sourceStep(plan); converts && step.TaskID == "" {
				v.markCharged(s.requestedConversion(step.OfferingID, step.Input))
			}
			continue
		}
		// A one-step plan holds its formats itself. One whose step the person
		// canceled is given up; its canceled Task says what it may have cost.
		if len(plan.Steps) < 2 || !activePlan(plan) || plan.Failure == processing.ReasonTaskCanceled {
			continue
		}
		step, converts := sourceStep(plan)
		if !converts {
			continue
		}
		for _, format := range s.requestedConversion(step.OfferingID, step.Input) {
			if _, taken := v.inFlight[format]; !taken && v.lacksAny([]string{format}) {
				v.inFlight[format] = generation.Task{}
			}
			if plan.State == processing.Paused {
				v.paused[format] = true
			}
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

// sourceStep returns the unfinished step that works on the plan's own source
// model: the first one that was not skipped. Every later step takes the model
// the step before it made, so what it converts is no format of the source
// (#1398).
func sourceStep(plan processing.Plan) (processing.Step, bool) {
	for _, step := range plan.Steps {
		if step.State != processing.Skipped {
			return step, step.State != processing.Succeeded
		}
	}
	return processing.Step{}, false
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
// for them, so the rules the plan was made under are read again without it. At
// the automatic completion's deadline a plan that may charge ends, whether it
// has to wait or could be submitted now, and gives its platform slot back
// (#1398).
func (s *Service) CheckAutomaticStep(ctx context.Context, plan processing.Plan) (processing.DeliveryVerdict, error) {
	verdict, err := s.judgeAutomaticStep(ctx, plan)
	if verdict != processing.DeliveryDrop && s.paidRoute(plan.Steps[0].OfferingID) && s.deadlinePassed(plan.CreatedAt) {
		s.logger.Warn("自动补齐计划到时限仍未提交，不再等待也不再付费", "plan_id", plan.ID, "source_task_id", plan.SourceTaskID, "error", err)
		return processing.DeliveryDrop, nil
	}
	return verdict, err
}

func (s *Service) judgeAutomaticStep(ctx context.Context, plan processing.Plan) (processing.DeliveryVerdict, error) {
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
		if missing[id] && v.charged[id] {
			return processing.DeliveryDrop, nil
		}
		holder, active := v.active[id]
		if missing[id] && v.paused[id] || active && holder.State == processing.Paused {
			// That plan waits for a person, who may leave it for good: what is
			// converted, and paid for, is theirs to decide (#1398).
			return processing.DeliveryDrop, nil
		}
		_, converting := v.inFlight[id]
		owed, running = owed || missing[id], running || active || converting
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
