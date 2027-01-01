package generationtool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1107: a canvas turn that redraws a selection asks for the board's size when
// the Offering composes the result back onto the snapshot; the highest size of
// the ratio (#653) could not be composed. Everything else keeps its size rule.
func TestCanvasTurnWithASelectionKeepsTheBoardSize(t *testing.T) {
	t.Parallel()
	_, schema := handleExecutor(t)
	offering := func(options string) generation.Offering {
		result := pixelSizeOffering()
		result.ProviderOptions = json.RawMessage(options)
		result.Parameters = append(result.Parameters, generation.Parameter{Name: "mask", Type: "asset", Semantic: generation.SemanticMask})
		return result
	}
	composing := offering(`{"mask_composite":{"background_tolerance":12}}`)
	masked := func() chat.ToolCommand {
		command := canvasCommand(schema, 2048, 1365)
		command.Tool.SelectionMask = selectionMaskBinding
		command.Options.SelectionMask = &chat.SelectionMask{MaskAssetID: "mask", Width: 2048, Height: 1365}
		return command
	}
	beyond := masked() // 4096×4096 is above the model's maximum: nothing covers it.
	beyond.Options.Selection = canvasCommand(schema, 4096, 4096).Options.Selection
	uncomposed := func(size, canvas string) string {
		return strings.NewReplacer("{size}", size, "{canvas}", canvas).Replace(schema.Context.CanvasOutputSizeUncomposedTemplate)
	}
	ignored := masked()
	ignored.Tool.SelectionMask = ""
	agentChose := &Executor{chat: schema,
		offeringParameters: func(_, _, _ string) map[string]json.RawMessage {
			return map[string]json.RawMessage{"size": json.RawMessage(`"3840x2160"`)}
		},
		offeringParameterStates: func(_, _, _ string) map[string]RememberedParameter {
			return map[string]RememberedParameter{"size": {Value: json.RawMessage(`"3840x2160"`), Source: "agent"}}
		}}
	// A custom Catalog without the text keeps the note it had (#1328).
	older := schema
	older.Context.CanvasOutputSizeUncomposedTemplate = ""
	olderChose := &Executor{chat: older, offeringParameters: agentChose.offeringParameters, offeringParameterStates: agentChose.offeringParameterStates}
	note := strings.NewReplacer("{size}", "2064x1376", "{canvas}", "2048x1365").Replace(schema.Context.CanvasOutputSizeMaskedTemplate)
	highest := strings.NewReplacer("{ratio}", "3:2", "{size}", "3504x2336").Replace(schema.Context.CanvasOutputSizeTemplate)
	for name, test := range map[string]struct {
		executor   *Executor
		command    chat.ToolCommand
		offering   generation.Offering
		size, note string
	}{
		"selection":                         {&Executor{chat: schema}, masked(), composing, "2064x1376", note},
		"no selection":                      {&Executor{chat: schema}, canvasCommand(schema, 2048, 1365), composing, "3504x2336", highest},
		"a tool that takes no mask":         {&Executor{chat: schema}, ignored, composing, "3504x2336", highest},
		"an Offering that composes nothing": {&Executor{chat: schema}, masked(), offering(`{}`), "3504x2336", highest},
		"the size the Agent chose":          {agentChose, masked(), composing, "3840x2160", uncomposed("3840x2160", "2048x1365")},
		"that size without a selection":     {agentChose, canvasCommand(schema, 2048, 1365), composing, "3840x2160", ""},
		"that size, nothing composed":       {agentChose, masked(), offering(`{}`), "3840x2160", ""},
		"that size, an older Catalog":       {olderChose, masked(), composing, "3840x2160", ""},
		"a board nothing covers":            {&Executor{chat: schema}, beyond, composing, "2880x2880", uncomposed("2880x2880", "4096x4096")},
	} {
		t.Run(name, func(t *testing.T) {
			raw, _, err := test.executor.buildInput(context.Background(), test.command, test.offering, map[string]json.RawMessage{}, "edit", nil, nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			var input map[string]any
			if err := json.Unmarshal(raw, &input); err != nil {
				t.Fatal(err)
			}
			if input["size"] != test.size {
				t.Errorf("size = %v; want %s", input["size"], test.size)
			}
			if got := test.executor.canvasSizeNote(test.command, test.offering, raw); got != test.note {
				t.Errorf("note = %q\nwant   %q", got, test.note)
			}
		})
	}
}

// Off the canvas the mask is the Agent's own (create_selection_mask): the size
// covers the first picture, which the result is composed back onto.
func TestMaskedEditOutsideACanvasTurnCoversThePicture(t *testing.T) {
	t.Parallel()
	_, schema := handleExecutor(t)
	composing := referencedPixelOffering()
	composing.Parameters = append(composing.Parameters, generation.Parameter{Name: "mask", Type: "asset", Semantic: generation.SemanticMask})
	plain := composing
	composing.ProviderOptions = json.RawMessage(`{"mask_composite":{"background_tolerance":12}}`)
	masked := map[string]json.RawMessage{"mask": json.RawMessage(`"mask"`)}
	pictures := measuredReferences{"picture": {1400, 900}, "other": {2048, 2048}, "huge": {4096, 4096}}
	note := strings.NewReplacer("{size}", "1568x1008", "{canvas}", "1400x900").Replace(schema.Context.CanvasOutputSizeMaskedTemplate)
	uncomposed := strings.NewReplacer("{size}", "1024x1024", "{canvas}", "1400x900").Replace(schema.Context.CanvasOutputSizeUncomposedTemplate)
	nearest := strings.NewReplacer("{reference}", "1400×900", "{size}", "1408x896").Replace(schema.Context.ReferenceOutputSizeNearestTemplate)
	for name, test := range map[string]struct {
		offering   generation.Offering
		arguments  map[string]json.RawMessage
		references []string
		remembered string
		size       any
		note       string
	}{
		"a mask":                            {composing, masked, []string{"picture"}, "", "1568x1008", note},
		"a mask and another reference":      {composing, masked, []string{"picture", "other"}, "", "1568x1008", note},
		"no mask":                           {composing, nil, []string{"picture"}, "", "1408x896", nearest},
		"no mask and another reference":     {composing, nil, []string{"picture", "other"}, "", nil, ""},
		"an Offering that composes nothing": {plain, masked, []string{"picture"}, "", "1408x896", nearest},
		"nothing covers the first of two":   {composing, masked, []string{"huge", "other"}, "", nil, ""},
		"a size somebody chose":             {composing, masked, []string{"picture"}, `"1024x1024"`, "1024x1024", uncomposed},
		"that size without a mask":          {composing, nil, []string{"picture"}, `"1024x1024"`, "1024x1024", ""},
		"that size, nothing composed":       {plain, masked, []string{"picture"}, `"1024x1024"`, "1024x1024", ""},
	} {
		t.Run(name, func(t *testing.T) {
			executor := &Executor{chat: schema, references: pictures, offeringParameters: func(_, _, _ string) map[string]json.RawMessage {
				if test.remembered == "" {
					return nil
				}
				return map[string]json.RawMessage{"size": json.RawMessage(test.remembered)}
			}}
			command := chat.ToolCommand{OwnerID: "owner", SessionID: "session", Tool: schema.Tools[0]}
			raw, _, err := executor.buildInput(context.Background(), command, test.offering, test.arguments, "edit", test.references, nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			var input map[string]any
			if err := json.Unmarshal(raw, &input); err != nil {
				t.Fatal(err)
			}
			if input["size"] != test.size {
				t.Errorf("size = %v; want %v", input["size"], test.size)
			}
			if got := executor.referenceSizeNote(context.Background(), command, test.offering, raw); got != test.note {
				t.Errorf("note = %q\nwant   %q", got, test.note)
			}
		})
	}
}

// The transparent default of a call (#1315, 2K) never moves a masked edit off
// the size that can be composed: the shipped Offering, the Agent asking for a
// transparent background, a selection on the canvas and a mask of its own.
func TestAMaskedEditAskedForTransparentKeepsTheComposableSize(t *testing.T) {
	t.Parallel()
	session := newCall1315Session(t)
	for name, test := range map[string]struct {
		width, height int
		size          string
	}{
		"the board's own size":  {2048, 1152, "2048x1152"},
		"a board off the grid":  {2048, 1365, "2064x1376"},
		"a board above 2K":      {3840, 2160, "3840x2160"},
		"a board below minimum": {512, 512, "816x816"},
	} {
		selection := session.command("", "transparent")
		selection.Options = canvasCommand(session.schema, test.width, test.height).Options
		selection.Options.SelectionMask = &chat.SelectionMask{MaskAssetID: "mask", Width: test.width, Height: test.height}
		if got := session.input(selection, call1315GPT, "wide"); got["mask"] == nil || got["size"] != test.size {
			t.Errorf("%s: mask = %v size = %v, want %s", name, got["mask"], got["size"], test.size)
		}
	}
	own := session.command("", "transparent")
	own.Call.Arguments = json.RawMessage(`{"prompt":"the helmet","background":"transparent","mask":"mask"}`)
	if got := session.input(own, call1315GPT, "wide", "large"); got["size"] != "1536x1024" {
		t.Errorf("the Agent's mask on the first of two: size = %v, want 1536x1024", got["size"])
	}
}
