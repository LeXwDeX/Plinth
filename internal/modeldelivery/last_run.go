package modeldelivery

import (
	"context"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// Charge says whether an earlier run was charged (#1398). Empty: it was not, or
// nothing is known against it.
type Charge string

const (
	// ChargeConfirmed: the run was charged, at the price named with it.
	ChargeConfirmed Charge = "charged"
	// ChargePossible: the run may have been charged; no price is named.
	ChargePossible Charge = "possible"
)

// LastRun is an earlier run of a format that did not deliver it.
type LastRun struct {
	// Canceled tells a canceled run from a failed one.
	Canceled bool                 `json:"canceled,omitempty"`
	Charge   Charge               `json:"charge,omitempty"`
	Credits  int                  `json:"credits,omitempty"`
	Amount   *schema.NativeAmount `json:"amount,omitempty"`
	// RefetchTaskID is the run's Task while its result can still be fetched for
	// free, and RefetchFormats are the formats that fetch delivers.
	RefetchTaskID  generation.TaskID `json:"refetch_task_id,omitempty"`
	RefetchFormats []string          `json:"refetch_formats,omitempty"`
}

func (run *LastRun) fetchable() bool { return run != nil && run.RefetchTaskID != "" }

func (charge directCharge) priced() bool { return charge.credits > 0 || charge.amount != nil }

// run projects the charge. A charge without a known price is shown as possible.
func (charge directCharge) run() *LastRun {
	run := &LastRun{Canceled: charge.canceled}
	switch {
	case charge.priced():
		run.Charge, run.Credits, run.Amount = ChargeConfirmed, charge.credits, charge.amount
	case charge.charged || charge.unconfirmed:
		run.Charge = ChargePossible
	}
	return run
}

// lastRun reads what became of the format's last conversion: the step's own
// failed or given-up plan, or a direct conversion. The one whose result can
// still be fetched for free comes first, in whichever order they ran, then the
// one with a known charge, then the one that may have been charged. A free step
// names no charge: converting the format again costs nothing.
func (s *Service) lastRun(v view, step plannedStep, format string) *LastRun {
	var charges []directCharge
	var requested []string
	plan, exists := v.plans[step.candidate.key]
	if !exists {
		plan, exists = v.previous[step.candidate.key]
	}
	// A finished plan counts once nameUndelivered found what it was charged.
	if _, read := v.refetch[plan.ID]; exists && plan.Failure != processing.ReasonDeliverySkipped && (plan.State != processing.Succeeded || read) {
		if requested = s.requestedFormats(plan, step.candidate.format); slices.Contains(requested, format) {
			charges = append(charges, v.planCharge(plan))
		}
	}
	own := len(charges) > 0
	if direct, kept := v.lastCharge[format]; kept {
		charges = append(charges, direct)
	}
	if len(charges) == 0 {
		if v.failed[format] {
			return &LastRun{}
		}
		return nil
	}
	if !step.candidate.offering.CreditsMetered {
		return &LastRun{Canceled: !own && charges[0].canceled}
	}
	best := 0
	for index, charge := range charges {
		if charge.rank() > charges[best].rank() {
			best = index
		}
	}
	run := charges[best].run()
	if !charges[best].fetch {
		return run
	}
	run.RefetchTaskID = charges[best].taskID
	for _, candidate := range step.formats {
		if own && best == 0 && slices.Contains(requested, candidate) || v.lastCharge[candidate].taskID == run.RefetchTaskID {
			run.RefetchFormats = append(run.RefetchFormats, candidate)
		}
	}
	return run
}

func (charge directCharge) rank() int {
	switch {
	case charge.fetch:
		return 3
	case charge.priced():
		return 2
	case charge.charged || charge.unconfirmed:
		return 1
	}
	return 0
}

// canceledStep reads what the canceled run of a paused plan was, or may have
// been, charged: continuing the plan runs the step again.
func (s *Service) canceledStep(ctx context.Context, owner generation.OwnerID, plan processing.Plan) *LastRun {
	if plan.State != processing.Paused || plan.Failure != processing.ReasonTaskCanceled || len(plan.Steps) == 0 {
		return nil
	}
	step := plan.Steps[len(plan.Steps)-1]
	if offering, exists := s.gateway.Offering(step.OfferingID); step.TaskID == "" || !exists || !offering.CreditsMetered {
		return nil
	}
	charge, charged, err := s.canceledRun(ctx, owner, step.TaskID)
	if err != nil {
		s.logger.Warn("读取已取消的格式转换的扣费记录失败，按可能已扣费显示", "task_id", step.TaskID, "error", err)
	}
	if !charged {
		return nil
	}
	return charge.run()
}
