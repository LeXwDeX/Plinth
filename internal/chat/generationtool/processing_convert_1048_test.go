package generationtool_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1048: with no route that delivers the requested format, the ordinary
// Offering order must not pick a converter whose own fixed target is another
// format (the local to-glTF routes) and then refuse it with a misleading
// "requires target format" reason. Nothing is submitted, and the refusal is
// the Schema's own sentence naming the formats the services that did take the
// model deliver, so the person can continue with one of them.
func TestConvertModelFormatWithoutARouteDoesNotFallBackToAnotherFixedFormat(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	// A saved GLB over Meshy Convert's inline limit: only the local glTF
	// converters still take it, and they cannot deliver FBX.
	large := modelTask("large-1", "owner-a", "session-a", h.meshy, "animation", "glb")
	large.Assets[0].Size = 71 << 20
	h.gateway.tasks[large.ID] = large
	result, _ := h.run("convert_model_format", `{"source_task_id":"large-1","format":"FBX"}`)
	h.expectRejected(result, "No available service can convert this model to FBX")
	for _, unwanted := range []string{"requires target format", "local/", "to-gltf"} {
		if strings.Contains(result.Error, unwanted) {
			t.Fatalf("refusal %q still carries the misleading fallback reason %q", result.Error, unwanted)
		}
	}
	// The workable option: the format those services do deliver.
	if !strings.Contains(result.Error, "gltf") {
		t.Fatalf("refusal %q does not name the format the remaining services deliver", result.Error)
	}
}

// The same source still converts to the format the fixed converters deliver.
func TestConvertModelFormatKeepsTheFixedConverterForItsOwnFormat(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	large := modelTask("large-1", "owner-a", "session-a", h.meshy, "animation", "glb")
	large.Assets[0].Size = 71 << 20
	h.gateway.tasks[large.ID] = large
	result, _ := h.run("convert_model_format", `{"source_task_id":"large-1","format":"gltf"}`)
	if result.NoSubmission || h.gateway.submitCount != 1 || !strings.HasSuffix(string(h.gateway.frozen[0].OfferingID), "/to-gltf") {
		t.Fatalf("a glTF request must still reach a glTF converter: %+v frozen=%+v", result, h.gateway.frozen)
	}
}

// A model no converter accepts at all is still refused as an incompatible
// source, not as a missing format route: there is no format to offer instead.
func TestConvertModelFormatOfAModelNoConverterTakesIsStillSourceIncompatible(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	// An FBX over Meshy Convert's inline limit: the local converters take only
	// GLB or glTF, so no Offering binds it.
	large := modelTask("large-fbx", "owner-a", "session-a", h.meshy, "animation", "fbx")
	large.Assets[0].Size = 71 << 20
	h.gateway.tasks[large.ID] = large
	result, _ := h.run("convert_model_format", `{"source_task_id":"large-fbx","format":"OBJ"}`)
	h.expectRejected(result, "accepts this model")
	if strings.Contains(result.Error, "No available service can convert") {
		t.Fatalf("a source no converter takes was refused as a missing format route: %q", result.Error)
	}
}

// #1048 review: a format no route provides must not fall back to a converter
// that does not take the format argument at all (Meshy Convert asked for a
// format outside its list), where the call would be refused for an
// unsupported argument, possibly after a paid-service question. The refusal
// names the formats the converters taking the model deliver.
func TestConvertModelFormatToAFormatNoConverterDeliversNamesTheDeliveredFormats(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	h.gateway.parameterFixture = func(offering generation.Offering) generation.Offering {
		offering.Enabled = offering.Enabled && offering.ID != "tripo/tripo-v3.1/format-conversion"
		return offering
	}
	result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"PLY"}`)
	h.expectRejected(result, "No available service can convert this model to PLY")
	if h.gateway.submitCount != 0 || strings.Contains(result.Error, "is not supported") {
		t.Fatalf("an undeliverable format reached a converter: %+v", result)
	}
	for _, format := range []string{"gltf", "fbx"} {
		if !strings.Contains(result.Error, format) {
			t.Fatalf("refusal %q does not name the delivered format %q", result.Error, format)
		}
	}
}

// #1048 review round 3: a converter that does not take the format argument and
// has no whole-run route to name is not skipped silently, which would blame the
// source ("no service accepts this model"); it is still refused for the
// unsupported argument.
func TestConvertModelFormatKeepsAConverterWithoutFormatsToName(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	h.gateway.parameterFixture = func(offering generation.Offering) generation.Offering {
		offering.Enabled = offering.Enabled && offering.ID == "meshy/processing/convert"
		return offering
	}
	// Without model_delivery routes Meshy Convert has no whole-run formats.
	config := h.config
	config.ModelDelivery = catalog.ModelDeliverySchema{}
	var err error
	if h.executor, err = generationtool.New(config); err != nil {
		t.Fatal(err)
	}
	result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"PLY"}`)
	if !result.NoSubmission || h.gateway.submitCount != 0 {
		t.Fatalf("an unsupported format argument was submitted: %+v", result)
	}
	if strings.Contains(result.Error, "accepts this model") || strings.Contains(result.Error, "No available service can convert") {
		t.Fatalf("a converter that takes the model was refused as if none did: %q", result.Error)
	}
	if !strings.Contains(result.Error, "format") {
		t.Fatalf("refusal %q does not name the unsupported format argument", result.Error)
	}
}

// #1048 review: a fixed converter's own format asked for in another case is
// not a conflict, on the ordinary Offering order too, and the declared value
// is what is frozen.
func TestConvertModelFormatMatchesAFixedFormatWithoutCase(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	h.gateway.parameterFixture = func(offering generation.Offering) generation.Offering {
		offering.Enabled = offering.Enabled && strings.HasPrefix(string(offering.ID), "local/")
		return offering
	}
	// No delivery route: only the ordinary order and its fixed-format rule.
	config := h.config
	config.ModelDelivery = catalog.ModelDeliverySchema{}
	var err error
	if h.executor, err = generationtool.New(config); err != nil {
		t.Fatal(err)
	}
	result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"GLTF"}`)
	if result.NoSubmission || h.gateway.submitCount != 1 || !strings.HasSuffix(string(h.gateway.frozen[0].OfferingID), "/to-gltf") ||
		h.frozenInput(0)["format"] != "gltf" {
		t.Fatalf("GLTF was not converted by the fixed glTF converter: %+v frozen=%+v", result, h.gateway.frozen)
	}
}
