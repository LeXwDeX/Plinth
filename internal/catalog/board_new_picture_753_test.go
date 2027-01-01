package catalog_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #753: the shipped correction names the tool to call and how to go on when the
// person was clear, in both languages; a Catalog without it still loads.
func TestShippedNewBoardPictureCorrection_753(t *testing.T) {
	t.Parallel()
	app := shippedApplication(t)
	const field = "chat.canvas_layers.new_picture_correction"
	english := app.Localization.Bundles["en"].Fields[field]
	for text, wants := range map[string][]string{
		app.Chat.CanvasLayers.NewPictureCorrection: {"还没有提交", "上一轮之后", "先调用 {tool}", "@canvas", "原样再调用一次", "不用告诉用户"},
		english: {"not submitted", "after the last turn", "Call {tool}", "@canvas", "the same arguments", "Do not mention"},
	} {
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("correction lacks %q: %q", want, text)
			}
		}
	}
	projections, err := catalog.NewLocalizedPublicSchemas(app)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(projections.For("en").JSON), "new_picture_correction") {
		t.Error("the correction reached the public projection")
	}

	app.Chat.CanvasLayers.NewPictureCorrection = "先看画板"
	if err := catalog.ValidateApplicationSchema(app); err == nil || !strings.Contains(err.Error(), "new_picture_correction") {
		t.Errorf("a correction without {tool} is accepted: %v", err)
	}
	// Blank turns the check off; its translation goes with it.
	app.Chat.CanvasLayers.NewPictureCorrection = ""
	delete(app.Localization.Bundles["en"].Fields, field)
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Errorf("a blank correction is refused: %v", err)
	}
	// A Catalog written before the field does not list it either.
	app.Localization.Coverage = slices.DeleteFunc(app.Localization.Coverage, func(path string) bool { return path == field })
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Errorf("a Catalog without the correction is refused: %v", err)
	}
}

// #971: a false the person never said reads as "no skeleton" later, so both
// flags are sent only when they answered.
func TestBriefFlagsAreSentOnlyWhenThePersonSaidSo_971(t *testing.T) {
	for _, tool := range shippedApplication(t).Chat.AgentTools {
		if tool.Name != "update_production_brief" {
			continue
		}
		var parameters struct {
			Properties map[string]struct {
				Description string `json:"description"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tool.Parameters, &parameters); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"needs_rig", "needs_animation"} {
			if got := parameters.Properties[name].Description; !strings.Contains(got, "only if the person said yes or no; else omit it, never default to false") {
				t.Errorf("%s = %q", name, got)
			}
		}
		if !strings.Contains(tool.Description, "needs_rig and needs_animation only when the person states them") {
			t.Error("the description does not say when the flags are recorded")
		}
		return
	}
	t.Fatal("update_production_brief is not declared")
}
