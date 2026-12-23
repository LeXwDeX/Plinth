package catalog_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1017: the official v2 limits on the Task a Meshy processing step takes
// (OpenAPI v2, read 2026-12-09) are Schema declarations the kernel applies
// before anything is paid:
//
//	Remesh   input_task_id  a task made with Meshy T3 Preview, or "a Retexture task
//	                        that kept its quads": 400 input_task_unsupported
//	UV Unwrap input_task_id a Meshy T3 Preview quad mesh: 400
//	Retexture input_task_id for a Meshy T3 Preview quad mesh meshy-n1 returns 400
//	Convert, Resize         no source refusal
//	Remesh, Convert, Retexture model_url: a data URI holds GLB or glTF only
//
// No Offering of the Catalog makes a Meshy T3 Preview task, so the T3 Preview
// limits cannot be met by a Plinth Task; the first test says so, and fails the
// day an Offering can, so that the rules get declared with it.

func TestMeshyRemeshDeclaresTheRetextureQuadSourceRules(t *testing.T) {
	product := shippedProduct(t)
	remesh, found := product.Get("meshy/processing/remesh")
	if !found {
		t.Fatal("meshy/processing/remesh is not in the Catalog")
	}
	source := sourceTaskParameter(t, remesh)
	if len(source.SourceInputRules) != 2 {
		t.Fatalf("source rules = %+v, want the quad rule and the link rule", source.SourceInputRules)
	}
	for index, rule := range source.SourceInputRules {
		if rule.Through == nil || !slices.Equal(rule.Through.Offerings, []schema.OfferingID{"meshy/processing/retexture"}) || rule.Through.Parameter != "source_task" {
			t.Fatalf("rule %d through = %+v, want the retexture step through source_task", index, rule.Through)
		}
		if len(rule.RequestConditions) != 0 {
			t.Fatalf("rule %d has request conditions %+v: the source alone decides", index, rule.RequestConditions)
		}
		english := product.Application().Localization.Bundles["en"].OfferingTexts[rule.Message]
		if english == "" || !strings.Contains(rule.Message, "这一步没有提交，也没有扣积分") || !strings.Contains(english, "no credits were spent") {
			t.Fatalf("rule %d message %q / %q must say nothing was submitted or spent in both languages", index, rule.Message, english)
		}
		// Every way on is in the message: the person is never left at a wall.
		if !strings.Contains(rule.Message, "请") {
			t.Fatalf("rule %d message %q does not say what to do instead", index, rule.Message)
		}
	}
	quad, link := source.SourceInputRules[0], source.SourceInputRules[1]
	// Quad is what a remesh to quad or a remeshed quad generation made: topology
	// quad, unless the request did not remesh ("A standard model ignores it without
	// a remesh"). A Remesh step has no should_remesh, so not-equals false holds for it.
	if len(quad.SourceConditions) != 2 ||
		quad.SourceConditions[0].Parameter != "topology" || quad.SourceConditions[0].Operator != "equals" || string(quad.SourceConditions[0].Value) != `"quad"` ||
		quad.SourceConditions[1].Parameter != "should_remesh" || quad.SourceConditions[1].Operator != "not-equals" || string(quad.SourceConditions[1].Value) != `false` {
		t.Fatalf("quad conditions = %+v", quad.SourceConditions)
	}
	// The link rule is about a Retexture made from a link: a Remesh always carries
	// topology and is judged by it, so topology absent keeps a Remesh made from a
	// link out of it (a triangle Remesh of a link is not "a Retexture that kept its quads").
	if len(link.SourceConditions) != 2 || link.SourceConditions[0].Parameter != "source_url" || link.SourceConditions[0].Operator != "present" ||
		link.SourceConditions[1].Parameter != "topology" || link.SourceConditions[1].Operator != "absent" {
		t.Fatalf("link conditions = %+v", link.SourceConditions)
	}
	if !strings.Contains(quad.Message, "无法确认") {
		t.Fatalf("the quad message %q must say the unconfirmable case, a lineage that cannot be read is refused with it", quad.Message)
	}
	// UV Unwrap, Convert and Resize name no source limit a Plinth Task can meet.
	for _, id := range []schema.OfferingID{"meshy/processing/uv-unwrap", "meshy/processing/convert", "meshy/processing/resize", "meshy/processing/retexture"} {
		offering, _ := product.Get(id)
		for _, parameter := range offering.Parameters {
			if len(parameter.SourceInputRules) != 0 {
				t.Errorf("%s declares source rules %+v the official pages do not give", id, parameter.SourceInputRules)
			}
		}
	}
}

// No Offering can make a Meshy T3 Preview task, so a Meshy processing step never
// receives one. The pages' T3 Preview limits (Remesh refuses any task made with
// it, UV Unwrap and meshy-n1 Retexture refuse its quad mesh) therefore need no
// rule today. An Offering that offers it must come with them.
func TestNoOfferingMakesAMeshyT3PreviewTask(t *testing.T) {
	document := readDefaultCatalogDocument(t)
	for _, raw := range document["offerings"].([]any) {
		offering := raw.(map[string]any)
		if offering["provider_id"] != "meshy" {
			continue
		}
		encoded, err := json.Marshal(offering)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "t3-preview") {
			t.Errorf("%v can make a Meshy T3 Preview task: declare the official limits (Remesh refuses any task made with it; UV Unwrap and meshy-n1 Retexture refuse its quad mesh) as source_input_rules first", offering["id"])
		}
	}
}

// Remesh, Convert and Retexture inline a saved model as a data URI, which the
// official pages say holds a GLB or glTF file; a model in another format is
// refused where it is bound, not by the upstream after approval.
func TestMeshyInlineSourceModelsAreGLBOrGLTF(t *testing.T) {
	product := shippedProduct(t)
	for _, id := range []schema.OfferingID{"meshy/processing/remesh", "meshy/processing/convert", "meshy/processing/retexture"} {
		offering, _ := product.Get(id)
		var asset *schema.Parameter
		for index := range offering.Parameters {
			if offering.Parameters[index].Name == "source_asset" {
				asset = &offering.Parameters[index]
			}
		}
		if asset == nil {
			t.Fatalf("%s has no source_asset", id)
		}
		if !slices.Equal(asset.Extensions, []string{".glb", ".gltf"}) || !slices.Equal(asset.MediaTypes, []string{"model/gltf-binary", "model/gltf+json"}) {
			t.Errorf("%s source_asset extensions %v media types %v, want GLB and glTF only", id, asset.Extensions, asset.MediaTypes)
		}
		if !strings.Contains(asset.Description, "FBX、OBJ、STL 请先转成 GLB") || product.Application().Localization.Bundles["en"].OfferingTexts[asset.Description] == "" {
			t.Errorf("%s source_asset description %q must tell what to do with the other formats, in both languages", id, asset.Description)
		}
	}
}

func TestSourceThroughIsValidated(t *testing.T) {
	t.Parallel()
	edit := func(change func(source, rule map[string]any)) func(document map[string]any) {
		return func(document map[string]any) {
			for _, raw := range catalogOffering(t, document, "meshy/processing/remesh")["parameters"].([]any) {
				if entry := raw.(map[string]any); entry["name"] == "source_task" {
					change(entry, entry["source_input_rules"].([]any)[0].(map[string]any))
					return
				}
			}
			t.Fatal("source_task missing")
		}
	}
	for name, tc := range map[string]struct {
		mutate func(document map[string]any)
		want   string // "" accepts the Catalog
	}{
		"the shipped rules": {func(map[string]any) {}, ""},
		// The lineage walk judges the Tasks a through step names, so a source
		// condition is checked against those Offerings too, not only the direct
		// sources (here a Retexture, which has no topology of its own).
		"conditions only the reached Offerings declare": {edit(func(source, _ map[string]any) {
			source["task_offerings"] = []any{"meshy/processing/retexture"}
		}), ""},
		"a through without steps": {edit(func(_, rule map[string]any) {
			rule["through"] = map[string]any{"offerings": []any{}, "parameter": "source_task"}
		}), "through"},
		"a through without a parameter": {edit(func(_, rule map[string]any) {
			rule["through"] = map[string]any{"offerings": []any{"meshy/processing/retexture"}, "parameter": ""}
		}), "through"},
		"a through step that is not a listed source": {edit(func(source, _ map[string]any) {
			source["task_offerings"] = []any{"meshy/processing/remesh", "meshy/meshy-7.1/image-to-3d"}
		}), "through.offerings"},
		"a repeated through step": {edit(func(_, rule map[string]any) {
			rule["through"] = map[string]any{"offerings": []any{"meshy/processing/retexture", "meshy/processing/retexture"}, "parameter": "source_task"}
		}), "through.offerings"},
		"a through parameter the step does not have": {edit(func(_, rule map[string]any) {
			rule["through"] = map[string]any{"offerings": []any{"meshy/processing/retexture"}, "parameter": "no_such_parameter"}
		}), "through.parameter"},
		"a through parameter that is not a task": {edit(func(_, rule map[string]any) {
			rule["through"] = map[string]any{"offerings": []any{"meshy/processing/retexture"}, "parameter": "source_url"}
		}), "through.parameter"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadMutatedCatalog(t, tc.mutate)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("a valid declaration was refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want mention of %q", err, tc.want)
			}
		})
	}
}
