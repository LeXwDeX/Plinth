package chat_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #380 step 1: chat.ResolveModel is the one rule the generation tools and the
// production plan share. The layers, highest first: the person's lock (or this
// turn's structured request), the Agent's model argument, the plan's pin, the
// purpose recommendation and the Offering default. The workspace picker's
// value is no layer (#810).
//
// The tests below fix each layer, the conflicts, and the one substitution the
// rule allows: the same model in another step shape, as the Catalog declares a
// model family (#417).

const (
	resolveSingleID    = "meshy/meshy-7.1/image-to-3d"
	resolveMultiviewID = "meshy/meshy-7.1-multiview/image-to-3d"
	resolveTripoID     = "tripo/tripo-v3.1-full/image-to-3d"
	resolveTripoMulti  = "tripo/tripo-v3.1-multiview/image-to-3d"
	resolveDefaultID   = "hyper3d/rodin-gen-2.5/image-to-3d"
)

func resolveOffering(id, modelID, providerID, family string, defaultFlag bool) generation.Offering {
	return generation.Offering{
		ID: generation.OfferingID(id), ModelID: modelID, ProviderID: providerID,
		ModelFamily: family, Capability: generation.ImageTo3D, Domain: generation.DomainModel3D,
		Enabled: true, Default: defaultFlag,
	}
}

func resolveCandidates() []generation.Offering {
	return []generation.Offering{
		resolveOffering(resolveSingleID, "meshy-7.1", "meshy", "meshy-7.1", false),
		resolveOffering(resolveMultiviewID, "meshy-7.1-multiview", "meshy", "meshy-7.1", false),
		resolveOffering(resolveTripoID, "tripo-v3.1-full", "tripo", "tripo-v3.1", false),
		resolveOffering(resolveTripoMulti, "tripo-v3.1-multiview", "tripo", "tripo-v3.1", false),
		resolveOffering(resolveDefaultID, "rodin-gen-2.5", "hyper3d", "", true),
	}
}

// resolveViewsOnly is the view test of a multiview step: the Offering must
// declare the views, and the single-picture shapes do not.
func resolveViewsOnly(offering generation.Offering) bool {
	return offering.ModelID == "meshy-7.1-multiview" || offering.ModelID == "tripo-v3.1-multiview"
}

func TestResolveModelFollowsTheLayers(t *testing.T) {
	tests := []struct {
		name      string
		request   chat.ModelRequest
		wantID    generation.OfferingID
		source    chat.ModelSource
		family    bool
		conflict  chat.ModelConflictKind
		conflictN string // the conflict's Named
		// locked is the Offering a ModelConflictLocked resolved the person's pick to.
	}{
		{
			name:    "the default when nothing chose",
			request: chat.ModelRequest{},
			wantID:  resolveDefaultID, source: chat.ModelSourceDefault,
		},
		{
			// Everything above the lock's own shape loses to it; a name of the
			// same family is the step's shape of the person's model (#417).
			name:    "the person's lock outranks everything",
			request: chat.ModelRequest{Lock: resolveSingleID, Named: "meshy-7.1-multiview", Recommended: []string{resolveTripoID}, PlanPinned: resolveTripoID},
			wantID:  resolveMultiviewID,
			source:  chat.ModelSourceLock, family: true,
		},
		{
			name:    "the lock alone",
			request: chat.ModelRequest{Lock: "meshy-7.1"},
			wantID:  resolveSingleID, source: chat.ModelSourceLock,
		},
		{
			name:    "this turn's structured request is the person's pick",
			request: chat.ModelRequest{Lock: resolveMultiviewID, LockSource: chat.ModelSourceTurn},
			wantID:  resolveMultiviewID, source: chat.ModelSourceTurn,
		},
		{
			name:     "a lock the Catalog no longer serves is refused",
			request:  chat.ModelRequest{Lock: "meshy-7", Recommended: []string{resolveTripoID}},
			conflict: chat.ModelConflictUnavailable, conflictN: "meshy-7",
		},
		{
			name:     "a lock of another provider is refused, not replaced",
			request:  chat.ModelRequest{Lock: "openai/gpt-image-2.6-sunburst"},
			conflict: chat.ModelConflictUnavailable, conflictN: "openai/gpt-image-2.6-sunburst",
		},
		{
			name:     "another family named by the call conflicts with the lock",
			request:  chat.ModelRequest{Lock: "meshy-7.1", Named: resolveTripoID},
			conflict: chat.ModelConflictLocked, conflictN: resolveTripoID,
		},
		{
			name:    "the same family in another shape is the person's model",
			request: chat.ModelRequest{Lock: "meshy-7.1", Named: "meshy-7.1-multiview"},
			wantID:  resolveMultiviewID, source: chat.ModelSourceLock, family: true,
		},
		{
			name:    "the Agent's argument outranks the plan and the purpose",
			request: chat.ModelRequest{Named: resolveTripoMulti, PlanPinned: resolveMultiviewID, Recommended: []string{resolveSingleID}},
			wantID:  resolveTripoMulti, source: chat.ModelSourceAgent,
		},
		{
			name:     "an Agent model no Offering carries is refused",
			request:  chat.ModelRequest{Named: "missing-model"},
			conflict: chat.ModelConflictUnavailable, conflictN: "missing-model",
		},
		{
			name:    "the plan's pin outranks the purpose",
			request: chat.ModelRequest{PlanPinned: resolveMultiviewID, Recommended: []string{resolveTripoID}},
			wantID:  resolveMultiviewID, source: chat.ModelSourcePlan,
		},
		{
			name:     "a plan pin the Catalog no longer serves is refused",
			request:  chat.ModelRequest{PlanPinned: "removed/offering"},
			conflict: chat.ModelConflictUnavailable, conflictN: "removed/offering",
		},
		{
			// #810: the person's lock is the only thing that outranks the
			// recommendation here; nothing else the picker might show takes part.
			name:    "the purpose recommendation runs when nothing above it chose",
			request: chat.ModelRequest{Recommended: []string{resolveTripoID}, Profile: "render"},
			wantID:  resolveTripoID, source: chat.ModelSourcePurpose,
		},
		{
			name:    "the first recommendation that can run wins",
			request: chat.ModelRequest{Recommended: []string{"removed/offering", resolveTripoMulti, resolveTripoID}, Profile: "render"},
			wantID:  resolveTripoMulti, source: chat.ModelSourcePurpose,
		},
		{
			name:    "the lock outranks the purpose recommendation",
			request: chat.ModelRequest{Lock: resolveSingleID, Recommended: []string{resolveTripoID}, Profile: "render"},
			wantID:  resolveSingleID, source: chat.ModelSourceLock,
		},
		{
			name:    "this turn's request outranks the purpose recommendation",
			request: chat.ModelRequest{Lock: resolveTripoMulti, LockSource: chat.ModelSourceTurn, Recommended: []string{resolveTripoID}},
			wantID:  resolveTripoMulti, source: chat.ModelSourceTurn,
		},
		{
			name:    "no recommendation fits: the default runs",
			request: chat.ModelRequest{Recommended: []string{resolveSingleID}, Fits: func(generation.Offering) bool { return false }},
			wantID:  resolveDefaultID, source: chat.ModelSourceDefault,
		},
		{
			name: "a recommendation the request does not fit is skipped",
			request: chat.ModelRequest{
				Recommended: []string{resolveSingleID, resolveMultiviewID},
				Fits:        func(offering generation.Offering) bool { return offering.ModelID != "meshy-7.1" },
			},
			wantID: resolveMultiviewID, source: chat.ModelSourcePurpose,
		},
		{
			name:    "the recommended flag decides when no Offering is the default",
			request: chat.ModelRequest{},
			wantID:  resolveDefaultID, source: chat.ModelSourceDefault,
		},
	}
	candidates := resolveCandidates()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := test.request
			request.Candidates = candidates
			resolution := chat.ResolveModel(request)
			if test.conflict != "" {
				if resolution.Conflict == nil || resolution.Conflict.Kind != test.conflict ||
					resolution.Conflict.Named != test.conflictN || resolution.Offering.ID != "" {
					t.Fatalf("resolution = %+v, want a %s conflict naming %q", resolution, test.conflict, test.conflictN)
				}
				if len(resolution.Conflict.Candidates) != len(candidates) {
					t.Fatalf("conflict candidates = %d", len(resolution.Conflict.Candidates))
				}
				return
			}
			if resolution.Conflict != nil {
				t.Fatalf("resolution refused: %+v", resolution.Conflict)
			}
			if resolution.Offering.ID != test.wantID || resolution.Source != test.source || resolution.Family != test.family {
				t.Fatalf("resolution = %s from %s (family %v), want %s from %s (family %v)",
					resolution.Offering.ID, resolution.Source, resolution.Family, test.wantID, test.source, test.family)
			}
		})
	}
}

// #417: the session's lock is Meshy 7.1 and the step is a multiview step. The
// person's model is the family; the shape that takes the views is the multiview
// one, and nothing falls to another vendor's model.
func TestResolveModelRunsTheLockFamilysShapeForAMultiviewStep(t *testing.T) {
	resolution := chat.ResolveModel(chat.ModelRequest{
		Candidates: resolveCandidates(),
		Lock:       "meshy-7.1",
		Views:      resolveViewsOnly,
	})
	if resolution.Conflict != nil || resolution.Offering.ID != resolveMultiviewID ||
		resolution.Source != chat.ModelSourceLock || !resolution.Family {
		t.Fatalf("multiview resolution = %+v", resolution)
	}

	// The plan quoted the multiview Offering, so the budget covers exactly the
	// Offering the step now runs: the same function resolves both.
	planned := chat.ResolveModel(chat.ModelRequest{
		Candidates: resolveCandidates(),
		Lock:       "meshy-7.1",
		Named:      "meshy-7.1-multiview",
	})
	if planned.Conflict != nil || planned.Offering.ID != resolution.Offering.ID {
		t.Fatalf("plan resolution = %+v, execution = %+v", planned, resolution)
	}
}

// A model family of one provider: a lock never runs another vendor's model, and
// a shape without a family sibling keeps the person's Offering (the step's own
// view check then words the refusal, as it always has).
func TestResolveModelDoesNotLeaveTheLockFamily(t *testing.T) {
	noSiblings := []generation.Offering{
		resolveOffering("hyper3d/rodin-gen-2.5/image-to-3d", "rodin-gen-2.5", "hyper3d", "", true),
		resolveOffering(resolveTripoMulti, "tripo-v3.1-multiview", "tripo", "tripo-v3.1", false),
	}
	resolution := chat.ResolveModel(chat.ModelRequest{
		Candidates: noSiblings,
		Lock:       "rodin-gen-2.5",
		Views:      resolveViewsOnly,
	})
	if resolution.Conflict != nil || resolution.Offering.ID != "hyper3d/rodin-gen-2.5/image-to-3d" || resolution.Family {
		t.Fatalf("resolution = %+v, want the person's Offering", resolution)
	}
}

// A frozen selection mask is all-or-nothing (#244): a lock or an argument that
// cannot bind it is refused rather than run without it. A plan's pin is not
// refused (#810): it was quoted before the mask existed, so the step goes on to
// the layers below (TestResolveModelSkipsAPlanPinThatCannotTakeTheInput).
func TestResolveModelRefusesAModelThatCannotBindTheMask(t *testing.T) {
	withMask := func(offering generation.Offering) bool {
		return offering.ProviderID == "tripo"
	}
	for _, test := range []struct {
		name    string
		request chat.ModelRequest
		layer   chat.ModelSource
	}{
		{name: "the lock", request: chat.ModelRequest{Lock: "meshy-7.1"}, layer: chat.ModelSourceLock},
		{name: "the Agent", request: chat.ModelRequest{Named: "meshy-7.1"}, layer: chat.ModelSourceAgent},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := test.request
			request.Candidates = resolveCandidates()
			request.SupportsMask = withMask
			resolution := chat.ResolveModel(request)
			if resolution.Conflict == nil || resolution.Conflict.Kind != chat.ModelConflictInput ||
				resolution.Conflict.Layer != test.layer || resolution.Conflict.Offering.ID != resolveSingleID {
				t.Fatalf("resolution = %+v, want an input conflict at %s", resolution, test.layer)
			}
		})
	}
	// The purpose recommendation only advises: a mask-less recommendation is
	// skipped for one that binds the mask.
	resolution := chat.ResolveModel(chat.ModelRequest{
		Candidates:   resolveCandidates(),
		Recommended:  []string{resolveSingleID, resolveTripoID},
		SupportsMask: withMask,
	})
	if resolution.Conflict != nil || resolution.Offering.ID != resolveTripoID || resolution.Source != chat.ModelSourcePurpose {
		t.Fatalf("mask recommendation = %+v", resolution)
	}
}

func TestResolveModelChoiceSourceNamesThePublicLayer(t *testing.T) {
	tests := map[chat.ModelSource]string{
		chat.ModelSourceLock:    "user",
		chat.ModelSourceTurn:    "user",
		chat.ModelSourcePlan:    "user",
		chat.ModelSourceAgent:   "agent",
		chat.ModelSourcePurpose: "profile",
		chat.ModelSourceDefault: "default",
	}
	for source, want := range tests {
		if got := (chat.ModelResolution{Source: source}).ChoiceSource(); got != want {
			t.Fatalf("source %q maps to %q, want %q", source, got, want)
		}
	}
}

// #810: a plan pins a step to the Offering it quoted, but the quote was made
// before the step's mask or reference pictures were known. A pin that cannot
// take the input is skipped, not refused: the purpose recommendation (filtered
// by the same input test) or the default decides, and the source names that
// layer. A pin that fits stays.
func TestResolveModelSkipsAPlanPinThatCannotTakeTheInput(t *testing.T) {
	withMask := func(offering generation.Offering) bool { return offering.ProviderID == "tripo" }
	t.Run("a mask the pin cannot bind falls to the default that can", func(t *testing.T) {
		resolution := chat.ResolveModel(chat.ModelRequest{
			Candidates: resolveCandidates(), PlanPinned: resolveSingleID, SupportsMask: withMask,
		})
		if resolution.Conflict != nil || resolution.Offering.ID != resolveTripoID || resolution.Source != chat.ModelSourceDefault {
			t.Fatalf("resolution = %+v, want the default that binds the mask", resolution)
		}
	})
	t.Run("a recommendation that fits decides, and the source says purpose", func(t *testing.T) {
		resolution := chat.ResolveModel(chat.ModelRequest{
			Candidates: resolveCandidates(), PlanPinned: resolveSingleID, SupportsMask: withMask,
			Recommended: []string{resolveSingleID, resolveTripoID}, Profile: "concept_art", Reason: "概念设计",
		})
		if resolution.Conflict != nil || resolution.Offering.ID != resolveTripoID ||
			resolution.Source != chat.ModelSourcePurpose || resolution.Profile != "concept_art" {
			t.Fatalf("resolution = %+v", resolution)
		}
	})
	t.Run("reference pictures the pin cannot take are skipped the same way", func(t *testing.T) {
		fits := func(offering generation.Offering) bool { return offering.ID == resolveTripoID }
		resolution := chat.ResolveModel(chat.ModelRequest{
			Candidates: resolveCandidates(), PlanPinned: resolveSingleID, Fits: fits,
			Recommended: []string{resolveTripoID},
		})
		if resolution.Conflict != nil || resolution.Offering.ID != resolveTripoID || resolution.Source != chat.ModelSourcePurpose {
			t.Fatalf("resolution = %+v", resolution)
		}
	})
	t.Run("with no recommendation, the default is picked by the same input test", func(t *testing.T) {
		fits := func(offering generation.Offering) bool { return offering.ID == resolveTripoID }
		resolution := chat.ResolveModel(chat.ModelRequest{
			Candidates: resolveCandidates(), PlanPinned: resolveSingleID, Fits: fits,
		})
		if resolution.Conflict != nil || resolution.Offering.ID != resolveTripoID || resolution.Source != chat.ModelSourceDefault {
			t.Fatalf("resolution = %+v, want the default that takes the reference pictures", resolution)
		}
	})
	t.Run("reference pictures no Offering takes are refused in the pin's name", func(t *testing.T) {
		resolution := chat.ResolveModel(chat.ModelRequest{
			Candidates: resolveCandidates(), PlanPinned: resolveSingleID,
			Fits: func(generation.Offering) bool { return false },
		})
		conflict := resolution.Conflict
		if conflict == nil || conflict.Kind != chat.ModelConflictInput || conflict.Layer != chat.ModelSourcePlan ||
			conflict.Offering.ID != resolveSingleID {
			t.Fatalf("resolution = %+v, want an input refusal naming the pin", resolution)
		}
	})
	t.Run("a pin that takes the input stays pinned", func(t *testing.T) {
		resolution := chat.ResolveModel(chat.ModelRequest{
			Candidates: resolveCandidates(), PlanPinned: resolveTripoID, SupportsMask: withMask,
			Recommended: []string{resolveSingleID},
		})
		if resolution.Conflict != nil || resolution.Offering.ID != resolveTripoID || resolution.Source != chat.ModelSourcePlan {
			t.Fatalf("resolution = %+v, want the plan's pin", resolution)
		}
	})
	t.Run("a pin that names no available Offering is still refused", func(t *testing.T) {
		resolution := chat.ResolveModel(chat.ModelRequest{Candidates: resolveCandidates(), PlanPinned: "no-such-model"})
		if resolution.Conflict == nil || resolution.Conflict.Kind != chat.ModelConflictUnavailable {
			t.Fatalf("resolution = %+v", resolution)
		}
	})
	t.Run("when nothing below can take the input either, the refusal names the pin", func(t *testing.T) {
		resolution := chat.ResolveModel(chat.ModelRequest{
			Candidates: resolveCandidates(), PlanPinned: resolveSingleID,
			SupportsMask: func(generation.Offering) bool { return false },
		})
		conflict := resolution.Conflict
		if conflict == nil || conflict.Kind != chat.ModelConflictInput || conflict.Layer != chat.ModelSourcePlan ||
			conflict.Named != resolveSingleID || conflict.Offering.ID != resolveSingleID {
			t.Fatalf("resolution = %+v, want an input refusal naming the pin", resolution)
		}
	})
}

func TestTheSharedInputTestsReadTheOfferingsParameters(t *testing.T) {
	array := generation.Offering{Parameters: []generation.Parameter{
		{Name: "images", Type: "asset-array", Semantic: generation.SemanticReferenceImage, MaxItems: 2}}}
	// An array that does not preserve the selection takes more and drops the surplus.
	if !chat.OfferingTakesReferences(array, 2) || !chat.OfferingTakesReferences(array, 3) {
		t.Fatalf("array limits: 2=%v 3=%v", chat.OfferingTakesReferences(array, 2), chat.OfferingTakesReferences(array, 3))
	}
	array.ReferenceSelectionPolicy = "preserve"
	if chat.OfferingTakesReferences(array, 3) {
		t.Fatal("a preserve-policy Offering over its limit must not take the pictures")
	}
	single := generation.Offering{Parameters: []generation.Parameter{
		{Name: "image", Type: "asset", Semantic: generation.SemanticReferenceImage}}}
	if !chat.OfferingTakesReferences(single, 1) || chat.OfferingTakesReferences(single, 2) {
		t.Fatal("a single-asset parameter takes exactly one picture")
	}
	if chat.OfferingTakesReferences(generation.Offering{}, 1) || !chat.OfferingTakesReferences(generation.Offering{}, 0) {
		t.Fatal("no reference parameter: only a request without pictures fits")
	}
	masked := generation.Offering{Parameters: []generation.Parameter{{Name: "mask", Semantic: generation.SemanticMask}}}
	if !chat.OfferingBindsMask(masked) || chat.OfferingBindsMask(single) {
		t.Fatal("a mask binds only to an Offering that declares the mask parameter")
	}
}
