package generationtool

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

const meshyMultiviewOffering = "meshy/meshy-7.5-multiview/image-to-3d"

func loadMultiviewOfferings(t *testing.T) (*catalog.Catalog, generation.Offering, generation.Offering) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	meshy, found := product.Get(meshyMultiviewOffering)
	if !found || meshy.Multiview == nil {
		t.Fatalf("Meshy multiview Offering missing or undeclared: %+v", meshy.Multiview)
	}
	tripo, found := product.Get("tripo/tripo-v3.1-multiview/image-to-3d")
	if !found {
		t.Fatal("Tripo v3.1 multiview Offering missing")
	}
	return product, meshy, tripo
}

// historicalSnapshot is a frozen Offering of a Task made before the multiview
// declaration (#752 P1): it carries only the provider endpoint.
func historicalSnapshot(t *testing.T, offering generation.Offering) generation.Offering {
	t.Helper()
	encoded, err := json.Marshal(offering)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatal(err)
	}
	delete(document, "multiview")
	encoded, _ = json.Marshal(document)
	var frozen generation.Offering
	if err := json.Unmarshal(encoded, &frozen); err != nil {
		t.Fatal(err)
	}
	if frozen.Multiview != nil {
		t.Fatal("snapshot still declares multiview")
	}
	return frozen
}

// #752: every reader decides "takes several views" from the normalized spec,
// for the declared Meshy, the undeclared Tripo and a historical Meshy snapshot
// alike, and a plain or single-picture Offering stays out.
func TestMultiviewReadersFollowTheNormalizedSpec(t *testing.T) {
	t.Parallel()
	product, meshy, tripo := loadMultiviewOfferings(t)
	historical := historicalSnapshot(t, meshy)
	multiview := product.Application().Chat.ThreeView.Multiview
	for name, offering := range map[string]generation.Offering{"meshy": meshy, "tripo": tripo, "historical meshy": historical} {
		if !TakesSeveralViews(offering) {
			t.Errorf("%s: TakesSeveralViews = false", name)
		}
		if _, declared := offering.MultiviewSpec(multiview.MultiviewDefaults()); !declared {
			t.Errorf("%s: no multiview spec", name)
		}
	}
	if declaresReferenceViews(meshy) || declaresReferenceViews(historical) || !declaresReferenceViews(tripo) {
		t.Fatal("only the labelled Tripo Offering takes a reference-views argument")
	}
	spec, _ := historical.MultiviewSpec(multiview.MultiviewDefaults())
	if spec.Mode != schema.MultiviewOrdered || !spec.Legacy || !reflect.DeepEqual(spec.ViewValues(), multiview.ViewOrder) {
		t.Fatalf("historical spec = %+v, want the chat view order", spec)
	}
	single, _ := product.Get("meshy/meshy-7.5/image-to-3d")
	if TakesSeveralViews(single) {
		t.Fatal("single-picture Meshy takes several views")
	}
	offerings := []generation.Offering{meshy, single}
	capabilities := []generation.Capability{generation.ImageTo3D}
	if !MultiviewModelAvailable(offerings, capabilities, nil, "meshy-7.5-multiview") {
		t.Fatal("declared Meshy multiview is not an available multiview model")
	}
	if MultiviewModelAvailable(offerings, capabilities, nil, "meshy-7.5") {
		t.Fatal("single-picture Meshy is an available multiview model")
	}
}

// #752 P1: a historical Meshy Task's frozen Offering keeps its view note by
// position, as before the declaration; it has no labels, so the note names the
// keys. The declared Offering reads the first picture as the front and the
// others as other views (#752 (a)), named "".
func TestHistoricalOrderedSnapshotKeepsItsViewsByPosition(t *testing.T) {
	t.Parallel()
	product, meshy, _ := loadMultiviewOfferings(t)
	historical := historicalSnapshot(t, meshy)
	input := json.RawMessage(`{"reference_assets":["a","b","c"]}`)
	views, ok := ReferenceViews(historical, input)
	if !ok || !reflect.DeepEqual(views, []string{"front", "left", "back"}) {
		t.Fatalf("historical views = %v ok=%v", views, ok)
	}
	views, ok = ReferenceViews(meshy, input)
	if !ok || !reflect.DeepEqual(views, []string{"front", "", ""}) {
		t.Fatalf("declared views = %v ok=%v", views, ok)
	}
	multiview := product.Application().Chat.ThreeView.Multiview
	if label := ReferenceViewDisplayLabel(meshy, multiview, ""); label != "其他视角" {
		t.Fatalf("other view label = %q", label)
	}
	if label := ReferenceViewDisplayLabel(meshy, multiview, "front"); label != "正面" {
		t.Fatalf("front label = %q", label)
	}
	tool := catalog.ChatToolSchema{}
	tool.ResultFields.ReferenceNote = "reference_note"
	// #752 review: the declared ordered note says the first picture is read as
	// the front (ordered_views_note); the historical snapshot keeps views_note.
	if note := ReferenceViewsNote(tool, meshy, multiview, input, nil); note != "由 正面 / 其他视角 / 其他视角 视图生成；第 1 张按正面读取，其余视角由模型自行判断" {
		t.Fatalf("declared note = %q", note)
	}
	if note := ReferenceViewsNote(tool, historical, multiview, input, nil); note != "由 front / left / back 视图生成" {
		t.Fatalf("historical note = %q", note)
	}
	if label := ReferenceViewLabel(historical, "left"); label != "left" {
		t.Fatalf("historical label = %q, want the key", label)
	}
	if label := ReferenceViewLabel(meshy, "left"); label != "左侧" {
		t.Fatalf("declared label = %q, want the declared label", label)
	}
	executor := &Executor{chat: catalog.ChatSchema{}}
	executor.chat.ThreeView.Multiview = catalog.ChatThreeViewMultiviewSchema{RequiredView: "front", MinimumViews: 2,
		ViewOrder: []string{"front", "left", "back", "right"}}
	for _, views := range [][]string{{"front", "left"}, {"front", "left", "back"}} {
		pictures := multiviewPictures{Views: append([]string(nil), views...)}
		if refusal := executor.fitMultiviewViews(chat.ToolCommand{}, historical, &pictures, true); refusal != "" {
			t.Fatalf("historical prefix %v refused: %q", views, refusal)
		}
	}
}

// The labelled Offering keeps reading the views the input names, or its
// option order, and its option labels.
func TestLabelledReferenceViewsAreUnchanged(t *testing.T) {
	t.Parallel()
	_, _, tripo := loadMultiviewOfferings(t)
	views, ok := ReferenceViews(tripo, json.RawMessage(`{"reference_assets":["a","b"],"reference_views":["front","back"]}`))
	if !ok || !reflect.DeepEqual(views, []string{"front", "back"}) {
		t.Fatalf("named views = %v ok=%v", views, ok)
	}
	views, ok = ReferenceViews(tripo, json.RawMessage(`{"reference_assets":["a","b"]}`))
	if !ok || !reflect.DeepEqual(views, []string{"front", "left"}) {
		t.Fatalf("option-order views = %v ok=%v", views, ok)
	}
	if label := ReferenceViewLabel(tripo, "back"); label != "背面" {
		t.Fatalf("label = %q", label)
	}
	if _, ok := ReferenceViews(generation.Offering{}, json.RawMessage(`{}`)); ok {
		t.Fatal("a plain Offering read as multiview")
	}
}
