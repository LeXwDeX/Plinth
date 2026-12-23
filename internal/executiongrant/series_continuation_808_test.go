package executiongrant

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
)

// seriesPolicy is the shipped #808 declaration: the auto and approve modes go
// on with every later view of a series, the strict mode after the person
// approved the group's first view.
func seriesPolicy() approvalpolicy.Policy {
	return approvalpolicy.New("auto", []string{"auto", "budget", "manual"},
		[]string{"text-to-3d", "image-to-3d"}, []string{"image-to-image", "text-to-image", "image-to-3d", "text-to-3d"}).
		WithCheckpoints(map[string]int{"auto": 100, "budget": 100}).
		WithSeriesContinuation(map[string]string{"auto": "every_view", "budget": "every_view", "manual": "after_first_approval"})
}

// #808: what the Schema declares for each mode decides whether a series of
// steps goes on by itself; a capability the mode asks a person for never does,
// and a Schema without the declaration continues nothing.
func TestContinuationFollowsTheDeclaredSeriesOfEachMode(t *testing.T) {
	for _, tc := range []struct {
		name       string
		mode       string
		capability string
		want       ContinuationBasis
	}{
		{"auto 2D", "auto", "image-to-image", ContinuationAuto},
		{"approve 2D needs no plan", "budget", "image-to-image", ContinuationBudget},
		{"strict 2D goes on after the first approval", "manual", "image-to-image", ContinuationConsent},
		{"approve 3D asks every step", "budget", "image-to-3d", ContinuationNone},
		{"strict 3D asks every step", "manual", "image-to-3d", ContinuationNone},
		{"approve unknown capability asks", "budget", "mystery", ContinuationNone},
		{"strict unknown capability asks", "manual", "mystery", ContinuationNone},
		{"an unknown mode is strict", "yolo", "image-to-image", ContinuationConsent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := Service{Policy: seriesPolicy(), Modes: &modeReader{mode: tc.mode}}
			got, err := service.Continuation(context.Background(), "owner-a", "session-a", tc.capability, "offering", 3)
			if err != nil || got != tc.want {
				t.Fatalf("Continuation = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	undeclared := Service{Policy: approvalpolicy.New("auto", []string{"auto", "budget", "manual"}, nil,
		[]string{"image-to-image"}), Modes: &modeReader{mode: "auto"}}
	if got, err := undeclared.Continuation(context.Background(), "owner-a", "session-a", "image-to-image", "offering", 3); err != nil || got != ContinuationNone {
		t.Fatalf("a Schema without the declaration continued: %q %v", got, err)
	}
	service := Service{Policy: seriesPolicy()}
	if got, err := service.Continuation(context.Background(), "owner-a", "session-a", "image-to-image", "offering", 3); err != nil || got != ContinuationNone {
		t.Fatalf("without a mode reader = %q %v", got, err)
	}
	service.Modes = &modeReader{mode: "auto"}
	if got, _ := service.Continuation(context.Background(), "owner-a", "session-a", "image-to-image", "offering", 0); got != ContinuationNone {
		t.Fatalf("an empty series continued: %q", got)
	}
}

// #808: in the strict mode only the marked later steps of a group a person
// approved are spared; every other Agent step and every 3D step still asks, and
// the recharge guard stays in front.
func TestStrictConsentSparesOnlyTheMarkedTwoDSeriesSteps(t *testing.T) {
	for _, tc := range []struct {
		name       string
		capability string
		marked     bool
		wantAsk    bool
	}{
		{"marked 2D step", "image-to-image", true, false},
		{"unmarked 2D step", "image-to-image", false, true},
		{"marked 3D step", "image-to-3d", true, true},
		{"marked unknown capability", "mystery", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := policyFixture(tc.capability)
			store.grant.Source, store.grant.TriggerTurnID, store.grant.BudgetEligible = AgentPending, "turn-a", true
			service := Service{Grants: store, Prepared: store, Policy: seriesPolicy()}
			ctx := context.Background()
			if tc.marked {
				ctx = ConsentedSeries(ctx)
			}
			got, err := service.ApproveByPolicy(ctx, "owner-a", "request-a", "manual")
			if tc.wantAsk {
				if !errors.Is(err, ErrHumanRequired) || store.grant.Status != Pending {
					t.Fatalf("approved without a person: %+v %v", got, err)
				}
				return
			}
			if err != nil || got.Status != Approved || got.DecidedBy != PolicyActorPrefix+"manual" {
				t.Fatalf("consented step = %+v %v", got, err)
			}
		})
	}
	// The recharge guard is the person's whatever the consent.
	store := policyFixture("image-to-image")
	store.grant.Source, store.grant.TriggerTurnID = AgentPending, "turn-a"
	service := Service{Grants: store, Prepared: store, Policy: seriesPolicy(),
		Recharge: func(context.Context, string, string, string, string) (string, error) { return "task-charged", nil }}
	if _, err := service.ApproveByPolicy(ConsentedSeries(context.Background()), "owner-a", "request-a", "manual"); !errors.Is(err, ErrHumanRequired) {
		t.Fatalf("a recharge was approved by consent: %v", err)
	}
	// A schema that declares no strict continuation spares nothing.
	store = policyFixture("image-to-image")
	store.grant.Source, store.grant.TriggerTurnID = AgentPending, "turn-a"
	plain := Service{Grants: store, Prepared: store, Policy: seriesPolicy().WithSeriesContinuation(nil)}
	if _, err := plain.ApproveByPolicy(ConsentedSeries(context.Background()), "owner-a", "request-a", "manual"); !errors.Is(err, ErrHumanRequired) {
		t.Fatalf("consent without a declaration approved: %v", err)
	}
}

// #808: a series step in the approve or auto mode is counted toward the window
// but never stopped by it; a first step that lands on the window point asks once.
func TestContinuingSeriesStepIsCountedButNotStoppedByTheWindow(t *testing.T) {
	for _, mode := range []string{"auto", "budget"} {
		approved := 100
		store := policyFixture("image-to-image")
		store.grant.Source, store.grant.TriggerTurnID = AgentPending, "turn-a"
		service := checkpointService(store, &approved)
		service.Policy = seriesPolicy()
		if _, err := service.ApproveByPolicy(context.Background(), "owner-a", "request-a", mode); !errors.Is(err, ErrHumanRequired) {
			t.Fatalf("%s: the first view at the window point did not ask: %v", mode, err)
		}
		got, err := service.ApproveByPolicy(ContinuingSeries(context.Background()), "owner-a", "request-a", mode)
		if err != nil || got.Status != Approved {
			t.Fatalf("%s: a later view at the window point = %+v %v", mode, got, err)
		}
	}
}
