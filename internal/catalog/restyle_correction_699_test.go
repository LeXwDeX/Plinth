package catalog_test

import (
	"os"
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

// #871: when the proportion card opens is written once, as its own craft brief
// that follows refine_image and carries no domain filter (a 3D workspace's
// auto turn offers refine_image too); the refine_image description carries
// neither the trigger nor the card format, and image2d_production does not
// repeat the trigger.
// The trigger and the card's format share one sentence, so a model that
// judges "open a card" also reads how the options name the step (dev-test
// sampling saw cards whose options carried no refine_image step).
func TestShippedProportionCardTriggerIsWrittenOnce_871(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chat := product.Application().Chat
	const trigger = "换画风时所有风格图都没有站立全身、用户也没给头身比，先用 ask_choice 开 next_step 比例卡（"
	// The card's format, written next to the trigger, and the closing that keeps the reply from submitting.
	formats := []string{"2 到 4 项", "step={tool: refine_image, capability: image-to-image}", "可自己输入头身比", "），本回复不提交"}
	var restyle catalog.ChatAgentCraftPrompt
	for _, prompt := range chat.Agent.CraftPrompts {
		if strings.Contains(prompt.Text, trigger) {
			if restyle.ID != "" {
				t.Fatalf("the trigger is in craft briefs %q and %q", restyle.ID, prompt.ID)
			}
			restyle = prompt
		}
		if prompt.ID != "restyle-proportion" && (strings.Contains(prompt.Text, "比例卡") || strings.Contains(prompt.Text, "站立全身")) {
			t.Errorf("craft brief %q repeats the proportion card trigger", prompt.ID)
		}
	}
	if restyle.ID != "restyle-proportion" {
		t.Fatalf("the trigger is not in the restyle-proportion craft brief (found %q)", restyle.ID)
	}
	for _, format := range formats {
		if !strings.Contains(restyle.Text, format) {
			t.Errorf("the restyle-proportion brief lacks the card format %q", format)
		}
	}
	if restyle.WhenDomain != "" || len(restyle.WhenBriefAny) != 0 {
		t.Errorf("the restyle-proportion brief is filtered by domain %q or brief %v; it must follow the tool alone", restyle.WhenDomain, restyle.WhenBriefAny)
	}
	if len(restyle.WhenToolsAny) != 1 || restyle.WhenToolsAny[0] != "refine_image" {
		t.Errorf("when_tools_any = %v, want [refine_image]", restyle.WhenToolsAny)
	}
	raw, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(raw), trigger); got != 1 {
		t.Errorf("the trigger appears %d times in the Catalog, want 1", got)
	}
	if got := strings.Count(string(raw), formats[1]); got != 1 {
		t.Errorf("the card's step format appears %d times in the Catalog, want 1", got)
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
		"A proportion card is",
		"ask_choice kind next_step",
		"2 to 4 options",
		"image-to-image as its step",
	} {
		if strings.Contains(refine.Description, repeated) {
			t.Errorf("the refine_image description repeats the trigger %q", repeated)
		}
	}
	if !strings.Contains(refine.Description, "When the proportions can be read from a style picture they are part of the style.") {
		t.Error("the refine_image description lost the proportions-are-style sentence")
	}
}
