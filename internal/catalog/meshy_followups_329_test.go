package catalog_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #329 follow-up C: a generation request that names a retired model's
// Offering directly is refused before anything is frozen or sent, with a
// reason the person can act on (the model that replaces it), as invalid input.
func TestRetiredModelOfferingIsRefusedWithSuccessor(t *testing.T) {
	taskCatalog := meshy329Catalog(t)
	for capability, input := range map[generation.Capability]string{
		generation.TextTo3D:  `{"prompt":"castle"}`,
		generation.ImageTo3D: `{"reference_assets":["asset-1"]}`,
	} {
		id := generation.OfferingID("meshy/meshy-7/" + string(capability))
		_, _, err := taskCatalog.Normalize(capability, id, json.RawMessage(input))
		var domainErr *schema.Error
		if !errors.As(err, &domainErr) || domainErr.Code != schema.ErrInvalidInput {
			t.Fatalf("%s: err = %v, want invalid_input", id, err)
		}
		reason := schema.UserFacingDetail(err)
		if !strings.Contains(strings.ReplaceAll(reason, "Meshy 7.5", ""), "Meshy 7") || !strings.Contains(reason, "Meshy 7.5") {
			t.Fatalf("%s: reason %q does not name the retired model and its successor", id, reason)
		}
	}
	// An Offering that is only switched off (not retired) keeps the old answer.
	_, _, err := taskCatalog.Normalize(generation.TextTo3D, "meshy/unknown/text-to-3d", json.RawMessage(`{"prompt":"x"}`))
	var domainErr *schema.Error
	if !errors.As(err, &domainErr) || domainErr.Code != schema.ErrUnknownOffering || schema.UserFacingDetail(err) != "" {
		t.Fatalf("unknown offering err = %v", err)
	}
}

// The chat service reads the retired models and their successors from the
// Catalog to normalize a turn's model picks (#329 follow-up C).
func TestRetiredModelSuccessorsNameBothModels(t *testing.T) {
	successors := meshy329Catalog(t).RetiredModelSuccessors()
	if len(successors) != 6 {
		t.Fatalf("successors = %+v", successors)
	}
	if gpt := successors[3]; gpt.ModelID != "gpt-image-2.5-sunburst" || gpt.SuccessorModelID != "gpt-image-2.6-sunburst" ||
		gpt.SuccessorModelName != "GPT Image 2.6 Sunburst (OpenAI)" {
		t.Fatalf("gpt image successor = %+v (#224)", gpt)
	}
	if seedream := successors[4]; seedream.ModelID != "doubao-seedream-4-5-251128" || seedream.SuccessorModelID != "doubao-seedream-5-5-261028" ||
		seedream.SuccessorModelName != "Seedream 5.5 (高质量)" {
		t.Fatalf("seedream successor = %+v (#840)", seedream)
	}
	if pro := successors[5]; pro.ModelID != "gemini-3-pro-image" || pro.ModelName != "Gemini 3 Pro (高质量)" ||
		pro.SuccessorModelID != "gemini-nano-banana-3" || pro.SuccessorModelName != "Nano Banana 3 (最新)" ||
		len(pro.OfferingIDs) != 0 {
		t.Fatalf("gemini 3 pro image successor = %+v (#1124)", pro)
	}
	got := successors[0]
	if got.ModelID != "meshy-7" || got.ModelName != "Meshy 7" || got.SuccessorModelID != "meshy-7.5" || got.SuccessorModelName != "Meshy 7.5" {
		t.Fatalf("successor = %+v", got)
	}
	// #1391: the three Meshy 7.1 Offerings stay for history, each with its 7.5
	// Offering of the same capability.
	for index, want := range map[int]map[string]string{
		1: {"meshy/meshy-7.1/text-to-3d": "meshy/meshy-7.5/text-to-3d", "meshy/meshy-7.1/image-to-3d": "meshy/meshy-7.5/image-to-3d"},
		2: {"meshy/meshy-7.1-multiview/image-to-3d": "meshy/meshy-7.5-multiview/image-to-3d"},
	} {
		if entry := successors[index]; !reflect.DeepEqual(entry.SuccessorOfferingIDs, want) {
			t.Fatalf("Meshy 7.1 successor = %+v (#1391)", entry)
		}
	}
}
