package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #699 second round: a real-model run that corrected proportions with "3.5–4,
// compact, big head" fell back to about two heads tall, and the style
// purpose's exclusion was written in only two of five runs. The shipped
// wording fixes the correction to one sentence with a head count and a normal
// head size, and every style purpose example carries the exclusion.
func TestShippedRefineImageFixesTheProportionCorrection_699(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	var refine catalog.ChatToolSchema
	for _, tool := range product.Application().Chat.Tools {
		if tool.Name == "refine_image" {
			refine = tool
		}
	}
	if refine.Name == "" {
		t.Fatal("refine_image is not declared")
	}
	for _, want := range []string{
		"keep the rest of the prompt as it was",
		"the target head count with a normal head size",
		"never big head, compact or chibi",
	} {
		if !strings.Contains(refine.Description, want) {
			t.Errorf("the refine_image description lacks %q", want)
		}
	}
	properties := string(refine.Parameters)
	const exclusion = "not its character, background, pose or text"
	if strings.Count(properties, "take only the art style") != strings.Count(properties, "take only the art style: body proportions, line work, shading and palette; "+exclusion) {
		t.Errorf("a style purpose example lacks %q", exclusion)
	}
	if !strings.Contains(properties, "end every style purpose with "+exclusion) {
		t.Error("reference_purposes does not ask every style purpose to carry the exclusion")
	}
}

// #871: when the proportion card opens is written once, in the 2D craft brief
// (the trigger sits with the other restyle rules); the refine_image
// description keeps only the card's format.
func TestShippedProportionCardTriggerIsWrittenOnce_871(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chat := product.Application().Chat
	var production string
	for _, prompt := range chat.Agent.CraftPrompts {
		if prompt.ID == "image2d_production" {
			production = prompt.Text
		}
	}
	const trigger = "换画风时，风格图没有站立全身、用户也没给头身比，就先开 next_step 比例卡，本回复不提交"
	if !strings.Contains(production, trigger) {
		t.Errorf("the 2D craft brief lacks the proportion card trigger %q", trigger)
	}
	var refine catalog.ChatToolSchema
	for _, tool := range chat.Tools {
		if tool.Name == "refine_image" {
			refine = tool
		}
	}
	if refine.Name == "" {
		t.Fatal("refine_image is not declared")
	}
	for _, repeated := range []string{
		"no style picture shows a standing full body",
		"submit no generation in that reply",
		"first open ask_choice",
	} {
		if strings.Contains(refine.Description, repeated) {
			t.Errorf("the refine_image description repeats the trigger %q", repeated)
		}
	}
	for _, format := range []string{"ask_choice kind next_step", "2 to 4 options", "image-to-image as its step"} {
		if !strings.Contains(refine.Description, format) {
			t.Errorf("the refine_image description lacks the card format %q", format)
		}
	}
}
