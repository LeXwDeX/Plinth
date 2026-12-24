package chat

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// The texts of processing options against the shipped services (#1376): a bare
// brand names the service here, as it does when the tool reads the pick.
func TestAProcessingOptionTextThatNamesAnotherService_1376(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	unavailable := generation.OfferingID("")
	service := &Service{productionPlans: &ProductionPlanPolicy{
		Offerings:         func() []generation.Offering { return product.List("") },
		OfferingAvailable: func(id generation.OfferingID) bool { return id != unavailable },
		StepModels: func(_, capability string) []string {
			var ids []string
			for _, offering := range product.List(generation.Capability(capability)) {
				ids = append(ids, string(offering.ID))
			}
			return ids
		},
	}}
	for _, tc := range []struct {
		text        string
		quoted      generation.OfferingID
		unavailable generation.OfferingID
		want        bool
	}{
		{"用 Tripo 换贴图", "meshy/processing/retexture", "", true},
		{"用tripo换贴图", "meshy/processing/retexture", "", true},
		{"Retexture with Hyper3D", "meshy/processing/retexture", "", true},
		{"用 Tripo 减面", "meshy/processing/remesh", "", true},
		{"用 Rodin 绑骨", "tripo/processing/rigging", "", true},
		{"用 Meshy 导出 FBX", "local/static-glb/to-gltf", "", true},
		{"用 Tripo Rigging v3.0 绑骨", "tripo/processing/rigging", "", true}, // the same brand, by its full name
		// The quoted service, by brand or by name.
		{"用 Meshy 换贴图", "meshy/processing/retexture", "", false},
		{"换掉 Meshy 模型的贴图", "meshy/processing/retexture", "", false},
		{"用 Tripo 绑骨", "tripo/processing/rigging", "", false},
		{"用 Tripo Rigging v3.0 绑骨", "tripo/processing/rigging-v3", "", false},
		// No service, another word, or one that cannot run now.
		{"换成石头贴图", "meshy/processing/retexture", "", false},
		{"做成 tripod 的贴图", "meshy/processing/retexture", "", false},
		{"用 Tripo 换贴图", "meshy/processing/retexture", "tripo/processing/texture", false},
	} {
		unavailable = tc.unavailable
		offering, found := product.Get(tc.quoted)
		if !found {
			t.Fatalf("offering %s is missing", tc.quoted)
		}
		quote := choiceStepQuote{step: &ChoiceStep{Tool: "process", Capability: string(offering.Capability)}, offering: offering}
		if got := len(service.otherModelsInChoiceText(quote, nil, tc.text)) > 0; got != tc.want {
			t.Errorf("%q at %s = %v, want %v", tc.text, tc.quoted, got, tc.want)
		}
		if switched := (&ChoiceAction{Type: catalog.ChoiceActionSwitchOperation}); len(service.otherModelsInChoiceText(quote, switched, tc.text)) > 0 {
			t.Errorf("%q with switch_operation is judged", tc.text)
		}
	}
}
