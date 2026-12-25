package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Names of the checks the three-view consistency decision reports (#243,
// #283). They are a wire contract with internal/imageinspect, which produces
// them, and internal/threeview, which words them with
// three_view.consistency.reasons.
const (
	threeViewCheckNonblank             = "nonblank"
	threeViewCheckBackground           = "background"
	threeViewCheckSubjectSize          = "subject_size"
	threeViewCheckEdge                 = "edge"
	threeViewCheckComponents           = "components"
	threeViewCheckMainComponent        = "main_component"
	threeViewCheckSubjectSizeDelta     = "subject_size_delta"
	threeViewCheckSilhouetteHeightDiff = "silhouette_height_delta"
	threeViewCheckPaletteDistance      = "palette_distance"
	threeViewCheckPartCountDelta       = "part_count_delta"
	threeViewCheckMirrorOverlap        = "mirror_overlap"
	threeViewCheckMirrorOrientation    = "mirror_orientation"
)

// threeViewKnownChecks are all check names a reason may be declared for.
var threeViewKnownChecks = []string{
	threeViewCheckNonblank, threeViewCheckBackground, threeViewCheckSubjectSize, threeViewCheckEdge,
	threeViewCheckComponents, threeViewCheckMainComponent, threeViewCheckSubjectSizeDelta,
	threeViewCheckSilhouetteHeightDiff, threeViewCheckPaletteDistance, threeViewCheckPartCountDelta,
	threeViewCheckMirrorOverlap, threeViewCheckMirrorOrientation,
}

// threeViewEmittedChecks lists the checks the declared bounds make the
// decision report; each of them needs a reason once the Schema words any.
func threeViewEmittedChecks(consistency ChatThreeViewConsistencySchema) []string {
	names := []string{threeViewCheckNonblank, threeViewCheckSubjectSize, threeViewCheckEdge}
	if consistency.MaxBackgroundSpread > 0 {
		names = append(names, threeViewCheckBackground)
	}
	if consistency.MaxSubjectRatioDelta > 0 && len(consistency.SubjectSizeViews) > 0 {
		names = append(names, threeViewCheckSubjectSizeDelta)
	}
	if consistency.MaxBBoxHeightDelta > 0 {
		names = append(names, threeViewCheckSilhouetteHeightDiff)
	}
	if consistency.Front.MaxComponents > 0 {
		names = append(names, threeViewCheckComponents)
	}
	if consistency.Front.MinMainComponentRatio > 0 {
		names = append(names, threeViewCheckMainComponent)
	}
	appearance := consistency.Appearance
	if appearance.Palette.MaxDistance > 0 {
		names = append(names, threeViewCheckPaletteDistance)
	}
	if appearance.Parts.MaxCountDelta > 0 {
		names = append(names, threeViewCheckPartCountDelta)
	}
	for _, pair := range appearance.Mirror.Pairs {
		if pair.MinOverlap > 0 {
			names = append(names, threeViewCheckMirrorOverlap)
			break
		}
	}
	for _, pair := range appearance.Mirror.Pairs {
		if pair.MaxOrientationMargin > 0 {
			names = append(names, threeViewCheckMirrorOrientation)
			break
		}
	}
	return names
}

// validateThreeViewPurposes checks the declared uses of the multi-view tool
// (#409): every use names a declared recipe no other use names, every recipe
// has the shape the default one has, and an override is held to the same rules
// with the shared wording it falls back to.
func validateThreeViewPurposes(schema ChatThreeViewSchema, recipes []ChatSkillRecipeSchema) error {
	if len(schema.Purposes) == 0 {
		if strings.TrimSpace(schema.DefaultPurpose) != "" {
			return errors.New("three_view.default_purpose 只在声明 purposes 时有意义")
		}
		return nil
	}
	seenID := map[string]bool{}
	seenRecipe := map[string]bool{}
	for _, purpose := range schema.Purposes {
		id := strings.TrimSpace(purpose.ID)
		if id == "" || seenID[id] || strings.TrimSpace(purpose.Label) == "" {
			return fmt.Errorf("three_view.purposes 的 id 与 label 必须唯一且非空，现为 %q", purpose.ID)
		}
		seenID[id] = true
		var recipe *ChatSkillRecipeSchema
		for i := range recipes {
			if recipes[i].ID == purpose.RecipeID {
				recipe = &recipes[i]
			}
		}
		if strings.TrimSpace(purpose.RecipeID) == "" || seenRecipe[purpose.RecipeID] ||
			recipe == nil || len(recipe.Steps) < 2 {
			return fmt.Errorf("three_view.purposes[%s].recipe_id %q 必须是未被占用的、至少两步的已声明 skill recipe",
				id, purpose.RecipeID)
		}
		seenRecipe[purpose.RecipeID] = true
		if recipe.Steps[0].Optional || recipe.Steps[0].Key != schema.ModelSourceStepKey {
			return fmt.Errorf("three_view.purposes[%s] 的第一个视图必须是 3D 来源视图，且不能是可选视图", id)
		}
		for index, step := range recipe.Steps {
			if index > 0 && step.SourceStepKey != schema.ModelSourceStepKey {
				return fmt.Errorf("three_view.purposes[%s] 的后续视图 %q 必须以 %q 为 source_step_key",
					id, step.Key, schema.ModelSourceStepKey)
			}
		}
		if err := validateThreeViewPurposeFrame(id, purpose.Frame); err != nil {
			return err
		}
		if purpose.Consistency == nil {
			continue
		}
		override := schema
		override.Consistency = *purpose.Consistency
		if len(override.Consistency.Reasons) == 0 {
			override.Consistency.Reasons = schema.Consistency.Reasons
		}
		if override.Consistency.ReasonSeparator == "" {
			override.Consistency.ReasonSeparator = schema.Consistency.ReasonSeparator
		}
		if err := validateThreeViewConsistency(override, *recipe); err != nil {
			return fmt.Errorf("three_view.purposes[%s].consistency 无效：%w", id, err)
		}
	}
	if !seenID[strings.TrimSpace(schema.DefaultPurpose)] {
		return fmt.Errorf("three_view.default_purpose %q 必须是已声明的 purpose", schema.DefaultPurpose)
	}
	if !strings.Contains(schema.Messages.PurposeInvalid, "{purpose}") ||
		!strings.Contains(schema.Messages.PurposeInvalid, "{choices}") {
		return errors.New("three_view.messages.purpose_invalid 必须包含 {purpose} 与 {choices}")
	}
	return nil
}

// validateThreeViewPurposeFrame checks a use's frame override: it takes the
// source picture's own shape, with no subject measurement to declare, or the
// shared subject measurement with its bounds.
func validateThreeViewPurposeFrame(purpose string, frame *ChatThreeViewFrameSchema) error {
	if frame == nil {
		return nil
	}
	if !frame.Enabled {
		return fmt.Errorf("three_view.purposes[%s].frame 必须启用", purpose)
	}
	if frame.SourceRatio {
		if frame.SubjectThreshold != 0 || frame.MinSubjectRatio != 0 || frame.MarginRatio != 0 {
			return fmt.Errorf("three_view.purposes[%s].frame 按源图比例时不能声明主体测量字段", purpose)
		}
		return nil
	}
	if frame.SubjectThreshold <= 0 || frame.MinSubjectRatio <= 0 || frame.MinSubjectRatio >= 1 ||
		frame.MarginRatio < 0 || frame.MarginRatio > 0.5 {
		return fmt.Errorf("three_view.purposes[%s].frame 的主体测量字段无效", purpose)
	}
	return nil
}

// validateThreeViewConsistency checks the automatic check's bounds (#243) and
// the appearance comparison, the front-view acceptance and the words of every
// reason (#283).
func validateThreeViewConsistency(schema ChatThreeViewSchema, recipe ChatSkillRecipeSchema) error {
	consistency := schema.Consistency
	if consistency.MaxSubjectRatioDelta < 0 || consistency.MaxBackgroundSpread < 0 || consistency.MaxBBoxHeightDelta < 0 {
		return errors.New("three_view.consistency 的阈值不能为负")
	}
	if schema.Continuation.Enabled && consistency.MaxAttemptsPerView < 1 {
		return errors.New("three_view.consistency.max_attempts_per_view 必须为正")
	}
	if err := validateThreeViewComparedViews("subject_size_views", consistency.SubjectSizeViews,
		"max_subject_ratio_delta", consistency.MaxSubjectRatioDelta, recipe); err != nil {
		return err
	}
	if err := validateThreeViewComparedViews("silhouette_height_views", consistency.SilhouetteHeightViews,
		"max_bbox_height_delta", consistency.MaxBBoxHeightDelta, recipe); err != nil {
		return err
	}
	front := consistency.Front
	if front.MaxComponents < 0 || front.MinMainComponentRatio < 0 || front.MinMainComponentRatio > 1 {
		return errors.New("three_view.consistency.front 的 max_components 不能为负，min_main_component_ratio 必须在 0..1 之间")
	}
	if err := validateThreeViewAppearance(consistency.Appearance, recipe); err != nil {
		return err
	}
	return validateThreeViewReasons(consistency)
}

// validateThreeViewComparedViews checks the views a measurement is compared on
// (the subject share, #1242; the outline height, #1429): only with a bound, each
// a distinct view of the recipe other than its first (the front, the reference itself), so a misspelt key
// cannot silently switch the comparison off. A recipe from before the
// front-source chain (#243) still names its views; they are not compared.
func validateThreeViewComparedViews(name string, views []string, boundName string, bound float64, recipe ChatSkillRecipeSchema) error {
	if len(views) == 0 {
		return nil
	}
	if bound == 0 {
		return fmt.Errorf("three_view.consistency.%s 只在 %s 大于 0 时声明", name, boundName)
	}
	later := map[string]bool{}
	for index, step := range recipe.Steps {
		if index > 0 {
			later[step.Key] = true
		}
	}
	seen := map[string]bool{}
	for _, view := range views {
		if !later[view] || seen[view] {
			return fmt.Errorf("three_view.consistency.%s 必须是该 recipe 中第一个视图以外、互不相同的视图，现为 %v", name, views)
		}
		seen[view] = true
	}
	return nil
}

// validateThreeViewAppearance checks the comparison bounds and the pairs of
// views the mirror check names.
func validateThreeViewAppearance(appearance ChatThreeViewAppearanceSchema, recipe ChatSkillRecipeSchema) error {
	palette, parts, mirror := appearance.Palette, appearance.Parts, appearance.Mirror
	if palette.MaxDistance < 0 || palette.MaxDistance > 1 {
		return errors.New("three_view.consistency.appearance.palette.max_distance 必须在 0..1 之间")
	}
	if parts.MaxCountDelta < 0 {
		return errors.New("three_view.consistency.appearance.parts.max_count_delta 不能为负")
	}
	paletteOn, partsOn, mirrorOn := palette.MaxDistance > 0, parts.MaxCountDelta > 0, len(mirror.Pairs) > 0
	if (paletteOn || partsOn || mirrorOn) && appearance.SubjectThreshold <= 0 {
		return errors.New("three_view.consistency.appearance.subject_threshold 必须为正")
	}
	if appearance.SilhouetteThreshold < 0 || appearance.SilhouetteThreshold > 442 {
		return errors.New("three_view.consistency.appearance.silhouette_threshold 必须在 0..442 之间（0 表示沿用 subject_threshold）")
	}
	if paletteOn {
		if palette.Colours < 1 || palette.Colours > 16 || palette.MinShare <= 0 || palette.MinShare >= 1 ||
			palette.MergeDistance <= 0 || palette.MergeDistance > 442 {
			return errors.New("three_view.consistency.appearance.palette 的 colours 必须在 1..16，min_share 在 0..1 之间（不含端点），merge_distance 在 0..442 之间")
		}
	}
	if partsOn && (parts.MinShare <= 0 || parts.MinShare >= 1) {
		return errors.New("three_view.consistency.appearance.parts.min_share 必须在 0..1 之间（不含端点）")
	}
	if !mirrorOn {
		return nil
	}
	if mirror.NormalizedSide < 8 || mirror.NormalizedSide > 256 {
		return errors.New("three_view.consistency.appearance.mirror.normalized_side 必须在 8..256 之间")
	}
	// A historical recipe (no subject templates) keeps the views it was
	// published with: a pair naming a view it lacks is never evaluated, so
	// only a current recipe is held to naming its own steps.
	current := recipeUsesSubjectPlaceholders(recipe)
	steps := map[string]bool{}
	for _, step := range recipe.Steps {
		steps[step.Key] = true
	}
	for _, pair := range mirror.Pairs {
		if len(pair.Views) != 2 || strings.TrimSpace(pair.Views[0]) == "" || pair.Views[0] == pair.Views[1] ||
			(current && (!steps[pair.Views[0]] || !steps[pair.Views[1]])) {
			return fmt.Errorf("three_view.consistency.appearance.mirror.pairs 的 views 必须是该 recipe 中两个不同的步骤，现为 %v", pair.Views)
		}
		if pair.MinOverlap < 0 || pair.MinOverlap > 1 || pair.MaxOrientationMargin < 0 || pair.MaxOrientationMargin > 1 ||
			(pair.MinOverlap == 0 && pair.MaxOrientationMargin == 0) {
			return fmt.Errorf("three_view.consistency.appearance.mirror.pairs %v 的 min_overlap 与 max_orientation_margin 须在 0..1 之间且至少声明一个", pair.Views)
		}
	}
	return nil
}

// validateThreeViewReasons checks the words of the failed checks: no unknown
// check, every reason carries {actual}, and once any new bound is declared
// (or any reason is) every check the bounds can report is worded.
func validateThreeViewReasons(consistency ChatThreeViewConsistencySchema) error {
	known := map[string]bool{}
	for _, name := range threeViewKnownChecks {
		known[name] = true
	}
	for name, text := range consistency.Reasons {
		if !known[name] {
			return fmt.Errorf("three_view.consistency.reasons 含未知的检查 %q", name)
		}
		if strings.TrimSpace(text) == "" || !strings.Contains(text, "{actual}") {
			return fmt.Errorf("three_view.consistency.reasons.%s 必须非空并包含 {actual}", name)
		}
	}
	appearance := consistency.Appearance
	wording := len(consistency.Reasons) > 0 || consistency.Front.MaxComponents > 0 ||
		consistency.Front.MinMainComponentRatio > 0 || appearance.Palette.MaxDistance > 0 ||
		appearance.Parts.MaxCountDelta > 0 || len(appearance.Mirror.Pairs) > 0
	if !wording {
		return nil
	}
	if consistency.ReasonSeparator == "" {
		return errors.New("three_view.consistency.reason_separator 不能为空")
	}
	for _, name := range threeViewEmittedChecks(consistency) {
		if strings.TrimSpace(consistency.Reasons[name]) == "" {
			return fmt.Errorf("three_view.consistency.reasons.%s 不能为空", name)
		}
	}
	return nil
}

// validateThreeViewFrame checks the frame rule and the frame bounds of the
// subject types (#283).
func validateThreeViewFrame(schema ChatThreeViewSchema) error {
	frame := schema.Frame
	if frame.Enabled {
		if frame.SubjectThreshold <= 0 || frame.MinSubjectRatio <= 0 || frame.MinSubjectRatio >= 1 ||
			frame.MarginRatio < 0 || frame.MarginRatio > 0.5 {
			return errors.New("three_view.frame 启用时 subject_threshold 必须为正，min_subject_ratio 必须在 0..1 之间（不含端点），margin_ratio 必须在 0..0.5 之间")
		}
	} else if frame.SubjectThreshold != 0 || frame.MinSubjectRatio != 0 || frame.MarginRatio != 0 {
		return errors.New("three_view.frame 未启用时不能声明其他字段")
	}
	for _, subject := range schema.SubjectTypes {
		minimum, maximum := subject.FrameMinimumRatio, subject.FrameMaximumRatio
		if minimum < 0 || maximum < 0 || (minimum > 0 && maximum > 0 && minimum > maximum) {
			return fmt.Errorf("three_view.subject_types %q 的 frame_minimum_ratio 与 frame_maximum_ratio 不能为负，且最小值不能大于最大值", subject.ID)
		}
	}
	return nil
}

// validateThreeViewReview checks the Agent's visual checklist (#283): the
// templates carry their fields, the items are unique, the notes name recipe
// views, and the completion receipt carries {checklist} so the checklist
// reaches the Agent.
func validateThreeViewReview(schema ChatThreeViewSchema, recipe ChatSkillRecipeSchema) error {
	review := schema.Review
	carried := strings.Contains(schema.Messages.AgentCompleted, "{checklist}")
	declared := review.ChecklistTemplate != "" || review.ItemTemplate != "" || len(review.Items) > 0 ||
		review.ViewNoteTemplate != "" || len(review.ViewNotes) > 0
	if !declared {
		if carried {
			return errors.New("three_view.messages.agent_completed 使用 {checklist}，但没有声明 three_view.review")
		}
		return nil
	}
	if !carried {
		return errors.New("three_view.messages.agent_completed 必须包含 {checklist}，否则 three_view.review 到不了 Agent")
	}
	if len(review.Items) == 0 || !strings.Contains(review.ChecklistTemplate, "{views}") ||
		!strings.Contains(review.ChecklistTemplate, "{items}") || !strings.Contains(review.ItemTemplate, "{text}") {
		return errors.New("three_view.review 必须声明 items，checklist_template 须含 {views} 与 {items}，item_template 须含 {text}")
	}
	seen := map[string]bool{}
	for _, item := range review.Items {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] || strings.TrimSpace(item.Text) == "" {
			return fmt.Errorf("three_view.review.items 含无效或重复的项 %q", item.ID)
		}
		seen[id] = true
	}
	if len(review.ViewNotes) == 0 {
		return nil
	}
	if !strings.Contains(review.ChecklistTemplate, "{view_notes}") ||
		!strings.Contains(review.ViewNoteTemplate, "{view}") || !strings.Contains(review.ViewNoteTemplate, "{note}") {
		return errors.New("three_view.review 声明 view_notes 时，checklist_template 须含 {view_notes}，view_note_template 须含 {view} 与 {note}")
	}
	current := recipeUsesSubjectPlaceholders(recipe) // see validateThreeViewAppearance
	steps := map[string]bool{}
	for _, step := range recipe.Steps {
		steps[step.Key] = true
	}
	for key, note := range review.ViewNotes {
		if (current && !steps[key]) || strings.TrimSpace(key) == "" || strings.TrimSpace(note) == "" {
			return fmt.Errorf("three_view.review.view_notes 的 %q 必须是该 recipe 的步骤且说明非空", key)
		}
	}
	return nil
}

// The subject placeholders of a step prompt: a later view takes the
// orthographic or the perspective one (#1429), never both.
const (
	subjectFrontPlaceholder       = "{subject_front_constraints}"
	subjectViewPlaceholder        = "{subject_view_constraints}"
	subjectPerspectivePlaceholder = "{subject_perspective_constraints}"
)

func usesSubjectPlaceholder(prompt string) bool {
	return strings.Contains(prompt, subjectFrontPlaceholder) || strings.Contains(prompt, subjectViewPlaceholder) ||
		strings.Contains(prompt, subjectPerspectivePlaceholder)
}

// UsesSubjectPlaceholders reports whether a recipe's prompts need the
// constraints of a declared subject type (#243).
func (recipe ChatSkillRecipeSchema) UsesSubjectPlaceholders() bool {
	return recipeUsesSubjectPlaceholders(recipe)
}

// SubjectPrompt fills a step prompt with the constraints of this subject type.
func (subject ChatThreeViewSubjectType) SubjectPrompt(template string) string {
	return strings.NewReplacer(
		subjectFrontPlaceholder, subject.FrontConstraints,
		subjectViewPlaceholder, subject.ViewConstraints,
		subjectPerspectivePlaceholder, subject.PerspectiveConstraints,
	).Replace(template)
}

// validateThreeViewLaterSubject checks the subject placeholder of a view after
// the first.
func validateThreeViewLaterSubject(subjects []ChatThreeViewSubjectType, step ChatSkillRecipeStepSchema) error {
	orthographic := strings.Contains(step.PromptTemplate, subjectViewPlaceholder)
	perspective := strings.Contains(step.PromptTemplate, subjectPerspectivePlaceholder)
	if orthographic == perspective {
		return fmt.Errorf("three_view 的视图 %q 提示词必须包含 %s 或 %s 之一", step.Key, subjectViewPlaceholder, subjectPerspectivePlaceholder)
	}
	if !perspective {
		return nil
	}
	return validatePerspectiveSubjects(subjects, step.Key)
}

// validatePerspectiveSubjects requires the perspective constraints of every
// subject type, so no prompt is sent with an empty place in it.
func validatePerspectiveSubjects(subjects []ChatThreeViewSubjectType, step string) error {
	for _, subject := range subjects {
		if strings.TrimSpace(subject.PerspectiveConstraints) == "" {
			return fmt.Errorf("three_view.subject_types %q 缺少 perspective_constraints，视图 %q 的提示词要用它", subject.ID, step)
		}
	}
	return nil
}

// validateThreeViewExcludedViews checks the views that are only shown (#1429):
// optional steps of the recipe outside the multiview order, so leaving them out
// never takes a view a 3D step needs.
func validateThreeViewExcludedViews(multiview ChatThreeViewMultiviewSchema, recipe ChatSkillRecipeSchema) error {
	seen := map[string]bool{}
	for _, view := range multiview.ExcludedViews {
		optional := slices.ContainsFunc(recipe.Steps, func(step ChatSkillRecipeStepSchema) bool { return step.Key == view && step.Optional })
		if !optional || seen[view] || slices.Contains(multiview.ViewOrder, view) {
			return fmt.Errorf("three_view.multiview.excluded_views 必须是 view_order 以外、互不相同的可选视图，现为 %q", view)
		}
		seen[view] = true
	}
	return nil
}

// ThreeViewIncludePrefix starts the name of a create_three_view argument that
// asks for one optional view: include_right, include_perspective (#1429). The
// rest is the recipe's step key, so an optional step needs no list in code.
const ThreeViewIncludePrefix = "include_"

func recipeUsesSubjectPlaceholders(recipe ChatSkillRecipeSchema) bool {
	for _, step := range recipe.Steps {
		if usesSubjectPlaceholder(step.PromptTemplate) {
			return true
		}
	}
	return false
}
