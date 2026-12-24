package catalog_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1391: Meshy 7.5 takes the place of Meshy 7.1. Each 7.5 Offering is the 7.1
// one with another ai_model, plus the listed differences; the 7.1 Offerings stay
// disabled for history.
var meshy75Pairs = map[generation.OfferingID]generation.OfferingID{
	"meshy/meshy-7.1/text-to-3d":            "meshy/meshy-7.5/text-to-3d",
	"meshy/meshy-7.1/image-to-3d":           "meshy/meshy-7.5/image-to-3d",
	"meshy/meshy-7.1-multiview/image-to-3d": "meshy/meshy-7.5-multiview/image-to-3d",
}

func TestMeshy75KeepsTheDefaultsAndPrice1391(t *testing.T) {
	product := meshy329Catalog(t)
	for oldID, newID := range meshy75Pairs {
		before, after := meshy329Offering(t, product, oldID), meshy329Offering(t, product, newID)
		if before.Enabled || before.Default || before.Recommended || !after.Enabled {
			t.Errorf("%s enabled=%v default=%v recommended=%v, %s enabled=%v", oldID, before.Enabled, before.Default, before.Recommended, newID, after.Enabled)
		}
		if len(before.Parameters) != len(after.Parameters) {
			t.Fatalf("%s has %d parameters, %s %d", oldID, len(before.Parameters), newID, len(after.Parameters))
		}
		for index, parameter := range after.Parameters {
			old := before.Parameters[index]
			// The model name is the one intended difference of a default value.
			if parameter.Name != old.Name || (parameter.Name != "ai_model" && !slices.Equal(parameter.Default, old.Default)) {
				t.Errorf("%s %s default = %s, %s had %s", newID, parameter.Name, parameter.Default, oldID, old.Default)
			}
		}
		// #1395 raised the GLB limit and lets the other formats be skipped for
		// their size; what is delivered is otherwise the same.
		outputs := slices.Clone(after.Outputs)
		for index := range outputs {
			if outputs[index].Role == "model" && outputs[index].Variant == "glb" {
				outputs[index].MaxBytes = before.Outputs[index].MaxBytes
			}
			outputs[index].OnOversize = ""
		}
		if !reflect.DeepEqual(before.Outputs, outputs) {
			t.Errorf("%s outputs differ from %s", newID, oldID)
		}
		input := json.RawMessage(`{"prompt":"castle","reference_assets":["front"],"authorize_extra_credits":true}`)
		quoteBefore, errBefore := before.DefaultNativeQuote(input)
		quoteAfter, errAfter := after.DefaultNativeQuote(input)
		if errBefore != nil || errAfter != nil || quoteBefore.TotalAmount != quoteAfter.TotalAmount || quoteAfter.TotalAmount != "40" {
			t.Errorf("%s default quote = %+v %v, %s %+v %v", newID, quoteAfter, errAfter, oldID, quoteBefore, errBefore)
		}
		// A direct request, or the retry of a 7.1 task, is refused before it is
		// frozen, with the model to use instead.
		_, _, err := product.Normalize(before.Capability, oldID, json.RawMessage(`{"prompt":"castle"}`))
		if reason := schema.UserFacingDetail(err); !strings.Contains(reason, before.ModelName) || !strings.Contains(reason, after.ModelName) {
			t.Errorf("%s refusal = %q", oldID, reason)
		}
	}
}

// Every processing step that took a finished 7.1 task still does, and takes the
// 7.5 task of the same step.
func TestMeshyProcessingTakesBothGenerations1391(t *testing.T) {
	product := meshy329Catalog(t)
	steps := map[generation.OfferingID]int{}
	for _, offering := range product.List("") {
		for _, parameter := range offering.Parameters {
			for oldID, newID := range meshy75Pairs {
				hasOld, hasNew := slices.Contains(parameter.TaskOfferings, oldID), slices.Contains(parameter.TaskOfferings, newID)
				if hasOld != hasNew {
					t.Errorf("%s %s takes %s=%v, %s=%v", offering.ID, parameter.Name, oldID, hasOld, newID, hasNew)
				}
				if hasNew {
					steps[newID]++
				}
			}
		}
	}
	// The disabled Repair Printability is not listed.
	want := map[generation.OfferingID]int{
		"meshy/meshy-7.5/text-to-3d": 8, "meshy/meshy-7.5/image-to-3d": 8, "meshy/meshy-7.5-multiview/image-to-3d": 2,
	}
	if !reflect.DeepEqual(steps, want) {
		t.Fatalf("steps = %v, want %v", steps, want)
	}
}
