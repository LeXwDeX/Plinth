package generationtool

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #284/#653: the web client's canvas size notice computes the size a canvas
// turn sends from the same Schema declarations (src/lib/workspace/canvas-size.ts,
// canvasRatioTurnOutput). Both read testdata/canvas_turn_sizes.json, so the
// notice and the submitted size cannot drift apart: the highest quality at the
// canvas ratio, or at the nearest ratio a model has. #296: the cases with
// source "reference" are a chat edit of one uploaded picture with no size
// chosen; the client computes them with referenceTurnOutput.
func TestCanvasTurnSizesSharedWithTheWebClient(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	executor := Executor{chat: product.Application().Chat, canvasArtboard: product.Application().Canvas.Frontend.Artboard}
	raw, err := os.ReadFile("testdata/canvas_turn_sizes.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Offerings map[string]generation.Offering
		Cases     []struct {
			Name, Source, Offering, Parameter, Value, Ratio, Pixels string
			Width, Height                                           int
			Nearest, Masked                                         bool
			Also                                                    map[string]string
		}
	}
	if err := json.Unmarshal(raw, &fixture); err != nil || len(fixture.Cases) == 0 {
		t.Fatalf("fixture: %v", err)
	}
	for _, test := range fixture.Cases {
		t.Run(test.Name, func(t *testing.T) {
			offering, ok := fixture.Offerings[test.Offering]
			if !ok {
				offering, ok = product.Get(generation.OfferingID(test.Offering))
			}
			if !ok {
				t.Fatalf("offering %s is neither in the fixture nor in the default Schema", test.Offering)
			}
			picked := canvasRatioValues(offering, executor.canvasArtboard, test.Width, test.Height)
			if test.Source == "reference" {
				picked = referenceSizeValues(offering, nil, test.Width, test.Height)
			}
			input := map[string]any{}
			command := canvasCommand(executor.chat, test.Width, test.Height)
			if test.Source == "mask" {
				var masked bool
				command.Options.SelectionMask = &chat.SelectionMask{MaskAssetID: "mask", Width: test.Width, Height: test.Height}
				if picked, masked = executor.canvasTurnValues(command, offering, input, test.Width, test.Height); masked != test.Masked {
					t.Fatalf("masked = %v; want %v (%v)", masked, test.Masked, picked)
				}
			}
			for name, value := range picked {
				input[name] = value
			}
			// The submitted input is normalised with the Offering's forced values.
			schema.ApplyForcedValues(offering.Parameters, input)
			if input[test.Parameter] != test.Value {
				t.Fatalf("%s = %v; want %s (input %v)", test.Parameter, input[test.Parameter], test.Value, input)
			}
			for name, value := range test.Also {
				if input[name] != value {
					t.Fatalf("%s = %v; want %s (input %v)", name, input[name], value, input)
				}
			}
			if test.Pixels != "" {
				size, _ := parseSizeValue(test.Value)
				if pixels, ok := executor.ratioPixels(offering, input, size); !ok || pixels.Value != test.Pixels {
					t.Fatalf("pixels = %v; want %s", pixels.Value, test.Pixels)
				}
			}
			if test.Source == "reference" {
				template := executor.chat.Context.ReferenceOutputSizeTemplate
				if test.Nearest {
					template = executor.chat.Context.ReferenceOutputSizeNearestTemplate
				}
				reference := fmt.Sprintf("%d×%d", test.Width, test.Height)
				want := strings.NewReplacer("{reference}", reference, "{size}", test.Value).Replace(template)
				if got := executor.referenceSizeNoteFor(offering, input, nil, test.Width, test.Height, nil); got != want {
					t.Fatalf("note = %q\nwant   %q", got, want)
				}
				return
			}
			submitted, _ := json.Marshal(input)
			template := executor.chat.Context.CanvasOutputSizeTemplate
			if test.Nearest {
				template = executor.chat.Context.CanvasOutputSizeNearestTemplate
			}
			if test.Masked {
				template = strings.ReplaceAll(executor.chat.Context.CanvasOutputSizeMaskedTemplate, "{canvas}", fmt.Sprintf("%dx%d", test.Width, test.Height))
			}
			if shape := canvasShapeOf(executor.canvasArtboard, test.Width, test.Height); shape.Label != test.Ratio {
				t.Fatalf("canvas ratio = %s; want %s", shape.Label, test.Ratio)
			}
			want := strings.NewReplacer("{ratio}", test.Ratio, "{size}", test.Value).Replace(template)
			if got := executor.canvasSizeNote(command, offering, submitted); got != want {
				t.Fatalf("note = %q\nwant   %q", got, want)
			}
		})
	}
}
