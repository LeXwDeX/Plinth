package generationtool_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #612 / #613 / #810: the two 2D generation tools of the image workspace choose
// their model by one rule, for a text-to-image and an image-to-image call
// alike. A workspace without a picked model does not refuse the call, and a
// workspace value that differs from the purpose's recommendation neither
// refuses nor asks: the recommendation runs and the reply says so.

// capabilityGateway lists only the Offerings of the asked capability, as the
// real gateway does.
type capabilityGateway struct{ *fakeGateway }

func (gateway capabilityGateway) Offerings(capability generation.Capability) []generation.Offering {
	var found []generation.Offering
	for _, offering := range gateway.offerings {
		if offering.Capability == capability {
			found = append(found, offering)
		}
	}
	return found
}

type workspaceModelHarness struct {
	product     *catalog.Catalog
	application catalog.ApplicationSchema
	gateway     capabilityGateway
}

func newWorkspaceModelHarness(t *testing.T) *workspaceModelHarness {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	gateway := capabilityGateway{&fakeGateway{
		tasks: []generation.Task{{ID: "sketch-task", State: generation.TaskSucceeded, Progress: 100}},
	}}
	for _, model := range []string{"gemini/gemini-nano-banana-3", "meshy/nano-banana-3", "jimeng/seedream-5-5"} {
		for _, capability := range []generation.Capability{generation.TextToImage, generation.ImageToImage} {
			offering, ok := product.Get(generation.OfferingID(model + "/" + string(capability)))
			if !ok {
				t.Fatalf("default catalog lacks %s/%s", model, capability)
			}
			gateway.offerings = append(gateway.offerings, offering)
		}
	}
	return &workspaceModelHarness{product: product, application: product.Application(), gateway: gateway}
}

func (h *workspaceModelHarness) tool(t *testing.T, name string) catalog.ChatToolSchema {
	t.Helper()
	for _, tool := range h.application.Chat.Tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("default catalog lacks tool %s", name)
	return catalog.ChatToolSchema{}
}

func (h *workspaceModelHarness) executor(t *testing.T) *generationtool.Executor {
	t.Helper()
	executor, err := generationtool.New(generationtool.Config{
		Gateway: h.gateway, References: &fakeReferences{}, Chat: h.application.Chat,
		TaskStates: h.application.TaskStates,
	})
	if err != nil {
		t.Fatal(err)
	}
	return executor
}

func (h *workspaceModelHarness) command(tool catalog.ChatToolSchema, capability generation.Capability,
	workspace string, brief chat.ProductionBrief, callID string) chat.ToolCommand {
	command := chat.ToolCommand{
		OwnerID: "owner", SessionID: "session", AssistantMessageID: "reply-1", Tool: tool,
		Options: chat.TurnOptions{CreativeDomain: "image", AIModel: workspace, ProductionBrief: brief},
		Call:    agents.ToolCall{ID: callID, Name: tool.Name, Arguments: json.RawMessage(`{"prompt":"a bearded axe icon"}`)},
	}
	if capability == generation.ImageToImage {
		command.History = []chat.Message{{Role: h.application.Chat.Roles.User, ImageURLs: []string{"/owned-reference"}}}
	}
	return command
}

func conceptArtBrief() chat.ProductionBrief {
	return chat.ProductionBrief{"image_use": json.RawMessage(`"concept_art"`)}
}

// The shipped Schema gives both 2D generation tools the same model contract:
// the model argument with the derived choices, and no hard requirement of a
// workspace pick, which only the concept sketch tool used to declare.
func TestTheTwo2DGenerationToolsShareOneModelContract(t *testing.T) {
	t.Parallel()
	h := newWorkspaceModelHarness(t)
	for _, name := range []string{"refine_image", "create_concept_sketch"} {
		tool := h.tool(t, name)
		if tool.ModelArgument != "model" || tool.ModelChoices == nil || tool.RequireUserModel || tool.IgnoreUserModel {
			t.Fatalf("%s model contract: argument=%q choices=%v require_user_model=%v ignore_user_model=%v",
				name, tool.ModelArgument, tool.ModelChoices, tool.RequireUserModel, tool.IgnoreUserModel)
		}
	}
}

// #612: four concept sketches in an image workspace with no picked model were
// all refused with "pick a model in the workspace first". The call now runs on
// the model the layers choose, like refine_image does, for both shapes.
func TestAConceptSketchWithoutAWorkspaceModelIsNotRefused(t *testing.T) {
	t.Parallel()
	for _, capability := range []generation.Capability{generation.TextToImage, generation.ImageToImage} {
		t.Run(string(capability), func(t *testing.T) {
			h := newWorkspaceModelHarness(t)
			tool := h.tool(t, "create_concept_sketch")
			executor := h.executor(t)
			command := h.command(tool, capability, "", nil, "call-1")
			if message := executor.SelectionError(command); message != "" {
				t.Fatalf("preflight refused the sketch: %q", message)
			}
			result, err := executor.Execute(context.Background(), command, nil)
			if err != nil {
				t.Fatal(err)
			}
			if result.NoSubmission || h.gateway.submitted.OfferingID == "" {
				t.Fatalf("sketch was not submitted: result=%+v", result)
			}
			if h.gateway.submitted.Capability != capability {
				t.Fatalf("submitted %s, want %s", h.gateway.submitted.Capability, capability)
			}
		})
	}
}

// #810: a purpose the brief names recommends another model than the one the
// workspace picker shows. Both tools and both shapes run the recommendation:
// no refusal, no card, and the step reports who chose the model so the reply can
// say it.
func TestAWorkspaceValueThePurposeDoesNotRecommendDoesNotStopTheCall(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"refine_image", "create_concept_sketch"} {
		for _, capability := range []generation.Capability{generation.TextToImage, generation.ImageToImage} {
			t.Run(name+"/"+string(capability), func(t *testing.T) {
				h := newWorkspaceModelHarness(t)
				tool := h.tool(t, name)
				executor := h.executor(t)
				want := generation.OfferingID("gemini/gemini-nano-banana-3/" + string(capability))
				// The task the gateway reports back carries the Offering it ran.
				recommended, ok := h.product.Get(want)
				if !ok {
					t.Fatalf("default catalog lacks %s", want)
				}
				h.gateway.tasks[0].Offering = recommended
				result, err := executor.Execute(context.Background(),
					h.command(tool, capability, "doubao-seedream-5-5-261028", conceptArtBrief(), "call-1"), nil)
				if err != nil {
					t.Fatal(err)
				}
				if result.NoSubmission || result.ChoiceOpened || h.gateway.submitted.OfferingID != want {
					t.Fatalf("the recommendation did not run: result=%+v submitted=%+v", result, h.gateway.submitted)
				}
				var content map[string]any
				if err := json.Unmarshal([]byte(result.AgentContent), &content); err != nil {
					t.Fatalf("agent content %q: %v", result.AgentContent, err)
				}
				if _, refused := content["service_confirmation_required"]; refused || content["choice_required"] != nil {
					t.Fatalf("the call was refused or asked: %v", content)
				}
				if result.ModelUse == nil || result.ModelUse.Source != "profile" || result.ModelUse.Profile == "" ||
					result.ModelUse.Model == "" || result.ModelUse.Inferred {
					t.Fatalf("model use = %+v, want the named purpose's recommendation", result.ModelUse)
				}
			})
		}
	}
}

// #810 review: a brief that names no 2D purpose runs on the Schema's default
// purpose, which the person never chose. The step reports it as inferred, so the
// reply's line says "the default purpose", not a purpose the person picked.
func TestTheDefault2DPurposeIsReportedAsInferred(t *testing.T) {
	t.Parallel()
	h := newWorkspaceModelHarness(t)
	tool := h.tool(t, "refine_image")
	executor := h.executor(t)
	want := generation.OfferingID("gemini/gemini-nano-banana-3/" + string(generation.TextToImage))
	recommended, ok := h.product.Get(want)
	if !ok {
		t.Fatalf("default catalog lacks %s", want)
	}
	h.gateway.tasks[0].Offering = recommended
	result, err := executor.Execute(context.Background(),
		h.command(tool, generation.TextToImage, "", nil, "call-1"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if h.gateway.submitted.OfferingID != want {
		t.Fatalf("submitted %+v, want the default purpose's recommendation %s", h.gateway.submitted, want)
	}
	if result.ModelUse == nil || result.ModelUse.Source != "profile" || !result.ModelUse.Inferred {
		t.Fatalf("model use = %+v, want the default 2D purpose reported as inferred", result.ModelUse)
	}
}
