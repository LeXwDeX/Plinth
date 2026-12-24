package pendingapproval_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1392: the approval card of a Rodin step names views only when the multiview
// tool marked them. A step without marks, and the single-picture tool's own
// marks (#376), keep the card they had. A multiview step that lost style
// pictures to the model's limit shows the frozen note, which says that too.
func TestTheApprovalCardNamesRodinViewsOnlyForMarkedMultiviewSteps(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	rodin, ok := product.Get("hyper3d/rodin-gen-2.5/image-to-3d")
	if !ok {
		t.Fatal("missing the Rodin image Offering")
	}
	const viewsTool = "create_model_3d_from_views"
	const markedInput = `{"reference_image":["ref-asset"],"reference_image_labels":["FL"]}`
	for name, test := range map[string]struct {
		tool, input, frozenNote string
		used, given             int
		note, view              string
	}{
		"marked multiview step":         {tool: viewsTool, input: markedInput, note: "由 左前 视图生成", view: "左前"},
		"multiview step without marks":  {tool: viewsTool, input: `{"reference_image":["ref-asset"]}`},
		"single-picture step's marks":   {tool: imageTo3DTool, input: markedInput},
		"single-picture step, no marks": {tool: imageTo3DTool, input: `{"reference_image":["ref-asset"]}`},
		"style pictures were dropped": {tool: viewsTool, input: markedInput, frozenNote: "由 左前 视图生成 风格图已截断", used: 5, given: 6,
			note: "由 左前 视图生成 风格图已截断", view: "左前"},
	} {
		t.Run(name, func(t *testing.T) {
			w := openWorld(t, filepath.Join(t.TempDir(), "card.db"), time.Hour)
			w.capability, w.gateway.offering.Capability = generation.ImageTo3D, generation.ImageTo3D
			w.gateway.offering.Multiview = rodin.Multiview
			w.gateway.offering.Parameters = slices.Clone(rodin.Parameters)
			for index := range w.gateway.offering.Parameters {
				if w.gateway.offering.Parameters[index].Semantic == generation.SemanticReferenceImage {
					w.gateway.offering.Parameters[index].Name = "reference_image" // the fixture's frozen asset
				}
			}
			w.tool, w.normalized = test.tool, json.RawMessage(test.input)
			w.referenceNote, w.referencesUsed, w.referencesGiven = test.frozenNote, test.used, test.given
			w.pending("call")
			items, err := w.service.List(context.Background(), "owner-a", "session-a")
			if err != nil || len(items) != 1 || len(items[0].Inputs) != 1 {
				t.Fatalf("list = %+v err=%v", items, err)
			}
			if items[0].ReferenceNote != test.note || items[0].Inputs[0].ViewLabel != test.view {
				t.Fatalf("note = %q, view label = %q; want %q, %q", items[0].ReferenceNote, items[0].Inputs[0].ViewLabel, test.note, test.view)
			}
			if encoded, _ := json.Marshal(items[0]); strings.Contains(string(encoded), `"FL"`) {
				t.Fatalf("the card carries the upstream's mark: %s", encoded)
			}
		})
	}
}
