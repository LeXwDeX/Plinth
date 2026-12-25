package processing

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// upgrade makes every input frozen so far one of an older Catalog.
func upgrade(gateway *gatewayFake) {
	gateway.stale = map[generation.PreparedInputID]bool{}
	for id := range gateway.prepared {
		gateway.stale[id] = true
	}
}

// frozenAt copies a plan, whose steps the memory store shares.
func frozenAt(plan Plan) Plan {
	plan.Steps = slices.Clone(plan.Steps)
	return plan
}

func setOffering(service *Service, change func(*generation.Offering)) {
	products := service.catalog.(memoryCatalog)
	offering := products["step"]
	change(&offering)
	products["step"] = offering
}

func resumeNow(t *testing.T, service *Service, plan Plan, grant string) (Plan, error) {
	t.Helper()
	return service.Resume(context.Background(), ResumeCommand{OwnerID: plan.OwnerID, PlanID: plan.ID, ExpectedPlanVersion: plan.Version,
		ExpectedOfferingRevision: string(service.catalog.(memoryCatalog)["step"].Revision), AuthorizationRef: grant})
}

// #1358: the kernel's refusal of an input frozen before the release is not an
// unknown submission. The step is frozen again under a new key, once.
func TestARefusedOldInputIsFrozenAgainUnderANewKey1358(t *testing.T) {
	service, gateway, grants, plan := policyPlanFixture(t, "remesh", "budget")
	gateway.submitError = errors.New("connection lost")
	before := frozenAt(advanced(t, service, plan.ID))
	if before.Failure != ReasonSubmitUnknown {
		t.Fatalf("fixture = %+v", before)
	}
	gateway.submitError = nil
	upgrade(gateway)
	resumed, err := resumeNow(t, service, before, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resumeNow(t, service, before, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("second click = %v", err)
	}
	if step := resumed.Steps[0]; step.PreparedInputID != "" || step.IdempotencyKey != "" || step.SubmissionUncertain || step.Retry != 1 {
		t.Fatalf("resumed = %+v", step)
	}
	after := advanced(t, service, plan.ID)
	if len(gateway.commands) != 1 || after.Steps[0].IdempotencyKey == before.Steps[0].IdempotencyKey || after.Steps[0].TaskID == "" {
		t.Fatalf("plan = %+v, commands = %+v", after, gateway.commands)
	}
	if old := grants.grants[before.Steps[0].AuthorizationRef]; old.Status != executiongrant.Denied {
		t.Fatalf("the old approval still stands: %+v", old)
	}
}

// Approved, then the release came before the submission.
func TestAnApprovedOldInputIsFrozenAgainByTheWorker1358(t *testing.T) {
	service, gateway, _, plan := policyPlanFixture(t, "remesh", "budget")
	gateway.submitError = &generation.Error{Code: generation.ErrConflict, Cause: generation.ErrNotSubmitted}
	refused := advanced(t, service, plan.ID)
	// The input is not stale: another check of the kernel refused it. The person
	// continues, and it is prepared from today's facts.
	if refused.State != Paused || refused.Failure != ReasonPrepareUnavailable || refused.Steps[0].PreparedInputID != "" || refused.Steps[0].SubmissionUncertain {
		t.Fatalf("refused = %+v", refused)
	}
	gateway.submitError = nil
	if _, err := resumeNow(t, service, refused, ""); err != nil {
		t.Fatal(err)
	}
	if got := advanced(t, service, plan.ID); len(gateway.commands) != 1 || got.Steps[0].TaskID == "" {
		t.Fatalf("plan = %+v", got)
	}
}

// A new price is shown before anything is paid at it.
func TestARefusedOldInputWithANewPriceAsksOnce1358(t *testing.T) {
	service, gateway, _, plan := policyPlanFixture(t, "remesh", "budget")
	gateway.submitError = errors.New("connection lost")
	before := frozenAt(advanced(t, service, plan.ID))
	gateway.submitError = nil
	upgrade(gateway)
	setOffering(service, func(o *generation.Offering) { o.EstimatedCredits = 9 })
	asked, err := resumeNow(t, service, before, "")
	if err != nil || asked.State != Paused || asked.Failure != ReasonOfferingChanged || !asked.Steps[0].Resumable || asked.Steps[0].SubmissionUncertain {
		t.Fatalf("asked = %+v, %v", asked, err)
	}
	if advanced(t, service, plan.ID); len(gateway.commands) != 0 {
		t.Fatal("paid the new price without an answer")
	}
	confirmed, err := resumeNow(t, service, asked, "")
	if err != nil || confirmed.Steps[0].EstimatedCredits != 9 {
		t.Fatalf("confirmed = %+v, %v", confirmed, err)
	}
	if advanced(t, service, plan.ID); len(gateway.commands) != 1 {
		t.Fatalf("commands = %+v", gateway.commands)
	}
}

// priceShown is what the panel sends back with a continue.
func priceShown(plan Plan) *Price {
	for _, step := range plan.Steps {
		if step.State == Paused {
			price := stepPrice(step)
			return &price
		}
	}
	return nil
}

// pricedFixture is a policy fixture natively priced at 5.
func pricedFixture(t *testing.T, capability, mode string) (*Service, *gatewayFake, *memoryGrants, Plan) {
	t.Helper()
	service, gateway, grants, plan := policyPlanFixture(t, capability, mode)
	setOffering(service, nativePrice("5"))
	gateway.quote = func(command generation.PrepareInputCommand) *generation.NativeQuote {
		quote, err := service.catalog.(memoryCatalog)[command.OfferingID].DefaultNativeQuote(command.Input)
		if err != nil {
			t.Error(err)
		}
		return quote
	}
	repriced(service, plan.ID)
	return service, gateway, grants, plan
}

func nativePrice(amount string) func(*generation.Offering) {
	return func(o *generation.Offering) {
		o.NativePricing = &schema.NativePricing{Version: 1, Unit: "credit", UnitLabel: "credits", BaseAmount: amount}
	}
}

// pricePauses are the pauses a step can be in when its price changes. Each
// leaves an auto-mode plan natively priced at 5, with nothing submitted.
var pricePauses = map[string]func(*testing.T) (*Service, *gatewayFake, Plan){
	"approved, the submission's outcome is unknown": func(t *testing.T) (*Service, *gatewayFake, Plan) { return approvedPause(t, ReasonSubmitUnknown) },
	"approved, the service is unavailable":          func(t *testing.T) (*Service, *gatewayFake, Plan) { return approvedPause(t, ReasonOfferingUnavailable) },
	"approved, a check found no task":               func(t *testing.T) (*Service, *gatewayFake, Plan) { return approvedPause(t, ReasonReconciledAbsent) },
	"approved, then the worker found the change":    func(t *testing.T) (*Service, *gatewayFake, Plan) { return approvedPause(t, ReasonOfferingChanged) },
	"not approved, the service is unavailable": func(t *testing.T) (*Service, *gatewayFake, Plan) {
		service, gateway, _, plan := pricedFixture(t, "remesh", "auto")
		return service, gateway, stopped(service, plan.ID, ReasonOfferingUnavailable)
	},
	"not approved, preparing it failed": func(t *testing.T) (*Service, *gatewayFake, Plan) {
		service, gateway, _, plan := pricedFixture(t, "remesh", "auto")
		return service, gateway, stopped(service, plan.ID, ReasonPrepareUnavailable)
	},
	"waiting for the person": func(t *testing.T) (*Service, *gatewayFake, Plan) {
		service, gateway, grants, plan := pricedFixture(t, "retexture", "manual")
		advanced(t, service, plan.ID)
		// From here on the session approves by itself.
		service.WithGrants(&executiongrant.Service{Grants: grants, Prepared: grants, Policy: autoPolicy, Modes: fixedMode("auto")})
		waiting := frozenAt(service.store.(*memoryStore).plans[plan.ID])
		if waiting.Failure != ReasonConsentRequired {
			t.Fatalf("fixture = %+v", waiting)
		}
		return service, gateway, waiting
	},
}

var autoPolicy = approvalpolicy.New("auto", []string{"auto"}, nil, []string{"retexture", "remesh"})

func approvedPause(t *testing.T, reason string) (*Service, *gatewayFake, Plan) {
	t.Helper()
	service, gateway, _, plan := pricedFixture(t, "remesh", "auto")
	gateway.submitError = errors.New("connection lost")
	advanced(t, service, plan.ID)
	gateway.submitError = nil
	paused := stopped(service, plan.ID, reason)
	if paused.Steps[0].AuthorizationRef == "" {
		t.Fatalf("fixture = %+v", paused)
	}
	return service, gateway, paused
}

// repriced makes the fixture's step one that was planned at the current price.
func repriced(service *Service, id string) {
	store := service.store.(*memoryStore)
	plan := frozenAt(store.plans[id])
	price, _ := service.todaysPrice(plan.Steps[0])
	plan.Steps[0].EstimatedCredits, plan.Steps[0].NativeQuote = price.EstimatedCredits, price.NativeQuote
	store.plans[id] = plan
}

func stopped(service *Service, id, reason string) Plan {
	store := service.store.(*memoryStore)
	plan := frozenAt(store.plans[id])
	step := &plan.Steps[0]
	plan.State, plan.Failure, step.State, step.Failure, step.Resumable = Paused, reason, Paused, reason, true
	step.SubmissionUncertain = reason == ReasonSubmitUnknown
	store.plans[id] = plan
	return frozenAt(plan)
}

// Whatever pause a step is in and even in auto mode, a new price is shown before
// it is paid: the continue made at the old price only takes the new one, and the
// one made at the new price starts exactly one Task.
func TestANewPriceIsShownBeforeItIsPaidFromEveryPause1358(t *testing.T) {
	ctx := context.Background()
	for name, pause := range pricePauses {
		t.Run(name, func(t *testing.T) {
			service, gateway, paused := pause(t)
			upgrade(gateway)
			setOffering(service, nativePrice("9"))
			asked, err := resumeNow(t, service, paused, "test-human-approved")
			if err != nil || asked.State != Paused || asked.Failure != ReasonOfferingChanged {
				t.Fatalf("asked = %+v, %v", asked, err)
			}
			if advanced(t, service, paused.ID); len(gateway.commands) != 0 {
				t.Fatal("paid the new price without an answer")
			}
			shown, err := service.Get(ctx, "owner", paused.ID)
			if err != nil || shown.Failure != ReasonOfferingChanged || !shown.Steps[0].Resumable || shown.Steps[0].NativeQuote.TotalAmount != "9" {
				t.Fatalf("shown = %+v, %v", shown, err)
			}
			// The price moves again, the Offering's revision does not.
			setOffering(service, nativePrice("12"))
			again, err := resumeSeeing(service, shown)
			if err != nil || again.Failure != ReasonOfferingChanged || again.Steps[0].NativeQuote.TotalAmount != "12" {
				t.Fatalf("again = %+v, %v", again, err)
			}
			if advanced(t, service, paused.ID); len(gateway.commands) != 0 {
				t.Fatal("paid the second new price without an answer")
			}
			if _, err := resumeSeeing(service, again); err != nil {
				t.Fatal(err)
			}
			if _, err := resumeSeeing(service, again); !errors.Is(err, ErrConflict) {
				t.Fatalf("second click = %v", err)
			}
			advanced(t, service, paused.ID)
			if got := advanced(t, service, paused.ID); len(gateway.commands) != 1 || got.Steps[0].TaskID == "" || got.Steps[0].NativeQuote.TotalAmount != "12" {
				t.Fatalf("plan = %+v, commands = %+v", got, gateway.commands)
			}
		})
	}
}

// A price the read already shows is confirmed by one continue that names it.
func TestTheShownPriceIsConfirmedByOneContinue1358(t *testing.T) {
	service, gateway, paused := pricePauses["waiting for the person"](t)
	upgrade(gateway)
	setOffering(service, nativePrice("9"))
	shown, err := service.Get(context.Background(), "owner", paused.ID)
	if err != nil || shown.Failure != ReasonOfferingChanged || shown.Steps[0].NativeQuote.TotalAmount != "9" {
		t.Fatalf("shown = %+v, %v", shown, err)
	}
	if service.store.(*memoryStore).plans[paused.ID].Steps[0].NativeQuote.TotalAmount != "5" {
		t.Fatal("reading the plan changed the stored one")
	}
	if got, err := resumeSeeing(service, shown); err != nil || got.State != Pending {
		t.Fatalf("continued = %+v, %v", got, err)
	}
	if advanced(t, service, paused.ID); len(gateway.commands) != 1 {
		t.Fatalf("commands = %+v", gateway.commands)
	}
}

// An approved input whose old price is back is not paid by a continue that names
// another price; the next one, at that price, runs the very same input.
func TestAContinueAtAnotherPriceDoesNotRunTheApprovedInput1358(t *testing.T) {
	service, gateway, paused := approvedPause(t, ReasonOfferingChanged)
	setOffering(service, nativePrice("3"))
	shown, err := service.Get(context.Background(), "owner", paused.ID)
	if err != nil || shown.Steps[0].NativeQuote.TotalAmount != "3" {
		t.Fatalf("shown = %+v, %v", shown, err)
	}
	setOffering(service, nativePrice("5"))
	asked, err := resumeSeeing(service, shown)
	if err != nil || asked.Failure != ReasonOfferingChanged || asked.Steps[0].NativeQuote.TotalAmount != "5" {
		t.Fatalf("asked = %+v, %v", asked, err)
	}
	if advanced(t, service, paused.ID); len(gateway.commands) != 0 {
		t.Fatal("paid a price the person did not see")
	}
	if _, err := resumeSeeing(service, asked); err != nil {
		t.Fatal(err)
	}
	if got := advanced(t, service, paused.ID); len(gateway.commands) != 1 || got.Steps[0].PreparedInputID != paused.Steps[0].PreparedInputID {
		t.Fatalf("plan = %+v, commands = %+v", got, gateway.commands)
	}
}

// A release that only words the unit differently has not changed the price.
func TestARenamedUnitIsNotANewPrice1358(t *testing.T) {
	for name, pause := range pricePauses {
		t.Run(name, func(t *testing.T) {
			service, gateway, paused := pause(t)
			upgrade(gateway)
			setOffering(service, func(o *generation.Offering) {
				nativePrice("5")(o)
				o.NativePricing.UnitLabel = "renamed credits"
			})
			if got, err := resumeNow(t, service, paused, ""); err != nil || got.State != Pending {
				t.Fatalf("continued = %+v, %v", got, err)
			}
			if advanced(t, service, paused.ID); len(gateway.commands) != 1 {
				t.Fatalf("commands = %+v", gateway.commands)
			}
		})
	}
}

// An unchanged price needs no second click, whatever the pause.
func TestAnUnchangedPriceContinuesAtOnce1358(t *testing.T) {
	for name, pause := range pricePauses {
		t.Run(name, func(t *testing.T) {
			service, gateway, paused := pause(t)
			upgrade(gateway)
			if got, err := resumeNow(t, service, paused, ""); err != nil || got.State != Pending {
				t.Fatalf("continued = %+v, %v", got, err)
			}
			if advanced(t, service, paused.ID); len(gateway.commands) != 1 {
				t.Fatalf("commands = %+v", gateway.commands)
			}
		})
	}
}

// The retry of a failed step is paid at the price it failed at, or shown first.
func TestARetryAtANewPriceAsksFirst1358(t *testing.T) {
	for _, amount := range []string{"5", "9"} {
		t.Run(amount, func(t *testing.T) {
			service, gateway, _, plan := pricedFixture(t, "remesh", "auto")
			ran := advanced(t, service, plan.ID)
			task := gateway.tasks[ran.Steps[0].TaskID]
			task.State, task.Failure = generation.TaskFailed, &generation.Failure{Class: generation.FailureInternal, Retryable: true}
			gateway.tasks[task.ID] = task
			failed := advanced(t, service, plan.ID)
			setOffering(service, nativePrice(amount))
			got, err := service.Retry(context.Background(), RetryCommand{OwnerID: "owner", PlanID: plan.ID, ExpectedPlanVersion: failed.Version, ExpectedOfferingRevision: "v1"})
			if err != nil {
				t.Fatal(err)
			}
			advanced(t, service, plan.ID)
			if amount == "9" {
				if got.State != Paused || got.Failure != ReasonOfferingChanged || got.Steps[0].NativeQuote.TotalAmount != "9" || len(gateway.commands) != 1 {
					t.Fatalf("retry = %+v, commands = %d", got, len(gateway.commands))
				}
				if _, err := resumeSeeing(service, got); err != nil {
					t.Fatal(err)
				}
				advanced(t, service, plan.ID)
			}
			if len(gateway.commands) != 2 {
				t.Fatalf("commands = %d", len(gateway.commands))
			}
		})
	}
}

func resumeSeeing(service *Service, plan Plan) (Plan, error) {
	return service.Resume(context.Background(), ResumeCommand{OwnerID: plan.OwnerID, PlanID: plan.ID, ExpectedPlanVersion: plan.Version,
		ExpectedOfferingRevision: service.catalog.(memoryCatalog)["step"].Revision, ExpectedPrice: priceShown(plan)})
}

// A step that waited for the person when the release came.
func TestAWaitingOldInputShowsTheChangeAndIsFrozenAgain1358(t *testing.T) {
	service, gateway, _, plan := policyPlanFixture(t, "retexture", "manual")
	waiting := frozenAt(advanced(t, service, plan.ID))
	if waiting.Failure != ReasonConsentRequired {
		t.Fatalf("fixture = %+v", waiting)
	}
	upgrade(gateway)
	shown, err := service.Get(context.Background(), "owner", plan.ID)
	if err != nil || shown.State != Paused || shown.Failure != ReasonOfferingChanged || !shown.Steps[0].Resumable {
		t.Fatalf("shown = %+v, %v", shown, err)
	}
	// An approval of the old input that a stale page still sends cannot run it.
	resumed, err := resumeNow(t, service, waiting, "test-human-approved")
	if err != nil || resumed.Steps[0].AuthorizationRef != "" || resumed.Steps[0].Retry != 1 {
		t.Fatalf("resumed = %+v, %v", resumed, err)
	}
	if again := advanced(t, service, plan.ID); again.Failure != ReasonConsentRequired || again.Steps[0].IdempotencyKey == waiting.Steps[0].IdempotencyKey ||
		len(gateway.commands) != 0 {
		t.Fatalf("again = %+v", again)
	}
}

// Nothing is submitted again unless the old key can never run any more.
func TestAnOldInputThatMayHaveRunIsNotSubmittedAgain1358(t *testing.T) {
	for name, block := range map[string]func(*Service, *gatewayFake, *memoryGrants, string){
		"the approval was used": func(_ *Service, _ *gatewayFake, grants *memoryGrants, id string) {
			grant := grants.grants[id]
			grant.Status = executiongrant.Claimed
			grants.grants[id] = grant
		},
		"the approval is unknown": func(_ *Service, _ *gatewayFake, grants *memoryGrants, id string) { delete(grants.grants, id) },
		"approvals cannot be read": func(service *Service, _ *gatewayFake, _ *memoryGrants, _ string) {
			service.WithGrants(nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			service, gateway, grants, plan := policyPlanFixture(t, "remesh", "budget")
			gateway.submitError = errors.New("connection lost")
			before := frozenAt(advanced(t, service, plan.ID))
			gateway.submitError = nil
			upgrade(gateway)
			block(service, gateway, grants, before.Steps[0].AuthorizationRef)
			if _, err := resumeNow(t, service, before, ""); err != nil && !errors.Is(err, ErrReconcileFrozenChanged) {
				t.Fatal(err)
			}
			for range 3 {
				got := advanced(t, service, plan.ID)
				if len(gateway.commands) != 0 || got.Steps[0].IdempotencyKey != before.Steps[0].IdempotencyKey || got.Steps[0].Retry != 0 {
					t.Fatalf("plan = %+v, commands = %+v", got, gateway.commands)
				}
			}
		})
	}
}

// The platform's own plan ends and gives the format back, whichever pause it
// reached before the change; one that may have been submitted does not.
func TestContinuingAnOutdatedDeliveryPlanEndsIt1358(t *testing.T) {
	revision := func(o *generation.Offering) { o.Revision = "v2" }
	for name, tc := range map[string]struct {
		pause string
		used  bool
		ended bool
	}{
		"stopped at the change before #1398":        {ReasonOfferingChanged, false, true},
		"the service was unavailable, then changed": {ReasonOfferingUnavailable, false, true},
		"the submission was unknown, then changed":  {ReasonSubmitUnknown, false, true},
		"its approval was used":                     {ReasonOfferingChanged, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			service, gateway, grants, plan := deliveryFixture(t)
			service.WithDeliveryCheck((&deliveryJudge{verdict: DeliveryWait}).check)
			advanced(t, service, plan.ID)
			store := service.store.(*memoryStore)
			paused := store.plans[plan.ID]
			step := &paused.Steps[0]
			paused.State, paused.Failure, step.State, step.Failure, step.Resumable = Paused, tc.pause, Paused, tc.pause, true
			step.SubmissionUncertain = tc.pause == ReasonSubmitUnknown
			store.plans[plan.ID] = paused
			if tc.used {
				grant := grants.grants[step.AuthorizationRef]
				grant.Status = executiongrant.Claimed
				grants.grants[step.AuthorizationRef] = grant
			}
			setOffering(service, revision)
			got, err := resumeNow(t, service, paused, "")
			if tc.ended {
				if err != nil || got.State != Failed || got.Failure != ReasonDeliverySkipped || got.Steps[0].Resumable || got.Steps[0].Retryable {
					t.Fatalf("plan = %+v, %v", got, err)
				}
			} else if !errors.Is(err, ErrReconcileFrozenChanged) {
				t.Fatalf("plan = %+v, %v", got, err)
			}
			if len(gateway.commands) != 0 {
				t.Fatal("submitted")
			}
		})
	}
}

// The platform's queued step whose input the release outdated, at one price.
func TestAnOutdatedQueuedDeliveryStepEnds1358(t *testing.T) {
	service, gateway, _, plan := deliveryFixture(t)
	judge := &deliveryJudge{verdict: DeliveryWait}
	service.WithDeliveryCheck(judge.check)
	advanced(t, service, plan.ID)
	upgrade(gateway)
	judge.verdict = DeliverySubmit
	dueAgain(t, service, plan.ID)
	if got := advanced(t, service, plan.ID); got.State != Failed || got.Failure != ReasonDeliverySkipped || len(gateway.commands) != 0 {
		t.Fatalf("plan = %+v", got)
	}
}
