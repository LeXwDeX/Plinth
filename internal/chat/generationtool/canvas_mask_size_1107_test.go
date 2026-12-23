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
	ignored := masked()
	ignored.Tool.SelectionMask = ""
	agentChose := &Executor{chat: schema,
		offeringParameters: func(_, _, _ string) map[string]json.RawMessage {
			return map[string]json.RawMessage{"size": json.RawMessage(`"3840x2160"`)}
		},
		offeringParameterStates: func(_, _, _ string) map[string]RememberedParameter {
			return map[string]RememberedParameter{"size": {Value: json.RawMessage(`"3840x2160"`), Source: "agent"}}
		}}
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
		"the size the Agent chose":          {agentChose, masked(), composing, "3840x2160", ""},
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
