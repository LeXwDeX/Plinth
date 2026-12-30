package catalog

import (
	"strings"
	"testing"
)

// #329: application.provider_deprecations lists what Meshy has deprecated or
// retired (models, wire fields, values). Catalog loading rejects any Offering
// of that provider that would send one, except the disabled history records
// named in history_offerings, which can never be enabled again.

func offeringByID(t *testing.T, document map[string]any, id string) map[string]any {
	t.Helper()
	for _, raw := range document["offerings"].([]any) {
		offering := raw.(map[string]any)
		if offering["id"] == id {
			return offering
		}
	}
	t.Fatalf("offering %s missing", id)
	return nil
}

func offeringParameters(offering map[string]any) []any {
	return offering["parameters"].([]any)
}

func providerOptions(offering map[string]any) map[string]any {
	return offering["provider_options"].(map[string]any)
}

func addExemption(document map[string]any, exemption map[string]any) {
	entry := document["application"].(map[string]any)["provider_deprecations"].([]any)[0].(map[string]any)
	existing, _ := entry["exemptions"].([]any)
	entry["exemptions"] = append(existing, exemption)
}

func TestProviderDeprecationsRejectDeprecatedMeshyWire(t *testing.T) {
	t.Parallel()
	if err := mutateDefaultCatalog(t, func(map[string]any) {}); err != nil {
		t.Fatalf("default catalog rejected: %v", err)
	}
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, document map[string]any)
	}{
		{"meshy-7 history offering enabled", func(t *testing.T, document map[string]any) {
			offeringByID(t, document, "meshy/meshy-7/text-to-3d")["enabled"] = true
			discovery := document["application"].(map[string]any)["provider_discovery"].(map[string]any)
			discovery["legacy_models"] = append(discovery["legacy_models"].([]any), map[string]any{"model_id": "meshy-7", "provider_key": "meshy-3d"})
		}},
		{"meshy-7 sent on text to 3d", func(t *testing.T, document map[string]any) {
			providerOptions(offeringByID(t, document, "meshy/meshy-7.5/text-to-3d"))["model_parameter_value"] = "meshy-7"
		}},
		{"meshy-7 sent on multi-image", func(t *testing.T, document map[string]any) {
			providerOptions(offeringByID(t, document, "meshy/meshy-7.5-multiview/image-to-3d"))["model_parameter_value"] = "meshy-7"
		}},
		{"unpinned latest model", func(t *testing.T, document map[string]any) {
			providerOptions(offeringByID(t, document, "meshy/meshy-7.5-multiview/image-to-3d"))["model_parameter_value"] = "latest"
		}},
		{"retired meshy-5 on retexture", func(t *testing.T, document map[string]any) {
			// Retexture sends its model as texture_model since #944; the retired
			// value is still refused when it goes out under the v1 name.
			options := providerOptions(offeringByID(t, document, "meshy/processing/retexture"))
			options["model_parameter"] = "ai_model"
			options["model_parameter_value"] = "meshy-5"
		}},
		{"ultra_mode parameter", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/meshy-7.5/image-to-3d")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "ultra_mode", "label": "超高精度", "type": "boolean"})
		}},
		{"symmetry_mode under another wire name", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/meshy-t2.5/image-to-3d")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "symmetry", "wire_name": "symmetry_mode", "label": "对称", "type": "boolean"})
		}},
		{"hd_texture fixed in a request template", func(t *testing.T, document map[string]any) {
			providerOptions(offeringByID(t, document, "meshy/processing/retexture"))["request_template"] = map[string]any{"hd_texture": true}
		}},
		{"is_a_t_pose fixed in a request template", func(t *testing.T, document map[string]any) {
			providerOptions(offeringByID(t, document, "meshy/meshy-7.5/text-to-3d"))["request_template"] = map[string]any{"is_a_t_pose": true}
		}},
		// #835: v2 Text to 3D makes the textured model in one call; mode and
		// the preview_task_id of the refine are deprecated (stop 2027-03-15).
		{"mode on text to 3d", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/meshy-7.5/text-to-3d")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "mode", "label": "模式", "type": "text"})
		}},
		{"preview_task_id on text to 3d", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/meshy-7.5/text-to-3d")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "preview", "wire_name": "preview_task_id", "label": "预览任务", "type": "text"})
		}},
		{"model_type on image to 3d", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/meshy-t2.5/image-to-3d")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{
				"name": "model_type", "label": "网格类型", "type": "select", "default": "lowpoly",
				"options": []any{map[string]any{"value": "lowpoly", "label": "低模"}},
			})
		}},
		{"remesh resize field", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/processing/remesh")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "resize_height", "label": "调整高度", "type": "number"})
		}},
		{"negative_prompt on retexture", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/processing/retexture")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "negative_prompt", "label": "负向提示词", "type": "text"})
		}},
		{"image_urls on single image to 3d", func(t *testing.T, document map[string]any) {
			for _, raw := range offeringParameters(offeringByID(t, document, "meshy/meshy-7.5/image-to-3d")) {
				if parameter := raw.(map[string]any); parameter["name"] == "reference_assets" {
					parameter["wire_name"] = "image_urls"
				}
			}
		}},
		// #330 left no exemption; an exemption added later must name a listed
		// field, a Meshy Offering, its tracking Issue and a reason.
		{"exemption for a field that is not deprecated", func(t *testing.T, document map[string]any) {
			addExemption(document, map[string]any{"offering_id": "meshy/processing/remesh", "field": "topology", "issue": "#1", "reason": "test"})
		}},
		{"exemption for another provider's offering", func(t *testing.T, document map[string]any) {
			addExemption(document, map[string]any{"offering_id": "tripo/tripo-v3.1/format-conversion", "field": "convert_format_only", "issue": "#1", "reason": "test"})
		}},
		{"exemption without issue", func(t *testing.T, document map[string]any) {
			addExemption(document, map[string]any{"offering_id": "meshy/processing/remesh", "field": "convert_format_only", "issue": "", "reason": "test"})
		}},
		{"history offering is unknown", func(t *testing.T, document map[string]any) {
			deprecations := document["application"].(map[string]any)["provider_deprecations"].([]any)
			entry := deprecations[0].(map[string]any)
			entry["history_offerings"] = append(entry["history_offerings"].([]any), "meshy/missing/text-to-3d")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := mutateDefaultCatalog(t, func(document map[string]any) { tc.change(t, document) })
			if err == nil || !strings.Contains(err.Error(), "provider_deprecations") {
				t.Fatalf("deprecated wire accepted or wrong error: %v", err)
			}
		})
	}
	// Endpoint-scoped entries do not reach other endpoints: Retexture's newest
	// model is meshy-7, and auto_size is deprecated only on Remesh.
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, document map[string]any)
	}{
		{"meshy-7 on retexture", func(*testing.T, map[string]any) {}},
		{"auto_size on image to 3d", func(t *testing.T, document map[string]any) {
			for _, raw := range offeringParameters(offeringByID(t, document, "meshy/meshy-7.5/image-to-3d")) {
				if raw.(map[string]any)["name"] == "auto_size" {
					return
				}
			}
			t.Fatal("meshy-7.5 image to 3d no longer declares auto_size")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := mutateDefaultCatalog(t, func(document map[string]any) { tc.change(t, document) }); err != nil {
				t.Fatalf("documented wire rejected: %v", err)
			}
		})
	}
}

func TestRetiredGenerationModelsNameAnOfferedSuccessor(t *testing.T) {
	t.Parallel()
	retired := func(document map[string]any) []any {
		frontend := document["application"].(map[string]any)["runtime"].(map[string]any)["frontend"].(map[string]any)
		return frontend["retired_generation_models"].([]any)
	}
	if err := mutateDefaultCatalog(t, func(document map[string]any) {
		entries := retired(document)
		// meshy-7 → meshy-7.5 (#329, #1391), gpt-image-2.5-sunburst → 2.6 (#224) and
		// doubao-seedream-4-5-251128 → 5.5 (#840) and gemini-3-pro-image →
		// gemini-nano-banana-3 (#1124); #1391 adds meshy-7.1 and
		// meshy-7.1-multiview → their 7.5 models; #1471 adds nano-banana-pro and
		// nano-banana-2 → nano-banana-3.
		if len(entries) != 8 {
			t.Fatalf("retired models = %v", entries)
		}
		if gpt := entries[3].(map[string]any); gpt["provider_id"] != "openai" || gpt["model_id"] != "gpt-image-2.5-sunburst" || gpt["successor_model_id"] != "gpt-image-2.6-sunburst" {
			t.Fatalf("gpt image retirement = %v", gpt)
		}
		if seedream := entries[4].(map[string]any); seedream["provider_id"] != "jimeng" || seedream["model_id"] != "doubao-seedream-4-5-251128" || seedream["successor_model_id"] != "doubao-seedream-5-5-261028" {
			t.Fatalf("seedream retirement = %v", seedream)
		}
		if pro := entries[5].(map[string]any); pro["provider_id"] != "gemini" || pro["model_id"] != "gemini-3-pro-image" || pro["successor_model_id"] != "gemini-nano-banana-3" {
			t.Fatalf("gemini 3 pro image retirement = %v", pro)
		}
		entry := entries[0].(map[string]any)
		if entry["provider_id"] != "meshy" || entry["model_id"] != "meshy-7" || entry["successor_model_id"] != "meshy-7.5" {
			t.Fatalf("retired model = %v", entry)
		}
	}); err != nil {
		t.Fatal(err)
	}
	// #933: a retired model whose Offerings were removed from the Catalog is
	// still a valid entry while its successor is offered (Seedream 4.5 is
	// one), so a model_id no Offering carries is accepted rather than
	// reported as a typo; its successor must still be offered.
	if err := mutateDefaultCatalog(t, func(document map[string]any) {
		retired(document)[0].(map[string]any)["model_id"] = "meshy-3"
	}); err != nil {
		t.Fatalf("a retired model without Offerings: %v", err)
	}
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, document map[string]any)
	}{
		{"retired model unknown and successor not offered", func(t *testing.T, document map[string]any) {
			retired(document)[0].(map[string]any)["model_id"] = "meshy-3"
			retired(document)[0].(map[string]any)["successor_model_id"] = "meshy-9"
		}},
		{"successor not offered", func(t *testing.T, document map[string]any) {
			retired(document)[0].(map[string]any)["successor_model_id"] = "meshy-9"
		}},
		{"retired model still offered", func(t *testing.T, document map[string]any) {
			retired(document)[0].(map[string]any)["model_id"] = "meshy-t2.5"
			retired(document)[0].(map[string]any)["successor_model_id"] = "meshy-7.5"
		}},
		{"retired model name differs", func(t *testing.T, document map[string]any) {
			retired(document)[0].(map[string]any)["model_name"] = "Meshy Seven"
		}},
		{"successor misses a capability", func(t *testing.T, document map[string]any) {
			// The multi-view model has no text to 3D Offering.
			retired(document)[0].(map[string]any)["successor_model_id"] = "meshy-7.5-multiview"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := mutateDefaultCatalog(t, func(document map[string]any) { tc.change(t, document) })
			if err == nil || !strings.Contains(err.Error(), "retired_generation_models") {
				t.Fatalf("invalid retired model accepted or wrong error: %v", err)
			}
		})
	}
}

// #329 follow-up C: the retired-model texts the server writes name the
// retired model and its successor.
func TestRetiredModelMessagesAreDeclared(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		path []string
	}{
		{"direct refusal", []string{"runtime", "generation_messages", "retired_model"}},
		{"agent note", []string{"chat", "presentation", "messages", "retired_model_fallback"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := mutateDefaultCatalog(t, func(document map[string]any) {
				node := document["application"].(map[string]any)
				for _, key := range tc.path[:len(tc.path)-1] {
					node = node[key].(map[string]any)
				}
				node[tc.path[len(tc.path)-1]] = "已停用"
			})
			if err == nil || !strings.Contains(err.Error(), tc.path[len(tc.path)-1]) {
				t.Fatalf("template without {from}/{to} accepted or wrong error: %v", err)
			}
		})
	}
}

// #1471: offering_ids names only Offerings that left the Catalog, each once, for
// a capability the successor offers.
func TestRetiredOfferingIDsAreChecked1471(t *testing.T) {
	t.Parallel()
	entry := func(document map[string]any, index int) map[string]any {
		frontend := document["application"].(map[string]any)["runtime"].(map[string]any)["frontend"].(map[string]any)
		return frontend["retired_generation_models"].([]any)[index].(map[string]any)
	}
	for name, tc := range map[string]struct {
		change func(map[string]any)
		want   string
	}{
		"an Offering still in the Catalog": {func(document map[string]any) {
			entry(document, 6)["offering_ids"].(map[string]any)["text-to-image"] = "meshy/nano-banana-3/text-to-image"
		}, "仍然存在"},
		"the same id twice": {func(document map[string]any) {
			entry(document, 7)["offering_ids"].(map[string]any)["text-to-image"] = "meshy/nano-banana-pro/text-to-image"
		}, "重复登记"},
		"an empty id": {func(document map[string]any) {
			entry(document, 6)["offering_ids"].(map[string]any)["text-to-image"] = ""
		}, "空"},
		"a capability the successor lacks": {func(document map[string]any) {
			entry(document, 6)["offering_ids"].(map[string]any)["text-to-3d"] = "meshy/nano-banana-pro/text-to-3d"
		}, "没有启用的 text-to-3d"},
	} {
		if err := mutateDefaultCatalog(t, tc.change); err == nil || !strings.Contains(err.Error(), "retired_generation_models") || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}
