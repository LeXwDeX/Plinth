package chat

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #810: the models a turn's finished steps ran on are stored in the turn
// checkpoint (JSON in the repository) so the closing line survives a restart.
// A checkpoint written before the field existed must still load, and a step
// noted again after the restart replaces its entry instead of listing it twice.

func TestAnOldCheckpointWithoutModelUsesLoadsAndNotesOnce810(t *testing.T) {
	var checkpoint TurnCheckpoint
	if err := json.Unmarshal([]byte(`{"Round":2,"GenerationUnits":{"call-1":1}}`), &checkpoint); err != nil {
		t.Fatalf("a checkpoint written before model_uses must load: %v", err)
	}
	if len(checkpoint.ModelUses) != 0 {
		t.Fatalf("an old checkpoint lists no model uses: %+v", checkpoint.ModelUses)
	}
	checkpoint.noteModelUse("call-1", &ModelUse{Model: "模型甲", Source: "user"})
	if len(checkpoint.ModelUses) != 1 || checkpoint.ModelUses[0].CallID != "call-1" {
		t.Fatalf("the first note after the load is kept: %+v", checkpoint.ModelUses)
	}
}

func TestModelUsesSurviveTheCheckpointRoundTripAndDedupeOnRecovery810(t *testing.T) {
	checkpoint := TurnCheckpoint{Round: 1}
	checkpoint.noteModelUse("call-1", &ModelUse{Model: "模型丁", Source: "profile", Profile: "概念图", Inferred: true})
	checkpoint.noteModelUse("call-2", &ModelUse{Model: "模型戊", Source: "default"})
	encoded, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	var restored TurnCheckpoint
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if len(restored.ModelUses) != 2 || restored.ModelUses[0] != checkpoint.ModelUses[0] || restored.ModelUses[1] != checkpoint.ModelUses[1] {
		t.Fatalf("model uses change across the round trip (profile and inferred included): %+v vs %+v", restored.ModelUses, checkpoint.ModelUses)
	}
	// Recovery replays the finished call: the same call id is noted again and
	// must not make the closing line name the model twice.
	restored.noteModelUse("call-1", &ModelUse{Model: "模型丁", Source: "profile", Profile: "概念图", Inferred: true})
	restored.noteModelUse("call-2", &ModelUse{Model: "模型戊", Source: "default"})
	if len(restored.ModelUses) != 2 {
		t.Fatalf("a replayed call is noted once: %+v", restored.ModelUses)
	}
	// A turn that noted nothing stores no field at all.
	empty, _ := json.Marshal(TurnCheckpoint{})
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(empty, &fields)
	if _, present := fields["model_uses"]; present {
		t.Fatalf("an empty list is omitted: %s", empty)
	}
}

// #810: the plan quotes a 2D step by the same input test the step runs with. A
// turn that carries a frozen mask quotes only a recommendation that declares a
// mask parameter; without a mask, or for a 3D step, nothing narrows the quote.
func TestAPlanQuoteSkipsARecommendationThatCannotBindTheTurnsMask810(t *testing.T) {
	masked := generation.Offering{Parameters: []generation.Parameter{{Name: "mask", Semantic: generation.SemanticMask}}}
	plain := generation.Offering{}
	withMask := ToolCommand{Options: TurnOptions{SelectionMask: &SelectionMask{MaskAssetID: "mask"}}}
	fits := planStepFits(withMask, string(generation.DomainImage))
	if fits == nil || !fits(masked) || fits(plain) {
		t.Fatal("a 2D quote on a mask turn keeps only the Offerings that bind the mask")
	}
	if planStepFits(ToolCommand{}, string(generation.DomainImage)) != nil {
		t.Fatal("no mask, nothing narrows the quote")
	}
	if planStepFits(withMask, string(generation.DomainModel3D)) != nil {
		t.Fatal("a 3D step has no mask to bind")
	}
}
