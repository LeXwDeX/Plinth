package catalog

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #952 relaxed static-glb-v1 to 100 MiB. Every downstream uploaded_model
// parameter declares the limits it had before, so a direct upload to it must
// still be judged by exactly these values (in-flight tasks froze them too).
var preRelaxationLimits = schema.ModelInputLimits{
	MaxBytes: 10485760, MaxJSONBytes: 2097152, MaxDepth: 64, MaxElements: 250000, MaxVertices: 500000,
	MaxTriangles: 500000, MaxNodes: 10000, MaxWork: 134217728, MaxImagePixels: 16777216, MaxTotalImagePixels: 33554432,
}

func TestHundredMiBDownstreamUploadedModelLimitsAreUnchanged(t *testing.T) {
	c, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	profile := c.Application().Runtime.InputAssets.ModelProfile
	if profile.Limits.MaxBytes != 100<<20 || limitsWithin(profile.Limits, preRelaxationLimits) {
		t.Fatalf("the profile must be relaxed past the old limits: %+v", profile.Limits)
	}
	seen := 0
	for _, id := range []schema.OfferingID{
		"meshy/processing/remesh", "meshy/processing/convert", "meshy/processing/retexture", "meshy/processing/rigging",
		"local/static-glb/to-gltf", "tripo/format-conversion/uploaded-glb-to-stl", "meshy/processing/uv-unwrap", "meshy/processing/resize",
		"meshy/processing/analyze-printability", "meshy/processing/repair-printability", "meshy/processing/multi-color-print",
		"hyper3d/bang/local-model", "hyper3d/texture/local-model", "tripo/geometry/smartsegment-model",
	} {
		offering, found := c.Get(id)
		if !found {
			t.Fatalf("missing %s", id)
		}
		for _, parameter := range offering.Parameters {
			if parameter.UploadedModel == nil {
				continue
			}
			seen++
			if parameter.UploadedModel.ProfileLimits == nil || *parameter.UploadedModel.ProfileLimits != preRelaxationLimits {
				t.Errorf("%s/%s froze %+v, want the pre-relaxation limits", offering.ID, parameter.Name, parameter.UploadedModel.ProfileLimits)
			}
			if parameter.UploadedModel.Budget != nil {
				t.Errorf("%s/%s kept its authored budget after freezing", offering.ID, parameter.Name)
			}
			// The effective byte limit of an upload is the smaller of the
			// parameter's and the frozen one; it must be the old 10 MiB.
			if effective := min(parameter.MaxBytes, parameter.UploadedModel.ProfileLimits.MaxBytes); effective != 10<<20 {
				t.Errorf("%s/%s effective upload limit = %d", offering.ID, parameter.Name, effective)
			}
		}
	}
	if seen != 14 {
		t.Fatalf("audited %d uploaded_model parameters, want 14", seen)
	}
	// A parameter added later must declare its budget and join the list above.
	total := 0
	for _, offering := range c.List("") {
		for _, parameter := range offering.Parameters {
			if parameter.UploadedModel != nil {
				total++
			}
		}
	}
	if total != 13 {
		t.Fatalf("%d enabled uploaded_model parameters, want 13 (14 with the disabled repair-printability); add new ones to the audit", total)
	}
}

func TestHundredMiBNarrowedModelLimits(t *testing.T) {
	profile := schema.ModelInputLimits{
		MaxBytes: 1000, MaxJSONBytes: 100, MaxDepth: 10, MaxElements: 50, MaxVertices: 40, MaxTriangles: 30, MaxNodes: 20, MaxWork: 900, MaxImagePixels: 60, MaxTotalImagePixels: 120,
	}
	got, err := narrowedModelLimits(profile, nil)
	if err != nil || got != profile {
		t.Fatalf("no budget = %+v, %v", got, err)
	}
	got, err = narrowedModelLimits(profile, &schema.ModelInputLimits{MaxBytes: 500, MaxTriangles: 10, MaxImagePixels: 5000, MaxWork: 901})
	want := profile
	want.MaxBytes, want.MaxTriangles = 500, 10
	if err != nil || got != want {
		t.Fatalf("narrowing = %+v, %v; a zero field inherits and a wider one never widens (want %+v)", got, err, want)
	}
	for name, budget := range map[string]schema.ModelInputLimits{
		"negative":              {MaxBytes: -1},
		"json above bytes":      {MaxBytes: 50, MaxJSONBytes: 100},
		"total below per image": {MaxImagePixels: 60, MaxTotalImagePixels: 30},
	} {
		if _, err := narrowedModelLimits(profile, &budget); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func budgetedMeshyOffering(t *testing.T, application ApplicationSchema, inlineMax int64, budget *schema.ModelInputLimits) schema.Offering {
	t.Helper()
	profile := application.Runtime.InputAssets.ModelProfile
	options, _ := json.Marshal(map[string]any{
		"model_input_profile": map[string]any{"parameter": "source_asset", "profile_id": profile.ID, "profile_revision": profile.Revision},
		"inline_model_input":  map[string]any{"max_bytes": inlineMax},
	})
	return schema.Offering{AdapterKey: "meshy.v2", ProviderOptions: options, Parameters: []schema.Parameter{{
		Name: "source_asset", Type: "asset", Semantic: schema.SemanticSourceAsset, MaxBytes: inlineMax,
		UploadedModel: &schema.UploadedModel{ProfileID: profile.ID, Budget: budget},
	}}}
}

// The Provider adapter requires the binding's limits to equal the source
// parameter's snapshot, so a budget must reach both, and a parameter ceiling
// below the profile is legal as long as the effective upload limit fits it.
func TestHundredMiBBudgetedMeshySourceFreezesTheSynthesizedLimitsIntoBothPlaces(t *testing.T) {
	c, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := c.Application()
	profile := application.Runtime.InputAssets.ModelProfile
	budget := preRelaxationLimits
	o := budgetedMeshyOffering(t, application, 70<<20, &budget)
	if err := freezeOfferingModelProfiles(&o, application); err != nil {
		t.Fatal(err)
	}
	var frozen struct {
		Profile schema.ModelInputProfileOptions `json:"model_input_profile"`
	}
	if err := json.Unmarshal(o.ProviderOptions, &frozen); err != nil {
		t.Fatal(err)
	}
	source := o.Parameters[0].UploadedModel
	if source.ProfileLimits == nil || *source.ProfileLimits != preRelaxationLimits || frozen.Profile.ProfileLimits == nil || *frozen.Profile.ProfileLimits != *source.ProfileLimits || source.Budget != nil {
		t.Fatalf("source %+v binding %+v", source, frozen.Profile.ProfileLimits)
	}
	if profile.Limits.MaxBytes <= 70<<20 {
		t.Fatal("this case needs a parameter ceiling below the profile")
	}
	// Without a budget the effective upload limit is the profile's 100 MiB,
	// which a 70 MiB inline ceiling cannot carry.
	o = budgetedMeshyOffering(t, application, 70<<20, nil)
	if err := freezeOfferingModelProfiles(&o, application); err == nil {
		t.Fatal("a parameter ceiling below the frozen upload limit was accepted")
	}
	// An authored ProfileLimits or revision stays forbidden next to a budget.
	o = budgetedMeshyOffering(t, application, 70<<20, &budget)
	limits := profile.Limits
	o.Parameters[0].UploadedModel.ProfileLimits = &limits
	if err := freezeOfferingModelProfiles(&o, application); err == nil {
		t.Fatal("authored profile_limits accepted")
	}
}

func TestHundredMiBAuthoredBudgetIsFrozenAndCleared(t *testing.T) {
	c, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := c.Application()
	o := schema.Offering{Parameters: []schema.Parameter{{
		Name: "source_asset", Type: "asset", Semantic: schema.SemanticSourceAsset, MaxBytes: 1 << 20,
		UploadedModel: &schema.UploadedModel{ProfileID: application.Runtime.InputAssets.ModelProfile.ID, Budget: &schema.ModelInputLimits{MaxBytes: 1 << 20, MaxJSONBytes: 1 << 19, MaxTriangles: 7}},
	}}}
	if err := freezeOfferingModelProfiles(&o, application); err != nil {
		t.Fatal(err)
	}
	limits := o.Parameters[0].UploadedModel.ProfileLimits
	profile := application.Runtime.InputAssets.ModelProfile.Limits
	if limits.MaxBytes != 1<<20 || limits.MaxTriangles != 7 || limits.MaxVertices != profile.MaxVertices || limits.MaxWork != profile.MaxWork {
		t.Fatalf("frozen = %+v", limits)
	}
	// The clone a caller receives owns its budget and snapshot.
	o.Parameters[0].UploadedModel.Budget = &schema.ModelInputLimits{MaxBytes: 5}
	copied := cloneOfferingModelProfiles(o)
	copied.Parameters[0].UploadedModel.Budget.MaxBytes = 6
	copied.Parameters[0].UploadedModel.ProfileLimits.MaxBytes = 6
	if o.Parameters[0].UploadedModel.Budget.MaxBytes != 5 || o.Parameters[0].UploadedModel.ProfileLimits.MaxBytes != 1<<20 {
		t.Fatal("clone aliases the source")
	}
}
