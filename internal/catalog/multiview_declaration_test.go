package catalog

import (
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

func multiviewDeclarationOffering(mode schema.MultiviewMode) schema.Offering {
	offering := schema.Offering{
		ID: "test/multiview/image-to-3d", Capability: schema.ImageTo3D, ReferenceSelectionPolicy: "preserve",
		Parameters: []schema.Parameter{{
			Name: "reference_assets", Type: "asset-array", Semantic: schema.SemanticReferenceImage, MinItems: 1, MaxItems: 4,
		}},
		Multiview: &schema.MultiviewDeclaration{Mode: mode},
	}
	switch mode {
	case schema.MultiviewOrdered:
		offering.Multiview.Views = []schema.MultiviewView{
			{Value: "front", Label: "正面"}, {Value: "left", Label: "左侧"},
			{Value: "back", Label: "背面"}, {Value: "right", Label: "右侧"},
		}
	case schema.MultiviewMarked:
		offering.ReferenceSelectionPolicy = ""
		offering.Multiview.UnknownView = "unknown"
		offering.Multiview.Views = []schema.MultiviewView{
			{Value: "front", Mark: "F"}, {Value: "back", Mark: "B"}, {Value: "unknown", Mark: "?"},
		}
		offering.Parameters = append(offering.Parameters, schema.Parameter{
			Name: "marks", Type: "string-array", Semantic: schema.SemanticReferenceImageLabels, AllowDuplicateValues: true, MaxItems: 4,
			Options: []schema.ParameterOption{{Value: "B", Label: "背面"}, {Value: "F", Label: "正面"}, {Value: "?", Label: "不确定"}},
		})
	case schema.MultiviewLabelled:
		offering.Parameters = append(offering.Parameters, schema.Parameter{
			Name: "reference_views", Type: "string-array", Semantic: schema.SemanticReferenceViews,
			Options: []schema.ParameterOption{{Value: "front", Label: "正面"}, {Value: "left", Label: "左侧"}},
		})
	}
	return offering
}

// #752: every rule of the multiview declaration has a passing and a failing
// case.
func TestOfferingMultiviewDeclarationRules(t *testing.T) {
	for _, mode := range []schema.MultiviewMode{schema.MultiviewOrdered, schema.MultiviewLabelled, schema.MultiviewMarked} {
		if err := validateOfferingMultiview(multiviewDeclarationOffering(mode)); err != nil {
			t.Fatalf("%s: valid declaration refused: %v", mode, err)
		}
	}
	// No declaration is the historical contract: Tripo and external Catalogs
	// need none, with or without a reference-views parameter.
	undeclared := multiviewDeclarationOffering(schema.MultiviewLabelled)
	undeclared.Multiview = nil
	if err := validateOfferingMultiview(undeclared); err != nil {
		t.Fatalf("undeclared labelled Offering refused: %v", err)
	}
	if err := validateOfferingMultiview(schema.Offering{}); err != nil {
		t.Fatalf("plain Offering refused: %v", err)
	}
	for name, change := range map[string]struct {
		mode   schema.MultiviewMode
		mutate func(*schema.Offering)
		want   string
	}{
		"unknown mode": {schema.MultiviewOrdered, func(o *schema.Offering) { o.Multiview.Mode = "positional" }, "labelled、ordered 或 marked"},
		"empty mode":   {schema.MultiviewOrdered, func(o *schema.Offering) { o.Multiview.Mode = "" }, "labelled、ordered 或 marked"},
		"capability":   {schema.MultiviewOrdered, func(o *schema.Offering) { o.Capability = schema.TextTo3D }, "image-to-3d"},
		"no reference image": {schema.MultiviewOrdered, func(o *schema.Offering) {
			o.Parameters = nil
		}, "恰好一个 reference-image"},
		"two reference images": {schema.MultiviewOrdered, func(o *schema.Offering) {
			o.Parameters = append(o.Parameters, o.Parameters[0])
		}, "恰好一个 reference-image"},
		"scalar reference image": {schema.MultiviewOrdered, func(o *schema.Offering) { o.Parameters[0].Type = "asset" }, "asset-array"},
		"zero minimum":           {schema.MultiviewOrdered, func(o *schema.Offering) { o.Parameters[0].MinItems = 0 }, "min_items"},
		"maximum below minimum": {schema.MultiviewOrdered, func(o *schema.Offering) {
			o.Parameters[0].MinItems, o.Parameters[0].MaxItems = 3, 2
		}, "min_items"},
		"ordered with reference-views": {schema.MultiviewOrdered, func(o *schema.Offering) {
			o.Parameters = append(o.Parameters, schema.Parameter{Name: "reference_views", Type: "string-array", Semantic: schema.SemanticReferenceViews})
		}, "reference-views"},
		"ordered without preserve": {schema.MultiviewOrdered, func(o *schema.Offering) { o.ReferenceSelectionPolicy = "" }, "preserve"},
		"ordered without views":    {schema.MultiviewOrdered, func(o *schema.Offering) { o.Multiview.Views = nil }, "views"},
		"ordered duplicate view": {schema.MultiviewOrdered, func(o *schema.Offering) {
			o.Multiview.Views = append(o.Multiview.Views, o.Multiview.Views[0])
		}, "重复"},
		"ordered unlabelled view": {schema.MultiviewOrdered, func(o *schema.Offering) { o.Multiview.Views[1].Label = "" }, "label"},
		"ordered empty view":      {schema.MultiviewOrdered, func(o *schema.Offering) { o.Multiview.Views[1].Value = " " }, "value"},
		"labelled without reference-views": {schema.MultiviewLabelled, func(o *schema.Offering) {
			o.Parameters = o.Parameters[:1]
		}, "reference-views"},
		"labelled with own views": {schema.MultiviewLabelled, func(o *schema.Offering) {
			o.Multiview.Views = []schema.MultiviewView{{Value: "front", Label: "正面"}}
		}, "不能另写 views"},
		"ordered with a mark":          {schema.MultiviewOrdered, func(o *schema.Offering) { o.Multiview.Views[1].Mark = "L" }, "mark 只能用于 marked"},
		"ordered with an unknown view": {schema.MultiviewOrdered, func(o *schema.Offering) { o.Multiview.UnknownView = "front" }, "unknown_view 只能用于 marked"},
		// #1392: a marked Offering's views are its marks, one to one.
		"marked without marks parameter": {schema.MultiviewMarked, func(o *schema.Offering) { o.Parameters = o.Parameters[:1] }, "reference-image-labels"},
		"marked marks cannot repeat":     {schema.MultiviewMarked, func(o *schema.Offering) { o.Parameters[1].AllowDuplicateValues = false }, "可重复取值"},
		"marked with reference-views": {schema.MultiviewMarked, func(o *schema.Offering) {
			o.Parameters = append(o.Parameters, schema.Parameter{Name: "reference_views", Type: "string-array", Semantic: schema.SemanticReferenceViews})
		}, "reference-views"},
		"marked own label":       {schema.MultiviewMarked, func(o *schema.Offering) { o.Multiview.Views[0].Label = "正面" }, "不能另写"},
		"marked empty view":      {schema.MultiviewMarked, func(o *schema.Offering) { o.Multiview.Views[0].Value = "" }, "value 不能为空"},
		"marked repeated view":   {schema.MultiviewMarked, func(o *schema.Offering) { o.Multiview.Views[1].Value = "front" }, "重复"},
		"marked repeated mark":   {schema.MultiviewMarked, func(o *schema.Offering) { o.Multiview.Views[1].Mark = "F" }, "重复"},
		"marked undeclared mark": {schema.MultiviewMarked, func(o *schema.Offering) { o.Multiview.Views[1].Mark = "X" }, "不是参数"},
		"marked missing mark":    {schema.MultiviewMarked, func(o *schema.Offering) { o.Multiview.Views = append(o.Multiview.Views[:1], o.Multiview.Views[2]) }, "一一对应"},
		"marked unknown view":    {schema.MultiviewMarked, func(o *schema.Offering) { o.Multiview.UnknownView = "" }, "unknown_view"},
	} {
		t.Run(name, func(t *testing.T) {
			offering := multiviewDeclarationOffering(change.mode)
			change.mutate(&offering)
			err := validateOfferingMultiview(offering)
			if err == nil || !strings.Contains(err.Error(), change.want) {
				t.Fatalf("error = %v, want one naming %q", err, change.want)
			}
		})
	}
}

// #752, #1391: an ordered Offering's views start with the required view; a view
// outside the chat view order (the platform order when the Catalog has none),
// such as top and bottom, comes after every view of the order.
func TestOfferingMultiviewViewsFollowTheChatViewOrder(t *testing.T) {
	multiview := ChatThreeViewMultiviewSchema{RequiredView: "front", ViewOrder: []string{"front", "left", "back", "right"},
		OtherViewLabel: "其他视角", OrderedViewsNote: "由 {views} 视图生成；第 1 张按正面读取"}
	ordered := multiviewDeclarationOffering(schema.MultiviewOrdered)
	offerings := func(offering schema.Offering) generationMap {
		return generationMap{offering.ID: offering}
	}
	if err := validateOfferingMultiviewViews(multiview, offerings(ordered)); err != nil {
		t.Fatalf("valid views refused: %v", err)
	}
	if err := validateOfferingMultiviewViews(ChatThreeViewMultiviewSchema{RequiredView: "front", OtherViewLabel: "其他视角",
		OrderedViewsNote: "由 {views} 视图生成"}, offerings(ordered)); err != nil {
		t.Fatalf("platform order refused: %v", err)
	}
	extra := multiviewDeclarationOffering(schema.MultiviewOrdered)
	extra.Multiview.Views = append(extra.Multiview.Views,
		schema.MultiviewView{Value: "top", Label: "顶部"}, schema.MultiviewView{Value: "bottom", Label: "底部"})
	if err := validateOfferingMultiviewViews(multiview, offerings(extra)); err != nil {
		t.Fatalf("views after the view order refused: %v", err)
	}
	between := multiviewDeclarationOffering(schema.MultiviewOrdered)
	between.Multiview.Views[2] = schema.MultiviewView{Value: "top", Label: "顶部"}
	if err := validateOfferingMultiviewViews(multiview, offerings(between)); err == nil || !strings.Contains(err.Error(), "view_order") {
		t.Fatalf("a further view before one of the order = %v", err)
	}
	noFront := multiviewDeclarationOffering(schema.MultiviewOrdered)
	noFront.Multiview.Views = noFront.Multiview.Views[1:]
	if err := validateOfferingMultiviewViews(multiview, offerings(noFront)); err == nil || !strings.Contains(err.Error(), "required_view") {
		t.Fatalf("missing required view error = %v", err)
	}
	// Labelled Offerings read their views from the parameter and are not
	// checked here.
	if err := validateOfferingMultiviewViews(multiview, offerings(multiviewDeclarationOffering(schema.MultiviewLabelled))); err != nil {
		t.Fatalf("labelled Offering refused: %v", err)
	}
	// #1392: a marked Offering's views start with the whole view order.
	marked := multiviewDeclarationOffering(schema.MultiviewMarked)
	if err := validateMarkedMultiviewViews(multiview, offerings(marked)); err == nil || !strings.Contains(err.Error(), "view_order") {
		t.Fatalf("a marked Offering without the left view = %v", err)
	}
	marked.Multiview.Views = []schema.MultiviewView{{Value: "front", Mark: "F"}, {Value: "left", Mark: "L"},
		{Value: "back", Mark: "B"}, {Value: "right", Mark: "R"}, {Value: "unknown", Mark: "?"}}
	if err := validateMarkedMultiviewViews(multiview, offerings(marked)); err != nil {
		t.Fatalf("a marked Offering with the view order first refused: %v", err)
	}
}

// #752: a Catalog that loads a broken declaration fails to load, through both
// the Offering check and the chat view-order check.
func TestCatalogLoadRefusesABrokenMultiviewDeclaration(t *testing.T) {
	t.Parallel()
	const meshy = "meshy/meshy-7.5-multiview/image-to-3d"
	for name, change := range map[string]func(map[string]any){
		"mode": func(multiview map[string]any) { multiview["mode"] = "positional" },
		"view": func(multiview map[string]any) {
			multiview["views"] = []any{map[string]any{"value": "front", "label": "正面"}, map[string]any{"value": "top", "label": "顶部"}, map[string]any{"value": "left", "label": "左侧"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := mutateDefaultCatalog(t, func(document map[string]any) {
				for _, raw := range document["offerings"].([]any) {
					offering := raw.(map[string]any)
					if offering["id"] == meshy {
						change(offering["multiview"].(map[string]any))
					}
				}
			})
			if err == nil || !strings.Contains(err.Error(), "multiview") {
				t.Fatalf("broken declaration loaded: %v", err)
			}
		})
	}
}

// #752, #1392: the default Catalog declares Meshy 7.5 multiview, as ordered with
// labelled views, and Rodin, as marked; Tripo keeps no declaration and is labelled through its
// reference-views parameter. Every multiview Offering is selected by
// require_multiview, and the single-picture Meshy shape is not.
func TestDefaultCatalogMultiviewDeclarations(t *testing.T) {
	loaded, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	defaults := loaded.Application().Chat.ThreeView.Multiview.MultiviewDefaults()
	meshy, _ := loaded.Get("meshy/meshy-7.5-multiview/image-to-3d")
	if meshy.Multiview == nil || meshy.Multiview.Mode != schema.MultiviewOrdered {
		t.Fatalf("Meshy multiview declaration = %+v", meshy.Multiview)
	}
	spec, ok := meshy.MultiviewSpec(defaults)
	want := schema.MultiviewSpec{
		Mode: schema.MultiviewOrdered, RequiredView: "front", MinItems: 1, MaxItems: 4, FirstViewOnly: true,
		Views: []schema.MultiviewView{
			{Value: "front", Label: "正面"}, {Value: "left", Label: "左侧"},
			{Value: "back", Label: "背面"}, {Value: "right", Label: "右侧"},
			{Value: "top", Label: "顶部"}, {Value: "bottom", Label: "底部"},
		},
	}
	if !ok || !reflect.DeepEqual(spec, want) {
		t.Fatalf("Meshy spec = %+v, want %+v", spec, want)
	}
	for _, id := range []schema.OfferingID{"tripo/tripo-v3.1-multiview/image-to-3d", "tripo/tripo-p2-multiview/image-to-3d"} {
		offering, _ := loaded.Get(id)
		if offering.Multiview != nil {
			t.Fatalf("%s declares multiview %+v; Tripo is derived from reference-views", id, offering.Multiview)
		}
		spec, ok := offering.MultiviewSpec(defaults)
		if !ok || spec.Mode != schema.MultiviewLabelled || spec.MinItems != 2 || spec.MaxItems != 4 ||
			!reflect.DeepEqual(spec.ViewValues(), []string{"front", "left", "back", "right"}) || spec.ViewLabel("front") != "正面" {
			t.Fatalf("%s spec = %+v", id, spec)
		}
		if !offeringTakesSeveralViews(offering) {
			t.Fatalf("%s is not selected by require_multiview", id)
		}
	}
	if !offeringTakesSeveralViews(meshy) {
		t.Fatal("Meshy multiview is not selected by require_multiview")
	}
	// #1392: Rodin's views start with the platform order, each is labelled as its
	// mark is, the fifth picture starts as unknown, no view is required, and the
	// spec that is projected carries no mark.
	rodin, _ := loaded.Get(rodinImageOffering)
	marked, ok := rodin.MultiviewSpec(defaults)
	if !ok || marked.Mode != schema.MultiviewMarked || marked.RequiredView != "" || marked.MinItems != 1 || marked.MaxItems != 5 ||
		marked.FirstViewOnly || !reflect.DeepEqual(marked.DefaultViews, []string{"front", "left", "back", "right", "unknown"}) {
		t.Fatalf("Rodin spec = %+v", marked)
	}
	marks := map[string]string{"front": "F 正面", "left": "L 左侧", "back": "B 背面", "right": "R 右侧", "top": "U 顶部", "bottom": "D 底部",
		"front_left": "FL 左前", "front_right": "FR 右前", "back_left": "BL 左后", "back_right": "BR 右后", "unknown": "? 不确定"}
	if len(marked.Views) != len(marks) || !reflect.DeepEqual(marked.ViewValues()[:4], defaults.Order()) {
		t.Fatalf("Rodin views = %v", marked.ViewValues())
	}
	for _, view := range marked.Views {
		if got := marked.Mark(view.Value) + " " + view.Label; got != marks[view.Value] || view.Mark != "" || marked.ViewOfMark(marked.Mark(view.Value)) != view.Value {
			t.Errorf("view %s = %q (%+v), want %q", view.Value, got, view, marks[view.Value])
		}
	}
	if marked.UnknownMark() != "?" || marked.Mark("side") != "" || marked.ViewOfMark("side") != "" {
		t.Errorf("unknown mark = %q", marked.UnknownMark())
	}
	single, _ := loaded.Get("meshy/meshy-7.5/image-to-3d")
	if _, ok := single.MultiviewSpec(defaults); ok || offeringTakesSeveralViews(single) {
		t.Fatal("single-picture Meshy reads as a multiview step")
	}
	declared := 0
	for _, offering := range loaded.List("") {
		if offering.Multiview != nil {
			declared++
		}
	}
	if declared != 2 {
		t.Fatalf("%d Offerings declare multiview, want Meshy 7.5 multiview and Rodin", declared)
	}
}

// #752 (a): an ordered Offering's first view is the required view (the
// upstream reads the first picture as the front), and the chat schema names
// the other pictures with other_view_label.
func TestOrderedMultiviewNeedsTheFrontFirstAndTheOtherViewLabel(t *testing.T) {
	multiview := ChatThreeViewMultiviewSchema{RequiredView: "front", ViewOrder: []string{"front", "left", "back", "right"},
		OtherViewLabel: "其他视角", OrderedViewsNote: "由 {views} 视图生成；第 1 张按正面读取"}
	offerings := func(offering schema.Offering) generationMap { return generationMap{offering.ID: offering} }
	ordered := multiviewDeclarationOffering(schema.MultiviewOrdered)
	if err := validateOfferingMultiviewViews(multiview, offerings(ordered)); err != nil {
		t.Fatalf("valid declaration refused: %v", err)
	}
	backFirst := multiviewDeclarationOffering(schema.MultiviewOrdered)
	backFirst.Multiview.Views[0], backFirst.Multiview.Views[2] = backFirst.Multiview.Views[2], backFirst.Multiview.Views[0]
	if err := validateOfferingMultiviewViews(multiview, offerings(backFirst)); err == nil || !strings.Contains(err.Error(), "开头") {
		t.Fatalf("back-first declaration error = %v", err)
	}
	unlabelled := multiview
	unlabelled.OtherViewLabel = " "
	if err := validateOfferingMultiviewViews(unlabelled, offerings(ordered)); err == nil || !strings.Contains(err.Error(), "other_view_label") {
		t.Fatalf("missing other_view_label error = %v", err)
	}
	// A Catalog with only labelled Offerings needs no other_view_label.
	if err := validateOfferingMultiviewViews(unlabelled, offerings(multiviewDeclarationOffering(schema.MultiviewLabelled))); err != nil {
		t.Fatalf("labelled Offering refused: %v", err)
	}
	// #752 review: the note of an ordered step says the first picture is read
	// as the front, so an ordered Offering needs ordered_views_note too.
	unnoted := multiview
	unnoted.OrderedViewsNote = ""
	if err := validateOfferingMultiviewViews(unnoted, offerings(ordered)); err == nil || !strings.Contains(err.Error(), "ordered_views_note") {
		t.Fatalf("missing ordered_views_note error = %v", err)
	}
	unnoted.OrderedViewsNote = "第 1 张按正面读取"
	if err := validateOfferingMultiviewViews(unnoted, offerings(ordered)); err == nil || !strings.Contains(err.Error(), "{views}") {
		t.Fatalf("ordered_views_note without {views} error = %v", err)
	}
	if err := validateOfferingMultiviewViews(unnoted, offerings(multiviewDeclarationOffering(schema.MultiviewLabelled))); err != nil {
		t.Fatalf("labelled Offering refused: %v", err)
	}
}

// #752 review: an enabled Offering on the multi-image endpoint without the
// multiview declaration (an external or older Catalog) runs under the rules of
// before #752; the Catalog names it so the assembly can warn about it.
func TestUndeclaredMultiviewOfferingsNamesEnabledLegacyOfferings(t *testing.T) {
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	if ids := product.UndeclaredMultiviewOfferings(); len(ids) != 0 {
		t.Fatalf("the shipped Catalog has undeclared multiview Offerings %v", ids)
	}
	meshy, found := product.Get("meshy/meshy-7.5-multiview/image-to-3d")
	if !found {
		t.Fatal("shipped Meshy multiview Offering missing")
	}
	meshy.Multiview = nil
	disabled := meshy
	disabled.ID, disabled.Enabled = "meshy/meshy-old-multiview/image-to-3d", false
	single, _ := product.Get("meshy/meshy-7.5/image-to-3d")
	legacy := &Catalog{application: product.Application(), byID: generationMap{meshy.ID: meshy, disabled.ID: disabled, single.ID: single}}
	if ids := legacy.UndeclaredMultiviewOfferings(); !reflect.DeepEqual(ids, []schema.OfferingID{meshy.ID}) {
		t.Fatalf("undeclared multiview Offerings = %v, want only the enabled Meshy", ids)
	}
}

// #752: a production purpose may recommend the ordered Meshy multiview Offering
// as its multiview-to-3d shape; it takes no view argument.
func TestModel3DUsageRecommendsAnOrderedMultiviewOffering(t *testing.T) {
	meshy := multiviewDeclarationOffering(schema.MultiviewOrdered)
	if err := checkRecommendedShape(meshy, "multiview-to-3d", "reference_views"); err != nil {
		t.Fatalf("ordered multiview Offering refused as a multiview shape: %v", err)
	}
	legacy := multiviewDeclarationOffering(schema.MultiviewOrdered)
	legacy.Multiview = nil
	legacy.ProviderOptions = []byte(`{"endpoint":"multi-image-to-3d"}`)
	if err := checkRecommendedShape(legacy, "multiview-to-3d", "reference_views"); err == nil {
		t.Fatal("an undeclared order-only Offering is accepted as a multiview shape")
	}
	plain := multiviewDeclarationOffering(schema.MultiviewOrdered)
	plain.Multiview = nil
	if err := checkRecommendedShape(plain, "multiview-to-3d", "reference_views"); err == nil {
		t.Fatal("a plain Offering is accepted as a multiview shape")
	}
}
