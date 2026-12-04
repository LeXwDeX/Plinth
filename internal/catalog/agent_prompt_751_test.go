package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #751: when a 3D step would be approved without a card, a self-check finding
// does not let the Agent pay for a whole redo or another model's version on
// its own: it reports the finding and asks once with ask_choice. Repairs on the
// existing result (cutting parts, reducing faces) stay automatic. The rule
// lives once, in the revision-priority paragraph of the 3D craft brief, which
// is present on every turn that can submit 3D.
func TestShippedPromptAsksBeforeAnUnapproved3DRedo_751(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	agent := product.Application().Chat.Agent
	rule := "最后才改进输入整体重做或换模型另出一版，要再付 3D 费"
	if strings.Contains(agent.SystemPrompt, rule) {
		t.Errorf("the system prompt repeats the 3D redo rule of the 3D craft brief")
	}
	found := 0
	for _, prompt := range agent.CraftPrompts {
		count := strings.Count(prompt.Text, rule)
		if count == 0 {
			continue
		}
		found += count
		if prompt.ID != "model3d" {
			t.Errorf("craft %q states the 3D redo rule, want only model3d", prompt.ID)
		}
		start := strings.Index(prompt.Text, "修改优先级：")
		if start < 0 || !strings.Contains(prompt.Text[start:], rule) {
			t.Errorf("the 3D redo rule is not in the revision-priority paragraph")
			continue
		}
		paragraph := prompt.Text[start:]
		if end := strings.Index(paragraph, "\n"); end >= 0 {
			paragraph = paragraph[:end]
		}
		for _, want := range []string{"不出批准卡时", "先报告自检发现", "ask_choice 问一次", "只有用户本轮明确要求重做或另出一版才直接做", "只说转成 3D 只算一版", "修补照旧直接做"} {
			if !strings.Contains(paragraph, want) {
				t.Errorf("the 3D redo rule lacks %q", want)
			}
		}
	}
	if found != 1 {
		t.Errorf("the 3D redo rule appears %d times in the craft briefs, want 1", found)
	}
	for _, prompt := range agent.CraftPrompts {
		if strings.Contains(prompt.Text, "用户本轮已要求的直接做") {
			t.Errorf("craft %q still lets \"asked for 3D\" count as asking for a redo", prompt.ID)
		}
	}
}

// #751: the system prompt's "send independent paid steps together" line is
// what pushed the extra versions out in parallel. It keeps its rule for other
// steps and points 3D redo and another model's version at the 3D craft brief,
// so it does not override the ask-once rule there. It only points; the rule
// itself stays in one place.
func TestShippedSystemPromptLeavesThe3DRedoToTheCraftBrief_751(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	agent := product.Application().Chat.Agent
	const parallel = "互不依赖的付费步骤在同一次回复里一起发出"
	line := ""
	for _, candidate := range strings.Split(agent.SystemPrompt, "\n") {
		if strings.Contains(candidate, parallel) {
			line = candidate
		}
	}
	if line == "" {
		t.Fatalf("the system prompt lost %q", parallel)
	}
	const pointer = "3D 整体重做或换模型另出一版除外，见 3D 制作要领"
	if !strings.Contains(line, pointer) {
		t.Errorf("the parallel-steps line %q does not exempt the 3D redo, want %q", line, pointer)
	}
	if count := strings.Count(agent.SystemPrompt, "3D 整体重做"); count != 1 {
		t.Errorf("the system prompt mentions the 3D redo %d times, want only the pointer", count)
	}
	found := false
	for _, prompt := range agent.CraftPrompts {
		if prompt.ID == "model3d" {
			found = strings.HasPrefix(prompt.Text, "【3D 制作要领】")
		}
	}
	if !found {
		t.Errorf("the pointer names 【3D 制作要领】 but no model3d craft brief starts with it")
	}
}
