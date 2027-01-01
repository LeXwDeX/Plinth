package processing

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

var overLimit = &generation.Error{Code: generation.ErrInvalidInput, Operation: "validate_input", Detail: "来源模型超过上限", UserFacing: true, Cause: generation.ErrSourceOverLimit}

// limitGateway adds the kernel's read-only check to the fake.
type limitGateway struct {
	*gatewayFake
	err error
}

func (g limitGateway) ValidateOfferingInput(context.Context, generation.OwnerID, generation.OfferingID, string, json.RawMessage) error {
	return g.err
}

// #1495: a step whose source turns out to be over the limit ends the plan with that reason,
// submits nothing and offers no retry that would be refused again.
func TestASourceOverTheLimitAtTheStepEndsThePlan1495(t *testing.T) {
	ctx := context.Background()
	service, _, gateway, _, plan := singleRemeshFixture(t)
	gateway.prepareError = overLimit
	if err := advanceApproved(ctx, service); err != nil {
		t.Fatal(err)
	}
	failed, _ := service.Get(ctx, "owner", plan.ID)
	if failed.State != Failed || failed.Failure != ReasonSourceOverLimit || failed.Steps[0].Retryable || len(gateway.commands) != 0 {
		t.Fatalf("plan = %+v, submitted %d", failed, len(gateway.commands))
	}
	if got := ClassifyStepFailure(ReasonSourceOverLimit, nil, nil); got != ClassifyStepFailure(ReasonSourceIncompatible, nil, nil) {
		t.Fatalf("class = %+v", got)
	}
}

func TestPlanCreationChecksTheFirstSource1495(t *testing.T) {
	for name, test := range map[string]struct {
		err     error
		refused bool
	}{
		"over the limit":      {overLimit, true},
		"fits":                {nil, false},
		"could not be judged": {&generation.Error{Code: generation.ErrUnavailable}, false},
		"another refusal":     {&generation.Error{Code: generation.ErrInvalidInput, UserFacing: true, Detail: "其他"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newChainFixture(t, textTo3DSource, "{}")
			f.service.gateway = limitGateway{f.gateway, test.err}
			_, err := f.create(t, "limit", [2]string{riggingOffering, `{}`})
			if !test.refused {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			refusal := generation.UserFacingError(err)
			if !errors.Is(err, ErrInvalid) || refusal == nil || refusal.Detail != overLimit.Detail || len(f.store.plans) != 0 {
				t.Fatalf("err = %v, plans = %d", err, len(f.store.plans))
			}
		})
	}
}
