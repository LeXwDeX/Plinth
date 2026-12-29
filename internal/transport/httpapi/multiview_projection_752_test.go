package httpapi_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func multiviewProjections(t *testing.T, body []byte) map[string]map[string]any {
	t.Helper()
	var document struct {
		Offerings []map[string]any `json:"offerings"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		t.Fatal(err)
	}
	projections := map[string]map[string]any{}
	for _, offering := range document.Offerings {
		id, _ := offering["id"].(string)
		if multiview, ok := offering["multiview"].(map[string]any); ok {
			projections[id] = multiview
		} else if _, exists := offering["multiview"]; exists {
			t.Fatalf("%s multiview = %v", id, offering["multiview"])
		}
	}
	return projections
}

// #752: /api/v1/offerings projects every multiview Offering's normalized shape
// the same way: the declared ordered Meshy and the labelled Tripo derived from
// its reference-views parameter. A single-picture Offering has none. Only the
// declared ordered Offering carries first_view_only (#752 review).
func TestOfferingsProjectTheNormalizedMultiviewShape(t *testing.T) {
	t.Parallel()
	_, handler, _ := newHTTPHarness(t)
	projections := multiviewProjections(t, getWithLocale(t, handler, "/api/v1/offerings?capability=image-to-3d", "zh-CN"))
	views := []any{
		map[string]any{"value": "front", "label": "正面"}, map[string]any{"value": "left", "label": "左侧"},
		map[string]any{"value": "back", "label": "背面"}, map[string]any{"value": "right", "label": "右侧"},
	}
	// #1391: only Meshy 7.5 also takes a top and a bottom view.
	meshyViews := append(slices.Clone(views),
		map[string]any{"value": "top", "label": "顶部"}, map[string]any{"value": "bottom", "label": "底部"})
	want := map[string]map[string]any{
		"meshy/meshy-7.5-multiview/image-to-3d": {
			"mode": "ordered", "views": meshyViews, "required_view": "front", "min_items": float64(1), "max_items": float64(4),
			// #752 review: the upstream reads only the first picture as the
			// front; the others carry no view of their own.
			"first_view_only": true,
		},
		"tripo/tripo-v3.1-multiview/image-to-3d": {
			"mode": "labelled", "views": views, "required_view": "front", "min_items": float64(2), "max_items": float64(4),
		},
		"tripo/tripo-h3.5-multiview/image-to-3d": {
			"mode": "labelled", "views": views, "required_view": "front", "min_items": float64(2), "max_items": float64(4),
		},
		"tripo/tripo-p2-multiview/image-to-3d": {
			"mode": "labelled", "views": views, "required_view": "front", "min_items": float64(2), "max_items": float64(4),
		},
		// #1392: Rodin is marked: eleven views, no required one, and the views the
		// panel starts with. The upstream's own marks are not projected.
		"hyper3d/rodin-gen-2.5/image-to-3d": {
			"mode": "marked", "min_items": float64(1), "max_items": float64(5),
			"views": append(slices.Clone(meshyViews),
				map[string]any{"value": "front_left", "label": "左前"}, map[string]any{"value": "front_right", "label": "右前"},
				map[string]any{"value": "back_left", "label": "左后"}, map[string]any{"value": "back_right", "label": "右后"},
				map[string]any{"value": "unknown", "label": "不确定"}),
			"default_views": []any{"front", "left", "back", "right", "unknown"},
		},
	}
	if !reflect.DeepEqual(projections, want) {
		encoded, _ := json.MarshalIndent(projections, "", "  ")
		t.Fatalf("multiview projections =\n%s", encoded)
	}
}

// The view labels are Schema copy and follow the request locale.
func TestOfferingMultiviewLabelsFollowTheRequestLocale(t *testing.T) {
	t.Parallel()
	_, handler, _ := newHTTPHarness(t)
	projections := multiviewProjections(t, getWithLocale(t, handler, "/api/v1/offerings?capability=image-to-3d", "en"))
	meshy := projections["meshy/meshy-7.5-multiview/image-to-3d"]
	if meshy == nil {
		t.Fatal("Meshy multiview projection missing")
	}
	encoded, _ := json.Marshal(meshy)
	if found := chineseStrings(t, encoded); len(found) > 0 {
		t.Fatalf("English multiview projection keeps Chinese copy: %v", found)
	}
	rodin, _ := json.Marshal(projections["hyper3d/rodin-gen-2.5/image-to-3d"])
	if found := chineseStrings(t, rodin); len(found) > 0 || len(rodin) < 100 {
		t.Fatalf("English Rodin projection = %s, Chinese %v", rodin, found)
	}
	first := meshy["views"].([]any)[0].(map[string]any)
	if first["value"] != "front" || first["label"] == "" {
		t.Fatalf("first view = %v, want a translated label", first)
	}
}

// #1392: the marks Rodin's upstream takes stay on the server: no person and no
// administrator reads them from an offering, schema or provider projection.
func TestMultiviewMarksAreNotProjected(t *testing.T) {
	t.Parallel()
	_, handler, _ := newHTTPHarnessWithRoles(t, []string{"admin"})
	for _, path := range []string{
		"/api/v1/offerings", "/api/v1/offerings?capability=image-to-3d", "/api/v1/schema",
	} {
		body := string(getWithLocale(t, handler, path, "zh-CN"))
		for _, private := range []string{`"mark"`, `"unknown_view"`} {
			if strings.Contains(body, private) {
				t.Errorf("%s projects %s", path, private)
			}
		}
	}
}
