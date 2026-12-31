package generationtool

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1124: a session lock that named Gemini 3 Pro Image moves to its successor
// (Nano Banana 3) when the turn starts. When the successor cannot run (its
// connection is not registered, or the Offering is not available), the step is
// refused as model_choice_unavailable: the person's lock is not silently
// replaced by another model, and nothing is submitted. The moved lock is the
// default Catalog's own retired-model successor, so the test follows the
// Schema, not a copy of it.
func TestAMovedGemini3ProImageLockIsRefusedNotReplacedWhenNanoBanana3CannotRun(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	successor := ""
	for _, entry := range product.RetiredModelSuccessors() {
		if entry.ProviderID == "gemini" && entry.ModelID == "gemini-3-pro-image" {
			successor = entry.SuccessorModelID
		}
	}
	if successor != "gemini-nano-banana-3" {
		t.Fatalf("the retired Gemini 3 Pro Image moves to %q, want gemini-nano-banana-3", successor)
	}
	nanoBanana3 := choiceTestOffering("gemini/"+successor+"/text-to-image", successor, generation.TextToImage)
	nanoBanana3.Domain = generation.DomainImage
	other := choiceTestOffering("meshy/nano-banana-3/text-to-image", "nano-banana-3", generation.TextToImage)
	other.Domain = generation.DomainImage
	other.Default = true

	tests := []struct {
		name    string
		gateway *choiceTestGateway
		wantID  string
	}{
		{name: "Nano Banana 3 runs when it is available",
			gateway: &choiceTestGateway{offerings: []generation.Offering{nanoBanana3, other}}, wantID: string(nanoBanana3.ID)},
		{name: "its connection is not registered",
			gateway: &choiceTestGateway{offerings: []generation.Offering{other}}},
		{name: "the Offering is not available at runtime",
			gateway: &choiceTestGateway{offerings: []generation.Offering{nanoBanana3, other},
				unavailable: map[generation.OfferingID]bool{nanoBanana3.ID: true}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			executor := choiceTestExecutor(test.gateway)
			command := choiceTestCommand(choiceTestTool("create_image", generation.TextToImage))
			command.Options.CreativeDomain = "image"
			command.Options.ExplicitModelImage = successor
			choice, err := executor.chooseOffering(command, generation.TextToImage, nil, modelInput{}, "")
			if err != nil {
				t.Fatal(err)
			}
			if test.wantID != "" {
				if choice.Refusal != "" || string(choice.Offering.ID) != test.wantID || choice.Source != "user" {
					t.Fatalf("choice = %+v, want %s from the person's lock", choice, test.wantID)
				}
				return
			}
			if choice.Offering.ID != "" || choice.Code != "model_choice_unavailable" ||
				!strings.Contains(choice.Refusal, "不可用") {
				t.Fatalf("choice = %+v, want a model_choice_unavailable refusal and no Offering", choice)
			}
			// The refusal is the person's to answer: the tool reports it without
			// submitting anything and without falling back to the other model.
			result := executor.modelChoiceFailure(command, choice.Code, choice.Refusal, choice.nothingToPick)
			if !result.NoSubmission || result.TaskID != "" || result.Error == "" {
				t.Fatalf("refusal result = %+v", result)
			}
		})
	}
}
