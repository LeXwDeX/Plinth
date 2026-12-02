package mcppublic

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #517: a call that names no service gets the first enabled, available
// service in the Schema's order that meets its need, the one marked default
// first; never a disabled or unconfigured one, and no match is a code.
func TestChooseOfferingTakesTheDefaultElseTheFirstThatMeetsTheNeed(t *testing.T) {
	mask := []generation.Parameter{{Name: "mask", Semantic: generation.SemanticMask}}
	views := []generation.Parameter{{Name: "views", Semantic: generation.SemanticReferenceViews}}
	offering := func(id string, enabled, isDefault bool, parameters []generation.Parameter) generation.Offering {
		return generation.Offering{ID: generation.OfferingID(id), Enabled: enabled, Default: isDefault, Parameters: parameters}
	}
	unavailable := map[generation.OfferingID]bool{"unconfigured": true}
	available := func(id generation.OfferingID) bool { return !unavailable[id] }
	for name, test := range map[string]struct {
		candidates []generation.Offering
		need       OfferingNeed
		want       generation.OfferingID
		code       SelectionCode
	}{
		"mask: the default": {[]generation.Offering{
			offering("plain-default", true, true, nil), offering("first-mask", true, false, mask), offering("mask-default", true, true, mask),
		}, OfferingNeed{Mask: true}, "mask-default", SelectionChosen},
		"mask: the first without a default": {[]generation.Offering{
			offering("disabled", false, true, mask), offering("unconfigured", true, true, mask),
			offering("first-mask", true, false, mask), offering("second-mask", true, false, mask),
		}, OfferingNeed{Mask: true}, "first-mask", SelectionChosen},
		"mask: none": {[]generation.Offering{offering("plain", true, true, nil)},
			OfferingNeed{Mask: true}, "", SelectionNoService},
		"several views": {[]generation.Offering{
			offering("single", true, true, nil), offering("views", true, false, views),
		}, OfferingNeed{SeveralViews: true}, "views", SelectionChosen},
		"several views: none available": {[]generation.Offering{offering("unconfigured", true, true, views)},
			OfferingNeed{SeveralViews: true}, "", SelectionNoService},
		"source: none accepts": {[]generation.Offering{offering("processing", true, true, nil)},
			OfferingNeed{Source: &generation.Task{State: generation.TaskFailed}}, "", SelectionSourceIncompatible},
	} {
		got := ChooseOffering(test.candidates, available, test.need)
		if got.Offering.ID != test.want || got.Code != test.code {
			t.Errorf("%s: chose %q code %q; want %q code %q", name, got.Offering.ID, got.Code, test.want, test.code)
		}
	}
}

// #752: a service that declares an ordered multiview (Meshy 7.1 multiview)
// meets the several-views need without a reference-views parameter, as a
// historical order-only snapshot did; a plain multi-reference service does not.
func TestChooseOfferingReadsTheMultiviewDeclaration(t *testing.T) {
	references := []generation.Parameter{{
		Name: "reference_assets", Type: "asset-array", Semantic: generation.SemanticReferenceImage, MinItems: 1, MaxItems: 4,
	}}
	ordered := generation.Offering{ID: "ordered", Enabled: true, Parameters: references,
		Multiview: &schema.MultiviewDeclaration{Mode: schema.MultiviewOrdered, Views: []schema.MultiviewView{{Value: "front", Label: "正面"}}}}
	plain := generation.Offering{ID: "plain", Enabled: true, Default: true, Parameters: references}
	available := func(generation.OfferingID) bool { return true }
	got := ChooseOffering([]generation.Offering{plain, ordered}, available, OfferingNeed{SeveralViews: true})
	if got.Offering.ID != "ordered" || got.Code != SelectionChosen {
		t.Fatalf("chose %q code %q; want the declared multiview service", got.Offering.ID, got.Code)
	}
	if got := ChooseOffering([]generation.Offering{plain}, available, OfferingNeed{SeveralViews: true}); got.Code != SelectionNoService {
		t.Fatalf("plain multi-reference service chosen: %q code %q", got.Offering.ID, got.Code)
	}
}
