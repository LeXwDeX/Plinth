package generationtool

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

func textModel1447(id string, maximum int, features ...string) generation.Offering {
	return generation.Offering{
		ID: generation.OfferingID("fake/" + id), ModelID: id, ModelName: id, Capability: generation.TextToImage, Enabled: true, Features: features,
		Parameters: []generation.Parameter{{Name: "prompt", Type: "string", Semantic: generation.SemanticPrompt, MaxLength: maximum}},
	}
}

func modelIDs1447(offerings []generation.Offering) string {
	var ids []string
	for _, offering := range offerings {
		ids = append(ids, offering.ModelID)
	}
	return strings.Join(ids, " ")
}

// #1447: a call no layer named a model for goes to a model that takes its style
// Skill and holds it; a call without one, with an instruction Skill or with no
// such model keeps every candidate.
func TestUnnamedModelNarrowsToTheOnesThatHoldTheStyleSkill1447(t *testing.T) {
	executor, refine, configuration := skillChoiceRig(t)
	feature := executor.chat.Skills.Feature
	all := []generation.Offering{textModel1447("plain", 0), textModel1447("small", 20, feature), textModel1447("large", 5000, feature)}
	for name, test := range map[string]struct {
		skill string
		from  []generation.Offering
		want  string
	}{
		"style Skill":       {watercolorID, all, "large"},
		"no Skill":          {"", all, "plain small large"},
		"instruction Skill": {howtoID, all, "plain small large"},
		"none takes it":     {watercolorID, all[:2], "plain small"},
	} {
		command := skillCommand(refine, configuration, test.skill, map[string]any{"prompt": "a cat"})
		if got := modelIDs1447(executor.callParameterOfferings(command, test.from, modelInput{})); got != test.want {
			t.Errorf("%s: candidates = %q, want %q", name, got, test.want)
		}
	}
}

// #1447: a prompt over the model's limit with its style Skill in it is refused
// with the numbers and the models that hold it; the instruction and Skill-less
// calls keep prompt_report's own rule.
func TestStyleSkillOverTheLimitNamesTheModelsThatHoldIt1447(t *testing.T) {
	executor, refine, configuration := skillChoiceRig(t)
	feature := executor.chat.Skills.Feature
	small := textModel1447("small", 100, feature)
	executor.gateway = &choiceTestGateway{offerings: []generation.Offering{small, textModel1447("large", 5000, feature), textModel1447("plain", 0)}}
	command := skillCommand(refine, configuration, watercolorID, map[string]any{"prompt": "a cat"})
	refusal := executor.styleSkillTooLong(command, small, generation.TextToImage, strings.Repeat("字", 130))
	for _, part := range []string{"水彩", "130", "100", "30", "large"} {
		if !strings.Contains(refusal, part) {
			t.Errorf("refusal lacks %q: %s", part, refusal)
		}
	}
	if strings.Contains(refusal, "plain") || strings.Contains(refusal, "{") {
		t.Errorf("refusal = %s", refusal)
	}
	if got := executor.styleSkillTooLong(command, small, generation.TextToImage, strings.Repeat("字", 100)); got != "" {
		t.Errorf("a prompt at the limit is refused: %s", got)
	}
	none := skillCommand(refine, configuration, "", map[string]any{"prompt": "a cat"})
	if got := executor.styleSkillTooLong(none, small, generation.TextToImage, strings.Repeat("字", 130)); got != "" {
		t.Errorf("a call without a Skill is refused as one: %s", got)
	}
	// A custom Catalog without the new texts still gets a readable refusal.
	executor.chat.Skills.Directory.Messages.TooLong, executor.chat.Skills.Directory.Messages.TooLongModels = "", ""
	if got := executor.styleSkillTooLong(command, small, generation.TextToImage, strings.Repeat("字", 130)); !strings.Contains(got, "130") || strings.Contains(got, "{") {
		t.Errorf("without the Schema text: %s", got)
	}
}
