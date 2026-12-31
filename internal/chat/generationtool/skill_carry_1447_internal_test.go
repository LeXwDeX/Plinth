package generationtool

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func carriedCommand1447(tool catalog.ChatToolSchema, configuration *chat.AgentConfigurationSnapshot) chat.ToolCommand {
	command := skillCommand(tool, configuration, watercolorID, map[string]any{"prompt": "a cat"})
	command.Options.SkillCarried = true
	return command
}

// #1447: a card option that names a step, or a plan, was priced without the
// Skill: the carried Skill does not move that step to another model. A card
// that decided no step leaves the choice open, as in the turn itself.
func TestCarriedStyleSkillKeepsTheDecidedModel1447(t *testing.T) {
	t.Parallel()
	executor, refine, configuration := skillChoiceRig(t)
	all := []generation.Offering{textModel1447("plain", 0), textModel1447("large", 5000, executor.chat.Skills.Feature)}
	for name, test := range map[string]struct {
		edit func(*chat.ToolCommand)
		want string
	}{
		"card step without a model": {func(command *chat.ToolCommand) {
			command.ChoiceScope = &chat.ChoiceScope{Step: &chat.ChoiceStep{Tool: "refine_image"}}
		}, "plain large"},
		"plan":            {func(command *chat.ToolCommand) { command.Options.PlanContinuation = "pb_1" }, "plain large"},
		"nothing decided": {func(command *chat.ToolCommand) { command.ChoiceScope = &chat.ChoiceScope{} }, "large"},
	} {
		command := carriedCommand1447(refine, configuration)
		test.edit(&command)
		command.CarriedStepDecided = executor.carriedStepDecided(context.Background(), command, command.Tool.Execution.Capabilities...)
		if got := modelIDs1447(executor.callParameterOfferings(command, all, modelInput{})); got != test.want {
			t.Errorf("%s: candidates = %q, want %q", name, got, test.want)
		}
	}
}

type budgetMode1447 struct{}

func (budgetMode1447) SessionApprovalMode(context.Context, string, string) (string, error) {
	return approvalpolicy.ModeBudget, nil
}

type activePlan1447 struct {
	executiongrant.ProductionBudgetStore
	plan budget.Plan
}

func (store activePlan1447) ProductionBudgetSummary(context.Context, string, string) (budget.Summary, bool, error) {
	return budget.Summary{State: budget.StateActive, Plan: store.plan}, true, nil
}

// #1447: an active plan beside the turn decides the picture's model only when
// it has a picture step; a plan of 3D steps leaves the choice open.
func TestActivePlanDecidesOnlyTheStepsItHas1447(t *testing.T) {
	t.Parallel()
	executor, refine, configuration := skillChoiceRig(t)
	command := carriedCommand1447(refine, configuration)
	for name, test := range map[string]struct {
		step    budget.PlanStep
		decided bool
	}{
		"3D only":          {budget.PlanStep{Capability: string(generation.ImageTo3D), OfferingID: "model"}, false},
		"picture":          {budget.PlanStep{Capability: string(generation.TextToImage)}, true},
		"picture, a model": {budget.PlanStep{Capability: string(generation.TextToImage), OfferingID: "plain"}, true},
	} {
		executor.grants = &executiongrant.Service{Modes: budgetMode1447{}, Budgets: activePlan1447{plan: budget.Plan{Steps: []budget.PlanStep{test.step}}}}
		if got := executor.carriedStepDecided(context.Background(), command, command.Tool.Execution.Capabilities...); got != test.decided {
			t.Errorf("%s: decided = %v", name, got)
		}
	}
}

// #1447: the carried Skill is left out, with a note, on a model that does not
// take it or whose limit the prompt with it is over. A Skill the Agent named
// itself keeps its refusal.
func TestCarriedStyleSkillIsLeftOutWhereItDoesNotFit1447(t *testing.T) {
	t.Parallel()
	executor, refine, configuration := skillChoiceRig(t)
	feature := executor.chat.Skills.Feature
	command, skill := executor.resolveCallSkill(carriedCommand1447(refine, configuration))
	for name, test := range map[string]struct {
		offering generation.Offering
		fits     bool
	}{
		"takes it": {textModel1447("large", 5000, feature), true},
		"no limit": {textModel1447("open", 0, feature), true},
		"too long": {textModel1447("small", 100, feature), false},
		"no Skill": {textModel1447("plain", 0), false},
	} {
		if got := executor.carriedSkillFits(command, test.offering, generation.TextToImage, "a cat"); got != test.fits {
			t.Errorf("%s: fits = %v", name, got)
		}
	}
	if !carriesStyleSkill(command, skill) {
		t.Fatalf("the carried Skill is not known as one: %+v", skill)
	}
	left := skill
	executor.leaveCarriedSkill(command, &left, textModel1447(`plain`, 0))
	if left.Used != nil || left.Refusal != "" || !strings.Contains(left.Note, "水彩") || !strings.Contains(left.Note, "plain") || strings.Contains(left.Note, "{") {
		t.Fatalf("left out = %+v", left)
	}
	executor.chat.Skills.Directory.Messages.CarriedNotApplied = "" // a custom Catalog without the text
	left = skill
	if executor.leaveCarriedSkill(command, &left, textModel1447("plain", 0)); !strings.Contains(left.Note, "水彩") || strings.Contains(left.Note, "{") {
		t.Fatalf("without the Schema text: %q", left.Note)
	}
	named := skillCommand(refine, configuration, "", map[string]any{"prompt": "a cat", "skill": slugOf(t, configuration, watercolorID)})
	named.Options.SkillCarried = true
	if resolved, byAgent := executor.resolveCallSkill(named); byAgent.Used == nil || carriesStyleSkill(resolved, byAgent) {
		t.Fatalf("a Skill the Agent named counts as carried: %+v", byAgent)
	}
}

// #1447: the Skill's quality is applied to a decided step only while the step
// costs the same with it.
func TestCarriedStyleSkillNeverChangesThePrice1447(t *testing.T) {
	t.Parallel()
	executor, refine, configuration := skillChoiceRig(t)
	command := carriedCommand1447(refine, configuration)
	offering := pricedByQuality1447(executor)
	overrides := executor.chat.Skills.Execution.ParameterOverrides
	if executor.overridesKeepPrice(context.Background(), command, offering, nil, overrides) {
		t.Fatal("quality raises the price and is applied all the same")
	}
	offering.NativePricing.Components = nil
	if !executor.overridesKeepPrice(context.Background(), command, offering, nil, overrides) {
		t.Fatal("a price that does not read quality counts as changed")
	}
}

// submitGateway1447 keeps what would go to the generation kernel.
type submitGateway1447 struct {
	approvalGateway
	submitted []generation.PrepareInputCommand
}

func (gateway *submitGateway1447) PrepareInput(_ context.Context, command generation.PrepareInputCommand) (generation.PreparedInput, error) {
	gateway.submitted = append(gateway.submitted, command)
	return generation.PreparedInput{}, errors.New("not submitted by this test")
}

type noOperation1447 struct{ OperationStore }

func (noOperation1447) LoadAgentOperation(context.Context, string, string, string, string) (Operation, error) {
	return Operation{}, ErrOperationNotFound
}

// withGrants1447 makes the executor prepare its steps for an approval.
func withGrants1447(executor *Executor, gateway Gateway, operations OperationStore) {
	executor.gateway, executor.operations, executor.logger = gateway, operations, slog.New(slog.DiscardHandler)
	executor.grants = &executiongrant.Service{Grants: struct{ executiongrant.Repository }{}}
	executor.stopRequested = func(context.Context, string, string, string) (bool, error) { return false, nil }
}

// The step of an approved plan goes to the kernel with the Skill's text and
// without its dearer quality; a Skill picked for the turn sets the quality.
func TestCarriedStyleSkillSubmitsAtTheDecidedPrice1447(t *testing.T) {
	t.Parallel()
	for _, carried := range []bool{true, false} {
		executor, refine, configuration := skillChoiceRig(t)
		gateway := &submitGateway1447{approvalGateway: approvalGateway{offering: pricedByQuality1447(executor)}}
		withGrants1447(executor, gateway, noOperation1447{})
		command := carriedCommand1447(refine, configuration)
		command.Options.SkillCarried = carried
		if carried {
			command.Options.PlanContinuation = "pb_1"
		}
		result, err := executor.Execute(context.Background(), command, func(chat.ToolObservation) error { return nil })
		if len(gateway.submitted) != 1 {
			t.Fatalf("carried = %v: %d submissions, %+v, %v", carried, len(gateway.submitted), result, err)
		}
		input, _ := json.Marshal(gateway.submitted[0].Input)
		if !strings.Contains(string(input), "柔和的水彩笔触") || strings.Contains(string(input), `"max"`) == carried {
			t.Errorf("carried = %v: input = %s", carried, input)
		}
	}
}

// #1447: only a model the person decided on runs without the carried Skill. One
// the Agent names by itself, where the card left the model open, is refused as
// in the turn the Skill was picked for: no picture without the style is paid for.
func TestCarriedStyleSkillRefusesAModelOnlyTheAgentNamed1447(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		edit      func(*chat.ToolCommand)
		submitted int
	}{
		"the Agent's own model": {func(*chat.ToolCommand) {}, 0},
		"the person's lock":     {func(command *chat.ToolCommand) { command.Options.ExplicitModelImage = "plain" }, 1},
		"an approved plan":      {func(command *chat.ToolCommand) { command.Options.PlanContinuation = "pb_1" }, 1},
	} {
		executor, refine, configuration := skillChoiceRig(t)
		gateway := &submitGateway1447{approvalGateway: approvalGateway{offering: textModel1447("plain", 0)}}
		withGrants1447(executor, gateway, noOperation1447{})
		command := carriedCommand1447(refine, configuration)
		command.Call.Arguments = json.RawMessage(`{"prompt":"a cat","model":"plain"}`)
		test.edit(&command)
		result, _ := executor.Execute(context.Background(), command, func(chat.ToolObservation) error { return nil })
		if len(gateway.submitted) != test.submitted || !result.NoSubmission {
			t.Errorf("%s: %d submissions, want %d: %+v", name, len(gateway.submitted), test.submitted, result)
		}
		if refused := strings.Contains(result.AgentContent+result.Error, "水彩"); refused != (test.submitted == 0) {
			t.Errorf("%s: refused for the Skill = %v: %+v", name, refused, result)
		}
	}
}

// #1447: a plan beside the turn decides the models it allows. The Agent's own
// model outside its pins is refused, and a plan with only the tool's other
// capability leaves the choice to the models that take the Skill.
func TestActivePlanDecidesOnlyTheModelsItAllows1447(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		step      budget.PlanStep
		named     string
		submitted string
	}{
		"the plan's model":             {budget.PlanStep{Capability: string(generation.TextToImage), OfferingID: "fake/plain"}, "plain", "fake/plain"},
		"a model outside the plan":     {budget.PlanStep{Capability: string(generation.TextToImage), OfferingID: "fake/large"}, "plain", ""},
		"the plan's, none named":       {budget.PlanStep{Capability: string(generation.TextToImage), OfferingID: "fake/large"}, "", "fake/large"},
		"an edit planned, a new image": {budget.PlanStep{Capability: string(generation.ImageToImage), OfferingID: "fake/plain"}, "", "fake/large"},
	} {
		executor, refine, configuration := skillChoiceRig(t)
		gateway := &planGateway1447{offerings: []generation.Offering{textModel1447("plain", 0), textModel1447("large", 5000, executor.chat.Skills.Feature)}}
		withGrants1447(executor, gateway, noOperation1447{})
		executor.grants.Modes, executor.grants.Budgets = budgetMode1447{}, activePlan1447{plan: budget.Plan{Steps: []budget.PlanStep{test.step}}}
		command := carriedCommand1447(refine, configuration)
		if test.named != "" {
			command.Call.Arguments = json.RawMessage(`{"prompt":"a cat","model":"` + test.named + `"}`)
		}
		result, _ := executor.Execute(context.Background(), command, func(chat.ToolObservation) error { return nil })
		got := ""
		for _, submitted := range gateway.submitted {
			got += string(submitted.OfferingID)
		}
		if got != test.submitted {
			t.Errorf("%s: submitted on %q, want %q: %+v", name, got, test.submitted, result)
		}
	}
}

// #1447: the approval card and the finished reply name the same chooser. The
// purpose's first model takes no Skill, so its second one ran, beside a plan
// that has only the tool's other capability or fixes that second model.
func TestTheModelBesideAPlanIsStillThePurposes1447(t *testing.T) {
	t.Parallel()
	for name, step := range map[string]budget.PlanStep{
		"an edit planned":  {Capability: string(generation.ImageToImage), OfferingID: "fake/plain"},
		"the plan's model": {Capability: string(generation.TextToImage), OfferingID: "fake/large"},
	} {
		executor, refine, configuration := skillChoiceRig(t)
		gateway := &planGateway1447{offerings: []generation.Offering{textModel1447("plain", 0), textModel1447("large", 5000, executor.chat.Skills.Feature)}}
		withGrants1447(executor, gateway, noOperation1447{})
		executor.grants.Modes, executor.grants.Budgets = budgetMode1447{}, activePlan1447{plan: budget.Plan{Steps: []budget.PlanStep{step}}}
		usage := &executor.chat.Image2DUsage
		usage.Profiles = slices.Clone(usage.Profiles)
		for index := range usage.Profiles {
			usage.Profiles[index].RecommendedOfferings = map[string][]string{string(generation.TextToImage): {"fake/plain", "fake/large"}}
		}
		command := carriedCommand1447(refine, configuration)
		_, _ = executor.Execute(context.Background(), command, func(chat.ToolObservation) error { return nil })
		if len(gateway.submitted) != 1 || gateway.submitted[0].OfferingID != "fake/large" || gateway.submitted[0].ModelChoice == nil ||
			gateway.submitted[0].ModelChoice.Source != "profile" {
			t.Errorf("%s: submitted = %+v", name, gateway.submitted)
		}
		// The resumed call reads its Task back with the flag Execute sets at first.
		command.CarriedStepDecided = executor.carriedStepDecided(context.Background(), command, command.Tool.Execution.Capabilities...)
		if choice := executor.modelChoiceFor(context.Background(), command, gateway.offerings[1], json.RawMessage(`{}`)); choice == nil || choice.Source != "profile" {
			t.Errorf("%s: read back = %+v", name, choice)
		}
	}
}

type answeredCards1447 struct {
	chat.ChoiceStore
	cards []chat.Choice
}

func (store answeredCards1447) ListChoices(context.Context, string, string, int) ([]chat.Choice, error) {
	return store.cards, nil
}

// #1447: a direction card names no step, but the arguments of the option the
// person picked may name the model. That model is theirs: the step runs on it
// without the Skill. Another model the Agent names is still refused.
func TestCarriedStyleSkillKeepsTheModelOfTheAnsweredOption1447(t *testing.T) {
	t.Parallel()
	for named, want := range map[string]int{"plain": 1, "other": 0} {
		executor, refine, configuration := skillChoiceRig(t)
		gateway := &planGateway1447{offerings: []generation.Offering{textModel1447("plain", 0), textModel1447("other", 0), textModel1447("large", 5000, executor.chat.Skills.Feature)}}
		withGrants1447(executor, gateway, noOperation1447{})
		executor.SetChoices(answeredCards1447{cards: []chat.Choice{{ID: "card", Kind: "concept_direction", ToolName: refine.Name, State: chat.ChoiceAnswered,
			AnswerSource: chat.ChoiceAnsweredOnCard, AnswerMessageID: "answer", AnswerOptionID: "a",
			Options: []chat.ChoiceOption{{ID: "a", Arguments: json.RawMessage(`{"prompt":"a cat","model":"plain"}`)}}}}})
		command := carriedCommand1447(refine, configuration)
		command.History = []chat.Message{{ID: "answer", Role: executor.chat.Roles.User, Content: "a"}}
		command.Call.Arguments = json.RawMessage(`{"prompt":"a cat","model":"` + named + `"}`)
		result, _ := executor.Execute(context.Background(), command, func(chat.ToolObservation) error { return nil })
		if len(gateway.submitted) != want {
			t.Errorf("%s: %d submissions, want %d: %+v", named, len(gateway.submitted), want, result)
		}
	}
}

type preparedCalls1447 struct {
	OperationStore
	prepared map[string]bool
}

func (store preparedCalls1447) LoadAgentOperation(_ context.Context, _, _, _, call string) (Operation, error) {
	if store.prepared[call] {
		return Operation{}, nil
	}
	return Operation{}, ErrOperationNotFound
}

// #1447: a sketch refused before it was prepared (the carried Skill does not
// fit the model the Agent named) drew nothing, so the Agent can still draw it
// on another model in the same reply. One the person declined keeps its place.
func TestARefusedSketchTakesNoPlaceInTheCount1447(t *testing.T) {
	t.Parallel()
	executor, _, _ := skillChoiceRig(t)
	withGrants1447(executor, &submitGateway1447{}, preparedCalls1447{prepared: map[string]bool{"declined": true}})
	concept := &executor.chat.ConceptDirections
	concept.Enabled, concept.SketchTool, concept.MaxCount = true, "create_concept_sketch", 1
	for call, limited := range map[string]bool{"refused": false, "declined": true} {
		command := chat.ToolCommand{Tool: catalog.ChatToolSchema{Name: concept.SketchTool}, EarlierCalls: []chat.ToolCall{{ID: call, Name: concept.SketchTool}}}
		if got := executor.conceptSketchLimit(context.Background(), command) != ""; got != limited {
			t.Errorf("%s: limited = %v", call, got)
		}
	}
}

// planGateway1447 lists several models.
type planGateway1447 struct {
	submitGateway1447
	offerings []generation.Offering
}

func (gateway *planGateway1447) Offerings(generation.Capability) []generation.Offering {
	return gateway.offerings
}

func pricedByQuality1447(executor *Executor) generation.Offering {
	offering := textModel1447("priced", 5000, executor.chat.Skills.Feature)
	offering.Parameters = append(offering.Parameters, generation.Parameter{Name: "quality", Type: "string", Semantic: generation.SemanticQuality,
		Default: json.RawMessage(`"low"`), Options: []generation.ParameterOption{{Value: "low"}, {Value: "max"}}})
	offering.NativePricing = &schema.NativePricing{Version: 1, Unit: "x.credit", UnitLabel: "x", BaseAmount: "5",
		Components: []schema.NativePriceComponent{{ID: "max", Label: "max", Amount: "9",
			When: &schema.ParameterCondition{Parameter: "quality", Operator: "equals", Value: json.RawMessage(`"max"`)}}}}
	return offering
}

type storedOperation1447 struct{ OperationStore }

func (storedOperation1447) LoadAgentOperation(context.Context, string, string, string, string) (Operation, error) {
	return Operation{OwnerID: "owner", PreparedInputID: "prepared"}, nil
}

// #1447: a call that resumes says what its first run did, and fingerprints alike.
func TestResumedCallKnowsWhetherTheCarriedSkillWasApplied1447(t *testing.T) {
	t.Parallel()
	executor, refine, configuration := skillChoiceRig(t)
	offering := textModel1447("plain", 0)
	gateway := &approvalGateway{offering: offering, prepared: generation.PreparedInput{OfferingID: offering.ID, Capability: offering.Capability}}
	withGrants1447(executor, gateway, storedOperation1447{})
	for _, applied := range []bool{false, true} {
		gateway.prepared.SkillChoice = nil
		if applied {
			gateway.prepared.SkillChoice = &generation.SkillChoice{ID: watercolorID}
		}
		command, skill := executor.resolveCallSkill(carriedCommand1447(refine, configuration))
		executor.restoreCarriedSkill(context.Background(), command, &skill)
		if (skill.Used != nil) != applied || (skill.Note == "") != applied || command.Options.SkillID != watercolorID {
			t.Errorf("applied = %v: %+v", applied, skill)
		}
	}
	// The model was disabled before the call resumed: the step still ran without the Skill.
	gateway.prepared.SkillChoice, gateway.offering = nil, textModel1447("another", 0)
	command, skill := executor.resolveCallSkill(carriedCommand1447(refine, configuration))
	if executor.restoreCarriedSkill(context.Background(), command, &skill); skill.Used != nil || !strings.Contains(skill.Note, string(offering.ID)) {
		t.Errorf("model no longer listed: %+v", skill)
	}
}
