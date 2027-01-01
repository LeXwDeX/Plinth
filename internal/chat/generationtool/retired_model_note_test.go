package generationtool_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// newRetiredNoteHarness is the cross-domain harness with the shipped contract
// of the 3D tool back: the Agent's optional model argument and the layers of
// chat.ResolveModel, not the legacy workspace-model contract the harness gives
// it for the cross-domain tests (#1087).
func newRetiredNoteHarness(t *testing.T, offerings ...generation.Offering) *crossDomainHarness {
	t.Helper()
	h := newCrossDomainHarness(t, offerings...)
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range product.Application().Chat.Tools {
		if candidate.Name == h.tool.Name {
			h.tool = candidate
		}
	}
	if h.tool.ModelArgument == "" || h.tool.RequireUserModel || h.tool.IgnoreUserModel {
		t.Fatalf("the shipped 3D tool declares no model argument: %+v", h.tool)
	}
	return h
}

// #329 follow-up C, #1087: when the person's lock was a retired model that the
// service moved to its successor, the generation step runs on the successor
// and its result says so in the Schema's words, so the Agent tells the person.
func TestStepOnTheSuccessorOfALockedRetiredModelSaysSo(t *testing.T) {
	t.Parallel()
	h := newRetiredNoteHarness(t,
		generation.Offering{ID: "meshy/meshy-7.5/text-to-3d", ModelID: "meshy-7.5", ModelName: "Meshy 7.5", Default: true},
	)
	h.expectOffering("meshy/meshy-7.5/text-to-3d")
	if h.tool.ResultFields.ModelNote == "" || !strings.Contains(h.chat.Presentation.Messages.RetiredModelFallback, "{from}") {
		t.Fatalf("the 3D tool declares no model note: %+v / %q", h.tool.ResultFields, h.chat.Presentation.Messages.RetiredModelFallback)
	}
	switched := []chat.RetiredModelSwitch{{Domain: "model-3d", From: "meshy-7", FromName: "Meshy 7", To: "meshy-7.5", ToName: "Meshy 7.5"}}
	result, payload := h.run(t, chat.TurnOptions{
		CreativeDomain: "model-3d", AIModel: "meshy-7.5", ExplicitModel3D: "meshy-7.5", RetiredModels: switched,
	})
	if h.gateway.submitted.OfferingID != "meshy/meshy-7.5/text-to-3d" {
		t.Fatalf("submitted = %#v", h.gateway.submitted)
	}
	want := strings.NewReplacer("{from}", "Meshy 7", "{to}", "Meshy 7.5").Replace(h.chat.Presentation.Messages.RetiredModelFallback)
	if payload[h.tool.ResultFields.ModelNote] != want {
		t.Fatalf("model note = %v, want %q (payload %v)", payload[h.tool.ResultFields.ModelNote], want, payload)
	}
	if result.ModelUse == nil || result.ModelUse.Source != "user" {
		t.Fatalf("the lock decided this step: model use = %+v", result.ModelUse)
	}

	// A turn without a switch (or a switch for the other domain) has no note.
	for name, options := range map[string]chat.TurnOptions{
		"no switch": {CreativeDomain: "model-3d", AIModel: "meshy-7.5", ExplicitModel3D: "meshy-7.5"},
		"other domain": {CreativeDomain: "model-3d", AIModel: "meshy-7.5", ExplicitModel3D: "meshy-7.5",
			RetiredModels: []chat.RetiredModelSwitch{{Domain: "image", From: "old", FromName: "Old", To: "new", ToName: "New"}}},
	} {
		h := newRetiredNoteHarness(t,
			generation.Offering{ID: "meshy/meshy-7.5/text-to-3d", ModelID: "meshy-7.5", ModelName: "Meshy 7.5", Default: true},
		)
		h.expectOffering("meshy/meshy-7.5/text-to-3d")
		_, payload := h.run(t, options)
		if _, noted := payload[h.tool.ResultFields.ModelNote]; noted {
			t.Fatalf("%s: got a note %v", name, payload)
		}
	}
}

// #1087: the workspace picker's retired value is only a display value now. A
// step that no lock and no structured request decided ran on the successor
// because the purpose recommended it (or the Agent named it, or it is the
// default): the reply's closing model line says which, and "the model you
// picked is retired, this step used the successor" would contradict it.
func TestRetiredPickNoteIsNotWrittenForAStepThePurposeOrTheAgentChose(t *testing.T) {
	t.Parallel()
	switched := []chat.RetiredModelSwitch{{Domain: "model-3d", From: "meshy-7", FromName: "Meshy 7", To: "meshy-7.5", ToName: "Meshy 7.5"}}
	offering := generation.Offering{ID: "meshy/meshy-7.5/text-to-3d", ModelID: "meshy-7.5", ModelName: "Meshy 7.5", Default: true}
	for name, testCase := range map[string]struct {
		arguments  string
		wantSource string
	}{
		"the purpose recommended the successor": {arguments: `{"prompt":"a stone fox"}`, wantSource: "profile"},
		"the Agent named the successor":         {arguments: `{"prompt":"a stone fox","model":"meshy-7.5"}`, wantSource: "agent"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRetiredNoteHarness(t, offering)
			h.expectOffering("meshy/meshy-7.5/text-to-3d")
			h.arguments = testCase.arguments
			// The picker still shows the successor, the session has no lock.
			result, payload := h.run(t, chat.TurnOptions{CreativeDomain: "model-3d", AIModel: "meshy-7.5", RetiredModels: switched})
			if h.gateway.submitted.OfferingID != "meshy/meshy-7.5/text-to-3d" {
				t.Fatalf("submitted = %#v", h.gateway.submitted)
			}
			if result.ModelUse == nil || result.ModelUse.Source != testCase.wantSource {
				t.Fatalf("model use = %+v, want source %q", result.ModelUse, testCase.wantSource)
			}
			if note, noted := payload[h.tool.ResultFields.ModelNote]; noted {
				t.Fatalf("a step the lock did not decide got the retired-pick note %v", note)
			}
		})
	}
}

// #1087: a tool that declares a model note but no model_choice result key
// still says the person's retired lock moved: who chose the step is worked out
// for the note even though the result does not report it. A step no lock
// decided still has no note.
func TestRetiredLockNoteWithoutAModelChoiceKey1087(t *testing.T) {
	t.Parallel()
	switched := []chat.RetiredModelSwitch{{Domain: "model-3d", From: "meshy-7", FromName: "Meshy 7", To: "meshy-7.5", ToName: "Meshy 7.5"}}
	offering := generation.Offering{ID: "meshy/meshy-7.5/text-to-3d", ModelID: "meshy-7.5", ModelName: "Meshy 7.5", Default: true}
	for name, testCase := range map[string]struct {
		lock     string
		wantNote bool
	}{
		"the lock decided": {lock: "meshy-7.5", wantNote: true},
		"no lock":          {lock: "", wantNote: false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRetiredNoteHarness(t, offering)
			h.tool.ResultFields.ModelChoice = ""
			h.expectOffering("meshy/meshy-7.5/text-to-3d")
			result, payload := h.run(t, chat.TurnOptions{CreativeDomain: "model-3d", AIModel: "meshy-7.5",
				ExplicitModel3D: testCase.lock, RetiredModels: switched})
			if result.ModelUse != nil {
				t.Fatalf("a tool without model_choice reported a model use: %+v", result.ModelUse)
			}
			_, noted := payload[h.tool.ResultFields.ModelNote]
			if noted != testCase.wantNote {
				t.Fatalf("model note present = %v, want %v (payload %v)", noted, testCase.wantNote, payload)
			}
		})
	}
}

// #1391: the person's structured multiview request named Meshy 7.1 multiview and
// the service moved it, so the step says so, although the multiview tool ignores
// the workspace pick. A moved pick of the 3D domain is not this step's model.
func TestMovedMultiviewRequestSaysSo1391(t *testing.T) {
	t.Parallel()
	moved := chat.RetiredModelSwitch{Domain: chat.ModelShapeMultiviewTo3D, From: "meshy-7.1-multiview", FromName: "Meshy 7.1 多视图",
		To: "meshy-7.5-multiview", ToName: "Meshy 7.5 多视图"}
	pick := chat.RetiredModelSwitch{Domain: "model-3d", From: "meshy-7.1", FromName: "Meshy 7.1", To: "meshy-7.5", ToName: "Meshy 7.5"}
	for name, test := range map[string]struct {
		switches []chat.RetiredModelSwitch
		noted    bool
	}{
		"the request moved":              {[]chat.RetiredModelSwitch{moved}, true},
		"the request and the pick moved": {[]chat.RetiredModelSwitch{pick, moved}, true},
		"only the pick moved":            {[]chat.RetiredModelSwitch{pick}, false},
	} {
		t.Run(name, func(t *testing.T) {
			scenario := meshyScenario(nil)
			scenario.retired = test.switches
			run := runMultiviewIn(t, scenario, nil, `{}`, &chat.MultiviewRequest{Model: "meshy-7.5-multiview",
				Views: []chat.MultiviewView{{View: "front", AssetID: "upload-1"}, {View: "left", AssetID: "upload-2"}}})
			wantMeshyRun(t, run)
			want := strings.NewReplacer("{from}", moved.FromName, "{to}", moved.ToName).Replace(run.chat.Presentation.Messages.RetiredModelFallback)
			note, _ := run.content["model_note"].(string)
			if (note == want) != test.noted || !test.noted && note != "" {
				t.Fatalf("model note = %q, noted = %v", note, test.noted)
			}
		})
	}
}

// #358: the retired-model note follows the turn locale. Only Schema names are
// translated; a person's or provider's own string stays as it is.
func TestRetiredModelNoteTranslatesOnlySchemaNames(t *testing.T) {
	t.Parallel()
	fromZH := "生成失败"
	toZH := "生成异常"
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	fromZH = application.Chat.Presentation.Messages.GenerationFailed
	toZH = application.Chat.Presentation.Messages.GenerationError
	fromEN, toEN := texts.Text("en", fromZH), texts.Text("en", toZH)
	if fromZH == "" || toZH == "" || fromEN == fromZH || toEN == toZH {
		t.Fatalf("need distinct default and English Schema names: %q/%q %q/%q", fromZH, fromEN, toZH, toEN)
	}

	h := newRetiredNoteHarness(t,
		generation.Offering{ID: "meshy/meshy-7.5/text-to-3d", ModelID: "meshy-7.5", Default: true},
	)
	h.expectOffering("meshy/meshy-7.5/text-to-3d")
	_, payload := h.run(t, chat.TurnOptions{
		CreativeDomain: "model-3d", AIModel: "meshy-7.5", ExplicitModel3D: "meshy-7.5", Locale: "en",
		RetiredModels: []chat.RetiredModelSwitch{{Domain: "model-3d", From: "meshy-7", FromName: fromZH,
			To: "meshy-7.5", ToName: toZH}},
	})
	want := strings.NewReplacer("{from}", fromEN, "{to}", toEN).Replace(
		texts.Text("en", h.chat.Presentation.Messages.RetiredModelFallback))
	if payload[h.tool.ResultFields.ModelNote] != want {
		t.Fatalf("model note = %v, want %q", payload[h.tool.ResultFields.ModelNote], want)
	}

	// A name that is not Schema copy is not translated.
	h = newRetiredNoteHarness(t,
		generation.Offering{ID: "meshy/meshy-7.5/text-to-3d", ModelID: "meshy-7.5", Default: true},
	)
	h.expectOffering("meshy/meshy-7.5/text-to-3d")
	_, payload = h.run(t, chat.TurnOptions{
		CreativeDomain: "model-3d", AIModel: "meshy-7.5", ExplicitModel3D: "meshy-7.5", Locale: "en",
		RetiredModels: []chat.RetiredModelSwitch{{Domain: "model-3d", From: "meshy-7", FromName: "user named model",
			To: "meshy-7.5", ToName: "user successor"}},
	})
	want = strings.NewReplacer("{from}", "user named model", "{to}", "user successor").Replace(
		texts.Text("en", h.chat.Presentation.Messages.RetiredModelFallback))
	if payload[h.tool.ResultFields.ModelNote] != want {
		t.Fatalf("user names changed: %v, want %q", payload[h.tool.ResultFields.ModelNote], want)
	}
}
