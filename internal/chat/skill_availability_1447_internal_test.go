package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1447: the picked instruction Skill's whole body is in the turn's context
// under the directory's preamble; a style, tool or absent Skill adds nothing.
// It comes from the turn's frozen configuration, so an edit made meanwhile
// changes nothing for a resumed turn.
func TestPickedInstructionSkillPutsItsBodyInTheContext1447(t *testing.T) {
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator := &Orchestrator{schema: loaded.Application().Chat}
	body := "先列出要改的地方。\n再逐处修改 {name}。"
	ctx := context.WithValue(context.Background(), configurationContextKey{}, &AgentConfigurationSnapshot{Skills: []catalog.SkillSchema{
		{ID: "howto", Name: "修图", Slug: "retouch", Apply: catalog.SkillApplyInstruction, Prompt: body},
		{ID: "style", Name: "水彩", Prompt: "水彩。"},
	}})
	block := orchestrator.instructionSkillDirective(ctx, TurnOptions{SkillID: "howto"})
	for _, part := range []string{body, "修图", "retouch", orchestrator.schema.Skills.Directory.InstructionPreamble} {
		if !strings.Contains(block, part) {
			t.Errorf("the block lacks %q: %q", part, block)
		}
	}
	if block := orchestrator.styleSkillDirective(ctx, TurnOptions{SkillID: "howto"}); block != "" {
		t.Errorf("an instruction Skill rendered a style block: %q", block)
	}
	for _, id := range []string{"", "style", "gone"} {
		if block := orchestrator.instructionSkillDirective(ctx, TurnOptions{SkillID: id}); block != "" {
			t.Errorf("Skill %q rendered an instruction block: %q", id, block)
		}
	}
	// A body over the bound is cut there and the block says so, with a Catalog
	// that declares the texts and with one that does not.
	maximum := orchestrator.schema.Skills.Directory.MaxInstructionCharacters
	long := catalog.SkillSchema{ID: "long", Name: "长", Apply: catalog.SkillApplyInstruction, Prompt: strings.Repeat("甲", maximum) + "乙"}
	bare := orchestrator.schema.Skills
	bare.ChatSkillAvailabilitySchema = catalog.ChatSkillAvailabilitySchema{}
	for name, skills := range map[string]catalog.ChatSkillsSchema{"shipped": orchestrator.schema.Skills, "bare": bare} {
		block := skills.InstructionDirective(long)
		if !strings.Contains(block, strings.Repeat("甲", maximum)) || strings.Contains(block, "乙") || !strings.Contains(block, "4000") ||
			!strings.Contains(block, skills.Directory.InstructionPreamble) || strings.Contains(block, "{") {
			t.Errorf("%s: cut block = %q", name, block)
		}
	}
}

// #1447: the list of image models is the Offerings' Skill feature and the
// Schema's reasons, whatever the models are called; a disabled or unavailable
// one is not listed, and a changed declaration changes the list.
func TestStyleSkillModelListFollowsTheDeclarations1447(t *testing.T) {
	skills := catalog.ChatSkillsSchema{Feature: "skills"}
	skills.Execution.PromptTemplates = map[generation.Capability]string{generation.TextToImage: "{user}|{skill}"}
	skills.Execution.PromptTemplateFields = catalog.ChatSkillPromptTemplateFields{UserInput: "{user}", SkillPrompt: "{skill}"}
	skills.StyleModelReasons = []catalog.ChatSkillModelReason{{ID: "b", Reason: "too short"}}
	offering := func(id string, enabled bool, features ...string) generation.Offering {
		return generation.Offering{ID: generation.OfferingID(id), ModelID: id, ModelName: "Model " + id, Capability: generation.TextToImage, Enabled: enabled, Features: features,
			Parameters: []generation.Parameter{{Name: "prompt", Semantic: generation.SemanticPrompt, MaxLength: 10}}}
	}
	offerings := []generation.Offering{offering("a", true, "skills"), offering("b", true), offering("off", false, "skills"), offering("down", true, "skills"),
		{ID: "mesh", ModelID: "mesh", Capability: generation.TextTo3D, Enabled: true, Features: []string{"skills"}}}
	available := func(id generation.OfferingID) bool { return id != "down" }
	models := StyleSkillModelList(offerings, skills, available)
	if len(models) != 2 || models[0].ID != "a" || !models[0].Supported || models[1].ID != "b" || models[1].Supported || models[1].Reason != "too short" {
		t.Fatalf("models = %+v", models)
	}
	for length, want := range map[int]bool{8: true, 9: false, 20: false} { // "|" takes one, the person's words need room
		if fits, _, _ := models[0].Hold(catalog.SkillSchema{Prompt: strings.Repeat("x", length)}, skills.Execution); fits != want {
			t.Errorf("a body of %d holds = %v, want %v", length, fits, want)
		}
	}
	offerings[0].Features, offerings[1].Features = nil, []string{"skills"}
	models = StyleSkillModelList(offerings, skills, available)
	if models[0].Supported || !models[1].Supported || models[1].Reason != "" {
		t.Fatalf("after the declarations changed: %+v", models)
	}
}

// #1447: a carried Skill goes on only when it is no tool Skill (#321) and the
// turn's own configuration still has it; one picked for the turn stays.
func TestCarriedSkillIsSettledByTheTurnsConfiguration1447(t *testing.T) {
	snapshot := &AgentConfigurationSnapshot{Skills: []catalog.SkillSchema{
		{ID: "howto", Apply: catalog.SkillApplyInstruction}, {ID: "style"}, {ID: "three-view", Tool: "create_three_view"}}}
	for id, want := range map[string]string{"howto": "howto", "style": "style", "three-view": "", "deleted": ""} {
		if got := carriedSkillOptions(TurnOptions{SkillID: id, SkillCarried: true}, snapshot); got.SkillID != want || got.SkillCarried != (want != "") {
			t.Errorf("%s: %q, carried %v", id, got.SkillID, got.SkillCarried)
		}
		if got := carriedSkillOptions(TurnOptions{SkillID: id}, snapshot).SkillID; got != id {
			t.Errorf("%s picked for the turn: %q", id, got)
		}
	}
	if got := carriedSkillOptions(TurnOptions{SkillID: "howto", SkillCarried: true}, nil).SkillID; got != "" {
		t.Errorf("without a configuration: %q", got)
	}
}
