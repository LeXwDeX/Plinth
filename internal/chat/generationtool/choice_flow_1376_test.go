package generationtool_test

import (
	"context"
	"encoding/json"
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
}

func newCardFlow1376(t *testing.T) *cardFlow1376 {
	t.Helper()
	h, repo := sourceProviderHarness(t, "auto")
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
		ChoiceStepTools:   map[string][]string{"retexture_model": {"retexture"}, "process_model": {"remesh", "rigging"}}})
	if err != nil {
		t.Fatal(err)
	}
	service.SetChoices(repo, 20)
	service.SetProductionPlans(chat.ProductionPlanPolicy{Budget: h.app.Chat.ApprovalPolicy.Budget, Usage: h.app.Chat.Model3DUsage,
		Store:               struct{ chat.ProductionPlanStore }{}, // no card reads a plan
		Offerings:           func() []generation.Offering { return h.gateway.Offerings("") },
		SourceProviderFirst: chat.SourceProviderCapabilities(h.app.Chat.Tools),
		StepModels: func(_, capability string) []string {
			var ids []string
			for _, offering := range h.gateway.Offerings(generation.Capability(capability)) {
				ids = append(ids, string(offering.ID))
			}
			return ids
		}})
	return &cardFlow1376{processingHarness: h, repo: repo, card: service}
}

// ask is one ask_choice call of the reply; options are id, label, step.model.
func (flow *cardFlow1376) ask(tool, capability string, options ...[3]string) chat.ToolResult {
	flow.t.Helper()
	arguments := chat.AskChoiceArguments{Kind: "next_step"}
	for _, option := range options {
		arguments.Options = append(arguments.Options, chat.ChoiceOptionInput{ID: option[0], Label: option[1],
			Steps: []chat.ChoiceStep{{Tool: tool, Capability: capability, Model: option[2]}}})
	}
	raw, err := json.Marshal(options)
	if err != nil {
		flow.t.Fatal(err)
	}
	call := agents.ToolCall{ID: "ask-" + string(rune('1'+len(flow.calls))), Name: "ask_choice", Arguments: raw}
	result, err := flow.card.AskChoice(context.Background(), chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a",
		AssistantMessageID: "turn-a", Call: call, EarlierCalls: slices.Clone(flow.calls)}, flow.kind(), arguments)
	if err != nil {
		flow.t.Fatal(err)
	}
	flow.calls = append(flow.calls, chat.ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments})
	return result
}

// pick runs one call of the Agent after a click on that option of the open
// card, scoped by what the card stored.
func (flow *cardFlow1376) pick(id, callID, arguments string) chat.ToolResult {
	flow.t.Helper()
	option := flow.option(id)
	quote := option.NativeQuote
	if option.Step == nil || quote == nil {
		flow.t.Fatalf("the option has no step or price: %+v", option)
	}
	micros, err := schema.ParseNativeAmount(quote.TotalAmount)
	if err != nil {
		flow.t.Fatal(err)
	}
	correction := flow.kind().Step
	result, _ := flow.execute(chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: callID, Name: option.Step.Tool, Arguments: []byte(arguments)}, Tool: flow.tool(option.Step.Tool),
		ChoiceScope: &chat.ChoiceScope{ChoiceID: "choice-1", OptionID: id, OptionLabel: option.Label, Step: option.Step,
			Quote:   &budget.Amount{Unit: quote.Unit, UnitLabel: quote.UnitLabel, Micros: micros},
			Refusal: correction.UnchosenRefusal, MismatchCorrection: correction.MismatchCorrection},
		History: []chat.Message{{ID: "user-1", Role: flow.app.Chat.Roles.User, Content: "选择：" + option.Label,
			ImageURLs: []string{"/api/v1/input-assets/style"}}}})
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

// Three services for one step, none of them written in its step.
func TestTheThreeTextureServicesOnOneCard_1376(t *testing.T) {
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
		if flow.gateway.submitCount != 0 || len(flow.gateway.frozen) != 0 || !strings.Contains(result.AgentContent, tripoTexture1376) {
			t.Fatalf("result = %+v submits=%d; want no charge and the service to name", result, flow.gateway.submitCount)
		}
	}
}

// Two namings of one Tripo skeleton. "Mixamo" names no service, so only the
// other option is handed back.
func TestTheTwoSkeletonNamingsOnOneCard_1376(t *testing.T) {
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

	// Left unwritten (the other option after the correction, or both on a card
	// asked for again unchanged), the pick takes no Tripo credits for the Meshy
	// price: the person picks between the two Tripo services with their prices
	// once, and that answer runs.
	for _, written := range []string{rigTripo3, ""} {
		flow = newCardFlow1376(t)
		flow.wantHandedBack(flow.ask("process_model", "rigging", options("", "")...))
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
