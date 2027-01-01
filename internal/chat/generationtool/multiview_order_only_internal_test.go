package generationtool

import (
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #752 (formerly #243): an order-only multiview Offering reads the first
// picture as the front and the others in any order. Any set of its views that
// holds the front runs, from one picture up, with the front moved first; a set
// without the front is refused.
func TestOrderOnlyMultiviewTakesTheFrontFirst(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	executor := &Executor{chat: application.Chat}
	meshy, found := product.Get("meshy/meshy-7.5-multiview/image-to-3d")
	if !found {
		t.Fatal("meshy multiview Offering missing")
	}
	spec, declared := meshy.MultiviewSpec(application.Chat.ThreeView.Multiview.MultiviewDefaults())
	if !declared || spec.Mode != schema.MultiviewOrdered || len(spec.ViewValues()) < 3 {
		t.Fatalf("meshy spec = %+v declared=%v", spec, declared)
	}
	for _, test := range []struct{ views, want []string }{
		{[]string{"front"}, []string{"front"}},
		{[]string{"front", "left"}, []string{"front", "left"}},
		{[]string{"front", "back"}, []string{"front", "back"}},
		{[]string{"left", "front"}, []string{"front", "left"}},
		{[]string{"back", "right", "front", "left"}, []string{"front", "back", "right", "left"}},
	} {
		urls := make([]string, 0, len(test.views))
		for _, view := range test.views {
			urls = append(urls, view+"-url")
		}
		// A call's own or the person's pictures; the Agent's group call keeps
		// minimum_views (#752 review).
		pictures := multiviewPictures{Views: append([]string(nil), test.views...), URLs: urls}
		if refusal := executor.fitMultiviewViews(chat.ToolCommand{}, meshy, &pictures, false); refusal != "" {
			t.Fatalf("views %v refused: %q", test.views, refusal)
		}
		if !slices.Equal(pictures.Views, test.want) || pictures.URLs[0] != "front-url" || !pictures.ordered {
			t.Fatalf("views %v -> %v %v, want %v with the front picture first", test.views, pictures.Views, pictures.URLs, test.want)
		}
	}
	for _, views := range [][]string{{"left"}, {"left", "back"}} {
		pictures := multiviewPictures{Views: append([]string(nil), views...)}
		if refusal := executor.fitMultiviewViews(chat.ToolCommand{}, meshy, &pictures, true); refusal == "" {
			t.Fatalf("views without the front %v accepted", views)
		}
	}
}

// The labelled Tripo P2 Offering keeps its reference-views behavior: the
// pictures are filtered by their labels, not by position.
func TestReferenceViewsMultiviewOfferingKeepsLabelledBehavior(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	executor := &Executor{chat: application.Chat}
	tripo, found := product.Get("tripo/tripo-p2-multiview/image-to-3d")
	if !found {
		t.Fatal("tripo p2 multiview Offering missing")
	}
	spec, declared := tripo.MultiviewSpec(application.Chat.ThreeView.Multiview.MultiviewDefaults())
	if !declared || spec.Mode != schema.MultiviewLabelled || len(spec.ViewValues()) == 0 {
		t.Fatalf("tripo spec = %+v declared=%v", spec, declared)
	}
	pictures := multiviewPictures{Views: []string{"front", "back"}, URLs: []string{"front-url", "back-url"}}
	if refusal := executor.fitMultiviewViews(chat.ToolCommand{}, tripo, &pictures, true); refusal != "" {
		t.Fatalf("labelled front+back refused: %q", refusal)
	}
	if len(pictures.Views) != 2 || pictures.Views[0] != "front" || pictures.Views[1] != "back" {
		t.Fatalf("labelled views changed: %v", pictures.Views)
	}
}

// A plain multi-reference Offering (several pictures, no view keys) is not a
// multiview step and is never selected or accepted. #1392: Rodin was one until it
// declared marked views, so the test takes that declaration away.
func TestPlainMultiReferenceOfferingIsNotMultiview(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	var plain generation.Offering
	for _, candidate := range product.List("") {
		if candidate.ID == "hyper3d/rodin-gen-2.5/image-to-3d" {
			plain = candidate
		}
	}
	if plain.ID == "" {
		t.Fatal("rodin image-to-3d Offering missing")
	}
	plain.Multiview = nil
	if _, declared := plain.MultiviewSpec(application.Chat.ThreeView.Multiview.MultiviewDefaults()); declared {
		t.Fatal("a plain multi-reference Offering declared a multiview contract")
	}
	if multiviewAccepts(plain, modelInput{Views: []string{"front", "left"}, Group: true}, application.Chat.ThreeView.Multiview) {
		t.Fatal("a plain multi-reference Offering accepted a multiview input")
	}
}
