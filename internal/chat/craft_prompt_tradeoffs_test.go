package chat

import (
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func craftPromptFixture(t *testing.T, offerings func(string) []generation.Offering, allowed func(string, string) bool) (*Orchestrator, *toolRegistry, catalog.ChatAgentCraftPrompt) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chatSchema := product.Application().Chat
	registry, err := compileToolRegistry(chatSchema, func(string, string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	registry.offerings = offerings
	registry.offeringAllowed = allowed
	var craft catalog.ChatAgentCraftPrompt
	for _, prompt := range chatSchema.Agent.CraftPrompts {
		if prompt.ID == "model3d" {
			craft = prompt
		}
	}
	if craft.ID == "" {
		t.Fatal("model3d craft prompt missing")
	}
	return &Orchestrator{schema: chatSchema}, registry, craft
}

func TestCraftPromptTradeoffsComeFromOfferingKnowledge(t *testing.T) {
	offering := func(id, provider, model string, enabled bool, strengths, weaknesses []string) generation.Offering {
		return generation.Offering{
			ID: generation.OfferingID(id), ProviderID: provider, ModelID: model, ModelName: model,
			Capability: schema.TextTo3D, Enabled: enabled,
			Knowledge: &schema.OfferingKnowledge{Strengths: strengths, Weaknesses: weaknesses},
		}
	}
	offerings := []generation.Offering{
		offering("p2", "tripo", "tripo-p2-text", true, []string{"low poly"}, []string{"less detail"}),
		offering("meshy", "meshy", "meshy-t2.5", true, []string{"fast"}, []string{"coarse"}),
		offering("disabled", "tripo", "disabled-model", false, []string{"never shown"}, nil),
		// The same provider/model pair reached through another capability must
		// not appear twice.
		{ID: "p2-image", ProviderID: "tripo", ModelID: "tripo-p2-text", ModelName: "tripo-p2-text",
			Capability: schema.ImageTo3D, Enabled: true,
			Knowledge: &schema.OfferingKnowledge{Strengths: []string{"low poly"}, Weaknesses: []string{"less detail"}}},
	}
	offeringsByCapability := func(capability string) []generation.Offering {
		if capability == string(schema.TextTo3D) || capability == string(schema.ImageTo3D) {
			return offerings
		}
		return nil
	}
	orchestrator, registry, craft := craftPromptFixture(t, offeringsByCapability,
		func(_, modelID string) bool { return modelID != "disabled-model" })

	lines := registry.offeringTradeoffs(craft)
	if len(lines) != 2 {
		t.Fatalf("tradeoff lines = %v", lines)
	}
	if !strings.Contains(lines[0], "tripo-p2-text") || !strings.Contains(lines[0], "low poly") || !strings.Contains(lines[0], "less detail") {
		t.Fatalf("first line = %q", lines[0])
	}
	if strings.Contains(strings.Join(lines, "\n"), "never shown") {
		t.Fatal("a disabled Offering appeared in the tradeoff lines")
	}

	block := orchestrator.craftPrompt(registry, "3d", "model-3d", nil)
	if strings.Contains(block, "{offering_tradeoffs}") {
		t.Fatal("craft prompt kept the unresolved placeholder")
	}
	for _, line := range lines {
		if !strings.Contains(block, line) {
			t.Fatalf("craft prompt is missing %q", line)
		}
	}
}

// #1222: the Catalog writes every strength and weakness as a full sentence
// (the public projection lists them one per line), so joining them with "；"
// sent "A。；B。；避免 C。；D。" to the model. The closing punctuation of each
// item is dropped before joining, an item that is empty afterwards is skipped,
// and a side left with nothing reads as the Schema's unknown text. The
// Offering's own knowledge text is not edited.
func TestCraftPromptTradeoffsDropTheClosingPunctuationOfEachItem(t *testing.T) {
	offering := func(model string, strengths, weaknesses []string) generation.Offering {
		return generation.Offering{
			ID: generation.OfferingID(model), ProviderID: "vendor", ModelID: model, ModelName: model,
			Capability: schema.TextTo3D, Enabled: true,
			Knowledge: &schema.OfferingKnowledge{Strengths: strengths, Weaknesses: weaknesses},
		}
	}
	offerings := []generation.Offering{
		offering("sentences", []string{"低面数拓扑干净。", "出图快。"}, []string{"细节偏少。", "硬表面边缘偏软。"}),
		offering("mixed", []string{"Clean topology.", "fast；", " thin parts。 \n"}, []string{"slow;", "no PBR"}),
		offering("blank", []string{"。", " ", ""}, []string{"只支持单图。"}),
	}
	_, registry, craft := craftPromptFixture(t, func(capability string) []generation.Offering {
		if capability == string(schema.TextTo3D) {
			return offerings
		}
		return nil
	}, nil)
	line := func(model, strengths, weaknesses string) string {
		return strings.NewReplacer("{model}", model, "{strengths}", strengths, "{weaknesses}", weaknesses).
			Replace(craft.TradeoffTemplate)
	}
	want := []string{
		line("sentences", "低面数拓扑干净；出图快", "细节偏少；硬表面边缘偏软"),
		line("mixed", "Clean topology；fast；thin parts", "slow；no PBR"),
		line("blank", registry.craftPromptUnknownText(), "只支持单图"),
	}
	got := registry.offeringTradeoffs(craft)
	if !slices.Equal(got, want) {
		t.Fatalf("tradeoff lines = %q, want %q", got, want)
	}
	for _, rendered := range got {
		if strings.Contains(rendered, "。；") {
			t.Errorf("tradeoff line doubles the punctuation: %q", rendered)
		}
	}
	if first := offerings[0].Knowledge.Strengths[0]; first != "低面数拓扑干净。" {
		t.Errorf("the Offering's own knowledge text was edited: %q", first)
	}
}

// The same on the shipped Catalog: the real knowledge of every enabled
// Offering renders into the 3D and the 2D craft brief without "。；" (#1222).
func TestShippedOfferingKnowledgeRendersTradeoffsWithoutDoubledPunctuation(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, registry, _ := craftPromptFixture(t, func(capability string) []generation.Offering {
		return product.List(schema.Capability(capability))
	}, nil)
	lines := map[string][]string{}
	for _, prompt := range orchestrator.schema.Agent.CraftPrompts {
		if prompt.TradeoffTemplate == "" {
			continue
		}
		lines[prompt.ID] = registry.offeringTradeoffs(prompt)
	}
	for _, test := range []struct{ domain, craft string }{
		{"model-3d", "model3d"},
		{"image", "image2d"},
	} {
		if len(lines[test.craft]) == 0 {
			t.Fatalf("the %s craft renders no tradeoff line from the shipped Offerings", test.craft)
		}
		block := orchestrator.craftPrompt(registry, "auto", test.domain, nil)
		for _, rendered := range lines[test.craft] {
			if !strings.Contains(block, rendered) {
				t.Fatalf("the %s craft brief is missing %q", test.domain, rendered)
			}
		}
		if count := strings.Count(block, "。；"); count != 0 {
			t.Errorf("the %s craft brief doubles the punctuation %d times: %q", test.domain, count, block)
		}
	}
}

func TestCraftPromptDropsTheTradeoffBlockWhenNoOfferingSourceExists(t *testing.T) {
	orchestrator, registry, _ := craftPromptFixture(t, nil, nil)
	block := orchestrator.craftPrompt(registry, "3d", "model-3d", nil)
	if strings.Contains(block, "{offering_tradeoffs}") {
		t.Fatal("craft prompt kept the unresolved placeholder")
	}
	if strings.Contains(block, "\n\n\n") {
		t.Fatalf("empty tradeoff line left a double blank line: %q", block)
	}
	if !strings.Contains(block, "【3D 制作要领】") {
		t.Fatal("the rest of the craft prompt disappeared")
	}
}

// TestCraftPromptFollowsABriefHeadedFor3DOnA2DStage is #285: on a 2D stage
// turn of auto scope the 3D craft is left out, unless the frozen brief already
// chose a 3D purpose or marked the picture as a 3D input.
func TestCraftPromptFollowsABriefHeadedFor3DOnA2DStage(t *testing.T) {
	orchestrator, registry, _ := craftPromptFixture(t, nil, nil)
	const marker = "【3D 制作要领】"
	if block := orchestrator.craftPrompt(registry, "auto", "image", nil); strings.Contains(block, marker) {
		t.Fatal("a 2D stage turn without a brief got the 3D craft")
	}
	for name, brief := range map[string]ProductionBrief{
		"3D purpose":     {"purpose": []byte(`"game_character"`)},
		"3D input image": {"image_for_3d": []byte(`true`)},
	} {
		if block := orchestrator.craftPrompt(registry, "auto", "image", brief); !strings.Contains(block, marker) {
			t.Fatalf("%s: a 2D stage turn of a session headed for 3D lacks the 3D craft", name)
		}
	}
	for name, brief := range map[string]ProductionBrief{
		"2D only":          {"image_use": []byte(`"icon"`)},
		"3D input not set": {"image_for_3d": []byte(`false`), "purpose": []byte(`""`)},
	} {
		if block := orchestrator.craftPrompt(registry, "auto", "image", brief); strings.Contains(block, marker) {
			t.Fatalf("%s: the 3D craft was injected into a 2D turn", name)
		}
	}
	// The 3D tools must still be offered: a 2D-only scope never gets it.
	if block := orchestrator.craftPrompt(registry, "2d", "image", ProductionBrief{"purpose": []byte(`"render"`)}); strings.Contains(block, marker) {
		t.Fatal("a 2D-scope turn got the 3D craft")
	}
}

// TestAssetCraftFollowsTheGatesOfTheModel3DCraft is #286: the asset-type and
// style knowledge is one more craft prompt, so it reaches the Agent on a 3D
// stage turn and on a 2D stage turn of a session headed for 3D (where the
// A-pose reference pictures are made), and never in a 2D-only scope.
func TestAssetCraftFollowsTheGatesOfTheModel3DCraft(t *testing.T) {
	orchestrator, registry, _ := craftPromptFixture(t, nil, nil)
	const marker = "【资产类型与风格要点】"
	if block := orchestrator.craftPrompt(registry, "auto", "model-3d", nil); strings.Count(block, marker) != 1 {
		t.Fatalf("a 3D stage turn has %d asset crafts, want one", strings.Count(block, marker))
	}
	if block := orchestrator.craftPrompt(registry, "auto", "image", nil); strings.Contains(block, marker) {
		t.Fatal("a 2D stage turn without a brief got the asset craft")
	}
	for name, brief := range map[string]ProductionBrief{
		"3D purpose":     {"purpose": []byte(`"game_character"`)},
		"3D input image": {"image_for_3d": []byte(`true`)},
	} {
		if block := orchestrator.craftPrompt(registry, "auto", "image", brief); !strings.Contains(block, marker) {
			t.Fatalf("%s: a 2D stage turn of a session headed for 3D lacks the asset craft", name)
		}
	}
	if block := orchestrator.craftPrompt(registry, "2d", "model-3d", ProductionBrief{"purpose": []byte(`"render"`)}); strings.Contains(block, marker) {
		t.Fatal("a 2D-scope turn got the asset craft")
	}
}
