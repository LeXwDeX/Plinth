package chat_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/harness/resolve"
)

// #1361: an option that said "Meshy 7.1, 30 Meshy credits" showed 110 Tripo
// credits, the price of the session's current model. The option names the
// model in its step and the card shows the server's quote of that model (40 at
// its defaults: 30 plus 8K textures and Ultra geometry).

const missingModel1361 = "选择卡还没有打开：选项 {options} 提到了别的模型。"

func modelKind1361() catalog.ChatChoiceKindSchema {
	kind := oneStepNextStepKind()
	kind.Step.MissingModelCorrection = missingModel1361
	kind.Actions = []string{"switch_operation", "clear_operation", "continue_on_canvas"} // as shipped
	return kind
}

func openModelService1361(t *testing.T, unavailable ...generation.OfferingID) (*chat.Service, context.Context) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	service, ctx := openOneStepServiceWith(t, func(config *chat.ServiceConfig) {
		config.ChoiceKinds = []catalog.ChatChoiceKindSchema{modelKind1361()}
		config.HarnessOperations = product.Application().Chat.Harness.Operations
		config.ChoiceStepTools = map[string][]string{
			"create_model_3d_from_views": {"image-to-3d"},
			"refine_image":               {"image-to-image", "text-to-image"},
			"create_model_3d":            {"text-to-3d"},
			"retexture_model":            {"retexture"},
			"convert_model_as":           {"format-conversion"},
		}
	})
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget:            shippedBudgetSchema(t),
		Offerings:         func() []generation.Offering { return product.List("") },
		OfferingAvailable: func(id generation.OfferingID) bool { return !slices.Contains(unavailable, id) },
		Usage:             product.Application().Chat.Model3DUsage,
		Image2D:           product.Application().Chat.Image2DUsage,
		Store:             promptBudgetStore{},
		StepModels: func(tool, capability string) []string {
			var models []string
			for _, offering := range product.List(generation.Capability(capability)) {
				if !offering.Enabled || slices.Contains(unavailable, offering.ID) {
					continue
				}
				switch tool {
				case "refine_image", "create_model_3d":
					models = append(models, offering.ModelID)
				case "retexture_model":
					models = append(models, string(offering.ID))
				}
			}
			return models
		},
	})
	return service, ctx
}

func modelCard1361(label string, step chat.ChoiceStep) chat.AskChoiceArguments {
	return chat.AskChoiceArguments{Kind: "next_step", Options: []chat.ChoiceOptionInput{
		{ID: "again", Label: label, Steps: []chat.ChoiceStep{step}}, {ID: "keep", Label: "先不做"}}}
}

// gameBrief is the session of the report: its purpose recommends Tripo P2.
func gameBrief1361() chat.TurnOptions {
	return chat.TurnOptions{CreativeDomain: string(generation.DomainModel3D),
		ProductionBrief: chat.ProductionBrief{"purpose": json.RawMessage(`"game_character"`)}}
}

func TestTheCardShowsThePriceOfTheNamedModel_1361(t *testing.T) {
	for _, tc := range []struct {
		name, model, stored, unit, amount string
		tool, capability                  string
	}{
		{"no model: the session's own", "", "", "tripo.credit", "110", "create_model_3d", "text-to-3d"},
		{"model id", "meshy-7.5", "meshy-7.5", "meshy.credit", "40", "create_model_3d", "text-to-3d"},
		{"Offering ID", "meshy/meshy-7.5/text-to-3d", "meshy-7.5", "meshy.credit", "40", "create_model_3d", "text-to-3d"},
		{"provider and model", "meshy/meshy-t2.5", "meshy-t2.5", "meshy.credit", "15", "create_model_3d", "text-to-3d"},
		{"a service by its Offering ID", "tripo/processing/texture", "tripo/processing/texture", "tripo.credit", "", "retexture_model", "retexture"},
		{"a service by its model id", "tripo-texture", "tripo/processing/texture", "tripo.credit", "", "retexture_model", "retexture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, ctx := openModelService1361(t)
			command := oneStepCommand("turn-1")
			command.Options = gameBrief1361()
			result, err := service.AskChoice(ctx, command, modelKind1361(),
				modelCard1361("再出一版", chat.ChoiceStep{Tool: tc.tool, Capability: tc.capability, Model: tc.model}))
			if err != nil || result.Error != "" || !result.ChoiceOpened {
				t.Fatalf("card = %+v %v", result, err)
			}
			// Read back from the store, as the answer turn does.
			option := storedCards1202(t, service)[0].Options[0]
			if option.Step == nil || option.Step.Model != tc.stored || option.NativeQuote == nil || option.NativeQuote.Unit != tc.unit ||
				(tc.amount != "" && option.NativeQuote.TotalAmount != tc.amount) {
				t.Fatalf("option = %+v step=%+v quote=%+v", option, option.Step, option.NativeQuote)
			}
			if tc.stored != "" && !strings.Contains(result.AgentContent, `"model":"`+tc.stored+`"`) {
				t.Fatalf("the Agent does not read the model back: %s", result.AgentContent)
			}
		})
	}
}

// A model the option cannot run is refused with the reason and no card is
// stored; the card never falls back to another model's price.
func TestAnOptionWithAModelItCannotRunIsRefused_1361(t *testing.T) {
	locked := gameBrief1361()
	locked.ExplicitModel3D = "tripo-p2-text"
	fixed := gameBrief1361()
	fixed.Harness = &resolve.Snapshot{Selection: harness.Selection{OperationID: "text-to-3d", OfferingID: "tripo/tripo-p2/text-to-3d"}}
	create := chat.ChoiceStep{Tool: "create_model_3d", Capability: "text-to-3d", Model: "meshy-7.5"}
	unknown, wrongStep, noModels := create, create, create
	unknown.Model = "meshy-99"
	wrongStep.Model = "nano-banana-pro"
	noModels.Tool, noModels.Capability = "convert_model_as", "format-conversion"
	for _, tc := range []struct {
		name        string
		step        chat.ChoiceStep
		options     chat.TurnOptions
		action      *chat.ChoiceAction
		unavailable generation.OfferingID
		want        string
	}{
		{"unknown", unknown, gameBrief1361(), nil, "", `"meshy-99" is not available`},
		{"a model of another step", wrongStep, gameBrief1361(), nil, "", `"nano-banana-pro" is not available`},
		{"not available now", create, gameBrief1361(), nil, "meshy/meshy-7.5/text-to-3d", `"meshy-7.5" is not available`},
		{"the person locked another", create, locked, nil, "", "the person locked the 3D model to tripo-p2-text"},
		{"a fixed function runs another", create, fixed, nil, "", "the selected function runs tripo/tripo-p2/text-to-3d"},
		{"the tool takes no model", noModels, gameBrief1361(), nil, "", "omit step.model"},
		{"the function stays fixed on the board", create, fixed, &chat.ChoiceAction{Type: "continue_on_canvas"}, "",
			"the selected function runs tripo/tripo-p2/text-to-3d"},
		{"the fixed function cannot run the step", chat.ChoiceStep{Tool: "retexture_model", Capability: "retexture"}, fixed, nil, "",
			"cannot run retexture now"},
		{"the fixed service is not available now", chat.ChoiceStep{Tool: "create_model_3d", Capability: "text-to-3d"}, fixed, nil,
			"tripo/tripo-p2/text-to-3d", "cannot run text-to-3d now"},
		{"switching to a function", chat.ChoiceStep{Tool: "retexture_model", Model: "tripo-texture"}, gameBrief1361(),
			&chat.ChoiceAction{Type: "switch_operation", OperationID: "retexture"}, "", "omit step.model"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, ctx := openModelService1361(t, tc.unavailable)
			command := oneStepCommand("turn-1")
			command.Options = tc.options
			arguments := modelCard1361("再出一版", tc.step)
			arguments.Options[0].Action = tc.action
			result, err := service.AskChoice(ctx, command, modelKind1361(), arguments)
			if err != nil || result.ChoiceOpened || !strings.Contains(result.Error, "choice options invalid") ||
				!strings.Contains(result.Error, tc.want) || len(storedCards1202(t, service)) != 0 {
				t.Fatalf("card = %+v %v; want a refusal with %q", result, err, tc.want)
			}
		})
	}
}

// While a function is fixed the click runs its service, so the card shows that
// price and not the one of the session's own model; clear_operation frees it.
func TestTheCardShowsThePriceOfTheFixedFunction_1361(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action *chat.ChoiceAction
		unit   string
	}{
		{"fixed", nil, "meshy.credit"},
		{"fixed, on the board", &chat.ChoiceAction{Type: "continue_on_canvas"}, "meshy.credit"},
		{"cleared", &chat.ChoiceAction{Type: "clear_operation"}, "tripo.credit"},
	} {
		service, ctx := openModelService1361(t)
		command := oneStepCommand("turn-1")
		command.Options = gameBrief1361()
		command.Options.Harness = &resolve.Snapshot{Selection: harness.Selection{OperationID: "text-to-3d", OfferingID: "meshy/meshy-7.5/text-to-3d"}}
		arguments := modelCard1361("再出一版", chat.ChoiceStep{Tool: "create_model_3d", Capability: "text-to-3d"})
		arguments.Options[0].Action = tc.action
		result, err := service.AskChoice(ctx, command, modelKind1361(), arguments)
		if err != nil || !result.ChoiceOpened {
			t.Fatalf("%s: card = %+v %v", tc.name, result, err)
		}
		if quote := storedCards1202(t, service)[0].Options[0].NativeQuote; quote == nil || quote.Unit != tc.unit {
			t.Errorf("%s: quote = %+v, want %s", tc.name, quote, tc.unit)
		}
	}
}

// A switch to a function that one service runs fixes that service without the
// panel, so the card shows its price even when the session's own model costs
// something else. With several services the person picks one in the panel.
func TestTheCardShowsThePriceOfTheOnlyServiceOfASwitch_1361(t *testing.T) {
	for _, tc := range []struct {
		name, operation string
		unavailable     []generation.OfferingID
		same            generation.OfferingID
	}{
		{"the function takes one model", "multiview-to-3d", nil, "tripo/tripo-v3.1-multiview/image-to-3d"},
		{"one service is available", "retexture", []generation.OfferingID{"meshy/processing/retexture", "hyper3d/texture/local-model"},
			"tripo/processing/texture"},
	} {
		service, ctx := openModelService1361(t, tc.unavailable...)
		command := oneStepCommand("turn-1")
		command.Options = gameBrief1361()
		arguments := modelCard1361("改用这个功能", chat.ChoiceStep{})
		arguments.Options[0].Steps = nil
		arguments.Options[0].Action = &chat.ChoiceAction{Type: "switch_operation", OperationID: tc.operation}
		result, err := service.AskChoice(ctx, command, modelKind1361(), arguments)
		if err != nil || !result.ChoiceOpened {
			t.Fatalf("%s: card = %+v %v", tc.name, result, err)
		}
		product, err := catalog.LoadDefault()
		if err != nil {
			t.Fatal(err)
		}
		offering, _ := product.Get(tc.same)
		want, err := offering.DefaultNativeQuote(nil)
		if err != nil {
			t.Fatal(err)
		}
		quote := storedCards1202(t, service)[0].Options[0].NativeQuote
		if quote == nil || quote.Unit != want.Unit || quote.TotalAmount != want.TotalAmount {
			t.Errorf("%s: quote = %+v, want %+v", tc.name, quote, want)
		}
	}
}

// The text names a model, the step does not: the card goes back to the Agent
// once, before the person could read the wrong price. The second call opens.
func TestACardThatOnlyWritesTheModelIsHandedBackOnce_1361(t *testing.T) {
	service, ctx := openModelService1361(t)
	step := chat.ChoiceStep{Tool: "create_model_3d", Capability: "text-to-3d"}
	arguments := modelCard1361("换 Meshy 7.5 出高细节版", step)
	command := oneStepCommand("turn-1")
	command.Options = gameBrief1361()
	command.Call.Arguments = []byte(`{"kind":"next_step","options":[{"id":"again"}]}`)
	result, err := service.AskChoice(ctx, command, modelKind1361(), arguments)
	if err != nil || result.Error != strings.ReplaceAll(missingModel1361, "{options}", "again (step.model: meshy-7.5)") || !result.NoSubmission ||
		!result.NotFailure || len(storedCards1202(t, service)) != 0 {
		t.Fatalf("first call = %+v %v; want the correction and no card", result, err)
	}
	command.EarlierCalls = []chat.ToolCall{{ID: command.Call.ID, Name: "ask_choice", Arguments: command.Call.Arguments}}
	command.Call.ID = "call-again"
	if result, err = service.AskChoice(ctx, command, modelKind1361(), arguments); err != nil || !result.ChoiceOpened {
		t.Fatalf("unchanged second call = %+v %v; want an open card", result, err)
	}
	// A first call handed back or refused for another reason does not let the
	// wrong price through: the changed second call is still handed back, and a
	// third one opens.
	service, ctx = openModelService1361(t)
	command = oneStepCommand("turn-1")
	command.Options = gameBrief1361()
	command.EarlierCalls = []chat.ToolCall{{ID: "call-0", Name: "ask_choice", Arguments: []byte(`{"kind":"next_step"}`)}}
	command.Call.Arguments = []byte(`{"kind":"next_step","options":[]}`)
	if result, err = service.AskChoice(ctx, command, modelKind1361(), arguments); err != nil || result.ChoiceOpened || !result.NotFailure {
		t.Fatalf("changed second call = %+v %v; want the correction and no card", result, err)
	}
	command.EarlierCalls = append(command.EarlierCalls, chat.ToolCall{ID: command.Call.ID, Name: "ask_choice", Arguments: []byte(`{}`)})
	command.Call.ID = "call-third"
	if result, err = service.AskChoice(ctx, command, modelKind1361(), arguments); err != nil || !result.ChoiceOpened {
		t.Fatalf("third call = %+v %v; want an open card", result, err)
	}
	// An option that also clears the fixed function shows a price too.
	service, ctx = openModelService1361(t)
	cleared := modelCard1361("清空功能选择，换 Meshy 7.5 出高细节版", step)
	cleared.Options[0].Action = &chat.ChoiceAction{Type: "clear_operation"}
	command = oneStepCommand("turn-1")
	command.Options = gameBrief1361()
	if result, err = service.AskChoice(ctx, command, modelKind1361(), cleared); err != nil || result.ChoiceOpened || !result.NotFailure {
		t.Fatalf("option with clear_operation = %+v %v; want the correction and no card", result, err)
	}
	// With the model in the step, with no model in the text, or on a Catalog
	// without the text, the card opens at once.
	named := step
	named.Model = "meshy-7.5"
	for name, open := range map[string]struct {
		kind      catalog.ChatChoiceKindSchema
		arguments chat.AskChoiceArguments
	}{
		"the step names it": {modelKind1361(), modelCard1361("换 Meshy 7.5 出高细节版", named)},
		"no model in it":    {modelKind1361(), modelCard1361("换一个造型再出一版", step)},
		"an old Catalog":    {oneStepNextStepKind(), arguments},
	} {
		service, ctx := openModelService1361(t)
		command := oneStepCommand("turn-1")
		command.Options = gameBrief1361()
		if result, err := service.AskChoice(ctx, command, open.kind, open.arguments); err != nil || !result.ChoiceOpened {
			t.Errorf("%s = %+v %v; want an open card", name, result, err)
		}
	}
}

// refusingOnce1361 answers the first paid call the way the generation tools
// refuse a mismatch: nothing submitted.
type refusingOnce1361 struct {
	stepToolExecutor
	refused bool
}

func (executor *refusingOnce1361) Execute(ctx context.Context, command chat.ToolCommand,
	observe func(chat.ToolObservation) error) (chat.ToolResult, error) {
	if !executor.refused {
		executor.refused = true
		if command.ChoiceScope == nil || command.ChoiceScope.Quote == nil {
			return chat.ToolResult{Error: "the turn is not scoped by the card's price"}, nil
		}
		return chat.ToolResult{AgentContent: "请按卡上的步骤重新调用", NoSubmission: true}, nil
	}
	return executor.stepToolExecutor.Execute(ctx, command, observe)
}

// One click is enough (#1362): the call that did not match the card is
// repeated in the same reply and runs, and only once (#549).
func TestAMismatchedCallIsRepeatedInTheSameReply_1362(t *testing.T) {
	call := func(id string) agents.Completion {
		return agents.Completion{ToolCalls: []agents.ToolCall{{ID: id, Name: "refine_image", Arguments: []byte(`{"prompt":"redraw"}`)}}}
	}
	rig := newOneStepRig(t, nil, call("call-1"), call("call-2"), call("call-3"), agents.Completion{Content: "已重画。"})
	executor := &refusingOnce1361{}
	rig.domain, rig.executor = "image", executor
	step := &chat.ChoiceStep{Tool: "refine_image", Capability: "image-to-image"}
	rig.options = []chat.ChoiceOption{{ID: "redraw", Label: "重画概念图", Step: step, EstimatedCredits: 6, Arguments: json.RawMessage(`{}`)}}
	rig.run(t, "auto", "选择：重画概念图", "redraw", step)
	results := rig.toolResults()
	if !slices.Equal(executor.calls, []string{"refine_image"}) || len(results) != 3 ||
		results[0] != "请按卡上的步骤重新调用" || results[1] != "ran refine_image" || !strings.Contains(results[2], "重画概念图") {
		t.Fatalf("ran %v, results = %q; want one run, on the second call", executor.calls, results)
	}
}
