package catalog_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

func shippedApplication(t *testing.T) catalog.ApplicationSchema {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	return product.Application()
}

func briefField(t *testing.T, fields []catalog.ChatProductionBriefField, name string) catalog.ChatProductionBriefField {
	t.Helper()
	for _, field := range fields {
		if field.Name == name {
			return field
		}
	}
	t.Fatalf("brief field %q is not declared", name)
	return catalog.ChatProductionBriefField{}
}

func briefToolProperties(t *testing.T, app catalog.ApplicationSchema) map[string]struct {
	Type string   `json:"type"`
	Enum []string `json:"enum"`
} {
	t.Helper()
	for _, tool := range app.Chat.AgentTools {
		if tool.Execution.ImplementationKey != "session.brief" {
			continue
		}
		var parameters struct {
			Properties map[string]struct {
				Type string   `json:"type"`
				Enum []string `json:"enum"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tool.Parameters, &parameters); err != nil {
			t.Fatal(err)
		}
		return parameters.Properties
	}
	t.Fatal("the production brief tool is not declared")
	return nil
}

// TestShippedBriefDeclaresEngineAndPlatformSelects is #286: the brief asks for
// the target engine and the target platform as selects with stable ids (the
// ids and the two field names are what the platform budgets and the engine
// skeleton specs key on), and keeps the rigging, animation and budget fields.
func TestShippedBriefDeclaresEngineAndPlatformSelects(t *testing.T) {
	app := shippedApplication(t)
	fields := app.Chat.Model3DUsage.Brief.Fields
	for name, want := range map[string][]string{
		"target_engine":   {"unity", "unreal", "godot", "web", "other"},
		"target_platform": {"mobile", "pc_console", "web", "xr"},
	} {
		field := briefField(t, fields, name)
		if field.Type != "select" {
			t.Fatalf("%s is a %q, want a select", name, field.Type)
		}
		if got := field.OptionIDs(); !slices.Equal(got, want) {
			t.Fatalf("%s options = %v, want %v", name, got, want)
		}
		for _, option := range field.Options {
			if strings.TrimSpace(option.Label) == "" {
				t.Fatalf("%s option %q has no label", name, option.ID)
			}
		}
	}
	for name, kind := range map[string]string{"needs_rig": "boolean", "needs_animation": "boolean", "triangle_budget": "integer"} {
		if field := briefField(t, fields, name); field.Type != kind {
			t.Fatalf("%s is a %q, want %q", name, field.Type, kind)
		}
	}

	// A project's conventions seed new sessions with the same two fields and
	// the same choices.
	for _, name := range []string{"target_engine", "target_platform"} {
		convention := briefField(t, app.Project.Conventions.Fields, name)
		if !slices.Equal(convention.Options, briefField(t, fields, name).Options) {
			t.Fatalf("project convention %s options differ from the brief's", name)
		}
	}

	// The Agent writes both through the brief tool, offered exactly the ids.
	properties := briefToolProperties(t, app)
	for _, name := range []string{"target_engine", "target_platform"} {
		property, declared := properties[name]
		if !declared || property.Type != "string" || !slices.Equal(property.Enum, briefField(t, fields, name).OptionIDs()) {
			t.Fatalf("brief tool property %s = %+v", name, property)
		}
	}
	if _, declared := properties["needs_rig"]; !declared {
		t.Fatal("the brief tool dropped needs_rig")
	}
}

// TestEnglishProjectionTranslatesTheBriefSelects is #286: the browser reads the
// select labels from the public projection, and the English bundle translates
// every one of them, so an English reader sees no Chinese in the brief fields.
func TestEnglishProjectionTranslatesTheBriefSelects(t *testing.T) {
	projections, err := catalog.NewLocalizedPublicSchemas(shippedApplication(t))
	if err != nil {
		t.Fatal(err)
	}
	type publicField struct {
		Name    string `json:"name"`
		Label   string `json:"label"`
		Options []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"options"`
	}
	fields := func(locale string) map[string]publicField {
		var document struct {
			Chat struct {
				Model3DUsage struct {
					Brief struct {
						Fields []publicField `json:"fields"`
					} `json:"brief"`
				} `json:"model3d_usage"`
			} `json:"chat"`
		}
		if err := json.Unmarshal(projections.For(locale).JSON, &document); err != nil {
			t.Fatal(err)
		}
		result := map[string]publicField{}
		for _, field := range document.Chat.Model3DUsage.Brief.Fields {
			result[field.Name] = field
		}
		return result
	}
	english := fields("en")
	want := map[string]map[string]string{
		"target_engine":   {"unity": "Unity", "unreal": "Unreal Engine", "godot": "Godot", "web": "Web / three.js", "other": "Other engine"},
		"target_platform": {"mobile": "Mobile", "pc_console": "PC / console", "web": "Web", "xr": "XR (VR / AR / MR)"},
	}
	for name, labels := range want {
		field := english[name]
		if len(field.Options) != len(labels) {
			t.Fatalf("%s options = %+v", name, field.Options)
		}
		for _, option := range field.Options {
			if option.Label != labels[option.ID] {
				t.Errorf("en %s option %s = %q, want %q", name, option.ID, option.Label, labels[option.ID])
			}
		}
	}
	if english["target_engine"].Label != "Target engine" || english["target_platform"].Label != "Target platform" {
		t.Fatalf("en labels = %q, %q", english["target_engine"].Label, english["target_platform"].Label)
	}
	chinese := fields("zh-CN")
	if chinese["target_platform"].Options[0].ID != "mobile" || chinese["target_platform"].Options[0].Label != "手机" {
		t.Fatalf("zh-CN platform options = %+v", chinese["target_platform"].Options)
	}
}

// TestShippedBriefGuidanceAsksForEngineAndPlatformAndRigging is #286: every
// place that tells the Agent what to ask names the target engine, the target
// platform and the rigging need for a game asset.
func TestShippedBriefGuidanceAsksForEngineAndPlatformAndRigging(t *testing.T) {
	app := shippedApplication(t)
	brief := app.Chat.Model3DUsage.Brief
	// #381: the usage card no longer pre-announces the follow-up questions, so
	// it is not one of the places that must name the engine, platform and
	// rigging; the rules and the empty-brief text still are.
	for name, text := range map[string]string{
		"system prompt":          app.Chat.Agent.SystemPrompt,
		"empty brief text":       brief.EmptyText,
		"brief context":          brief.ContextTemplate,
		"brief tool description": briefToolDescription(app),
	} {
		if strings.TrimSpace(text) == "" {
			t.Fatalf("%s is not declared", name)
		}
		wants := []string{"引擎", "平台", "绑骨"}
		if name == "brief tool description" {
			wants = []string{"target_engine", "target_platform", "needs_rig"}
		}
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not mention %q", name, want)
			}
		}
	}
	// The brief context must not hand the decision to the Agent: engine,
	// platform and rigging are the user's to state, so the Agent never writes
	// an inferred value into the brief (#286, #873).
	if !strings.Contains(brief.ContextTemplate, "不替用户写入简报") {
		t.Error("the brief context lets the Agent write the engine, platform or rigging for the user")
	}
}

// TestShippedBriefDoesNotBlockOnEngineAndPlatform873 is #873: engine and
// platform are not a hard prerequisite. The Agent works to the purpose's
// defaults and asks when one is needed. #971: a character's rigging is not
// asked either.
func TestShippedBriefDoesNotBlockOnEngineAndPlatform873(t *testing.T) {
	app := shippedApplication(t)
	brief := app.Chat.Model3DUsage.Brief
	english := app.Localization.Bundles["en"].Fields
	for name, check := range map[string]struct {
		text      string
		wants     []string
		forbidden []string
	}{
		"brief context": {brief.ContextTemplate,
			[]string{"按用途的默认制作", "可以在简报里改", "用到时", "不把推断值写进简报"},
			[]string{"先用一两句话问清并记入简报，再开始制作", "前问一句"}},
		"empty brief text": {brief.EmptyText,
			[]string{"按用途默认制作", "用到时", "不把推断值写进简报"},
			[]string{"以及角色是否需要绑骨与动画；用户话里", "前问一句"}},
		"tool description": {briefToolDescription(app),
			[]string{"do not write an inferred value", "work to the purpose's defaults"},
			[]string{"also ask for, and record, the target engine", "ask once before"}},
		"en brief context": {english["chat.model3d_usage.brief.context_template"],
			[]string{"work to the purpose's defaults", "without writing an inferred value into the brief"},
			[]string{"ask in one or two sentences and record the answer in the brief before starting", "ask once before"}},
		"en empty brief text": {english["chat.model3d_usage.brief.empty_text"],
			[]string{"work to the purpose's defaults", "without writing an inferred value into the brief"},
			[]string{"also ask for the target engine", "ask once before"}},
		"en purpose card": {english["chat.choice.kinds[id=usage_profile].message"],
			[]string{"I will continue with that purpose"},
			[]string{"rigging", "target engine"}},
	} {
		requireAll873(t, name, check.text, check.wants, check.forbidden)
	}
}

// TestShippedBriefAsksNo2DPurposeBeforeTheFirstPicture964 is #964: only 3D work
// asks for a purpose that cannot be inferred. An open 2D request is drawn at
// once with the inferred or default purpose, and the 2D purpose card is left for
// a person who wants to choose.
func TestShippedBriefAsksNo2DPurposeBeforeTheFirstPicture964(t *testing.T) {
	app := shippedApplication(t)
	requireAll873(t, "tool description", briefToolDescription(app), []string{
		"For 3D, ask briefly when the request leaves it open",
		"For 2D, infer it from the request when the person does not say it, or use the default purpose when it cannot be inferred; draw at once and say it can be changed in the brief",
		"before the first picture neither ask about the purpose nor open a card for it",
		"kind image_usage_profile only when the person wants to choose the 2D purpose themselves",
	}, []string{
		"record what the result is for: ask briefly when the request leaves it open",
		"kind usage_profile or image_usage_profile when the person should pick a purpose",
	})
	requireAll873(t, "ask_choice description", askChoiceDescription(t, app), []string{
		"Use kind image_usage_profile only when the person wants to choose the 2D purpose themselves, not because the request leaves it open",
	}, []string{"Use kind image_usage_profile to ask what a 2D image is for"})
	// The mock Agent reads the opening words as "no brief yet".
	requireAll873(t, "empty brief text", app.Chat.Model3DUsage.Brief.EmptyText, []string{
		"尚未建立制作简报", "3D 用途推不出来时问用途", "2D 用途推不出来时按默认用途直接出图，并说明可以在简报里改", "第一张图之前不为用途提问或开卡",
	}, []string{"才提问：用途推不出来时问用途"})
	requireAll873(t, "en empty brief text", app.Localization.Bundles["en"].Fields["chat.model3d_usage.brief.empty_text"], []string{
		"for 3D, ask for the purpose only when it cannot be inferred",
		"for 2D, when it cannot be inferred, draw at once with the default purpose and say it can be changed in the brief",
		"before the first picture neither ask about the purpose nor open a card for it",
	}, []string{"cannot be inferred: ask for the purpose only"})
}

func briefToolDescription(app catalog.ApplicationSchema) string {
	for _, candidate := range app.Chat.AgentTools {
		if candidate.Execution.ImplementationKey == "session.brief" {
			return candidate.Description
		}
	}
	return ""
}

// TestShippedCharacterDefaultsToAnAPoseWithoutAskingAboutRigging971 is #971: the
// Agent neither asks about rigging nor adds a rigging step the person did not
// ask for. A game character is modeled in an A-pose, a figurine in the pose
// that suits it; a pose the person named, or the
// action pose of their picture, is kept and no picture is redrawn for it. The
// rule is stated once, in the brief context every turn carries.
func TestShippedCharacterDefaultsToAnAPoseWithoutAskingAboutRigging971(t *testing.T) {
	app := shippedApplication(t)
	requireAll873(t, "brief context", app.Chat.Model3DUsage.Brief.ContextTemplate, []string{
		"简报、用户和用户已确认的清单路线都没说角色要不要绑骨或动画时不用问，也不安排绑骨和动画步骤",
		"游戏或实时用途的角色默认按 A 姿态（双臂略张开）建模，做完用一句话说明可以再加绑骨", "手办、打印和展示用途的姿态按画面需要定",
		"不绑骨的角色，用户指定了姿态、或参考图已是明确的动作姿态又没说要改的，照那个姿态做", "要绑骨的仍须 A/T 姿态",
		"不按 A 姿态做时，用 set_params 改所选模型的姿态参数，这个角色做完设回 null：T 姿态只设 pose_mode 为 t-pose；其他姿态设 pose_mode 为空字符串或 TAPose 为 false", "三视图的 subject_type 传 generic（humanoid 会改成 A 姿态）",
		"不为改姿态重画", "绑骨可能受限",
		"非角色不提绑骨", "是否绑骨只有用户知道，不替用户写入简报",
	}, nil)
	requireAll873(t, "en brief context", app.Localization.Bundles["en"].Fields["chat.model3d_usage.brief.context_template"], []string{
		"When neither the brief, the user nor the route of an asset list the user confirmed says", "pass subject_type generic for three views (humanoid changes the pose to an A-pose)", "do not ask and add no rigging or animation step",
		"for game or real-time use, model it in an A-pose (arms slightly away from the body) by default", "for a figurine, printing or display, choose the pose", "rigging can be added",
		"for a character that is not to be rigged, when the user named a pose", "a character that needs rigging still needs an A-pose or T-pose",
		"When the pose is not an A-pose, use set_params on the pose parameter the chosen model has, and set it back to null when this character is done: for a T-pose only set pose_mode to t-pose; for any other pose set pose_mode to an empty string or TAPose to false", "do not redraw a picture just to change it", "rigging may be limited",
		"Do not mention rigging for anything that is not a character",
	}, nil)
	requireAll873(t, "system prompt", app.Chat.Agent.SystemPrompt,
		[]string{"目标引擎与平台、是否绑骨）照办", "只问用户才知道的事（3D 用途、给谁用、目标引擎与平台）"}, nil)
	for _, prompt := range app.Chat.Agent.CraftPrompts {
		if prompt.ID == "model3d" {
			requireAll873(t, "3D craft", prompt.Text, []string{
				"角色按简报姿态，默认 A/T-pose", "其他角色按简报姿态图生低模", "需绑骨的再绑骨、动画",
			}, []string{"角色之后绑骨、动画"})
		}
		// The asset craft keeps humanoid for an A-pose or T-pose, as the brief does.
		if prompt.ID == "model3d_assets" {
			requireAll873(t, "asset craft", prompt.Text, []string{"A/T 姿态角色 humanoid", "其他 generic"}, nil)
		}
	}
	// The gate for a character that needs rigging stays; the person's own pose
	// is no failure to repair.
	for _, item := range app.Chat.ImageReview.Input3DVisualItems {
		if item.ID == "pose" {
			requireAll873(t, "pose item", item.Instruction,
				[]string{"即 needs_rig）必须是 A 姿态或 T 姿态", "姿态由用户指定、沿用用户参考图的动作姿态，或手办、打印、展示用途按画面定的记 pass"}, nil)
		}
	}
	requireAll873(t, "3d_input checklist", app.Chat.ImageReview.Input3DChecklist, []string{"不绑骨且姿态由用户指定、沿用参考图的动作姿态，或手办、打印、展示用途按画面定的除外"}, nil)
}

// TestShippedAssetCraftCoversAssetTypesAndStyles is #286: craft knowledge by
// asset type and by style lives in one Schema craft prompt gated like the 3D
// craft, short enough to stay publishable.
func TestShippedAssetCraftCoversAssetTypesAndStyles(t *testing.T) {
	app := shippedApplication(t)
	var assets, model3d *catalog.ChatAgentCraftPrompt
	for index := range app.Chat.Agent.CraftPrompts {
		switch app.Chat.Agent.CraftPrompts[index].ID {
		case "model3d_assets":
			assets = &app.Chat.Agent.CraftPrompts[index]
		case "model3d":
			model3d = &app.Chat.Agent.CraftPrompts[index]
		}
	}
	if assets == nil || model3d == nil {
		t.Fatalf("craft prompts = %+v", app.Chat.Agent.CraftPrompts)
	}
	for _, want := range []string{
		"角色", "武器", "道具", "载具", "建筑与场景件",
		"写实 PBR", "手绘", "卡通渲染", "低模", "像素风",
		"法线", "无缝", "LOD", "A 姿态", "模块",
	} {
		if !strings.Contains(assets.Text, want) {
			t.Errorf("the asset craft omits %q", want)
		}
	}
	// The same gates as the 3D craft: the 3D stage, or a brief headed for 3D.
	if assets.WhenDomain != model3d.WhenDomain || !slices.Equal(assets.WhenBriefAny, model3d.WhenBriefAny) {
		t.Fatalf("asset craft gates = %q %v, 3D craft = %q %v",
			assets.WhenDomain, assets.WhenBriefAny, model3d.WhenDomain, model3d.WhenBriefAny)
	}
	for _, tool := range []string{"create_model_3d", "create_model_3d_from_image", "create_model_3d_from_views"} {
		if !slices.Contains(assets.WhenToolsAny, tool) {
			t.Errorf("the asset craft is not triggered by %s", tool)
		}
	}
	// Compact: the knowledge costs every 3D turn, so it stays small, and far
	// inside the bound a published Agent configuration shares.
	length := utf8.RuneCountInString(assets.Text)
	if length > 1200 || length > app.AgentConfiguration.Limits.MaxPromptCharacters {
		t.Fatalf("the asset craft has %d runes", length)
	}
}

// TestShippedRiggedCharacterRouteIsDeclaredAsGuidance is #286: a character that
// needs rigging defaults to the A-pose three-view then multiview-to-3D route.
// The route is Schema guidance, stated once in the 3D craft text (#407); the
// purpose still recommends multiview Offerings to serve it.
func TestShippedRiggedCharacterRouteIsDeclaredAsGuidance(t *testing.T) {
	app := shippedApplication(t)
	var craft string
	for _, prompt := range app.Chat.Agent.CraftPrompts {
		if prompt.ID == "model3d" {
			craft = prompt.Text
		}
	}
	for _, want := range []string{"A 姿态", "create_three_view", "create_model_3d_from_views", "humanoid"} {
		if !strings.Contains(craft, want) {
			t.Errorf("the 3D craft omits %q from the rigged-character route", want)
		}
	}
	if strings.Contains(app.Chat.Agent.SystemPrompt, "create_three_view") {
		t.Error("the system prompt repeats the rigged-character route that lives in the 3D craft")
	}
	for _, profile := range app.Chat.Model3DUsage.Profiles {
		if profile.ID == "game_character" {
			if len(profile.RecommendedOfferings["multiview-to-3d"]) == 0 {
				t.Fatal("the game character purpose recommends no multiview Offering for the route")
			}
			return
		}
	}
	t.Fatal("no game_character purpose")
}

// TestShippedInput3DChecklistDeclaresVisualItems is #286: pose, perspective and
// cast shadows are Agent-judged items of the 3d_input checklist, declared in
// the Schema with the argument that records the verdicts.
func TestShippedInput3DChecklistDeclaresVisualItems(t *testing.T) {
	app := shippedApplication(t)
	review := app.Chat.ImageReview
	var ids []string
	for _, item := range review.Input3DVisualItems {
		ids = append(ids, item.ID)
		if strings.TrimSpace(item.Label) == "" || strings.TrimSpace(item.Instruction) == "" || strings.TrimSpace(item.FixHint) == "" {
			t.Errorf("visual item %q is incomplete: %+v", item.ID, item)
		}
	}
	if !slices.Equal(ids, []string{"pose", "perspective", "cast_shadow"}) {
		t.Fatalf("visual items = %v", ids)
	}
	if review.VisualReviewArgument != "visual_review" || review.VisualNoteMaxCharacters <= 0 {
		t.Fatalf("verdict argument = %q, note bound = %d", review.VisualReviewArgument, review.VisualNoteMaxCharacters)
	}
	for _, item := range review.Input3DVisualItems {
		if item.ID == "pose" && !(strings.Contains(item.Instruction, "A 姿态") && strings.Contains(item.Instruction, "T 姿态") &&
			strings.Contains(item.Instruction, "needs_rig")) {
			t.Errorf("the pose item does not require an A or T pose for a rigged character: %q", item.Instruction)
		}
	}
	for _, want := range []string{"visual_items", "visual_review", "自检记录"} {
		if !strings.Contains(review.Input3DChecklist, want) {
			t.Errorf("the 3d_input checklist text omits %q", want)
		}
	}
	// The visual items are not pixel checks. The deterministic component rule is
	// the three-view front rule (#291 review): a main piece plus accessories.
	front := app.Chat.ThreeView.Consistency.Front
	if review.Input3D.RequirePlainBackground != true || review.Input3D.MaxComponents != front.MaxComponents ||
		review.Input3D.MinMainComponentRatio != front.MinMainComponentRatio {
		t.Fatalf("the deterministic 3d_input checklist changed: %+v", review.Input3D)
	}
}

// TestGameAssetDeclarationsAreValidated is #286: a Catalog that breaks one of
// the new declarations does not load.
func TestGameAssetDeclarationsAreValidated(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*testing.T, *catalog.ApplicationSchema)
		want   string
	}{
		{"a select without options", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.Model3DUsage.Brief.Fields[fieldIndex(t, a, "target_engine")].Options = nil
		}, "options"},
		{"a duplicate option id", func(t *testing.T, a *catalog.ApplicationSchema) {
			field := &a.Chat.Model3DUsage.Brief.Fields[fieldIndex(t, a, "target_platform")]
			field.Options = append(field.Options, field.Options[0])
		}, "重复"},
		{"options on a boolean", func(t *testing.T, a *catalog.ApplicationSchema) {
			field := &a.Chat.Model3DUsage.Brief.Fields[fieldIndex(t, a, "needs_rig")]
			field.Options = []catalog.ChatProductionBriefOption{{ID: "yes", Label: "是"}}
		}, "不是 select"},
		{"an option the brief tool does not offer", func(t *testing.T, a *catalog.ApplicationSchema) {
			field := &a.Chat.Model3DUsage.Brief.Fields[fieldIndex(t, a, "target_engine")]
			field.Options = append(field.Options, catalog.ChatProductionBriefOption{ID: "cryengine", Label: "CryEngine"})
		}, "enum"},
		{"a refusal without the select wording", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.Model3DUsage.Brief.Messages.SelectUndeclared = ""
		}, "select_undeclared"},
		{"project conventions with other options", func(t *testing.T, a *catalog.ApplicationSchema) {
			for index := range a.Project.Conventions.Fields {
				if a.Project.Conventions.Fields[index].Name == "target_platform" {
					a.Project.Conventions.Fields[index].Options = a.Project.Conventions.Fields[index].Options[1:]
				}
			}
		}, "options"},
		{"a craft prompt gated by an undeclared brief field", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.Agent.CraftPrompts[len(a.Chat.Agent.CraftPrompts)-1].WhenBriefAny = []string{"no_such_field"}
		}, "when_brief_any"},
		{"a visual item without a fix hint", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.ImageReview.Input3DVisualItems[0].FixHint = " "
		}, "fix_hint"},
		{"a duplicate visual item", func(t *testing.T, a *catalog.ApplicationSchema) {
			items := &a.Chat.ImageReview.Input3DVisualItems
			*items = append(*items, (*items)[0])
		}, "重复"},
		{"a visual item id that is a sentence", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.ImageReview.Input3DVisualItems[0].ID = "Pose Check"
		}, "小写标识"},
		{"a verdict argument that collides", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.ImageReview.VisualReviewArgument = "checklist"
		}, "重名"},
		{"no note bound", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.ImageReview.VisualNoteMaxCharacters = 0
		}, "visual_note_max_characters"},
		{"an argument without items", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.ImageReview.Input3DVisualItems = nil
		}, "input_3d_visual_items"},
		{"a verdict argument the tool does not declare", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.ImageReview.VisualReviewArgument = "visual_verdicts"
		}, "visual_verdicts"},
		{"a tool item enum that drifted", func(t *testing.T, a *catalog.ApplicationSchema) {
			a.Chat.ImageReview.Input3DVisualItems = a.Chat.ImageReview.Input3DVisualItems[:2]
		}, "item enum"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := shippedApplication(t)
			test.mutate(t, &app)
			err := catalog.ValidateApplicationSchema(app)
			if err == nil {
				t.Fatal("ValidateApplicationSchema accepted the broken declaration")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want mention of %q", err, test.want)
			}
		})
	}
}

func fieldIndex(t *testing.T, app *catalog.ApplicationSchema, name string) int {
	t.Helper()
	for index, field := range app.Chat.Model3DUsage.Brief.Fields {
		if field.Name == name {
			return index
		}
	}
	t.Fatalf("brief field %q is not declared", name)
	return -1
}
