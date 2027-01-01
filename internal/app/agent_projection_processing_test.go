package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func TestAgentOfferingProjectionIncludesProcessingDependenciesAndCredits(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	var projection struct {
		Capabilities []agentCapabilityView `json:"capabilities"`
	}
	if err := json.Unmarshal(buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, ""), &projection); err != nil {
		t.Fatal(err)
	}
	for _, capability := range projection.Capabilities {
		if capability.Capability != "animation" {
			continue
		}
		for _, offering := range capability.Offerings {
			if offering.OfferingID != "meshy/processing/animation" {
				continue
			}
			// Priced natively at 3 Meshy credits per action since #626 (2026-12-02 batch).
			if offering.PriceMode != "native" || offering.EstimatedCredits != 0 || offering.DefaultNativeQuote == nil ||
				offering.DefaultNativeQuote.Unit != "meshy.credit" || offering.DefaultNativeQuote.TotalAmount != "3" || len(offering.Sources) != 1 || offering.Sources[0].Parameter != "source_task" || len(offering.Sources[0].TaskCapabilities) != 1 || offering.Sources[0].TaskCapabilities[0] != "rigging" {
				t.Fatalf("animation projection = %#v", offering)
			}
			return
		}
	}
	t.Fatal("animation offering missing")
}

func TestAgentOfferingProjectionExposesTheConditionalFaceLimit(t *testing.T) {
	t.Parallel()
	// P2 is enabled with the official P Series price; the shared input
	// projection carries its Agent-adjustable face budget.
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("tripo/tripo-p2/image-to-3d")
	if !ok {
		t.Fatal("P2 offering missing")
	}
	for _, input := range agentInputViews(offering) {
		if input.Name != "face_limit" {
			continue
		}
		if input.Minimum == nil || *input.Minimum != 48 || input.Maximum == nil || *input.Maximum != 50000 {
			t.Fatalf("face_limit range = %#v", input)
		}
		if len(input.Default) != 0 || input.AdjustmentPolicy != "advised" {
			t.Fatalf("adaptive advised face_limit = %#v", input)
		}
		if len(input.MaximumWhen) != 1 || input.MaximumWhen[0].Maximum != 25000 ||
			input.MaximumWhen[0].When.Parameter != "quad" || input.MaximumWhen[0].When.Operator != "truthy" {
			t.Fatalf("quad face_limit bound missing: %#v", input.MaximumWhen)
		}
		return
	}
	t.Fatal("face_limit input missing")
}

func TestAgentOfferingProjectionListsActionChoicesAndExtraCredits(t *testing.T) {
	t.Parallel()
	// Conversion ships disabled (the 3D stage reads GLB only); the projection
	// of its extra-credit inputs is still checked with it enabled.
	product := catalogtest.LoadDefaultWithTripoConversion(t)
	var projection struct {
		Capabilities []agentCapabilityView `json:"capabilities"`
	}
	if err := json.Unmarshal(buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, ""), &projection); err != nil {
		t.Fatal(err)
	}
	find := func(id string) agentOfferingView {
		for _, capability := range projection.Capabilities {
			for _, offering := range capability.Offerings {
				if offering.OfferingID == id {
					return offering
				}
			}
		}
		t.Fatalf("offering %s missing", id)
		return agentOfferingView{}
	}
	animation := find("meshy/processing/animation")
	var action *agentInputView
	for index := range animation.Inputs {
		if animation.Inputs[index].Name == "action_id" {
			action = &animation.Inputs[index]
		}
	}
	if action == nil || !action.Required || len(action.Options) != 0 || !strings.HasPrefix(action.OptionsCompact, "0:Idle,1:Walking_Woman,") {
		t.Fatalf("animation action input = %#v", action)
	}
	conversion := find("tripo/tripo-v3.1/format-conversion")
	if conversion.ExtraCredits <= 0 || len(conversion.ExtraCreditParameters) == 0 {
		t.Fatalf("format conversion extra credits = %#v", conversion)
	}
	for _, input := range conversion.Inputs {
		if input.Name == "authorize_extra_credits" || input.Name == "source_task" {
			t.Fatalf("input %s must not be exposed to the Agent", input.Name)
		}
	}
}

func TestAgentOfferingProjectionOmitsDisabledFormatConversion(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	var projection struct {
		Capabilities []agentCapabilityView `json:"capabilities"`
	}
	if err := json.Unmarshal(buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, ""), &projection); err != nil {
		t.Fatal(err)
	}
	for _, capability := range projection.Capabilities {
		for _, offering := range capability.Offerings {
			if offering.OfferingID == "tripo/tripo-v3.1/format-conversion" {
				t.Fatalf("disabled format conversion offered to the Agent: %#v", offering)
			}
		}
	}
}

func TestAgentGenerationAdviceUsesTheSamePublicDefaultAndBounds(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	var projection struct {
		Capabilities []agentCapabilityView `json:"capabilities"`
	}
	if err = json.Unmarshal(buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, ""), &projection); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, capability := range projection.Capabilities {
		for _, o := range capability.Offerings {
			if o.OfferingID != "openai/gpt-image-2/text-to-image" {
				continue
			}
			for _, p := range o.Inputs {
				if p.Name == "moderation" {
					t.Fatal("hidden protocol parameter exposed")
				}
				if p.Name == "quality" {
					found = true
					if p.AdjustmentPolicy != "advised" || p.AdjustmentReason == "" || string(p.Default) != `"max"` || len(p.Options) < 2 {
						t.Fatalf("advice projection=%+v", p)
					}
				}
			}
		}
	}
	if !found {
		t.Fatal("generation advised parameter missing")
	}
}

// #265: the Meshy action library has 656 entries. The Agent projection is read
// into LLM context on every list_offerings call, so a large option list is
// sent as one compact "value:OfficialName" list; the public Schema keeps the
// full Chinese labels and groups. Small option lists keep the full form.
func TestAgentProjectionCompactsLargeOptionLists(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	raw := buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, "")
	var projection struct {
		Capabilities []agentCapabilityView `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &projection); err != nil {
		t.Fatal(err)
	}
	var action, quality *agentInputView
	for _, capability := range projection.Capabilities {
		for _, offering := range capability.Offerings {
			for index := range offering.Inputs {
				input := &offering.Inputs[index]
				if offering.OfferingID == "meshy/processing/animation" && input.Name == "action_id" {
					action = input
				}
				if offering.OfferingID == "openai/gpt-image-2/text-to-image" && input.Name == "quality" {
					quality = input
				}
			}
		}
	}
	if action == nil || quality == nil {
		t.Fatalf("inputs missing: action=%v quality=%v", action != nil, quality != nil)
	}
	encoded, _ := json.Marshal(action)
	if len(encoded) > 16*1024 || len(action.Options) != 0 {
		t.Fatalf("action_id projection = %d bytes, %d full options", len(encoded), len(action.Options))
	}
	items := strings.Split(action.OptionsCompact, ",")
	if len(items) != 656 || !slices.Contains(items, "4:Attack") || !slices.Contains(items, "290:Wave_One_Hand") || strings.ContainsAny(action.OptionsCompact, "（(日") {
		t.Fatalf("compact actions = %d items: %.120s", len(items), action.OptionsCompact)
	}
	if len(quality.Options) < 2 || quality.Options[0].Label == "" || quality.OptionsCompact != "" {
		t.Fatalf("small option list changed: %#v", quality)
	}
	// #189 enabled the 17 Creative Lab stages (about 9 KB of inputs: the relief,
	// lampshade, keycap and pixel build options), so the budget moved from 64 to
	// 80 KiB; the full default projection was 69,783 bytes on 2026-10-22.
	// #192 enabled the three Tripo P2 low-poly Offerings (92,373 bytes on 2026-11-08).
	// #249 projects Offering knowledge (104,876 bytes on 2026-11-10), so the
	// budget moved to 112 KiB. The game-asset batch (#277 skeleton specs and
	// animation presets, #278 export parameters, #279 Rodin game parameters)
	// brings it to 117,559 bytes on 2026-11-12, so the budget moves to 120 KiB.
	// #292 adds the export texture size to the nine enabled Tripo processing
	// Offerings (119,912 bytes on 2026-11-12), inside the same budget. #305 exports
	// the GLB of the two rigs and the triangle decimation too (119,930 bytes on
	// 2026-11-16): the pivot parameter is fixed, so it adds almost nothing.
	// #586 lets the Agent set the 2D image count (GPT Image n, Seedream's
	// image set switch and maximum on six Offerings, 123,902 bytes on
	// 2026-11-25), so the budget moves to 124 KiB.
	// #626 prices Meshy 7.5 and t2.5 image-to-3d and Tripo texture and rigging natively
	// (native quotes and the extra-credit consent parameter on the projected Offerings), and #775
	// declares per Offering whether the output can carry an alpha channel (127,946 bytes on
	// 2026-11-30, 970 over the old budget), so the budget moves to 128 KiB.
	// The 2026-12-02 #626 batch prices eleven Meshy fixed-price and six Tripo geometry
	// Offerings natively (a default and an upper native quote on each, 133,420 bytes
	// on 2026-12-02, 2,348 over the old budget), so the budget moves to 132 KiB.
	// #819 adds the two Seedream 5.5 Offerings (136,871 bytes on 2026-12-03,
	// 1,703 over that budget), so the budget moves to 136 KiB.
	// #1459 adds the three Tripo H3.5 Offerings beside H3.1 (160,469 bytes on
	// 2026-12-29), so the budget moves to 160 KiB.
	if len(raw) > 160*1024 {
		t.Fatalf("agent list_offerings projection = %d bytes", len(raw))
	}
}

// #321 I: list_offerings showed "estimated_credits":55 and "extra_credits":10
// for Tripo Smart Segmentation, and the Agent told the person "about 10 more
// credits if you pick extra formats"; the five formats are fixed and cost 50.
// The projection now prices the default input as the step will be frozen.
func TestAgentOfferingProjectionPricesTheFixedExtraFormats(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	raw := buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, "")
	var projection struct {
		Capabilities []struct {
			Offerings []map[string]json.RawMessage `json:"offerings"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &projection); err != nil {
		t.Fatal(err)
	}
	for _, capability := range projection.Capabilities {
		for _, offering := range capability.Offerings {
			if string(offering["offering_id"]) != `"tripo/geometry/smartsegment-model"` {
				continue
			}
			// Priced natively in Tripo credits since #626 (2026-12-02 batch): the
			// default native quote is the step as it will be frozen, the five fixed
			// exports included, so the Agent still never quotes the bare base.
			if _, legacy := offering["default_quote"]; legacy {
				t.Fatalf("a natively priced Offering also carries a legacy default_quote: %s", offering["default_quote"])
			}
			var quote schema.NativeQuote
			if err := json.Unmarshal(offering["default_native_quote"], &quote); err != nil {
				t.Fatalf("default_native_quote = %s: %v", offering["default_native_quote"], err)
			}
			if quote.Unit != "tripo.credit" || quote.BaseAmount != "55" || quote.ExtraAmount != "50" || quote.TotalAmount != "105" ||
				len(quote.Components) != 1 || quote.Components[0].ID != "format_conversions" || quote.Components[0].Amount != "50" {
				t.Fatalf("default_native_quote = %+v", quote)
			}
			return
		}
	}
	t.Fatal("Tripo Smart Segmentation missing from the projection")
}

// projectionOfferingWire is one offering of the JSON the Agent's and MCP's
// list_offerings tools receive, kept raw so the test can tell an absent
// capacity from a zero one.
type projectionOfferingWire map[string]json.RawMessage

func projectionWireOfferings(t *testing.T, raw json.RawMessage) map[string]projectionOfferingWire {
	t.Helper()
	var wire struct {
		Capabilities []struct {
			Offerings []projectionOfferingWire `json:"offerings"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	result := map[string]projectionOfferingWire{}
	for _, capability := range wire.Capabilities {
		for _, offering := range capability.Offerings {
			var id string
			if err := json.Unmarshal(offering["offering_id"], &id); err != nil {
				t.Fatalf("offering_id = %s: %v", offering["offering_id"], err)
			}
			result[id] = offering
		}
	}
	return result
}

// #356: list_offerings hid asset-array inputs, so the Agent could not compare
// how many reference pictures the models take and told the person that no
// model takes more than the selected one. The projection now carries the
// read-only scalar reference_image_max for a reference-image list only.
func TestAgentOfferingProjectionStatesReferenceImageCapacity(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	raw := buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, "")
	offerings := projectionWireOfferings(t, raw)
	for id, want := range map[string]string{
		"hyper3d/rodin-gen-2.5/image-to-3d":     "5",
		"meshy/meshy-7.5-multiview/image-to-3d": "4",
		"meshy/meshy-7.5/image-to-3d":           "1",
		"meshy/meshy-t2.5/image-to-3d":          "1",
		"tripo/tripo-v3.1-full/image-to-3d":     "1",
	} {
		offering, ok := offerings[id]
		if !ok {
			t.Fatalf("%s missing from the projection", id)
		}
		if got := string(offering["reference_image_max"]); got != want {
			t.Errorf("%s reference_image_max = %q, want %q", id, got, want)
		}
		// The capacity is read-only: the reference and texture lists remain
		// absent from the writable inputs the Agent may set.
		var inputs []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		}
		if err := json.Unmarshal(offering["inputs"], &inputs); err != nil {
			t.Fatalf("%s inputs = %s: %v", id, offering["inputs"], err)
		}
		for _, input := range inputs {
			if input.Type == "asset" || input.Type == "asset-array" {
				t.Errorf("%s exposes asset input %s (%s) to the Agent", id, input.Name, input.Type)
			}
		}
	}
	// A model without a reference-image list states no capacity; the field is
	// absent, never a made-up one.
	for _, id := range []string{"meshy/meshy-7.5/text-to-3d", "openai/gpt-image-2/text-to-image"} {
		offering, ok := offerings[id]
		if !ok {
			t.Fatalf("%s missing from the projection", id)
		}
		if _, present := offering["reference_image_max"]; present {
			t.Errorf("%s declares reference_image_max without a reference-image list: %s", id, offering["reference_image_max"])
		}
	}
	// #249 moved the budget to 112 KiB when Offering knowledge joined the
	// projection; the game-asset batch (#277, #278, #279) moved it to 120 KiB,
	// and the Agent's 2D image count (#586) to 124 KiB; the native prices of #626 and the
	// per-Offering alpha declaration of #775 to 128 KiB, and the 2026-12-02 #626 batch of
	// native prices to 132 KiB, and the two Seedream 5.5 Offerings of #819 to
	// 136 KiB, and the three Tripo H3.5 Offerings of #1459 to 160 KiB (see the other
	// budget above).
	if len(raw) > 160*1024 {
		t.Fatalf("agent list_offerings projection = %d bytes", len(raw))
	}
}

// #356: unavailable models stay filtered out with the new scalar; a disabled or
// unconfigured model must not reappear just because its capacity is known.
func TestAgentOfferingProjectionKeepsAvailabilityFilterWithReferenceCapacity(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	available := func(id generation.OfferingID) bool { return id == "meshy/meshy-7.5/image-to-3d" }
	offerings := projectionWireOfferings(t, buildAgentOfferingsProjection(product.Application().Capabilities, product, available, "", "", true, ""))
	if _, present := offerings["hyper3d/rodin-gen-2.5/image-to-3d"]; present {
		t.Fatal("unavailable Rodin reappeared in the Agent projection")
	}
	offering, ok := offerings["meshy/meshy-7.5/image-to-3d"]
	if !ok || string(offering["reference_image_max"]) != "1" {
		t.Fatalf("available Meshy 7.5 = %v", offering)
	}
}

// adjustedOfferings lets a test change the Schema's declared reference list
// without touching the loaded Catalog.
type adjustedOfferings struct {
	catalog *catalog.Catalog
	adjust  func(*generation.Offering)
}

func (a adjustedOfferings) List(capability generation.Capability) []generation.Offering {
	offerings := a.catalog.List(capability)
	if a.adjust != nil {
		for index := range offerings {
			a.adjust(&offerings[index])
		}
	}
	return offerings
}

// #356: only a reference-image asset-array states the capacity. Another asset
// list (the multiview texture references) must not leak into it, and a list
// without a positive max_items stays absent rather than becoming 1.
func TestAgentOfferingProjectionDoesNotInferReferenceCapacityFromOtherArrays(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		reference, texture int
		present            bool
		want               string
	}{
		"texture list is not a reference list": {reference: 4, texture: 99, present: true, want: "4"},
		"no positive reference limit":          {reference: 0, texture: 99},
	} {
		t.Run(name, func(t *testing.T) {
			source := adjustedOfferings{catalog: product, adjust: func(offering *generation.Offering) {
				if offering.ID != "meshy/meshy-7.5-multiview/image-to-3d" {
					return
				}
				// The texture list goes first so reading the first asset array
				// would state 99 instead of the reference list's real value.
				for index := range offering.Parameters {
					if offering.Parameters[index].Name == "texture_assets" && index > 0 {
						offering.Parameters[0], offering.Parameters[index] = offering.Parameters[index], offering.Parameters[0]
						break
					}
				}
				if offering.Parameters[0].Name != "texture_assets" {
					t.Fatal("texture_assets is not before reference_assets")
				}
				for index := range offering.Parameters {
					switch offering.Parameters[index].Name {
					case "reference_assets":
						offering.Parameters[index].MaxItems = test.reference
					case "texture_assets":
						offering.Parameters[index].MaxItems = test.texture
					}
				}
			}}
			raw := buildAgentOfferingsProjection(product.Application().Capabilities, source, nil, "", "", true, "")
			offering := projectionWireOfferings(t, raw)["meshy/meshy-7.5-multiview/image-to-3d"]
			value, present := offering["reference_image_max"]
			if present != test.present || (present && string(value) != test.want) {
				t.Fatalf("reference_image_max = %s (present %t), want %q (present %t)", value, present, test.want, test.present)
			}
			var inputs []struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(offering["inputs"], &inputs); err != nil {
				t.Fatal(err)
			}
			for _, input := range inputs {
				if input.Name == "reference_assets" || input.Name == "texture_assets" {
					t.Fatalf("asset input %s is writable by the Agent", input.Name)
				}
			}
		})
	}
}

// #92: list_offerings hid the file-valued inputs, so the Agent saw only a
// prompt for Hyper3D texture and told the person the service takes no picture.
// A processing Offering now lists the reference image it takes from the chat,
// with its declared requirement.
func TestAgentOfferingProjectionStatesTheRequiredChatImage(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offerings := projectionWireOfferings(t, buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, ""))
	var inputs []agentInputView
	if err := json.Unmarshal(offerings["hyper3d/texture/local-model"]["inputs"], &inputs); err != nil {
		t.Fatal(err)
	}
	for _, input := range inputs {
		if input.Name == "reference_image" {
			if !input.Required || input.Supply != "chat_image" || input.Type != "asset" || len(input.MediaTypes) == 0 {
				t.Fatalf("reference_image input = %+v", input)
			}
			return
		}
	}
	t.Fatalf("Hyper3D texture inputs %+v omit the required reference image", inputs)
}

// #121: the Agent sees, from the Schema's own declarations, the source-model
// limit of Rigging and what it means for the Remesh step before it, so it
// picks compatible parameters instead of the defaults.
func TestAgentOfferingProjectionTellsTheRemeshRiggingConstraint(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	var projection struct {
		Capabilities []agentCapabilityView `json:"capabilities"`
	}
	if err := json.Unmarshal(buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, ""), &projection); err != nil {
		t.Fatal(err)
	}
	var remesh, rigging, animation *agentOfferingView
	for _, capability := range projection.Capabilities {
		for index := range capability.Offerings {
			switch capability.Offerings[index].OfferingID {
			case "meshy/processing/remesh":
				remesh = &capability.Offerings[index]
			case "meshy/processing/rigging":
				rigging = &capability.Offerings[index]
			case "meshy/processing/animation":
				animation = &capability.Offerings[index]
			}
		}
	}
	if remesh == nil || rigging == nil || animation == nil {
		t.Fatal("processing offerings missing from the projection")
	}
	if rigging.MaxSourceTriangles != 380000 || animation.MaxSourceTriangles != 0 {
		t.Fatalf("max source triangles: rigging %d, animation %d", rigging.MaxSourceTriangles, animation.MaxSourceTriangles)
	}
	// #93: UV unwrap takes at most 40,000 triangles, so Remesh also tells that chain.
	if len(remesh.ChainLimits) != 2 {
		t.Fatalf("remesh chain limits = %#v", remesh.ChainLimits)
	}
	limit := remesh.ChainLimits[0]
	if limit.NextCapability != "rigging" || limit.MaxTriangles != 380000 || limit.CountParameter != "target_polycount" ||
		limit.Topology != "topology" || limit.Compatible != "quad ≤ 190000 / triangle ≤ 380000" {
		t.Fatalf("chain limit = %#v", limit)
	}
	if uv := remesh.ChainLimits[1]; uv.NextCapability != "uv-unwrap" || uv.MaxTriangles != 40000 || uv.Compatible != "quad ≤ 20000 / triangle ≤ 40000" {
		t.Fatalf("UV chain limit = %#v", uv)
	}
	if len(rigging.ChainLimits) != 0 || len(animation.ChainLimits) != 0 {
		t.Fatalf("only the step that sets the triangle count lists chain limits: %#v %#v", rigging.ChainLimits, animation.ChainLimits)
	}
	// An unavailable limited step is not advertised.
	var hidden struct {
		Capabilities []agentCapabilityView `json:"capabilities"`
	}
	available := func(id generation.OfferingID) bool { return id != "meshy/processing/rigging" }
	if err := json.Unmarshal(buildAgentOfferingsProjection(product.Application().Capabilities, product, available, "", "", true, ""), &hidden); err != nil {
		t.Fatal(err)
	}
	for _, capability := range hidden.Capabilities {
		for _, offering := range capability.Offerings {
			if offering.OfferingID == "meshy/processing/remesh" && slices.ContainsFunc(offering.ChainLimits, func(limit agentChainLimitView) bool { return limit.NextCapability == "rigging" }) {
				t.Fatalf("limit of an unavailable step advertised: %#v", offering.ChainLimits)
			}
		}
	}
}

// #1495: the Agent sees both source ceilings of a step and, where simplifying does not help,
// what does.
func TestAgentOfferingProjectionStatesTheTripoSourceLimits1495(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	var projection struct {
		Capabilities []agentCapabilityView `json:"capabilities"`
	}
	if err := json.Unmarshal(buildAgentOfferingsProjection(product.Application().Capabilities, product, nil, "", "", true, ""), &projection); err != nil {
		t.Fatal(err)
	}
	seen := map[string]agentOfferingView{}
	for _, capability := range projection.Capabilities {
		for _, offering := range capability.Offerings {
			seen[offering.OfferingID] = offering
			for _, chain := range offering.ChainLimits {
				if chain.MaxTriangles <= 0 {
					t.Errorf("%s: chain limit %+v", offering.OfferingID, chain)
				}
			}
		}
	}
	rig, texture, meshy := seen["tripo/processing/rigging-v3"], seen["tripo/processing/texture"], seen["meshy/processing/rigging"]
	if rig.MaxSourceTriangles != 100_000 || rig.MaxSourceTrianglesQuad != 200_000 || rig.MaxSourceSize == "" || !strings.Contains(rig.SourceLimitAlternative, "Meshy") {
		t.Errorf("rig = %+v", rig)
	}
	if texture.MaxSourceTriangles != 0 || texture.MaxSourceSize != rig.MaxSourceSize || texture.SourceLimitAlternative != "" {
		t.Errorf("texture = %+v", texture)
	}
	if meshy.MaxSourceTriangles != 380_000 || meshy.MaxSourceTrianglesQuad != 0 || meshy.MaxSourceSize != "" {
		t.Errorf("meshy = %+v", meshy)
	}
}

// #1495: the limit of a Tripo rig is no chain limit of a Rodin model, which only
// Meshy Rigging takes; two limits for one step would make the Agent cut too much.
func TestAgentChainLimitsLeaveOutARigThatDoesNotTakeTheModel1495(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []generation.OfferingID{"hyper3d/rodin-gen-2.5/text-to-3d", "hyper3d/rodin-gen-2.5/image-to-3d"} {
		offering, found := product.Get(id)
		if !found {
			t.Fatalf("%s is not in the catalog", id)
		}
		var rigging []int
		for _, chain := range agentChainLimits(offering, product, nil) {
			if chain.NextCapability == "rigging" {
				rigging = append(rigging, int(chain.MaxTriangles))
			}
		}
		if len(rigging) != 1 || rigging[0] != 380_000 {
			t.Errorf("%s: rigging limits = %v, want only 380000", id, rigging)
		}
	}
}
