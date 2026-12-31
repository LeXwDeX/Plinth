package app

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1104: the mask binding a direction-card step is quoted with is read from the
// tools' selection_mask declarations, so a tool the quote treats as not binding
// the mask declares "ignore" in the shipped Catalog, and only refine_image binds.
func TestChoiceStepMaskToolsFollowTheShippedSelectionMaskDeclarations1104(t *testing.T) {
	t.Parallel()
	defaults, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	tools := defaults.Application().Chat.Tools
	steps, bound := choiceStepTools(tools), choiceStepMaskTools(tools)
	if len(bound) != 1 || !bound["refine_image"] {
		t.Fatalf("tools that bind the mask = %v, want refine_image only", bound)
	}
	if _, paid := steps["create_concept_sketch"]; !paid || bound["create_concept_sketch"] {
		t.Fatalf("create_concept_sketch must be a paid step tool that ignores the mask: step=%v bound=%v", paid, bound["create_concept_sketch"])
	}
	for name := range bound {
		if _, paid := steps[name]; !paid {
			t.Fatalf("%s binds the mask but is not a choice step tool", name)
		}
	}
}
