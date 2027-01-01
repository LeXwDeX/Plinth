package generationtool_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/harness/resolve"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1376: the cards the Agent really opened on dev-test with a Tripo model
// selected, from ask_choice to the submission: the shipped card kind and texts,
// the shipped tools and services, and the stored card's own step and price.

type cardFlow1376 struct {
	*processingHarness
	repo  *sqlite.Repository
	card  *chat.Service
	calls []chat.ToolCall
	// ran are the calls of the turn that answers the card, as they are stored.
	ran []chat.ToolCall
	// options are the turn's own (the selected model, a fixed function).
	options chat.TurnOptions
	// picked are those of the turn that answers the card (#1378).
	picked  chat.TurnOptions
	history []chat.Message
	// made is what this reply produced before the card.
	made chat.Message
	// asked counts the questions the card put to the service rule.
	asked int
	// pictures are those of the message that answers the card (#1378).
	pictures []string
	// bothShapes adds the edit of a picture as another option (#1378).
	bothShapes bool
	// cardCalls numbers the ask_choice calls.
	cardCalls int
}

func newCardFlow1376(t *testing.T) *cardFlow1376 {
	t.Helper()
	h, repo := sourceProviderHarness(t, "auto")
	h.gateway.normalize = true // the kernel freezes the quote of the normalized input
	service, err := chat.NewService(chat.ServiceConfig{Repository: repo, ApprovalPolicy: approvalpolicy.New("auto", []string{"auto", "manual"}, h.manual, h.known),
		DefaultTitle: "test", UserRole: "user", AssistantRole: "assistant", PendingContent: "pending",
		StreamActive: "active", StreamDone: "done", StreamError: "error", TurnQueued: "queued", TurnRunning: "running",
		TurnWaitingTask: "waiting_task", TurnDone: "done", TurnError: "error",
		PlaceholderHealing: chat.PlaceholderHealingPolicy{StaleAfter: time.Minute, PromptArgument: "prompt", PromptPreviewCharacters: 20,
			InterruptedMessage: "interrupted", InterruptedPromptTemplate: "interrupted {prompt}"},
		StreamCleanupTTL: time.Minute, SubscriberBufferSize: 8, EventFields: chat.EventFieldPolicy{Type: "type", MessageID: "message_id"},
		EventTypes:        chat.EventTypePolicy{MessageCreated: "message.created"},
		HarnessOperations: h.app.Chat.Harness.Operations,
		ChoiceKinds:       h.app.Chat.Choice.Kinds,
		ChoiceMaxOptions:  h.app.Chat.Choice.MaxOptions,
		ChoiceStepTools: map[string][]string{"retexture_model": {"retexture"}, "process_model": {"remesh", "rigging", "model-split", "model-merge"},
			"convert_model_format": {"format-conversion"}, "create_model_3d": {"text-to-3d"}, "create_model_3d_from_views": {"image-to-3d"}, "refine_image": {"text-to-image", "image-to-image"}}})
	if err != nil {
		t.Fatal(err)
	}
	service.SetChoices(repo, 20)
	flow := &cardFlow1376{processingHarness: h, repo: repo, card: service}
	service.SetProductionPlans(chat.ProductionPlanPolicy{Budget: h.app.Chat.ApprovalPolicy.Budget, Usage: h.app.Chat.Model3DUsage, Image2D: h.app.Chat.Image2DUsage,
		Store:               struct{ chat.ProductionPlanStore }{}, // no card reads a plan
		Offerings:           func() []generation.Offering { return h.gateway.Offerings("") },
		OfferingAvailable:   func(id generation.OfferingID) bool { return h.gateway.OfferingAvailable(id) },
		SourceProviderFirst: chat.SourceProviderCapabilities(h.app.Chat.Tools),
		Multiview:           h.app.Chat.ThreeView.Multiview,
		StepModels: func(_, capability string) []string {
			var ids []string
			for _, offering := range h.gateway.Offerings(generation.Capability(capability)) {
				if offering.Domain == generation.DomainProcessing {
					ids = append(ids, string(offering.ID))
				} else {
					ids = append(ids, offering.ModelID) // as app.choiceStepModels
				}
			}
			return ids
		}})
	service.SetChoiceStepServices(func(ctx context.Context, command chat.ToolCommand, tool, capability, label, description string) chat.ChoiceStepServices {
		flow.asked++
		return h.executor.ChoiceStepServices(ctx, command, tool, capability, label, description)
	})
	service.SetChoiceStepInput(func(ctx context.Context, command chat.ToolCommand, step chat.ChoiceStep, offering generation.Offering) json.RawMessage {
		return h.executor.ChoiceStepInput(ctx, command, step, offering)
	})
	return flow
}

// selected is a flow whose person selected that model.
func selected1376(t *testing.T, task string) *cardFlow1376 {
	flow := newCardFlow1376(t)
	flow.options.Selection = []chat.Attachment{{Kind: chat.AttachmentKindModel, TaskID: task}}
	return flow
}

// ask is one ask_choice call of the reply; options are id, label (with the
// description on a second line), step.model.
func (flow *cardFlow1376) ask(tool, capability string, options ...[3]string) chat.ToolResult {
	flow.t.Helper()
	arguments := chat.AskChoiceArguments{Kind: "next_step"}
	for _, option := range options {
		label, description, _ := strings.Cut(option[1], "\n")
		arguments.Options = append(arguments.Options, chat.ChoiceOptionInput{ID: option[0], Label: label, Description: description,
			Steps: []chat.ChoiceStep{{Tool: tool, Capability: capability, Model: option[2]}}})
	}
	if flow.bothShapes {
		arguments.Options = append(arguments.Options, chat.ChoiceOptionInput{ID: "edit", Label: "在原图上改",
			Steps: []chat.ChoiceStep{{Tool: tool, Capability: "image-to-image"}}})
	}
	raw, err := json.Marshal(options)
	if err != nil {
		flow.t.Fatal(err)
	}
	flow.cardCalls++
	call := agents.ToolCall{ID: fmt.Sprintf("ask-%d", flow.cardCalls), Name: "ask_choice", Arguments: raw}
	result, err := flow.card.AskChoice(context.Background(), chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a",
		AssistantMessageID: "turn-a", Call: call, EarlierCalls: slices.Clone(flow.calls), Options: flow.options, History: flow.history, Turn: flow.made}, flow.kind(), arguments)
	if err != nil {
		flow.t.Fatal(err)
	}
	flow.calls = append(flow.calls, chat.ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments})
	return result
}

// askAgain is the ask_choice of the reply that answered the card: a new reply
// whose earlier calls are the ones the pick made (#1378).
func (flow *cardFlow1376) askAgain(tool, capability string, options ...[3]string) chat.ToolResult {
	flow.t.Helper()
	for _, card := range flow.cards(flow.repo) {
		if card.State != chat.ChoicePending {
			continue
		}
		if _, err := flow.repo.AnswerChoice(context.Background(), "owner-a", "session-a", card.ID,
			chat.ChoiceRecord{OptionID: "a", MessageID: "user-1", Source: chat.ChoiceAnsweredOnCard}); err != nil {
			flow.t.Fatal(err)
		}
	}
	flow.calls = flow.ran
	return flow.ask(tool, capability, options...)
}

// pick runs one call of the Agent after a click on that option of the open
// card, scoped by what the card stored.
func (flow *cardFlow1376) pick(id, callID, arguments string) chat.ToolResult {
	flow.t.Helper()
	option := flow.option(id)
	if option.Step == nil {
		flow.t.Fatalf("the option has no step: %+v", option)
	}
	shown := budget.Legacy(option.EstimatedCredits)
	if quote := option.NativeQuote; quote != nil {
		micros, err := schema.ParseNativeAmount(quote.TotalAmount)
		if err != nil {
			flow.t.Fatal(err)
		}
		shown = budget.Amount{Unit: quote.Unit, UnitLabel: quote.UnitLabel, Micros: micros}
	}
	correction := flow.kind().Step
	// The turn's picture is for the texture services that need one.
	message := chat.Message{ID: "user-1", Role: flow.app.Chat.Roles.User, Content: "选择：" + option.Label, ImageURLs: flow.pictures}
	if flow.tool(option.Step.Tool).Processing != nil {
		message.ImageURLs = []string{"/api/v1/input-assets/style"}
	}
	result, _ := flow.execute(chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: callID, Name: option.Step.Tool, Arguments: []byte(arguments)}, Tool: flow.tool(option.Step.Tool),
		Options: flow.picked,
		ChoiceScope: &chat.ChoiceScope{ChoiceID: "choice-1", OptionID: id, OptionLabel: option.Label, Step: option.Step,
			Quote: &shown, CostHidden: option.NativeQuote == nil && !option.CreditsMetered,
			Refusal: correction.UnchosenRefusal, MismatchCorrection: correction.MismatchCorrection},
		History: []chat.Message{message}})
	flow.ran = append(flow.ran, chat.ToolCall{ID: callID, Name: option.Step.Tool, Arguments: json.RawMessage(arguments), TaskID: result.TaskID, Summary: result.Summary})
	return result
}

func (flow *cardFlow1376) kind() catalog.ChatChoiceKindSchema {
	kinds := flow.app.Chat.Choice.Kinds
	return kinds[slices.IndexFunc(kinds, func(kind catalog.ChatChoiceKindSchema) bool { return kind.ID == "next_step" })]
}

func (flow *cardFlow1376) option(id string) chat.ChoiceOption {
	flow.t.Helper()
	for _, card := range flow.cards(flow.repo) {
		if card.Kind != "next_step" {
			continue
		}
		if option, found := card.Option(id); found {
			return option
		}
	}
	flow.t.Fatalf("no open direction card has the option %s", id)
	return chat.ChoiceOption{}
}

func (flow *cardFlow1376) wantHandedBack(result chat.ToolResult, names ...string) {
	flow.t.Helper()
	if result.ChoiceOpened || !result.NotFailure || len(flow.cards(flow.repo)) != 0 {
		flow.t.Fatalf("result = %+v; want the card handed back to the Agent, unseen by the person", result)
	}
	for _, name := range names {
		if !strings.Contains(result.Error, name) {
			flow.t.Fatalf("the correction does not say %q: %s", name, result.Error)
		}
	}
}

func (flow *cardFlow1376) wantOpen(result chat.ToolResult) {
	flow.t.Helper()
	if !result.ChoiceOpened {
		flow.t.Fatalf("result = %+v; want an open card", result)
	}
}

// wantOnly requires the one submission of the flow, of this service, and none
// of any other one.
func (flow *cardFlow1376) wantOnly(result chat.ToolResult, offering generation.OfferingID) {
	flow.t.Helper()
	if flow.gateway.submitCount != 1 || len(flow.gateway.frozen) != 1 || flow.gateway.frozen[0].OfferingID != offering {
		flow.t.Fatalf("result = %+v submits=%d frozen=%+v; want one run of %s", result, flow.gateway.submitCount, flow.gateway.frozen, offering)
	}
}

const hyper3DTexture1376 = "hyper3d/texture/local-model"

func textureOptions1376(meshy, tripo, hyper3D string) [][3]string {
	return [][3]string{{"meshy", "Meshy 换贴图", meshy}, {"tripo", "Tripo 换贴图", tripo}, {"hyper3d", "Hyper3D 换贴图", hyper3D}}
}

// wantPrice requires the open card's option to run that service at its price.
func (flow *cardFlow1376) wantPrice(id string, runs generation.OfferingID) {
	flow.t.Helper()
	offering, found := flow.gateway.product.Get(runs)
	if !found {
		flow.t.Fatalf("no offering %s", runs)
	}
	option, want := flow.option(id), 0
	if option.Step.Model != string(runs) {
		flow.t.Fatalf("option %s runs %q, want %s", id, option.Step.Model, runs)
	}
	if offering.NativePricing != nil {
		quote, err := offering.DefaultNativeQuote(nil)
		if err != nil || option.NativeQuote == nil || option.NativeQuote.TotalAmount != quote.TotalAmount || option.NativeQuote.Unit != quote.Unit {
			flow.t.Fatalf("option %s shows %+v, want %+v (%v)", id, option.NativeQuote, quote, err)
		}
		return
	}
	if want = offering.QuotedCredits(); option.NativeQuote != nil || option.EstimatedCredits != want {
		flow.t.Fatalf("option %s shows %d credits and %+v, want %d", id, option.EstimatedCredits, option.NativeQuote, want)
	}
}

const (
	tripoConvert1376   = "tripo/tripo-v3.1/format-conversion"
	generatedGLTF1376  = "local/generated-glb/to-gltf"
	tripoDecimate1376  = "tripo/geometry/decimate-triangle"
	hyper3DRigging1376 = "hyper3d/rigging/rodin-task"
)

// The Agent may write no step.model. With the
// model known, the first card shows the service that runs and one click runs it.
func TestTheFirstCardShowsTheServiceThatRuns_1376(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		source, tool, capability, label, arguments string
		runs                                       generation.OfferingID
	}{
		{"tripo-full", "retexture_model", "retexture", "重做贴图", `"prompt":"stone"`, tripoTexture1376},
		{"model-1", "retexture_model", "retexture", "重做贴图", `"prompt":"stone"`, meshyTexture1376},
		{"rodin-1", "retexture_model", "retexture", "Redo the texture", `"reference_image_indices":[1]`, hyper3DTexture1376},
		// The text names the maker of the model, which is the service too.
		{"tripo-full", "retexture_model", "retexture", "给这个 Tripo 模型重做贴图", `"prompt":"stone"`, tripoTexture1376},
		{"tripo-full", "process_model", "remesh", "减面到游戏可用", `"step":"remesh"`, tripoDecimate1376},
		{"model-1", "process_model", "remesh", "减面到游戏可用", `"step":"remesh"`, meshyRemesh1376},
		{"rodin-1", "process_model", "rigging", "绑骨", `"step":"rigging"`, hyper3DRigging1376},
		{"model-1", "convert_model_format", "format-conversion", "导出 FBX", `"format":"fbx"`, meshyConvert1376},
		{"model-1", "convert_model_format", "format-conversion", "导出 glTF", `"format":"gltf"`, generatedGLTF1376},
		{"tripo-full", "convert_model_format", "format-conversion", "把 GLB 导出为 FBX", `"format":"FBX"`, tripoConvert1376},
		{"tripo-full", "convert_model_format", "format-conversion", "导出 fbx", `"format":"fbx"`, tripoConvert1376},
		// Tripo would take 5 credits for what the platform does for nothing.
		{"tripo-full", "convert_model_format", "format-conversion", "导出 glTF", `"format":"GLTF"`, generatedGLTF1376},
	} {
		t.Run(tc.source+" "+tc.label, func(t *testing.T) {
			flow := selected1376(t, tc.source)
			flow.wantOpen(flow.ask(tc.tool, tc.capability, [3]string{"go", tc.label, ""}, [3]string{"again", tc.label + "，换一种", ""}))
			flow.wantPrice("go", tc.runs)
			arguments := `{"source_task_id":"` + tc.source + `",` + tc.arguments + `}`
			flow.wantOnly(flow.pick("go", "call-1", arguments), tc.runs)
			// A repeat of the click replays the one submission.
			again := flow.pick("go", "call-1", arguments)
			if sent := flow.gateway.submitted; len(flow.gateway.frozen) != 1 || len(sent) > 1 && sent[1].IdempotencyKey != sent[0].IdempotencyKey {
				t.Fatalf("again = %+v submitted=%+v; want one submission", again, sent)
			}
		})
	}
}

// Four skeleton namings on one card, one service and one price.
func TestFourSkeletonNamingsOpenAtOnce_1376(t *testing.T) {
	t.Parallel()
	namings := [][3]string{{"mixamo", "Mixamo 骨架", ""}, {"unity", "Unity Humanoid", ""}, {"unreal", "Unreal 骨架", ""}, {"plain", "只绑骨", ""}}
	for source, runs := range map[string]generation.OfferingID{"tripo-full": rigTripo, "model-1": rigMeshy} {
		flow := selected1376(t, source)
		flow.wantOpen(flow.ask("process_model", "rigging", namings...))
		for _, naming := range namings {
			flow.wantPrice(naming[0], runs)
		}
		flow.wantOnly(flow.pick("unity", "call-1", `{"step":"rigging","source_task_id":"`+source+`"}`), runs)
	}
}

// The model is not certain: several of the session's models lead to different
// services. The Agent reads the values once; the person sees nothing.
func TestAnUnknownModelIsHandedBackOnce_1376(t *testing.T) {
	t.Parallel()
	options := func(model string) [][3]string {
		return [][3]string{{"texture", "重做贴图", model}, {"other", "换成石头材质", model}}
	}
	flow := newCardFlow1376(t)
	flow.wantHandedBack(flow.ask("retexture_model", "retexture", options("")...), "texture (step.model: ", "other (step.model: ",
		meshyTexture1376, tripoTexture1376, hyper3DTexture1376, "next_steps")
	flow.wantOpen(flow.ask("retexture_model", "retexture", options(tripoTexture1376)...))
	flow.wantPrice("texture", tripoTexture1376)
	flow.wantOnly(flow.pick("texture", "call-1", `{"source_task_id":"tripo-full","prompt":"stone"}`), tripoTexture1376)

	// Unchanged, it opens, and still takes no Tripo credits for another price.
	flow = newCardFlow1376(t)
	flow.wantHandedBack(flow.ask("retexture_model", "retexture", options("")...))
	flow.wantOpen(flow.ask("retexture_model", "retexture", options("")...))
	if result := flow.pick("texture", "call-1", `{"source_task_id":"tripo-full","prompt":"stone","offering_id":"`+tripoTexture1376+`"}`); flow.gateway.submitCount != 0 {
		t.Fatalf("result = %+v; want no charge", result)
	}

	// A conversion without a format in its text has free and paid routes.
	flow = selected1376(t, "model-1")
	flow.wantHandedBack(flow.ask("convert_model_format", "format-conversion", [3]string{"a", "转换格式", ""}, [3]string{"b", "导出 FBX 或 STL", ""}),
		"a (step.model: ", "b (step.model: ", meshyConvert1376)

	// #839: no service of the model's own provider. The person must be told of another one.
	flow = selected1376(t, "tripo-p2")
	flow.wantHandedBack(flow.ask("retexture_model", "retexture", options("")...), meshyTexture1376, hyper3DTexture1376)

	// A handle in the text is certain, whatever else is selected.
	flow = selected1376(t, "model-1")
	flow.options.Selection = append(flow.options.Selection, chat.Attachment{Kind: chat.AttachmentKindModel, TaskID: "tripo-full", Handle: "@model7"})
	flow.history = []chat.Message{{ID: "m", Role: flow.app.Chat.Roles.Assistant, Attachments: flow.options.Selection}}
	flow.wantOpen(flow.ask("retexture_model", "retexture", [3]string{"a", "给 @model7 重做贴图", ""}, [3]string{"b", "重做贴图", ""}))
	flow.wantPrice("a", tripoTexture1376)
	flow.wantPrice("b", meshyTexture1376)
}

// A text that only mentions the service the card would quote does not run it:
// the click sends the label alone, and a declined service is not asked for. The
// card must not open at that service's price while another one runs.
func TestAMentionOfTheQuotedServiceIsNoChoiceOfIt_1376(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ source, tool, capability, label, runs string }{
		{"tripo-full", "retexture_model", "retexture", "重做贴图\n比 Meshy 的贴图更细", tripoTexture1376},
		{"tripo-full", "retexture_model", "retexture", "不用 Meshy，重做贴图", tripoTexture1376},
		{"tripo-full", "process_model", "rigging", "绑骨\n骨架比 Meshy 的更全", rigTripo},
		// Nor does it say which service runs when the model is not known.
		{"", "retexture_model", "retexture", "不用 Meshy，重做贴图", tripoTexture1376},
	} {
		flow := newCardFlow1376(t)
		if tc.source != "" {
			flow = selected1376(t, tc.source)
		}
		flow.wantHandedBack(flow.ask(tc.tool, tc.capability, [3]string{"a", tc.label, ""}, [3]string{"b", tc.label, ""}), "a (step.model: ", tc.runs)
		flow.wantOpen(flow.ask(tc.tool, tc.capability, [3]string{"a", tc.label, tc.runs}, [3]string{"b", tc.label, tc.runs}))
		flow.wantPrice("a", generation.OfferingID(tc.runs))
	}
}

// The option's text declines the very service the model's provider would give:
// writing it in the step would charge for what the option says it does not use.
// The Agent chooses among all services instead, as the same words can speak of
// the model. Left without one, the card charges nothing.
func TestAnOptionThatDeclinesTheInferredServiceDoesNotRunIt_1376(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ source, tool, capability, label, own, other string }{
		{"model-1", "retexture_model", "retexture", "不用 Meshy，重做贴图", meshyTexture1376, hyper3DTexture1376},
		{"model-1", "retexture_model", "retexture", "重做贴图\n不用 Meshy", meshyTexture1376, hyper3DTexture1376},
		{"model-1", "retexture_model", "retexture", "换掉 Meshy 模型的贴图", meshyTexture1376, hyper3DTexture1376},
		{"tripo-full", "process_model", "rigging", "不要 Tripo，绑骨", rigTripo, rigMeshy},
	} {
		t.Run(tc.label, func(t *testing.T) {
			options := func(model string) [][3]string {
				return [][3]string{{"a", tc.label, model}, {"b", tc.label, model}}
			}
			flow := selected1376(t, tc.source)
			flow.wantHandedBack(flow.ask(tc.tool, tc.capability, options("")...), "a (step.model: ", tc.own)
			flow.wantOpen(flow.ask(tc.tool, tc.capability, options(tc.other)...))
			flow.wantPrice("a", generation.OfferingID(tc.other))

			flow = selected1376(t, tc.source)
			flow.wantHandedBack(flow.ask(tc.tool, tc.capability, options("")...))
			flow.wantOpen(flow.ask(tc.tool, tc.capability, options("")...))
			if model := flow.option("a").Step.Model; model != "" {
				t.Fatalf("step.model = %q; want none written", model)
			}
		})
	}
}

// The reply made a Tripo model while a Meshy one is still selected: the next
// step may mean either, so the card must not open at the selected one's service.
func TestAModelThisReplyMadeIsNotTheSelectedOne_1376(t *testing.T) {
	t.Parallel()
	flow := selected1376(t, "model-1")
	flow.made = chat.Message{ToolCalls: []chat.ToolCall{{ID: "gen", Name: "create_model_3d", TaskID: "tripo-full"}},
		Attachments: []chat.Attachment{{Kind: chat.AttachmentKindModel, TaskID: "tripo-full", Handle: "@model7"}}}
	flow.wantHandedBack(flow.ask("retexture_model", "retexture", [3]string{"a", "重做贴图", ""}, [3]string{"b", "换成石头材质", ""}),
		meshyTexture1376, tripoTexture1376)
	flow.wantOpen(flow.ask("retexture_model", "retexture", [3]string{"a", "给 @model7 重做贴图", ""}, [3]string{"b", "重做贴图", meshyTexture1376}))
	flow.wantPrice("a", tripoTexture1376)

	// Both of the same provider: one service, nothing to ask.
	flow = selected1376(t, "tripo-full")
	second := flow.gateway.tasks["tripo-full"]
	second.ID = "tripo-second"
	flow.gateway.tasks[second.ID] = second
	flow.made.ToolCalls = []chat.ToolCall{{ID: "gen", Name: "create_model_3d", TaskID: "tripo-second"}}
	flow.wantOpen(flow.ask("retexture_model", "retexture", [3]string{"a", "重做贴图", ""}, [3]string{"b", "换成石头材质", ""}))
	flow.wantPrice("a", tripoTexture1376)
}

// The person asked for another provider's service themselves, so there is
// nothing to explain (#839) and the first card names it.
func TestTheServiceThePersonAskedForIsOnTheFirstCard_1376(t *testing.T) {
	t.Parallel()
	flow := selected1376(t, "tripo-full")
	flow.history = []chat.Message{{ID: "m", Role: flow.app.Chat.Roles.User, Content: "用 Meshy 给它绑骨"}}
	flow.wantOpen(flow.ask("process_model", "rigging", [3]string{"a", "Mixamo 骨架", ""}, [3]string{"b", "只绑骨", ""}))
	flow.wantPrice("a", rigMeshy)
	flow.wantOnly(flow.pick("a", "call-1", `{"step":"rigging","source_task_id":"tripo-full"}`), rigMeshy)
}

// Every model of the session leads to the same service, so nothing is unclear.
func TestModelsOfOneServiceNeedNoSelection_1376(t *testing.T) {
	t.Parallel()
	flow := newCardFlow1376(t)
	version := flow.gateway.tasks["tripo-full"]
	flow.gateway.tasks = map[generation.TaskID]generation.Task{"tripo-full": version}
	version.ID = "tripo-second"
	flow.gateway.tasks[version.ID] = version
	flow.wantOpen(flow.ask("retexture_model", "retexture", [3]string{"a", "重做贴图", ""}, [3]string{"b", "换成石头材质", ""}))
	flow.wantPrice("a", tripoTexture1376)
}

// What decided the service or the price before still does.
func TestTheCardsThatDoNotChange_1376(t *testing.T) {
	t.Parallel()
	two := func(label string) [][3]string {
		return [][3]string{{"a", label, ""}, {"b", label + "，换一种", ""}}
	}
	unwritten := func(flow *cardFlow1376) {
		t.Helper()
		if option := flow.option("a"); option.Step.Model != "" || flow.asked != 0 {
			t.Fatalf("option = %+v asked=%d; want the card as before", option, flow.asked)
		}
	}
	// One free service.
	for _, capability := range []string{"model-split", "model-merge"} {
		flow := newCardFlow1376(t)
		flow.wantOpen(flow.ask("process_model", capability, two("免费处理")...))
		unwritten(flow)
	}
	// A generation step keeps the session's model.
	flow := selected1376(t, "tripo-full")
	flow.wantOpen(flow.ask("create_model_3d", "text-to-3d", two("重新生成")...))
	unwritten(flow)
	// A fixed function runs its own service.
	flow = selected1376(t, "tripo-full")
	flow.options.Harness = &resolve.Snapshot{Selection: harness.Selection{OperationID: "retexture", OfferingID: meshyTexture1376}}
	flow.wantOpen(flow.ask("retexture_model", "retexture", two("重做贴图")...))
	unwritten(flow)
	if quote := flow.option("a").NativeQuote; quote == nil || quote.Unit != "meshy.credit" {
		t.Fatalf("quote = %+v, want the fixed service's", quote)
	}
	// A locked generation model says nothing about a processing step.
	flow = selected1376(t, "model-1")
	flow.options.AIModel, flow.options.DomainModels = "tripo-v3.1-full", map[string]string{"model-3d": "tripo-v3.1-full"}
	flow.wantOpen(flow.ask("retexture_model", "retexture", two("重做贴图")...))
	flow.wantPrice("a", meshyTexture1376)

	// The text names another service: the Agent writes it, or the card opens as
	// it was when the text names the one already quoted.
	flow = selected1376(t, "tripo-full")
	flow.wantHandedBack(flow.ask("retexture_model", "retexture", two("改用 Hyper3D 重做贴图")...), hyper3DTexture1376)
	flow = selected1376(t, "tripo-full")
	flow.wantOpen(flow.ask("retexture_model", "retexture", two("改用 Meshy 重做贴图")...))
	flow.wantOnly(flow.pick("a", "call-1", `{"source_task_id":"tripo-full","prompt":"stone"}`), meshyTexture1376)
}

// The service of the card goes away before the click: the person is told, and
// no other one is charged.
func TestTheServiceOfTheCardIsGone_1376(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		tool, capability, label, arguments string
		gone                               generation.OfferingID
	}{
		{"retexture_model", "retexture", "重做贴图", `{"source_task_id":"tripo-full","prompt":"stone"}`, tripoTexture1376},
		{"process_model", "rigging", "Mixamo 骨架", `{"step":"rigging","source_task_id":"tripo-full"}`, rigTripo},
		{"convert_model_format", "format-conversion", "导出 FBX", `{"source_task_id":"tripo-full","format":"FBX"}`, tripoConvert1376},
	} {
		flow := selected1376(t, "tripo-full")
		flow.wantOpen(flow.ask(tc.tool, tc.capability, [3]string{"a", tc.label, ""}, [3]string{"b", tc.label + "，换一种", ""}))
		flow.wantPrice("a", tc.gone)
		flow.gateway.unavailable = map[generation.OfferingID]bool{tc.gone: true}
		result := flow.pick("a", "call-1", tc.arguments)
		if flow.gateway.submitCount != 0 || len(flow.gateway.frozen) != 0 || !result.NoSubmission ||
			result.Error == "" && !strings.Contains(result.AgentContent, "没有扣费") {
			t.Fatalf("%s: result = %+v submits=%d; want a reason and no charge", tc.capability, result, flow.gateway.submitCount)
		}
	}
}

// Three services for one step, none of them written in its step.
func TestTheThreeTextureServicesOnOneCard_1376(t *testing.T) {
	t.Parallel()
	const onModel = `{"source_task_id":"tripo-full","prompt":"stone"}`
	for _, tc := range []struct {
		pick, unit string
		runs       generation.OfferingID
	}{
		{"meshy", "meshy.credit", meshyTexture1376}, {"tripo", "tripo.credit", tripoTexture1376}, {"hyper3d", "hyper3d.credit", hyper3DTexture1376},
	} {
		t.Run(tc.pick, func(t *testing.T) {
			flow := newCardFlow1376(t)
			flow.wantHandedBack(flow.ask("retexture_model", "retexture", textureOptions1376("", "", "")...),
				"tripo (step.model: "+tripoTexture1376+")", "hyper3d (step.model: "+hyper3DTexture1376+")")
			// The Agent writes the values it read; the card already showed Meshy's.
			flow.wantOpen(flow.ask("retexture_model", "retexture", textureOptions1376("", tripoTexture1376, hyper3DTexture1376)...))
			offering, _ := flow.gateway.product.Get(tc.runs)
			want, err := offering.DefaultNativeQuote(nil)
			if err != nil {
				t.Fatal(err)
			}
			if quote := flow.option(tc.pick).NativeQuote; quote.Unit != tc.unit || quote.TotalAmount != want.TotalAmount {
				t.Fatalf("quote = %+v, want %+v", quote, want)
			}
			arguments := onModel
			if tc.pick == "hyper3d" {
				arguments = `{"source_task_id":"tripo-full","reference_image_indices":[1]}`
			}
			flow.wantOnly(flow.pick(tc.pick, "call-1", arguments), tc.runs)
		})
	}

	// The same card again opens as it is. Picking Tripo never takes Tripo
	// credits for the Meshy price: the Agent reads the service for a new card.
	flow := newCardFlow1376(t)
	flow.wantHandedBack(flow.ask("retexture_model", "retexture", textureOptions1376("", "", "")...))
	flow.wantOpen(flow.ask("retexture_model", "retexture", textureOptions1376("", "", "")...))
	for id, call := range map[string]string{"call-1": onModel, "call-2": onModel[:len(onModel)-1] + `,"offering_id":"` + tripoTexture1376 + `"}`} {
		result := flow.pick("tripo", id, call)
		if flow.gateway.submitCount != 0 || !strings.Contains(result.AgentContent, tripoTexture1376) {
			t.Fatalf("result = %+v submits=%d; want no charge and the service to name", result, flow.gateway.submitCount)
		}
	}
}

// Two namings of one Tripo skeleton in a session of several models: "Mixamo"
// names no service, so both options are handed back, each with its reason.
func TestTheTwoSkeletonNamingsOnOneCard_1376(t *testing.T) {
	t.Parallel()
	options := func(tripo, mixamo string) [][3]string {
		return [][3]string{{"tripo", "绑骨：Tripo 骨架命名", tripo}, {"mixamo", "绑骨：Mixamo 骨架命名", mixamo}}
	}
	const onModel = `{"step":"rigging","source_task_id":"tripo-full","spec":"mixamo"}`

	flow := newCardFlow1376(t)
	flow.wantHandedBack(flow.ask("process_model", "rigging", options("", "")...),
		"tripo (step.model: "+rigTripo+" | "+rigTripo3+")")
	// Both written: one click, one run.
	flow.wantOpen(flow.ask("process_model", "rigging", options(rigTripo3, rigTripo3)...))
	flow.wantOnly(flow.pick("mixamo", "call-1", onModel), rigTripo3)

	// Left unwritten (the other option on the reply's third card, or both on a
	// card asked for again unchanged), the pick takes no Tripo credits for the Meshy
	// price: the person picks between the two Tripo services with their prices
	// once, and that answer runs.
	for _, written := range []string{rigTripo3, ""} {
		flow = newCardFlow1376(t)
		flow.wantHandedBack(flow.ask("process_model", "rigging", options("", "")...))
		if written != "" {
			flow.wantHandedBack(flow.ask("process_model", "rigging", options(written, "")...), "mixamo (step.model: ")
		}
		flow.wantOpen(flow.ask("process_model", "rigging", options(written, "")...))
		result := flow.pick("mixamo", "call-1", onModel)
		if flow.gateway.submitCount != 0 || len(flow.gateway.frozen) != 0 || !result.ChoiceOpened ||
			!strings.Contains(result.AgentContent, rigTripo3) || strings.Contains(result.AgentContent, meshyRigging1376) {
			t.Fatalf("result = %+v submits=%d; want one card of the Tripo services", result, flow.gateway.submitCount)
		}
		answered, _ := flow.runAs("owner-a", "session-a", "process_model", onModel[:len(onModel)-1]+`,"offering_id":"`+rigTripo3+`"}`,
			[]chat.Message{{ID: "user-2", Role: flow.app.Chat.Roles.User, Content: "Tripo Rigging v3.0"}})
		flow.wantOnly(answered, rigTripo3)
	}
}
