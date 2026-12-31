package generationtool_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1060: when no delivery route passes the kernel's input check, the ordinary
// Offering order must not fall back onto a service the same check refuses. The
// person is neither asked to confirm the source for a paid run that
// PrepareInput then rejects, nor told a converter can take the model when it
// cannot.

// refusingValidator is the kernel's read-only input check refusing the listed
// Offerings with a model-input code, as an oversized or untrusted model is.
type refusingValidator struct {
	*processingGateway
	code      generation.ErrorCode
	refuse    map[generation.OfferingID]bool
	codes     map[generation.OfferingID]generation.ErrorCode
	validated []generation.OfferingID
	inputs    map[generation.OfferingID]map[string]any
}

func (g *refusingValidator) ValidateOfferingInput(_ context.Context, _ generation.OwnerID, offering generation.OfferingID, _ string, input json.RawMessage) error {
	g.validated = append(g.validated, offering)
	values := map[string]any{}
	_ = json.Unmarshal(input, &values)
	if g.inputs == nil {
		g.inputs = map[generation.OfferingID]map[string]any{}
	}
	g.inputs[offering] = values
	if g.refuse[offering] {
		code := g.code
		if own, ok := g.codes[offering]; ok {
			code = own
		}
		return &generation.Error{Code: code, Detail: "refused"}
	}
	return nil
}

func refusingHarness(t *testing.T, code generation.ErrorCode, refuse ...generation.OfferingID) (*processingHarness, *refusingValidator) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	h.gateway.product, h.gateway.normalize = product, true
	h.gateway.grantGateway.offering = product.Get
	for _, id := range []generation.TaskID{"model-1", "tripo-1"} {
		task := h.gateway.tasks[id]
		task.Assets[0].MediaType = "model/gltf-binary"
		h.gateway.tasks[id] = task
	}
	gateway := &refusingValidator{processingGateway: h.gateway, code: code, refuse: map[generation.OfferingID]bool{}}
	for _, id := range refuse {
		gateway.refuse[id] = true
	}
	config := h.config
	config.Gateway = gateway
	if h.executor, err = generationtool.New(config); err != nil {
		t.Fatal(err)
	}
	return h, gateway
}

var selectedMeshyModel = chat.TurnOptions{Selection: []chat.Attachment{
	{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "model-1"}}}

func convertHistory(userText string) []chat.Message {
	return []chat.Message{
		{Role: "assistant", Attachments: []chat.Attachment{
			{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "model-1"}}},
		{Role: "assistant", Attachments: []chat.Attachment{
			{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "tripo-1"}}},
		{Role: "user", Content: userText},
	}
}

// A paid whole-run service the kernel's check refuses is not a fallback: no
// source-confirmation card, no submission, and the refusal carries the model
// input copy instead of a question about which model to pay for.
func TestConvertModelFormatDoesNotAskBeforeAPaidServiceTheKernelRefuses1060(t *testing.T) {
	t.Parallel()
	for _, withSelection := range []bool{false, true} {
		name := "no selection"
		options := chat.TurnOptions{}
		if withSelection {
			name, options = "another model selected", selectedMeshyModel
		}
		t.Run(name, func(t *testing.T) {
			h, gateway := refusingHarness(t, generation.ErrModelInputLimit, meshyConvertOffering)
			result, _ := h.runWith("owner-a", "session-a", "convert_model_format", `{"source_task_id":"@model2","format":"fbx"}`,
				convertHistory("转成 FBX"), options)
			if !result.NoSubmission || result.Suspend || len(h.gateway.frozen) != 0 || h.gateway.submitCount != 0 {
				t.Fatalf("the refused paid service was picked: %+v frozen=%d", result, len(h.gateway.frozen))
			}
			content := h.content(result)
			if content["source_confirmation_required"] != nil || content["success"] != false || content["error"] == "" {
				t.Fatalf("a refused route asked a question instead of refusing: %v", content)
			}
			if !slices.Contains(gateway.validated, meshyConvertOffering) {
				t.Fatalf("the paid service was never checked: %v", gateway.validated)
			}
		})
	}
}

// A refusal that is not about the model (here an unavailable check) is no
// reason to skip the Offering: the ordinary order stays as it was.
func TestConvertModelFormatKeepsAServiceWhoseCheckFailsForAnotherReason1060(t *testing.T) {
	t.Parallel()
	h, _ := refusingHarness(t, generation.ErrInvalidInput, meshyConvertOffering)
	result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"fbx"}`)
	if result.NoSubmission || len(h.gateway.frozen) != 1 || h.gateway.frozen[0].OfferingID != meshyConvertOffering {
		t.Fatalf("result = %+v frozen = %+v", result, h.gateway.frozen)
	}
}

// {formats} promises only what the kernel's check accepts: a converter fixed
// to another format that the check refuses for this model is not offered, and
// when none is accepted the refusal is the ordinary no-service one.
func TestFormatUnavailableListsOnlyFormatsTheKernelAccepts1060(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		refuse []generation.OfferingID
		listed bool
	}{
		{"a converter accepted", []generation.OfferingID{"local/generated-glb/to-gltf"}, true},
		{"every converter refused", []generation.OfferingID{"local/generated-glb/to-gltf", "local/static-glb/to-gltf"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, gateway := refusingHarness(t, generation.ErrUnsupportedModelInput, append([]generation.OfferingID{meshyConvertOffering}, test.refuse...)...)
			h.gateway.parameterFixture = func(offering generation.Offering) generation.Offering {
				offering.Enabled = offering.Enabled && strings.HasPrefix(string(offering.ID), "local/")
				return offering
			}
			result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"ply"}`)
			content := h.content(result)
			message, _ := content["error"].(string)
			if !result.NoSubmission || content["success"] != false || len(h.gateway.frozen) != 0 {
				t.Fatalf("result = %v", content)
			}
			if listed := strings.Contains(message, "fixed different format: gltf"); listed != test.listed {
				t.Fatalf("formats listed = %v, want %v: %q", listed, test.listed, message)
			}
			if !test.listed && (message == "" || strings.Contains(message, "right now")) {
				t.Fatalf("every service refused, but the answer is not the refusal itself: %q", message)
			}
			if !slices.Contains(gateway.validated, "local/static-glb/to-gltf") {
				t.Fatalf("the converter was never checked: %v", gateway.validated)
			}
		})
	}
}

// When every candidate is refused, the answer is the refusal of the service
// that would deliver the requested format, not the different reason a
// converter fixed to another format was refused for: the person is told what
// to change to get the format they asked for.
func TestEveryCandidateRefusedTellsTheRequestedFormatsRefusal1060(t *testing.T) {
	t.Parallel()
	converters := []generation.OfferingID{"local/generated-glb/to-gltf", "local/static-glb/to-gltf"}
	h, gateway := refusingHarness(t, generation.ErrUnsupportedModelInput, append([]generation.OfferingID{meshyConvertOffering}, converters...)...)
	gateway.codes = map[generation.OfferingID]generation.ErrorCode{meshyConvertOffering: generation.ErrModelInputLimit}
	result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"fbx"}`)
	content := h.content(result)
	message, _ := content["error"].(string)
	if !result.NoSubmission || content["success"] != false || len(h.gateway.frozen) != 0 {
		t.Fatalf("result = %v frozen = %d", content, len(h.gateway.frozen))
	}
	for _, id := range append([]generation.OfferingID{meshyConvertOffering}, converters...) {
		if !slices.Contains(gateway.validated, id) {
			t.Fatalf("%s was never checked: %v", id, gateway.validated)
		}
	}
	want := h.config.Texts.Message("", "error."+string(generation.ErrModelInputLimit))
	other := h.config.Texts.Message("", "error."+string(generation.ErrUnsupportedModelInput))
	if want == "" || want == other {
		t.Fatalf("the two refusals have no distinct copy: %q / %q", want, other)
	}
	if message != want {
		t.Fatalf("answer = %q, want the requested format's refusal %q (not the converter's %q)", message, want, other)
	}
}
