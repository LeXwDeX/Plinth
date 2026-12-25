package generationtool

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #296: editing one picture keeps its shape. Outside a canvas turn, a tool
// whose Schema declares reference_size "single" takes the output size from
// the one reference picture it sends, when nobody chose a size: no value from
// the turn, the session (the 参数 panel, #246), the Agent's set_params or a
// Skill, only the Offering's default. Each output-size parameter a person may
// choose then gets the legal value closest to the picture, by the same rule as
// the canvas (canvasSizeChoice, #284): the picture's own size when legal, else
// its size snapped to the parameter's grid, else the option of the nearest
// shape and then the nearest pixel count. A chosen size always wins, several
// references keep the defaults (no single shape to follow), and on a canvas
// turn the artboard sets the size (#272). The web client's notice computes the
// same value (referenceTurnOutput in src/lib/workspace/canvas-size.ts); both
// run testdata/canvas_turn_sizes.json.
//
// #1107: a call with the Agent's own mask (create_selection_mask) edits the
// first picture. An Offering that composes the result back onto it is asked for
// the size covering that picture, also when other references follow it.

const referenceSizeSingle = "single"

// referenceSizeApplies reports whether the step's reference may set its output
// size: the tool declares it, the turn's canvas does not set it, and exactly
// one picture is sent, or a masked edit of the first one is composed (#1107).
func (executor *Executor) referenceSizeApplies(command chat.ToolCommand, offering generation.Offering, input map[string]any, references int) bool {
	return command.Tool.ReferenceSize == referenceSizeSingle && executor.canvasLayout(command) == nil &&
		(references == 1 || references > 1 && composesMask(offering, input, false))
}

// referenceTurnValues are the values the first of the sent pictures sets, and
// whether they are those of a masked edit (#1107). Without a mask, or when no
// legal size covers the picture, only a single reference sets them
// (referenceSizeValues, which reads callDefaults).
func referenceTurnValues(offering generation.Offering, input map[string]any, callDefaults map[string]json.RawMessage, references, width, height int) (map[string]string, bool) {
	if composesMask(offering, input, false) {
		if values := coveringValues(offering, width, height); len(values) > 0 {
			return values, true
		}
	}
	if references > 1 {
		return nil, false
	}
	return referenceSizeValues(offering, callDefaults, width, height), false
}

// ApplyMaskedOutputSize sets the output size of a masked edit started outside
// the chat (the external MCP, #1328) to the one covering its first picture of
// width×height, so that the result is composed back onto it: the same rule as
// referenceTurnValues. An output size the input already names is a choice (the
// caller's or the session purpose's) and is kept. The input is left as it is
// without a mask to compose, for a picture whose size is unknown (0) and for
// one no legal size covers.
func ApplyMaskedOutputSize(offering generation.Offering, input map[string]any, width, height int) {
	if !composesMask(offering, input, false) {
		return
	}
	for _, parameter := range canvasSizeParameters(offering) {
		if _, named := input[parameter.Name]; named {
			return
		}
	}
	for name, value := range coveringValues(offering, width, height) {
		input[name] = value
	}
}

// UncomposedMaskedSize is the output size of a frozen masked edit whose result
// cannot be composed back onto its first picture of width×height (#1328): it is
// neither that picture's size nor the one covering it. Empty when the result is
// composed, or there is no mask to compose.
func UncomposedMaskedSize(offering generation.Offering, input map[string]any, width, height int) string {
	if !composesMask(offering, input, false) {
		return ""
	}
	covering := coveringValues(offering, width, height)
	for _, parameter := range canvasSizeParameters(offering) {
		text, _ := input[parameter.Name].(string)
		size, ok := parseSizeValue(text)
		if !ok || size.matches(width, height) {
			continue
		}
		if fits, ok := parseSizeValue(covering[parameter.Name]); ok && size.Width == fits.Width && size.Height == fits.Height {
			continue
		}
		return text
	}
	return ""
}

// uncomposedSizeNote is the chat's note for a masked edit whose result was not
// composed back onto its first picture of width×height (UncomposedMaskedSize);
// empty for any other step, or when the Schema has no text for it.
func (executor *Executor) uncomposedSizeNote(offering generation.Offering, input map[string]any, width, height int, localize func(string) string) string {
	template := executor.chat.Context.CanvasOutputSizeUncomposedTemplate
	size := UncomposedMaskedSize(offering, input, width, height)
	if size == "" || strings.TrimSpace(template) == "" {
		return ""
	}
	if localize != nil {
		template = localize(template)
	}
	return strings.NewReplacer("{size}", size, "{canvas}", fmt.Sprintf("%dx%d", width, height)).Replace(template)
}

// referenceDimensions reads the pixel size of an input asset the owner holds.
// It reports false when the resolver cannot measure pictures or the picture
// has no readable size; the size is then left to the defaults.
func (executor *Executor) referenceDimensions(ctx context.Context, owner string, asset generation.AssetID) (int, int, bool) {
	reader, ok := executor.references.(chat.ImageDimensionReader)
	if !ok || asset == "" {
		return 0, 0, false
	}
	width, height, err := reader.ImageDimensions(ctx, owner, string(asset))
	if err != nil || width <= 0 || height <= 0 {
		return 0, 0, false
	}
	return width, height, true
}

// referenceSizeValues are the output-size values the rule picks for a picture
// of this size, one per output-size parameter a person may choose.
// callDefaults is the call's own default size (#1315): the output then has the
// picture's shape and at most that many pixels, not the picture's own size.
func referenceSizeValues(offering generation.Offering, callDefaults map[string]json.RawMessage, width, height int) map[string]string {
	values := map[string]string{}
	for _, parameter := range canvasSizeParameters(offering) {
		value, ok := "", false
		if bounded, sized := callDefaultParameter(callDefaults, parameter); sized {
			value, ok = canvasRatioChoice(bounded, canvasShape{Ratio: float64(width) / float64(height)})
		} else {
			value, ok = canvasSizeChoice(parameter, width, height)
		}
		if ok {
			values[parameter.Name] = value
		}
	}
	return values
}

// applyReferenceOutputSize sets the output size from the reference picture
// when the rule applies and none of the Offering's output-size parameters was
// chosen. chosen holds the parameters some layer set (not the tool's or the
// Offering's defaults).
func (executor *Executor) applyReferenceOutputSize(
	ctx context.Context,
	command chat.ToolCommand,
	offering generation.Offering,
	input map[string]any,
	chosen map[string]bool,
	callDefaults map[string]json.RawMessage,
	references []generation.AssetID,
) {
	if !executor.referenceSizeApplies(command, offering, input, len(references)) {
		return
	}
	parameters := canvasSizeParameters(offering)
	if len(parameters) == 0 {
		return
	}
	for _, parameter := range parameters {
		if chosen[parameter.Name] {
			return
		}
	}
	width, height, ok := executor.referenceDimensions(ctx, command.OwnerID, references[0])
	if !ok {
		return
	}
	values, _ := referenceTurnValues(offering, input, callDefaults, len(references), width, height)
	for name, value := range values {
		input[name] = value
	}
}

// referenceSizeNote is the Schema's note about the output size of a step whose
// one reference set it, read from the input that was really submitted: it kept
// the picture's shape, or which nearest legal size was used. Empty when the
// rule does not apply or the submitted size is not the one it picks (somebody
// chose it), except for a masked edit that could not be composed (#1328).
func (executor *Executor) referenceSizeNote(ctx context.Context, command chat.ToolCommand, offering generation.Offering, submitted json.RawMessage) string {
	if command.Tool.ResultFields.SizeNote == "" || command.Tool.ReferenceSize != referenceSizeSingle {
		return ""
	}
	var input map[string]any
	if json.Unmarshal(submitted, &input) != nil {
		return ""
	}
	references := submittedReferences(offering, input)
	if !executor.referenceSizeApplies(command, offering, input, len(references)) {
		return ""
	}
	width, height, ok := executor.referenceDimensions(ctx, command.OwnerID, references[0])
	if !ok {
		return ""
	}
	callDefaults, _ := executor.callDefaultValues(command, offering)
	return executor.referenceSizeNoteFor(offering, input, callDefaults, width, height, executor.localizeText(command))
}

// referenceSizeNoteFor words the note for a reference of width×height: the
// submitted output size must be the one the rule picks (after the Offering's
// forced values); a size of the picture's shape follows it, another shape is
// the nearest legal size; a masked edit keeps the picture's own size (#1107),
// or was not composed at the submitted one (#1328).
func (executor *Executor) referenceSizeNoteFor(offering generation.Offering, input map[string]any, callDefaults map[string]json.RawMessage, width, height int, localize func(string) string) string {
	if note := executor.uncomposedSizeNote(offering, input, width, height, localize); note != "" {
		return note
	}
	picked, masked := referenceTurnValues(offering, input, callDefaults, len(submittedReferences(offering, input)), width, height)
	if len(picked) == 0 {
		return ""
	}
	expected := make(map[string]any, len(input))
	for name, value := range input {
		expected[name] = value
	}
	for name, value := range picked {
		expected[name] = value
	}
	schema.ApplyForcedValues(offering.Parameters, expected)
	for name := range picked {
		if fmt.Sprint(expected[name]) != fmt.Sprint(input[name]) {
			return ""
		}
	}
	context := executor.chat.Context
	reference := fmt.Sprintf("%d×%d", width, height)
	for _, parameter := range canvasSizeParameters(offering) {
		text, _ := input[parameter.Name].(string)
		size, ok := parseSizeValue(text)
		if !ok {
			continue
		}
		template := context.ReferenceOutputSizeNearestTemplate
		if size.sameShape(width, height) || executor.ratioSameShape(offering, input, size, width, height) {
			template = context.ReferenceOutputSizeTemplate
		}
		if masked {
			template = context.CanvasOutputSizeMaskedTemplate
		}
		if localize != nil {
			template = localize(template)
		}
		return strings.NewReplacer("{reference}", reference, "{size}", text,
			"{canvas}", fmt.Sprintf("%dx%d", width, height)).Replace(template)
	}
	return ""
}

// sameShape reports whether a size has the shape of width×height. For a
// reference, any size of its shape keeps it: a smaller one is the legal size
// nearest a large picture, not a different picture (unlike a canvas above the
// model's maximum, see followsCanvas).
func (size sizeValue) sameShape(width, height int) bool {
	return math.Abs(math.Log(size.Ratio*float64(height)/float64(width))) < sameRatioTolerance
}

// ratioSameShape reports whether a ratio-only value has the picture's shape
// once read as the pixels the Schema maps it to (see Executor.ratioPixels),
// or the picture is exactly the pixels some table of the Schema maps that
// ratio to, the identification-only table of a retired model included (#1141:
// a Gemini 3 Pro 3072×5504 reference is 9:16 although the output of 9:16 at
// this Offering's 4K is 3060×5440, the same rule canvasShapeOf reads a canvas
// by).
func (executor *Executor) ratioSameShape(offering generation.Offering, input map[string]any, size sizeValue, width, height int) bool {
	if size.Width > 0 {
		return false
	}
	if ratioMapsTo(executor.canvasArtboard, size.Value, width, height) {
		return true
	}
	pixels, ok := executor.ratioPixels(offering, input, size)
	return ok && pixels.Width > 0 && pixels.sameShape(width, height)
}

// submittedReferences are the reference assets of a frozen input.
func submittedReferences(offering generation.Offering, input map[string]any) []generation.AssetID {
	for _, parameter := range offering.Parameters {
		if parameter.Semantic != generation.SemanticReferenceImage {
			continue
		}
		switch value := input[parameter.Name].(type) {
		case string:
			if value != "" {
				return []generation.AssetID{generation.AssetID(value)}
			}
		case []any:
			assets := make([]generation.AssetID, 0, len(value))
			for _, item := range value {
				if id, ok := item.(string); ok && id != "" {
					assets = append(assets, generation.AssetID(id))
				}
			}
			return assets
		}
		return nil
	}
	return nil
}
