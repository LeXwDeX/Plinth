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

// #871: the proportion card trigger stays in the refine_image description,
// written once. Moving it into its own craft brief (restyle-proportion,
// Catalog 871.2 to 871.4) made real-chat sampling worse (S1 11/13 with the
// rule in the tool description, 6/10 after the first move, 0/10 after the
// second): the further the rule sits from the tool description, the less it
// is followed. Do not move it again.
func TestShippedProportionCardTriggerStaysInTheToolDescription_871(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chat := product.Application().Chat
	for _, prompt := range chat.Agent.CraftPrompts {
		if prompt.ID == "restyle-proportion" {
			t.Error("the restyle-proportion craft brief is back; #871: moving the trigger into a craft brief gave S1 0/10")
		}
		if strings.Contains(prompt.Text, "比例卡") || strings.Contains(prompt.Text, "站立全身") || strings.Contains(prompt.Text, "standing full body") {
			t.Errorf("craft brief %q repeats the proportion card trigger; it belongs in the refine_image description only", prompt.ID)
		}
	}
	const trigger = "when no style picture shows a standing full body, first open ask_choice kind next_step"
	raw, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(raw), trigger); got != 1 {
		t.Errorf("the trigger appears %d times in the Catalog, want 1 (in the refine_image description)", got)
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
	if !strings.Contains(refine.Description, trigger) {
		t.Error("the refine_image description lost the proportion card trigger")
	}
}
