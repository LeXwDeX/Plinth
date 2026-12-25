package catalog_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

func perspectiveStep(a *catalog.ApplicationSchema) *catalog.ChatSkillRecipeStepSchema {
	for i := range a.Chat.Skills.Recipes {
		if steps := a.Chat.Skills.Recipes[i].Steps; a.Chat.Skills.Recipes[i].ID == a.Chat.ThreeView.RecipeID {
			return &steps[len(steps)-1]
		}
	}
	return nil
}

func TestThreeViewDeclarationsAreValidated(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*catalog.ApplicationSchema)
	}{
		{"recipe must exist", func(a *catalog.ApplicationSchema) { a.Chat.ThreeView.RecipeID = "no-such-recipe" }},
		{"model source must be a step of the recipe", func(a *catalog.ApplicationSchema) { a.Chat.ThreeView.ModelSourceStepKey = "top" }},
		{"list limit must be positive", func(a *catalog.ApplicationSchema) { a.Chat.ThreeView.MaximumListed = 0 }},
		{"label is required", func(a *catalog.ApplicationSchema) { a.Chat.ThreeView.Label = " " }},
		{"model source note is required", func(a *catalog.ApplicationSchema) { a.Chat.ThreeView.ModelSourceNote = "" }},
		{"front-unavailable text is required", func(a *catalog.ApplicationSchema) { a.Chat.ThreeView.Messages.ModelSourceNotYet = "" }},
		{"reference-selection text is required", func(a *catalog.ApplicationSchema) { a.Chat.ThreeView.Messages.ReferenceRequired = " " }},
		{"agent text names the task", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Messages.AgentStarted = strings.ReplaceAll(a.Chat.ThreeView.Messages.AgentStarted, "{task}", "")
		}},
		{"a later view must use the model-source view", func(a *catalog.ApplicationSchema) {
			for i := range a.Chat.Skills.Recipes {
				if a.Chat.Skills.Recipes[i].ID == a.Chat.ThreeView.RecipeID {
					a.Chat.Skills.Recipes[i].Steps[1].SourceStepKey = ""
				}
			}
		}},
		{"the first view must not depend on another", func(a *catalog.ApplicationSchema) {
			for i := range a.Chat.Skills.Recipes {
				if a.Chat.Skills.Recipes[i].ID == a.Chat.ThreeView.RecipeID {
					a.Chat.Skills.Recipes[i].Steps[0].SourceStepKey = a.Chat.Skills.Recipes[i].Steps[1].Key
				}
			}
		}},
		{"subject types need the default", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.DefaultSubjectType = "no-such-subject"
		}},
		{"the subject tool enum must match the declared types", func(a *catalog.ApplicationSchema) {
			for i := range a.Chat.AgentTools {
				if a.Chat.AgentTools[i].Name != "create_three_view" {
					continue
				}
				var parameters struct {
					Properties map[string]struct {
						Enum []string `json:"enum"`
					} `json:"properties"`
				}
				if err := json.Unmarshal(a.Chat.AgentTools[i].Parameters, &parameters); err != nil {
					t.Fatal(err)
				}
				property := parameters.Properties["subject_type"]
				property.Enum = property.Enum[:len(property.Enum)-1]
				encoded, err := json.Marshal(map[string]any{"properties": map[string]any{"subject_type": property}})
				if err != nil {
					t.Fatal(err)
				}
				a.Chat.AgentTools[i].Parameters = encoded
			}
		}},
		{"the front prompt needs its subject constraints", func(a *catalog.ApplicationSchema) {
			for i := range a.Chat.Skills.Recipes {
				if a.Chat.Skills.Recipes[i].ID == a.Chat.ThreeView.RecipeID {
					a.Chat.Skills.Recipes[i].Steps[0].PromptTemplate =
						strings.ReplaceAll(a.Chat.Skills.Recipes[i].Steps[0].PromptTemplate, "{subject_front_constraints}", "")
				}
			}
		}},
		{"a later view prompt needs the view constraints", func(a *catalog.ApplicationSchema) {
			for i := range a.Chat.Skills.Recipes {
				if a.Chat.Skills.Recipes[i].ID == a.Chat.ThreeView.RecipeID {
					a.Chat.Skills.Recipes[i].Steps[2].PromptTemplate =
						strings.ReplaceAll(a.Chat.Skills.Recipes[i].Steps[2].PromptTemplate, "{subject_view_constraints}", "")
				}
			}
		}},
		{"consistency thresholds must not be negative", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.MaxSubjectRatioDelta = -0.1
		}},
		{"subject_size_views names a recipe view", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.SubjectSizeViews = []string{"top"}
		}},
		{"subject_size_views does not name the front view", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.SubjectSizeViews = []string{"front"}
		}},
		{"subject_size_views names each view once", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.SubjectSizeViews = []string{"back", "back"}
		}},
		{"subject_size_views needs a subject share bound", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.MaxSubjectRatioDelta = 0
		}},
		{"silhouette_height_views names a recipe view", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.SilhouetteHeightViews = []string{"top"}
		}},
		{"silhouette_height_views needs a height bound", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.MaxBBoxHeightDelta = 0
		}},
		{"excluded_views names a recipe view", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Multiview.ExcludedViews = []string{"top"}
		}},
		{"excluded_views names no view a 3D step takes", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Multiview.ExcludedViews = []string{"right"}
		}},
		{"excluded_views needs the refusal text", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Messages.ViewExcluded = ""
		}},
		{"the refusal text names the view", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Messages.ViewExcluded = "not for 3D"
		}},
		{"an additional source is a step of the recipe", func(a *catalog.ApplicationSchema) {
			perspectiveStep(a).AdditionalSourceStepKeys = []string{"top"}
		}},
		{"an additional source is not the main one", func(a *catalog.ApplicationSchema) {
			perspectiveStep(a).AdditionalSourceStepKeys = []string{"front"}
		}},
		{"an additional source is named once", func(a *catalog.ApplicationSchema) {
			perspectiveStep(a).AdditionalSourceStepKeys = []string{"left", "left"}
		}},
		{"an additional source is not the step itself", func(a *catalog.ApplicationSchema) {
			perspectiveStep(a).AdditionalSourceStepKeys = []string{"perspective"}
		}},
		{"a step that is always made waits for no optional one", func(a *catalog.ApplicationSchema) {
			step := perspectiveStep(a)
			step.Optional, step.AdditionalSourceStepKeys = false, []string{"right"}
			a.Chat.ThreeView.Multiview.ExcludedViews = nil
		}},
		{"an additional source comes before the step", func(a *catalog.ApplicationSchema) {
			for i := range a.Chat.Skills.Recipes {
				if a.Chat.Skills.Recipes[i].ID == a.Chat.ThreeView.RecipeID {
					a.Chat.Skills.Recipes[i].Steps[2].AdditionalSourceStepKeys = []string{"right"}
				}
			}
		}},
		{"a subject type says how a perspective view is posed", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.SubjectTypes[0].PerspectiveConstraints = ""
		}},
		{"the palette distance is a share", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.Palette.MaxDistance = 1.5
		}},
		{"an enabled palette check needs its reading rules", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.Palette.Colours = 0
		}},
		{"the appearance measure needs a subject threshold", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.SubjectThreshold = 0
		}},
		{"the silhouette threshold must not be negative", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.SilhouetteThreshold = -1
		}},
		{"the silhouette threshold stays inside the colour range", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.SilhouetteThreshold = 443
		}},
		{"the part check needs a minimum share", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.Parts.MinShare = 0
		}},
		{"the part tolerance must not be negative", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.Parts.MaxCountDelta = -1
		}},
		{"a mirror pair names two different views", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.Mirror.Pairs[0].Views = []string{"left", "left"}
		}},
		{"a mirror pair names recipe views", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.Mirror.Pairs[0].Views = []string{"left", "top"}
		}},
		{"a mirror pair declares a bound", func(a *catalog.ApplicationSchema) {
			pair := &a.Chat.ThreeView.Consistency.Appearance.Mirror.Pairs[0]
			pair.MinOverlap, pair.MaxOrientationMargin = 0, 0
		}},
		{"the mirror silhouette needs a side", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Appearance.Mirror.NormalizedSide = 0
		}},
		{"the front piece share is a share", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Front.MinMainComponentRatio = 2
		}},
		{"the front piece count must not be negative", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Front.MaxComponents = -1
		}},
		{"every reported check needs its words", func(a *catalog.ApplicationSchema) {
			delete(a.Chat.ThreeView.Consistency.Reasons, "palette_distance")
		}},
		{"a reason names a known check", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Reasons["no_such_check"] = "x {actual}"
		}},
		{"a reason carries the measurement", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.Reasons["part_count_delta"] = "parts differ"
		}},
		{"reasons need a separator", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Consistency.ReasonSeparator = ""
		}},
		{"an enabled frame needs a subject threshold", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Frame.SubjectThreshold = 0
		}},
		{"a disabled frame declares nothing else", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Frame.Enabled = false
		}},
		{"the frame margin is bounded", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Frame.MarginRatio = 0.9
		}},
		{"a frame minimum may not exceed its maximum", func(a *catalog.ApplicationSchema) {
			for i := range a.Chat.ThreeView.SubjectTypes {
				if a.Chat.ThreeView.SubjectTypes[i].ID == "humanoid" {
					a.Chat.ThreeView.SubjectTypes[i].FrameMinimumRatio = 2
				}
			}
		}},
		{"the checklist reaches the Agent through the completion receipt", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Messages.AgentCompleted =
				strings.ReplaceAll(a.Chat.ThreeView.Messages.AgentCompleted, "{checklist}", "")
		}},
		{"a checklist needs items", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Review.Items = nil
		}},
		{"a checklist template carries the views and the items", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Review.ChecklistTemplate = "{views}"
		}},
		{"checklist items are unique", func(a *catalog.ApplicationSchema) {
			items := a.Chat.ThreeView.Review.Items
			a.Chat.ThreeView.Review.Items = append(items, items[0])
		}},
		{"a view note names a recipe view", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Review.ViewNotes["top"] = "from above"
		}},
		{"a checklist placeholder needs a declared checklist", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Review = catalog.ChatThreeViewReviewSchema{}
		}},
		{"view_order must start with the required view", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Multiview.ViewOrder = []string{"left", "front", "back", "right"}
		}},
		{"view_order must name recipe steps", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Multiview.ViewOrder = []string{"front", "top"}
		}},
		{"the completion receipt needs its placeholders", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Messages.AgentCompleted = "done"
		}},
		{"view route needs the run and view parameters", func(a *catalog.ApplicationSchema) {
			a.Runtime.HTTP.Routes.ChatSessionThreeViewItem = "/api/v1/chat/sessions/{sessionID}/three-views/view"
		}},
		{"a purpose must name a declared recipe", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Purposes[1].RecipeID = "no-such-recipe"
		}},
		{"the default purpose must be declared", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.DefaultPurpose = "no_such_use"
		}},
		{"a purpose needs its refusal copy", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Messages.PurposeInvalid = ""
		}},
		{"a purpose frame follows the source or measures a subject", func(a *catalog.ApplicationSchema) {
			a.Chat.ThreeView.Purposes[1].Frame.SourceRatio = true
			a.Chat.ThreeView.Purposes[1].Frame.MarginRatio = 0.1
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			app := c.Application()
			tt.mutate(&app)
			if err := catalog.ValidateApplicationSchema(app); err == nil {
				t.Fatal("ValidateApplicationSchema accepted an invalid declaration")
			}
		})
	}
}

func TestDefaultThreeViewUsesTheFrontViewForModels(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	three := c.Application().Chat.ThreeView
	if three.RecipeID != "image-three-view" || three.ModelSourceStepKey != "front" || three.ModelSourceNote == "" {
		t.Fatalf("three_view = %+v", three)
	}
}

// #409: the default Schema declares the design-sheet use beside the model
// input: its own recipe, the source picture's frame, and a consistency check
// that drops the subject-size, palette and part deltas but keeps the height
// and the mirror.
func TestDefaultThreeViewDeclaresTheDesignSheetUse(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	three := c.Application().Chat.ThreeView
	if three.DefaultPurpose != "model_input" || len(three.Purposes) != 2 {
		t.Fatalf("three_view purposes = %+v", three)
	}
	purposes := map[string]catalog.ChatThreeViewPurpose{}
	for _, purpose := range three.Purposes {
		purposes[purpose.ID] = purpose
	}
	design, ok := purposes["design_sheet"]
	if !ok || design.RecipeID != "image-design-sheet" {
		t.Fatalf("design sheet = %+v", design)
	}
	if design.Frame == nil || !design.Frame.SourceRatio || design.Consistency == nil {
		t.Fatalf("design sheet overrides = %+v", design)
	}
	check := design.Consistency
	if check.MaxSubjectRatioDelta != 0 || check.Appearance.Palette.MaxDistance != 0 ||
		check.Appearance.Parts.MaxCountDelta != 0 {
		t.Fatalf("the design sheet still compares subject share, palette or parts: %+v", check)
	}
	if check.MaxBBoxHeightDelta <= 0 || len(check.Appearance.Mirror.Pairs) == 0 {
		t.Fatalf("the design sheet must keep the silhouette height and the sides: %+v", check)
	}
	var recipe *catalog.ChatSkillRecipeSchema
	for i := range c.Application().Chat.Skills.Recipes {
		if c.Application().Chat.Skills.Recipes[i].ID == design.RecipeID {
			recipe = &c.Application().Chat.Skills.Recipes[i]
		}
	}
	if recipe == nil || len(recipe.Steps) != 5 {
		t.Fatalf("design sheet recipe = %+v", recipe)
	}
	for _, step := range recipe.Steps[1:] {
		if !step.IncludeSourceAsset {
			t.Fatalf("a later design-sheet view must take the original picture beside the front view: %+v", step)
		}
	}
	if recipe.Steps[3].Optional != true {
		t.Fatalf("the right view stays optional: %+v", recipe.Steps[3])
	}
	// #1429: the perspective view, last, optional and only shown.
	if step := recipe.Steps[4]; step.Key != "perspective" || !step.Optional ||
		!slices.Equal(step.AdditionalSourceStepKeys, []string{"left"}) ||
		!slices.Equal(three.Multiview.ExcludedViews, []string{"perspective"}) ||
		slices.Contains(three.Multiview.ViewOrder, "perspective") {
		t.Fatalf("perspective step = %+v, multiview = %+v", step, three.Multiview)
	}
	for _, consistency := range []catalog.ChatThreeViewConsistencySchema{three.Consistency, *design.Consistency} {
		if !slices.Equal(consistency.SilhouetteHeightViews, []string{"left", "back", "right"}) {
			t.Fatalf("silhouette_height_views = %v", consistency.SilhouetteHeightViews)
		}
	}
}

func TestThreeViewIsASchemaSystemSkill(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	skills := c.Application().Chat.Skills
	// #550: the three-view and four-view Skills, both bound to the three-view recipe.
	if len(skills.SystemSkills) != 2 || skills.SystemSkills[0].ID != "system-three-view" ||
		skills.SystemSkills[1].ID != "system-four-view" {
		t.Fatalf("system skills = %+v", skills.SystemSkills)
	}
	for _, skill := range skills.SystemSkills {
		// #593: the Skills no longer require a picture; without one the Agent draws a source first.
		if skill.Tool != "create_three_view" || skill.RequiresImage || skill.DefaultMessage == "" || !skill.OneShot {
			t.Fatalf("system skill = %+v", skill)
		}
		for _, tool := range c.Application().Chat.AgentTools {
			if tool.Name == skill.Tool && tool.Execution.AgentScope != "2d" {
				t.Fatalf("bound tool scope = %q, want 2d", tool.Execution.AgentScope)
			}
		}
	}
	for name, mutate := range map[string]func(*catalog.ApplicationSchema){
		"unknown tool":    func(a *catalog.ApplicationSchema) { a.Chat.Skills.SystemSkills[0].Tool = "no_such_tool" },
		"no default text": func(a *catalog.ApplicationSchema) { a.Chat.Skills.SystemSkills[0].DefaultMessage = "" },
		"style fields":    func(a *catalog.ApplicationSchema) { a.Chat.Skills.SystemSkills[0].ThumbnailPath = "/x.webp" },
		"duplicate id": func(a *catalog.ApplicationSchema) {
			a.Chat.Skills.SystemSkills[1].ID = a.Chat.Skills.SystemSkills[0].ID
		},
		"directive no tool": func(a *catalog.ApplicationSchema) { a.Chat.Skills.ToolDirectiveTemplate = "{name}{prompt}" },
	} {
		app := c.Application()
		app.Chat.Skills.SystemSkills = append([]catalog.SkillSchema(nil), skills.SystemSkills...)
		mutate(&app)
		if err := catalog.ValidateApplicationSchema(app); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}

// #283: the default Schema compares the look of every later view with the
// front view, lets the front view carry floating accessories, follows the
// source's shape, and gives the Agent a checklist.
func TestDefaultThreeViewComparesAppearanceAndFollowsTheSource(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	three := c.Application().Chat.ThreeView
	consistency := three.Consistency
	appearance := consistency.Appearance
	if appearance.Palette.MaxDistance <= 0 || appearance.Parts.MaxCountDelta <= 0 || len(appearance.Mirror.Pairs) == 0 {
		t.Fatalf("appearance bounds are not declared: %+v", appearance)
	}
	pairs := map[string]bool{}
	for _, pair := range appearance.Mirror.Pairs {
		pairs[strings.Join(pair.Views, "/")] = true
	}
	if !pairs["left/right"] || !pairs["front/back"] {
		t.Fatalf("mirror pairs = %+v", appearance.Mirror.Pairs)
	}
	// #1242: only the back shows the front's outline; a side view of a flat
	// subject is a thin strip, so it is not compared by subject share.
	if strings.Join(consistency.SubjectSizeViews, ",") != "back" || consistency.MaxSubjectRatioDelta <= 0 {
		t.Fatalf("subject share compared on %v (bound %v), want only the back view",
			consistency.SubjectSizeViews, consistency.MaxSubjectRatioDelta)
	}
	// A character with a floating weapon or a pet is one subject in pieces.
	if consistency.Front.MaxComponents <= 1 || consistency.Front.MinMainComponentRatio <= 0 {
		t.Fatalf("front acceptance = %+v: the front view must tolerate detached accessories", consistency.Front)
	}
	for _, name := range []string{"nonblank", "background", "subject_size", "edge", "components", "main_component",
		"subject_size_delta", "silhouette_height_delta", "palette_distance", "part_count_delta", "mirror_overlap",
		"mirror_orientation"} {
		if !strings.Contains(consistency.Reasons[name], "{actual}") {
			t.Errorf("check %s has no words in three_view.consistency.reasons", name)
		}
	}
	if !three.Frame.Enabled {
		t.Fatalf("frame = %+v: the views must follow the source's shape", three.Frame)
	}
	bounds := map[string][2]float64{}
	for _, subject := range three.SubjectTypes {
		bounds[subject.ID] = [2]float64{subject.FrameMinimumRatio, subject.FrameMaximumRatio}
	}
	if bounds["humanoid"][0] <= 0 || bounds["quadruped"][0] < 1 {
		t.Fatalf("frame bounds by subject = %+v: a quadruped's side view is wider than its front view", bounds)
	}
	ids := map[string]bool{}
	for _, item := range three.Review.Items {
		ids[item.ID] = true
	}
	for _, id := range []string{"clothing", "colours", "accessories", "sides"} {
		if !ids[id] {
			t.Errorf("the review checklist lacks %q", id)
		}
	}
	if !strings.Contains(three.Messages.AgentCompleted, "{checklist}") {
		t.Fatal("the completion receipt must carry the checklist")
	}
}

// #826: the silhouette fill distance is declared by the Schema, and a Schema
// that does not declare it (an older one) stays valid and falls back to
// subject_threshold in the measurement.
func TestSilhouetteThresholdIsDeclaredAndOptional(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := c.Application()
	appearance := app.Chat.ThreeView.Consistency.Appearance
	if appearance.SilhouetteThreshold <= 0 || appearance.SilhouetteThreshold >= appearance.SubjectThreshold {
		t.Fatalf("silhouette_threshold = %v, want a positive value under subject_threshold %v",
			appearance.SilhouetteThreshold, appearance.SubjectThreshold)
	}
	for _, purpose := range app.Chat.ThreeView.Purposes {
		if purpose.Consistency != nil && purpose.Consistency.Appearance.SubjectThreshold > 0 &&
			purpose.Consistency.Appearance.SilhouetteThreshold <= 0 {
			t.Fatalf("purpose %s declares appearance without silhouette_threshold", purpose.ID)
		}
	}
	app.Chat.ThreeView.Consistency.Appearance.SilhouetteThreshold = 0
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Fatalf("a Schema without silhouette_threshold must stay valid: %v", err)
	}
}
