package catalog_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #549: one option of a direction card does one thing. The shipped next-step
// kind declares the step an option may name and the two refusals the server
// returns, ask_choice offers one step object per option, and the Agent is told
// the rule once, in the tool description, plus what to do after the answer, in
// the answer template.
func TestShippedNextStepOptionDoesOneThing(t *testing.T) {
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := loaded.Application()
	if app.Revision < "2026-11-26.10.40" {
		t.Fatalf("revision = %q, want 2026-11-26.10.40 or later", app.Revision)
	}
	kind := nextStepKind(&app)
	if kind.Step == nil || !strings.Contains(kind.Step.OneStepRefusal, "一件事") ||
		!strings.Contains(kind.Step.UnchosenRefusal, "{tool}") || !strings.Contains(kind.Step.UnchosenRefusal, "ask_choice") {
		t.Fatalf("next_step.step = %+v", kind.Step)
	}
	english := app.Localization.Bundles["en"].Fields
	for _, field := range []string{"one_step_refusal", "unchosen_refusal"} {
		if text := english["chat.choice.kinds[id=next_step].step."+field]; !strings.Contains(strings.ToLower(text), "one") {
			t.Errorf("english %s = %q", field, text)
		}
	}
	// After the answer the Agent does the chosen thing once and stops.
	for _, want := range []string{"only that one", "stop", "new card"} {
		if !strings.Contains(kind.AnswerTemplate, want) {
			t.Errorf("answer_template lacks %q: %q", want, kind.AnswerTemplate)
		}
	}
	if strings.Contains(kind.AnswerTemplate, "Continue now with exactly that direction") {
		t.Errorf("answer_template still sends the Agent on without a stop: %q", kind.AnswerTemplate)
	}
	var ask catalog.ChatAgentToolSchema
	for _, tool := range app.Chat.AgentTools {
		if tool.Name == "ask_choice" {
			ask = tool
		}
	}
	for _, want := range []string{"exactly one action", "propose_production_plan", "step"} {
		if !strings.Contains(ask.Description, want) {
			t.Errorf("ask_choice description lacks %q", want)
		}
	}
	// No example of a multi-step route survives in the card wording.
	for _, text := range []string{ask.Description, kind.AnswerTemplate, kind.PendingTemplate, kind.Message} {
		for _, forbidden := range []string{"then retexture", "多步路线", "再按参考图"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("card wording still shows a multi-step route %q", forbidden)
			}
		}
	}
	var parameters struct {
		Properties struct {
			Options struct {
				Items struct {
					Properties struct {
						Step struct {
							Type       string `json:"type"`
							Properties struct {
								Tool       struct{ Type string } `json:"tool"`
								Capability struct{ Type string } `json:"capability"`
							} `json:"properties"`
						} `json:"step"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"options"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(ask.Parameters, &parameters); err != nil {
		t.Fatal(err)
	}
	step := parameters.Properties.Options.Items.Properties.Step
	if step.Type != "object" || step.Properties.Tool.Type != "string" || step.Properties.Capability.Type != "string" {
		t.Fatalf("ask_choice.options.step = %+v", step)
	}
}

// #549: the Schema refuses a step declaration the runtime could not carry out.
func TestNextStepStepDeclarationRejectsDrift(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*catalog.ApplicationSchema)
	}{
		{"step on a kind with a target tool", func(a *catalog.ApplicationSchema) {
			for index := range a.Chat.Choice.Kinds {
				if a.Chat.Choice.Kinds[index].ID == "direction" {
					a.Chat.Choice.Kinds[index].Step = &catalog.ChatChoiceStepSchema{OneStepRefusal: "x", UnchosenRefusal: "y"}
				}
			}
		}},
		{"step without its refusals", func(a *catalog.ApplicationSchema) {
			nextStepKind(a).Step = &catalog.ChatChoiceStepSchema{OneStepRefusal: "只能做一件事"}
		}},
		{"ask_choice loses the step parameter", func(a *catalog.ApplicationSchema) {
			for index := range a.Chat.AgentTools {
				if a.Chat.AgentTools[index].Name == "ask_choice" {
					a.Chat.AgentTools[index].Parameters = json.RawMessage(strings.Replace(
						string(a.Chat.AgentTools[index].Parameters), `"step": {`, `"renamed_step": {`, 1))
				}
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			loaded, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			app := loaded.Application()
			if nextStepKind(&app).Step == nil {
				t.Fatal("the shipped next_step kind declares no step")
			}
			tc.mutate(&app)
			if err := catalog.ValidateApplicationSchema(app); err == nil {
				t.Fatal("invalid step declaration accepted")
			}
		})
	}
}

// #1202: the shipped next-step kind hands a card without any step back once:
// the wording names the missing part, says that an unpaid card opens on the
// next call, and rules out drawing directly or listing the options as text.
func TestShippedNextStepCorrectsACardWithoutSteps_1202(t *testing.T) {
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := loaded.Application()
	english := app.Localization.Bundles["en"].Fields["chat.choice.kinds[id=next_step].step.missing_step_correction"]
	for text, wants := range map[string][]string{
		nextStepKind(&app).Step.MissingStepCorrection: {"还没有打开", "step", "tool", "capability", "ask_choice", "原样再调用一次", "不要改成直接生成", "不要用文字列出选项"},
		english: {"not open", "step", "tool", "capability", "ask_choice", "same arguments", "Do not generate directly", "as text"},
	} {
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("correction lacks %q: %q", want, text)
			}
		}
	}
	// A Catalog written before the field still loads.
	nextStepKind(&app).Step.MissingStepCorrection = ""
	delete(app.Localization.Bundles["en"].Fields, "chat.choice.kinds[id=next_step].step.missing_step_correction")
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Fatalf("a kind without the correction is refused: %v", err)
	}
}

// #1361, #1362: ask_choice offers the model of a step, and the shipped
// next-step kind words the corrections that follow from it in both
// languages.
func TestShippedNextStepNamesTheModelOfAStep_1361(t *testing.T) {
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := loaded.Application()
	for _, tool := range app.Chat.AgentTools {
		if tool.Name != "ask_choice" {
			continue
		}
		for _, want := range []string{`"model": {`, "names a model or service", "list_offerings", "offering_id", "convert_model_format use the offering_id", "not choosing for the person"} {
			if !strings.Contains(string(tool.Parameters), want) {
				t.Errorf("ask_choice.options.step.model lacks %q", want)
			}
		}
	}
	const field = "chat.choice.kinds[id=next_step].step."
	english := app.Localization.Bundles["en"].Fields
	step := nextStepKind(&app).Step
	for text, wants := range map[string][]string{
		step.MissingModelCorrection:                 {"还没有打开", "{options}", "step.model", "list_offerings", "offering_id", "原样再调用一次", "不要改成直接生成"},
		english[field+"missing_model_correction"]:   {"not open yet", "{options}", "step.model", "list_offerings", "offering_id", "same arguments", "Do not generate directly"},
		step.MissingServiceCorrection:               {"还没有打开", "{options}", "step.model", "next_steps", "offering_id", "原样再调用一次", "不要改成直接加工"},
		english[field+"missing_service_correction"]: {"not open yet", "{options}", "step.model", "next_steps", "offering_id", "same arguments", "Do not run the step directly"},
		step.MismatchCorrection:                     {"没有提交 {tool}", "没有扣费", "{option}", "{step}", "不用再问用户", "本回复", "step.model", "{offering}", "参数的加价也算在内", "四种情况"},
		english[field+"mismatch_correction"]:        {"{tool} was not submitted", "nothing was charged", "{option}", "{step}", "Do not ask the person again", "in this reply", "step.model", "{offering}", "what its parameters add counts", "four cases"},
		nextStepKind(&app).AnswerTemplate:           {"step's model"},
		// A typed pick has no server scope: only this text keeps its model.
		nextStepKind(&app).PendingTemplate: {"step's model", "offering_id"},
	} {
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("wording lacks %q: %q", want, text)
			}
		}
	}
	// A Catalog written before the two texts still loads.
	step.MissingModelCorrection, step.MissingServiceCorrection, step.MismatchCorrection = "", "", ""
	delete(english, field+"missing_model_correction")
	delete(english, field+"missing_service_correction")
	delete(english, field+"mismatch_correction")
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Fatalf("a kind without the corrections is refused: %v", err)
	}
}
