package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// model3dUsageShapes are the input shapes a purpose may recommend offerings
// for. multiview-to-3d is a selection class, not a Capability: it names the
// image-to-3d Offerings that declare the multiview views argument.
var model3dUsageShapes = []string{"text-to-3d", "image-to-3d", "multiview-to-3d"}

// validateModel3DUsageShape checks the parts of application.chat.model3d_usage
// that need no Offering: profiles, budgets, pipeline names, brief fields and
// templates, and the generic choice kinds. A Schema without purposes stays
// valid (historical Catalogs).
func validateModel3DUsageShape(schema ChatSchema, capabilityPresentations []CapabilityPresentation) error {
	usage := schema.Model3DUsage
	if len(usage.Profiles) == 0 {
		if strings.TrimSpace(usage.DefaultProfile) != "" || len(usage.Brief.Fields) > 0 || len(usage.Brief.ParameterDefaults) > 0 ||
			len(usage.BudgetLimits) > 0 || strings.TrimSpace(usage.PlatformField) != "" {
			return fmt.Errorf("model3d_usage.profiles 不能为空")
		}
		return validateChoiceKinds(schema)
	}
	capabilities := make(map[string]bool, len(capabilityPresentations))
	for _, capability := range capabilityPresentations {
		capabilities[string(capability.ID)] = true
	}
	profiles := make(map[string]bool, len(usage.Profiles))
	for index, profile := range usage.Profiles {
		if strings.TrimSpace(profile.ID) == "" {
			return fmt.Errorf("model3d_usage.profiles[%d].id 不能为空", index)
		}
		if profiles[profile.ID] {
			return fmt.Errorf("model3d_usage.profiles 中 %q 重复", profile.ID)
		}
		profiles[profile.ID] = true
		for name, value := range map[string]string{
			"label":       profile.Label,
			"description": profile.Description,
			"reason":      profile.Reason,
		} {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("model3d_usage.profiles[%d].%s 不能为空", index, name)
			}
		}
		if len([]rune(profile.Reason)) > 4096 {
			return fmt.Errorf("model3d_usage.profiles[%d].reason 不能超过 4096 个字符", index)
		}
		for shape, offerings := range profile.RecommendedOfferings {
			if !containsString(model3dUsageShapes, shape) {
				return fmt.Errorf("model3d_usage.profiles[%d].recommended_offerings 含未知输入形态 %q", index, shape)
			}
			seen := map[string]bool{}
			for _, id := range offerings {
				if strings.TrimSpace(id) == "" {
					return fmt.Errorf("model3d_usage.profiles[%d].recommended_offerings[%q] 含空 Offering ID", index, shape)
				}
				if seen[id] {
					return fmt.Errorf("model3d_usage.profiles[%d].recommended_offerings[%q] 中 %q 重复", index, shape, id)
				}
				seen[id] = true
			}
		}
		if profile.Budget.MaxTriangles <= 0 {
			return fmt.Errorf("model3d_usage.profiles[%d].budget.max_triangles 必须大于 0", index)
		}
		if profile.Budget.MinTriangles != nil && (*profile.Budget.MinTriangles < 0 || *profile.Budget.MinTriangles > profile.Budget.MaxTriangles) {
			return fmt.Errorf("model3d_usage.profiles[%d].budget.min_triangles 必须在 0 与 max_triangles 之间", index)
		}
		if profile.Budget.MaxTextureSize != nil && *profile.Budget.MaxTextureSize <= 0 {
			return fmt.Errorf("model3d_usage.profiles[%d].budget.max_texture_size 必须大于 0", index)
		}
		if scale := profile.ScaleRangeM; scale != nil && (scale.Min <= 0 || scale.Max <= scale.Min) {
			return fmt.Errorf("model3d_usage.profiles[%d].scale_range_m 必须满足 0 < min < max", index)
		}
		if ratio := profile.PivotBottomCenterRatio; ratio != nil && (*ratio <= 0 || *ratio > 1) {
			return fmt.Errorf("model3d_usage.profiles[%d].pivot_bottom_center_ratio 必须在 (0, 1] 内", index)
		}
		for stepIndex, step := range profile.Pipeline {
			if !capabilities[step.Capability] {
				return fmt.Errorf("model3d_usage.profiles[%d].pipeline[%d].capability %q 未声明", index, stepIndex, step.Capability)
			}
		}
	}
	if !profiles[usage.DefaultProfile] {
		return fmt.Errorf("model3d_usage.default_profile %q 不存在", usage.DefaultProfile)
	}
	if err := validateProductionBrief(usage.Brief, len(schema.Image2DUsage.Profiles) > 0); err != nil {
		return err
	}
	if err := validateBriefSelectParameters(schema); err != nil {
		return err
	}
	if err := validateUsagePlatforms(usage); err != nil {
		return err
	}
	if err := validateBriefParameterDefaultsShape(usage.Brief); err != nil {
		return err
	}
	if err := validateBudgetLimits(usage); err != nil {
		return err
	}
	return validateChoiceKinds(schema)
}

// validateUsagePlatforms checks the platform variants of the purposes (#275):
// the brief field that names the platform, the option ids each variant covers
// (once per purpose), and the budget each variant resolves to. A Catalog
// without a platform field and without variants stays valid.
func validateUsagePlatforms(usage ChatModel3DUsageSchema) error {
	declared := false
	for _, profile := range usage.Profiles {
		declared = declared || len(profile.Platforms) > 0
	}
	if strings.TrimSpace(usage.PlatformField) == "" {
		if declared {
			return fmt.Errorf("model3d_usage.platform_field 不能为空：用途声明了 platforms")
		}
		return nil
	}
	var field *ChatProductionBriefField
	for index := range usage.Brief.Fields {
		if usage.Brief.Fields[index].Name == usage.PlatformField {
			field = &usage.Brief.Fields[index]
			break
		}
	}
	if field == nil || field.Type != "select" {
		return fmt.Errorf("model3d_usage.platform_field %q 必须是 brief.fields 中的 select 字段", usage.PlatformField)
	}
	for index, profile := range usage.Profiles {
		covered := map[string]bool{}
		known := map[string]bool{}
		for _, ids := range profile.RecommendedOfferings {
			for _, id := range ids {
				known[id] = true
			}
		}
		for id := range profile.ParameterOverrides {
			known[id] = true
		}
		for variantIndex, variant := range profile.Platforms {
			path := fmt.Sprintf("model3d_usage.profiles[%d].platforms[%d]", index, variantIndex)
			if len(variant.IDs) == 0 {
				return fmt.Errorf("%s.ids 不能为空", path)
			}
			for _, id := range variant.IDs {
				if _, exists := field.OptionByID(id); !exists {
					return fmt.Errorf("%s.ids 的 %q 不是字段 %q 的选项", path, id, usage.PlatformField)
				}
				if covered[id] {
					return fmt.Errorf("model3d_usage.profiles[%d].platforms 中平台 %q 重复", index, id)
				}
				covered[id] = true
			}
			if variant.Budget.MinTriangles == nil && variant.Budget.MaxTriangles == nil && variant.Budget.MaxTextureSize == nil {
				return fmt.Errorf("%s.budget 至少要声明 min_triangles、max_triangles 或 max_texture_size 之一", path)
			}
			effective := profile.Budget.WithPlatform(variant.Budget)
			if effective.MaxTriangles <= 0 {
				return fmt.Errorf("%s.budget.max_triangles 必须大于 0", path)
			}
			if effective.MinTriangles != nil && (*effective.MinTriangles < 0 || *effective.MinTriangles > effective.MaxTriangles) {
				return fmt.Errorf("%s.budget.min_triangles 必须在 0 与 max_triangles 之间", path)
			}
			if effective.MaxTextureSize != nil && *effective.MaxTextureSize <= 0 {
				return fmt.Errorf("%s.budget.max_texture_size 必须大于 0", path)
			}
			offerings := make([]string, 0, len(variant.ParameterOverrides))
			for id := range variant.ParameterOverrides {
				offerings = append(offerings, id)
			}
			sort.Strings(offerings)
			for _, id := range offerings {
				if !known[id] {
					return fmt.Errorf("%s.parameter_overrides 的 Offering %q 不在用途的推荐或覆盖列表中", path, id)
				}
			}
		}
	}
	return nil
}

// validateBudgetLimits checks the parameter semantics a purpose budget bounds
// and the words of the note about a value over it (#129). A Catalog without
// limits bounds nothing and needs no note.
func validateBudgetLimits(usage ChatModel3DUsageSchema) error {
	if len(usage.BudgetLimits) == 0 {
		return nil
	}
	seen := map[schemacontract.ParameterSemantic]bool{}
	for index, limit := range usage.BudgetLimits {
		if !limit.Semantic.Valid() {
			return fmt.Errorf("model3d_usage.budget_limits[%d].semantic %q 未声明", index, limit.Semantic)
		}
		if seen[limit.Semantic] {
			return fmt.Errorf("model3d_usage.budget_limits 中 semantic %q 重复", limit.Semantic)
		}
		seen[limit.Semantic] = true
		if limit.Bound != BudgetBoundMaxTriangles && limit.Bound != BudgetBoundMaxTextureSize {
			return fmt.Errorf("model3d_usage.budget_limits[%d].bound %q 未实现", index, limit.Bound)
		}
		for option, amount := range limit.OptionValues {
			if strings.TrimSpace(option) == "" || amount <= 0 {
				return fmt.Errorf("model3d_usage.budget_limits[%d].option_values 的 %q 必须是大于 0 的数值", index, option)
			}
		}
		for _, placeholder := range []string{"{model}", "{parameter}", "{value}", "{maximum}"} {
			if !strings.Contains(limit.ItemTemplate, placeholder) {
				return fmt.Errorf("model3d_usage.budget_limits[%d].item_template 必须包含 %s", index, placeholder)
			}
		}
	}
	if !strings.Contains(usage.BudgetNote.Template, "{items}") {
		return fmt.Errorf("model3d_usage.budget_note.template 必须包含 {items}")
	}
	if strings.TrimSpace(usage.BudgetNote.Separator) == "" {
		return fmt.Errorf("model3d_usage.budget_note.separator 不能为空")
	}
	return nil
}

// validateProductionBrief checks the brief field declarations and the words
// the Agent reads in the system context. Fields are validated by their type,
// not by a fixed name list: the service locates the purpose and the triangle
// override by type, so a renamed Schema field needs no code change (#103
// review C3). imageProfilesDeclared makes the 2D image_profile field required
// when application.chat.image2d_usage declares purposes (#239).
func validateProductionBrief(brief ChatProductionBriefSchema, imageProfilesDeclared bool) error {
	if len(brief.Fields) == 0 {
		return fmt.Errorf("model3d_usage.brief.fields 不能为空")
	}
	declared := map[string]ChatProductionBriefField{}
	profiles, imageProfiles, integers, selects := 0, 0, 0, 0
	for index, field := range brief.Fields {
		if _, exists := declared[field.Name]; exists {
			return fmt.Errorf("model3d_usage.brief.fields 中 %q 重复", field.Name)
		}
		declared[field.Name] = field
		if strings.TrimSpace(field.Label) == "" {
			return fmt.Errorf("model3d_usage.brief.fields[%d].label 不能为空", index)
		}
		if field.Type != "select" && len(field.Options) > 0 {
			return fmt.Errorf("model3d_usage.brief.fields[%s] 不是 select，不能声明 options", field.Name)
		}
		switch field.Type {
		case "profile":
			profiles++
		case "image_profile":
			imageProfiles++
		case "boolean":
			// A boolean field has no other declaration.
		case "select":
			selects++
			if err := validateBriefSelectOptions(field); err != nil {
				return err
			}
		case "integer":
			integers++
			if field.Minimum <= 0 || field.Maximum <= 0 || field.Minimum > field.Maximum {
				return fmt.Errorf("model3d_usage.brief.fields[%s] 必须是带有效最小/最大值的 integer", field.Name)
			}
		case "text":
			if field.MaximumCharacters <= 0 {
				return fmt.Errorf("model3d_usage.brief.fields[%s] 必须是带 maximum_characters 的 text", field.Name)
			}
		default:
			return fmt.Errorf("model3d_usage.brief.fields[%s].type %q 未实现", field.Name, field.Type)
		}
	}
	// The service reads exactly one profile (the purpose) and one integer (the
	// triangle override); a second one would be silently ignored.
	if profiles != 1 {
		return fmt.Errorf("model3d_usage.brief.fields 必须声明且只声明一个 profile 字段")
	}
	if integers != 1 {
		return fmt.Errorf("model3d_usage.brief.fields 必须声明且只声明一个 integer 字段")
	}
	// The service reads exactly one 2D purpose field when image2d_usage
	// declares purposes (#239); a Catalog without them keeps the historical
	// brief unchanged.
	if imageProfilesDeclared && imageProfiles != 1 {
		return fmt.Errorf("model3d_usage.brief.fields 声明了 2D 用途时必须且只声明一个 image_profile 字段")
	}
	if !imageProfilesDeclared && imageProfiles > 1 {
		return fmt.Errorf("model3d_usage.brief.fields 最多只能声明一个 image_profile 字段")
	}
	templates := map[string]string{
		"context_template":            brief.ContextTemplate,
		"empty_text":                  brief.EmptyText,
		"field_template":              brief.FieldTemplate,
		"flag_template":               brief.FlagTemplate,
		"separator":                   brief.Separator,
		"purpose_template":            brief.PurposeTemplate,
		"budget_template":             brief.BudgetTemplate,
		"open_budget_template":        brief.OpenBudgetTemplate,
		"override_budget_template":    brief.OverrideBudgetTemplate,
		"requirements_template":       brief.RequirementsTemplate,
		"requirement_separator":       brief.RequirementSeparator,
		"image_purpose_template":      brief.ImagePurposeTemplate,
		"image_requirements_template": brief.ImageRequirementsTemplate,
		"image_requirement_separator": brief.ImageRequirementSeparator,
		"uv_text":                     brief.UVText,
		"watertight_text":             brief.WatertightText,
		"skin_text":                   brief.SkinText,
		"saved_message":               brief.SavedMessage,
		"invalid_template":            brief.InvalidTemplate,
	}
	for name, value := range templates {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("model3d_usage.brief.%s 不能为空", name)
		}
	}
	placeholders := map[string][]string{
		"context_template":            {"{brief}"},
		"field_template":              {"{label}", "{value}"},
		"flag_template":               {"{label}"},
		"purpose_template":            {"{label}", "{budget}"},
		"budget_template":             {"{minimum}", "{maximum}", "{requirements}"},
		"open_budget_template":        {"{maximum}", "{requirements}"},
		"override_budget_template":    {"{value}", "{requirements}"},
		"requirements_template":       {"{items}"},
		"image_purpose_template":      {"{label}", "{requirements}"},
		"image_requirements_template": {"{items}"},
		"invalid_template":            {"{reason}"},
	}
	for name, required := range placeholders {
		for _, placeholder := range required {
			if !strings.Contains(templates[name], placeholder) {
				return fmt.Errorf("model3d_usage.brief.%s 必须包含 %s", name, placeholder)
			}
		}
	}
	return validateProductionBriefMessages(brief.Messages, selects > 0)
}

// briefOptionID is the shape of a select option id: a lowercase identifier the
// brief stores and the Agent writes, never a sentence (#286).
var briefOptionID = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// validateBriefSelectOptions checks the choices of one select field: at least
// one, each with a unique identifier id and a label people can read (#286).
func validateBriefSelectOptions(field ChatProductionBriefField) error {
	if len(field.Options) == 0 {
		return fmt.Errorf("model3d_usage.brief.fields[%s] 必须是带 options 的 select", field.Name)
	}
	seen := make(map[string]bool, len(field.Options))
	for index, option := range field.Options {
		if !briefOptionID.MatchString(option.ID) {
			return fmt.Errorf("model3d_usage.brief.fields[%s].options[%d].id 必须为小写标识: %q", field.Name, index, option.ID)
		}
		if seen[option.ID] {
			return fmt.Errorf("model3d_usage.brief.fields[%s].options 中 %q 重复", field.Name, option.ID)
		}
		seen[option.ID] = true
		if strings.TrimSpace(option.Label) == "" {
			return fmt.Errorf("model3d_usage.brief.fields[%s].options[%d].label 不能为空", field.Name, index)
		}
	}
	return nil
}

// validateBriefParameterDefaultsShape checks the parts of
// brief.parameter_defaults that need no Offering (#277): each entry names a
// select field of the brief and one of its options, once, and holds at least one
// Offering with at least one value.
func validateBriefParameterDefaultsShape(brief ChatProductionBriefSchema) error {
	declared := make(map[string]ChatProductionBriefField, len(brief.Fields))
	for _, field := range brief.Fields {
		declared[field.Name] = field
	}
	seen := map[string]bool{}
	for index, entry := range brief.ParameterDefaults {
		field, exists := declared[entry.Field]
		if !exists || field.Type != "select" {
			return fmt.Errorf("model3d_usage.brief.parameter_defaults[%d].field %q 不是简报的 select 字段", index, entry.Field)
		}
		if _, exists := field.OptionByID(entry.Value); !exists {
			return fmt.Errorf("model3d_usage.brief.parameter_defaults[%d].value %q 不是字段 %q 的选项", index, entry.Value, entry.Field)
		}
		key := entry.Field + "\x00" + entry.Value
		if seen[key] {
			return fmt.Errorf("model3d_usage.brief.parameter_defaults 中 %s=%s 重复", entry.Field, entry.Value)
		}
		seen[key] = true
		if len(entry.ParameterOverrides) == 0 {
			return fmt.Errorf("model3d_usage.brief.parameter_defaults[%d].parameter_overrides 不能为空", index)
		}
		for offering, values := range entry.ParameterOverrides {
			if strings.TrimSpace(offering) == "" || len(values) == 0 {
				return fmt.Errorf("model3d_usage.brief.parameter_defaults[%d].parameter_overrides 含空 Offering ID 或空参数表", index)
			}
		}
	}
	return nil
}

// validateBriefParameterDefaultsOfferings checks the Offerings and values of
// brief.parameter_defaults once the Offerings are built (#277). Each value is
// frozen the way a real submission would freeze it, as a purpose override is.
func validateBriefParameterDefaultsOfferings(brief ChatProductionBriefSchema, byID generationMap) error {
	for index, entry := range brief.ParameterDefaults {
		ids := make([]string, 0, len(entry.ParameterOverrides))
		for id := range entry.ParameterOverrides {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			offering, exists := byID[schemacontract.OfferingID(id)]
			if !exists {
				return fmt.Errorf("model3d_usage.brief.parameter_defaults[%d].parameter_overrides 的 Offering %q 不存在", index, id)
			}
			if err := simulateProfileParameters(offering, entry.ParameterOverrides[id]); err != nil {
				return fmt.Errorf("model3d_usage.brief.parameter_defaults[%d].parameter_overrides[%q]: %w", index, id, err)
			}
		}
	}
	return nil
}

// validateBriefSelectParameters keeps the brief tool's parameters and the
// brief's select options one declaration (#286). The Agent writes a select
// value through update_production_brief, whose parameter enum is the list the
// model sees; a drift between the two would offer a value the brief refuses or
// hide one it accepts. A Schema without a select field, or without the brief
// tool, has nothing to compare.
func validateBriefSelectParameters(schema ChatSchema) error {
	var tool *ChatAgentToolSchema
	for index := range schema.AgentTools {
		if schema.AgentTools[index].Execution.ImplementationKey == "session.brief" {
			tool = &schema.AgentTools[index]
			break
		}
	}
	if tool == nil {
		return nil
	}
	var properties map[string]any
	if parameters, found := declaredToolParameters(schema, tool.Name); found && parameters != nil {
		properties, _ = parameters["properties"].(map[string]any)
	}
	for _, field := range schema.Model3DUsage.Brief.Fields {
		if field.Type != "select" {
			continue
		}
		property, ok := properties[field.Name].(map[string]any)
		if !ok || property["type"] != "string" {
			return fmt.Errorf("%s 必须把 select 字段 %q 声明为字符串参数", tool.Name, field.Name)
		}
		values, ok := property["enum"].([]any)
		ids := field.OptionIDs()
		if !ok || len(values) != len(ids) {
			return fmt.Errorf("%s.%s 的 enum 必须与简报 select 字段的 options 一一对应", tool.Name, field.Name)
		}
		for index, value := range values {
			if value != ids[index] {
				return fmt.Errorf("%s.%s 的 enum 第 %d 项必须是 %q", tool.Name, field.Name, index+1, ids[index])
			}
		}
	}
	return nil
}

// validateProductionBriefMessages checks the refusal wording of the brief
// write. A historical Catalog may declare none of it; a Catalog that declares
// any of it must declare all of it, so no refusal silently falls back to a
// hardcoded sentence in one language (#103 review C3). A Catalog with a select
// field must also word the refusal of an undeclared option (#286).
func validateProductionBriefMessages(messages ChatProductionBriefMessages, hasSelect bool) error {
	all := map[string]string{
		"unknown_field":      messages.UnknownField,
		"not_object":         messages.NotObject,
		"not_string":         messages.NotString,
		"not_boolean":        messages.NotBoolean,
		"not_integer":        messages.NotInteger,
		"profile_undeclared": messages.ProfileUndeclared,
		"text_too_long":      messages.TextTooLong,
		"out_of_range":       messages.OutOfRange,
		"unsupported_type":   messages.UnsupportedType,
	}
	if hasSelect || strings.TrimSpace(messages.SelectUndeclared) != "" {
		all["select_undeclared"] = messages.SelectUndeclared
	}
	any := false
	for _, value := range all {
		if strings.TrimSpace(value) != "" {
			any = true
			break
		}
	}
	if !any {
		return nil
	}
	for name, value := range all {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("model3d_usage.brief.messages.%s 不能为空", name)
		}
	}
	placeholders := map[string][]string{
		"unknown_field":      {"{field}"},
		"not_string":         {"{field}"},
		"not_boolean":        {"{field}"},
		"not_integer":        {"{field}"},
		"profile_undeclared": {"{value}"},
		"text_too_long":      {"{field}", "{maximum}"},
		"out_of_range":       {"{field}", "{minimum}", "{maximum}"},
		"unsupported_type":   {"{field}", "{type}"},
		"select_undeclared":  {"{field}", "{options}"},
	}
	for name, required := range placeholders {
		text, declared := all[name]
		if !declared {
			continue
		}
		for _, placeholder := range required {
			if !strings.Contains(text, placeholder) {
				return fmt.Errorf("model3d_usage.brief.messages.%s 必须包含 %s", name, placeholder)
			}
		}
	}
	return nil
}

// validateChoiceKinds checks the generic choice kinds declared by
// application.chat.choice.kinds. Every kind must take its options from an
// option source the service builds and name a declared tool and one of its
// string arguments; the one exception is an agent kind with no tool_name (#374),
// whose answer continues the conversation as text. The usage-profile kind may
// sit at any position (#103 review C3).
func validateChoiceKinds(schema ChatSchema) error {
	if len(schema.Choice.Kinds) == 0 {
		return nil
	}
	ids := make([]string, 0, len(schema.Choice.Kinds))
	seen := map[string]bool{}
	agentOptions := false
	declaredActions := map[string]bool{}
	for index, kind := range schema.Choice.Kinds {
		if strings.TrimSpace(kind.ID) == "" {
			return fmt.Errorf("choice.kinds[%d].id 不能为空", index)
		}
		if seen[kind.ID] {
			return fmt.Errorf("choice.kinds 中 %q 重复", kind.ID)
		}
		seen[kind.ID] = true
		ids = append(ids, kind.ID)
		switch kind.OptionSource {
		case "usage_profiles", "image_usage_profiles", "agent_proposal", "concept_quantities":
		case "agent":
			agentOptions = true
		default:
			return fmt.Errorf("choice.kinds[%d].option_source %q 未实现", index, kind.OptionSource)
		}
		targetless := strings.TrimSpace(kind.ToolName) == ""
		required := map[string]string{"question": kind.Question, "message": kind.Message}
		if !targetless {
			required["tool_name"] = kind.ToolName
		}
		for name, value := range required {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("choice.kinds[%d].%s 不能为空", index, name)
			}
		}
		if err := validateChoiceKindShape(index, kind, targetless, schema.Choice.MaxOptions); err != nil {
			return err
		}
		for _, action := range kind.Actions {
			declaredActions[action] = true
		}
		if targetless {
			// No target tool: the answer is text, so there is no tool or
			// argument to look up.
			continue
		}
		// An agent kind may carry no single answer argument: its options carry
		// the exact target-tool arguments instead (#242). The quantity card's
		// options are counts the server builds, so it needs no answer argument
		// either (#360). The historical direction kind still fills one string
		// argument.
		if kind.Argument == "" && kind.OptionSource != "agent" && kind.OptionSource != "concept_quantities" {
			return fmt.Errorf("choice.kinds[%d].argument 不能为空", index)
		}
		parameters, found := declaredToolParameters(schema, kind.ToolName)
		if !found {
			return fmt.Errorf("choice.kinds[%d].tool_name %q 不是已声明的工具", index, kind.ToolName)
		}
		if kind.OptionSource == "agent_proposal" || kind.OptionSource == "concept_quantities" {
			// The Agent's own proposal fills the options; the argument still
			// names the target tool's parameter that receives the chosen
			// action, and the kind needs a declared target tool. The quantity
			// card submits no tool call at all: its answer is the chosen count.
			continue
		}
		if kind.Argument == "" {
			// An agent kind whose options carry the whole target-tool call
			// needs no single string argument (#242).
			continue
		}
		properties, ok := parameters["properties"].(map[string]any)
		if !ok {
			return fmt.Errorf("choice.kinds[%d] 的目标工具 %q 没有参数声明", index, kind.ToolName)
		}
		property, ok := properties[kind.Argument].(map[string]any)
		if !ok {
			return fmt.Errorf("choice.kinds[%d].argument %q 不在目标工具的参数中", index, kind.Argument)
		}
		if property["type"] != "string" {
			return fmt.Errorf("choice.kinds[%d].argument %q 必须是字符串参数", index, kind.Argument)
		}
	}
	parameters, found := declaredToolParameters(schema, "ask_choice")
	if !found {
		return fmt.Errorf("choice.kinds 需要已声明的 ask_choice 工具")
	}
	properties, ok := parameters["properties"].(map[string]any)
	if !ok {
		return fmt.Errorf("ask_choice 没有参数声明")
	}
	if agentOptions {
		options, declared := properties["options"].(map[string]any)
		if !declared || options["type"] != "array" {
			return fmt.Errorf("choice.kinds 含 option_source=agent 时必须声明 ask_choice.options 数组参数")
		}
	}
	if len(declaredActions) > 0 {
		if err := validateChoiceActionParameter(parameters, declaredActions); err != nil {
			return err
		}
	}
	for _, kind := range schema.Choice.Kinds {
		if kind.Step != nil {
			if err := validateChoiceStepParameter(parameters); err != nil {
				return err
			}
			break
		}
	}
	kindProperty, ok := properties["kind"].(map[string]any)
	if !ok || kindProperty["type"] != "string" {
		return fmt.Errorf("ask_choice.kind 必须是字符串参数")
	}
	values, ok := kindProperty["enum"].([]any)
	if !ok || len(values) != len(ids) {
		return fmt.Errorf("ask_choice.kind 的 enum 必须与 choice.kinds 一一对应")
	}
	for index, value := range values {
		if value != ids[index] {
			return fmt.Errorf("ask_choice.kind 的 enum 第 %d 项必须是 %q", index+1, ids[index])
		}
	}
	return nil
}

// validateChoiceKindShape checks what one kind declares beyond its tool and
// argument (#374): a kind with no target tool is an agent kind that carries no
// argument and words its own answer and pending text; the option bounds only
// narrow the card default; the actions are the implemented ones.
func validateChoiceKindShape(index int, kind ChatChoiceKindSchema, targetless bool, schemaMaxOptions int) error {
	if targetless {
		if kind.OptionSource != "agent" || kind.Argument != "" {
			return fmt.Errorf("choice.kinds[%d] 没有 tool_name 时必须是 option_source=agent 且不声明 argument", index)
		}
		for name, value := range map[string]string{"answer_template": kind.AnswerTemplate, "pending_template": kind.PendingTemplate} {
			if !strings.Contains(value, "{continuation}") {
				return fmt.Errorf("choice.kinds[%d].%s 必须包含 {continuation}", index, name)
			}
		}
	} else if kind.AnswerTemplate != "" || kind.PendingTemplate != "" {
		return fmt.Errorf("choice.kinds[%d] 只有没有 tool_name 的 kind 才能声明 answer_template 与 pending_template", index)
	}
	if kind.Step != nil {
		// #549: only a card whose answer is text can scope the answer turn to
		// one step; a card with a target tool already runs exactly one call.
		if !targetless {
			return fmt.Errorf("choice.kinds[%d].step 只用于没有 tool_name 的 kind", index)
		}
		if strings.TrimSpace(kind.Step.OneStepRefusal) == "" || strings.TrimSpace(kind.Step.UnchosenRefusal) == "" {
			return fmt.Errorf("choice.kinds[%d].step 的 one_step_refusal 与 unchosen_refusal 不能为空", index)
		}
	}
	if kind.MinOptions != 0 || kind.MaxOptions != 0 {
		if kind.OptionSource != "agent" {
			return fmt.Errorf("choice.kinds[%d].min_options 与 max_options 只用于 option_source=agent", index)
		}
		if (kind.MinOptions != 0 && kind.MinOptions < 2) ||
			(kind.MaxOptions != 0 && (kind.MaxOptions < 2 || kind.MaxOptions < kind.MinOptions ||
				(schemaMaxOptions > 0 && kind.MaxOptions > schemaMaxOptions))) {
			return fmt.Errorf("choice.kinds[%d] 的选项数界限必须满足 2 <= min_options <= max_options <= choice.max_options", index)
		}
	}
	if len(kind.Actions) == 0 {
		return nil
	}
	if kind.OptionSource != "agent" {
		return fmt.Errorf("choice.kinds[%d].actions 只用于 option_source=agent", index)
	}
	seen := map[string]bool{}
	for _, action := range kind.Actions {
		if (action != ChoiceActionSwitchOperation && action != ChoiceActionClearOperation &&
			action != ChoiceActionContinueOnCanvas) || seen[action] {
			return fmt.Errorf("choice.kinds[%d].actions 含未实现或重复的动作 %q", index, action)
		}
		seen[action] = true
	}
	return nil
}

// validateChoiceActionParameter checks that ask_choice offers the Agent
// exactly the actions the kinds allow (#374): an object parameter on each
// option whose type enum is the declared set, and an operation_id for
// switch_operation.
func validateChoiceActionParameter(parameters map[string]any, declared map[string]bool) error {
	option := askChoiceOptionSchema(parameters)
	action, _ := option["action"].(map[string]any)
	actionProperties, _ := action["properties"].(map[string]any)
	if action == nil || action["type"] != "object" || actionProperties == nil {
		return fmt.Errorf("choice.kinds 声明 actions 时 ask_choice.options 的选项必须声明对象参数 action")
	}
	typeProperty, _ := actionProperties["type"].(map[string]any)
	values, _ := typeProperty["enum"].([]any)
	if typeProperty["type"] != "string" || len(values) != len(declared) {
		return fmt.Errorf("ask_choice.options.action.type 的 enum 必须与 choice.kinds 声明的 actions 一一对应")
	}
	for _, value := range values {
		name, _ := value.(string)
		if !declared[name] {
			return fmt.Errorf("ask_choice.options.action.type 的 enum 含未声明的动作 %v", value)
		}
	}
	if declared[ChoiceActionSwitchOperation] {
		if _, ok := actionProperties["operation_id"].(map[string]any); !ok {
			return fmt.Errorf("ask_choice.options.action 必须声明 operation_id（switch_operation 需要它）")
		}
	}
	return nil
}

// validateChoiceStepParameter checks that ask_choice offers the Agent the one
// step an option may name (#549): an object with a string tool and a string
// capability. One object, never a list: an option does one thing.
func validateChoiceStepParameter(parameters map[string]any) error {
	option := askChoiceOptionSchema(parameters)
	step, _ := option["step"].(map[string]any)
	properties, _ := step["properties"].(map[string]any)
	if step == nil || step["type"] != "object" || properties == nil {
		return fmt.Errorf("choice.kinds 声明 step 时 ask_choice.options 的选项必须声明对象参数 step")
	}
	for _, name := range []string{"tool", "capability"} {
		property, _ := properties[name].(map[string]any)
		if property == nil || property["type"] != "string" {
			return fmt.Errorf("ask_choice.options.step 必须声明字符串参数 %s", name)
		}
	}
	return nil
}

// declaredToolParameters returns a tool's parameters as a generic JSON object.
func declaredToolParameters(schema ChatSchema, name string) (map[string]any, bool) {
	for _, tool := range schema.Tools {
		if tool.Name == name {
			var parameters map[string]any
			if json.Unmarshal(tool.Parameters, &parameters) == nil {
				return parameters, true
			}
			return nil, true
		}
	}
	for _, tool := range schema.AgentTools {
		if tool.Name == name {
			var parameters map[string]any
			if json.Unmarshal(tool.Parameters, &parameters) == nil {
				return parameters, true
			}
			return nil, true
		}
	}
	return nil, false
}

// validateModel3DUsageOfferings checks the Offering IDs, capabilities and
// parameter overrides once the catalog's Offerings are built. Every override
// is frozen the way a real submission would freeze it, on an otherwise
// minimal valid input, so an override that forced_when rewrites, that breaks a
// cross-field rule or that costs extra credits without consent is refused at
// load time rather than at the person's first paid step.
func validateModel3DUsageOfferings(usage ChatModel3DUsageSchema, byID generationMap, viewsArgument string) error {
	if len(usage.Profiles) == 0 {
		return nil
	}
	if err := validateBriefParameterDefaultsOfferings(usage.Brief, byID); err != nil {
		return err
	}
	if err := validateBudgetLimitParameters(usage, byID); err != nil {
		return err
	}
	for index, profile := range usage.Profiles {
		shapes := make([]string, 0, len(profile.RecommendedOfferings))
		for shape := range profile.RecommendedOfferings {
			shapes = append(shapes, shape)
		}
		sort.Strings(shapes)
		for _, shape := range shapes {
			for _, id := range profile.RecommendedOfferings[shape] {
				offering, exists := byID[schemacontract.OfferingID(id)]
				if !exists {
					return fmt.Errorf("model3d_usage.profiles[%d].recommended_offerings[%q] 的 Offering %q 不存在", index, shape, id)
				}
				if err := checkRecommendedShape(offering, shape, viewsArgument); err != nil {
					return fmt.Errorf("model3d_usage.profiles[%d].recommended_offerings[%q]: %w", index, shape, err)
				}
			}
		}
		overrideOfferings := make([]string, 0, len(profile.ParameterOverrides))
		for id := range profile.ParameterOverrides {
			overrideOfferings = append(overrideOfferings, id)
		}
		sort.Strings(overrideOfferings)
		for _, id := range overrideOfferings {
			offering, exists := byID[schemacontract.OfferingID(id)]
			if !exists {
				return fmt.Errorf("model3d_usage.profiles[%d].parameter_overrides 的 Offering %q 不存在", index, id)
			}
			if offering.Domain != schemacontract.DomainModel3D {
				return fmt.Errorf("model3d_usage.profiles[%d].parameter_overrides 的 Offering %q 不属于 3D 域", index, id)
			}
			if err := simulateProfileParameters(offering, profile.ParameterOverrides[id]); err != nil {
				return fmt.Errorf("model3d_usage.profiles[%d].parameter_overrides[%q]: %w", index, id, err)
			}
			if err := checkOverridesWithinBudget(usage, profile, offering, profile.ParameterOverrides[id]); err != nil {
				return fmt.Errorf("model3d_usage.profiles[%d].parameter_overrides[%q]: %w", index, id, err)
			}
		}
		if err := validatePurposeOverrideCoverage(usage, index, profile); err != nil {
			return err
		}
		if err := validateUsagePlatformOfferings(usage, index, profile, byID); err != nil {
			return err
		}
		for stepIndex, step := range profile.Pipeline {
			if strings.TrimSpace(step.OfferingID) == "" {
				if len(step.Parameters) > 0 {
					return fmt.Errorf("model3d_usage.profiles[%d].pipeline[%d] 未指定 Offering 却声明了参数", index, stepIndex)
				}
				continue
			}
			offering, exists := byID[schemacontract.OfferingID(step.OfferingID)]
			if !exists {
				return fmt.Errorf("model3d_usage.profiles[%d].pipeline[%d].offering_id %q 不存在", index, stepIndex, step.OfferingID)
			}
			if string(offering.Capability) != step.Capability {
				return fmt.Errorf("model3d_usage.profiles[%d].pipeline[%d].offering_id %q 的能力是 %q，不是 %q", index, stepIndex, step.OfferingID, offering.Capability, step.Capability)
			}
			if err := simulateProfileParameters(offering, step.Parameters); err != nil {
				return fmt.Errorf("model3d_usage.profiles[%d].pipeline[%d]: %w", index, stepIndex, err)
			}
		}
	}
	return nil
}

// validateUsagePlatformOfferings freezes the overrides of every platform
// variant the way a real submission would and holds them to the variant's own
// budget (#275). The checked overrides are the merged ones: the purpose's values
// the variant keeps are measured against the variant's smaller budget too, so
// a variant that lowers the budget cannot leave a purpose override above it.
func validateUsagePlatformOfferings(usage ChatModel3DUsageSchema, index int, profile ChatModel3DUsageProfile,
	byID generationMap) error {
	for variantIndex, variant := range profile.Platforms {
		if len(variant.IDs) == 0 {
			continue
		}
		resolved, _ := usage.ForPlatform(profile, variant.IDs[0])
		offerings := make([]string, 0, len(resolved.ParameterOverrides))
		for id := range resolved.ParameterOverrides {
			offerings = append(offerings, id)
		}
		sort.Strings(offerings)
		for _, id := range offerings {
			path := fmt.Sprintf("model3d_usage.profiles[%d].platforms[%d].parameter_overrides[%q]", index, variantIndex, id)
			offering, exists := byID[schemacontract.OfferingID(id)]
			if !exists {
				return fmt.Errorf("model3d_usage.profiles[%d].platforms[%d].parameter_overrides 的 Offering %q 不存在", index, variantIndex, id)
			}
			if err := simulateProfileParameters(offering, resolved.ParameterOverrides[id]); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			if err := checkOverridesWithinBudget(usage, resolved, offering, resolved.ParameterOverrides[id]); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	return nil
}

// validatePurposeOverrideCoverage checks that every Offering a purpose
// recommends says how the purpose adjusts it (#249): either a non-empty
// parameter override or an explicit overrides_not_needed entry, never both.
// The shipped Catalog turns the check on; historical Catalogs keep only the
// structural checks when they declare overrides_not_needed.
func validatePurposeOverrideCoverage(usage ChatModel3DUsageSchema, index int, profile ChatModel3DUsageProfile) error {
	recommended := map[string]bool{}
	for _, ids := range profile.RecommendedOfferings {
		for _, id := range ids {
			recommended[id] = true
		}
	}
	notNeeded := map[string]bool{}
	for _, id := range profile.OverridesNotNeeded {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("model3d_usage.profiles[%d].overrides_not_needed 含空 Offering ID", index)
		}
		if notNeeded[id] {
			return fmt.Errorf("model3d_usage.profiles[%d].overrides_not_needed 中 %q 重复", index, id)
		}
		if !recommended[id] {
			return fmt.Errorf("model3d_usage.profiles[%d].overrides_not_needed 的 Offering %q 不在推荐列表中", index, id)
		}
		if len(profile.ParameterOverrides[id]) > 0 {
			return fmt.Errorf("model3d_usage.profiles[%d] 的 Offering %q 同时出现在 parameter_overrides 与 overrides_not_needed", index, id)
		}
		notNeeded[id] = true
	}
	ids := make([]string, 0, len(recommended))
	for id := range recommended {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		hasOverride := len(profile.ParameterOverrides[id]) > 0
		if hasOverride && notNeeded[id] {
			return fmt.Errorf("model3d_usage.profiles[%d] 的 Offering %q 不能同时覆盖与声明不需要覆盖", index, id)
		}
		if usage.OverrideCoverageRequired && !hasOverride && !notNeeded[id] {
			return fmt.Errorf("model3d_usage.profiles[%d] 的推荐 Offering %q 缺少 parameter_overrides 或 overrides_not_needed 声明", index, id)
		}
	}
	return nil
}

// validateBudgetLimitParameters checks that every Offering parameter of a
// bounded semantic can be measured (#129): a number, or a select whose every
// option the limit gives an amount for. Otherwise the budget could neither
// choose its value nor tell whether a chosen one is over it.
func validateBudgetLimitParameters(usage ChatModel3DUsageSchema, byID generationMap) error {
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, string(id))
	}
	sort.Strings(ids)
	for _, id := range ids {
		offering := byID[schemacontract.OfferingID(id)]
		for _, parameter := range offering.Parameters {
			limit, bounded := usage.BudgetLimit(parameter.Semantic)
			if !bounded {
				continue
			}
			switch parameter.Type {
			case "number":
			case "select":
				for _, option := range parameter.Options {
					if _, declared := limit.OptionValues[option.Value]; !declared {
						return fmt.Errorf("model3d_usage.budget_limits[%s].option_values 缺少 Offering %q 参数 %q 的选项 %q",
							limit.Semantic, id, parameter.Name, option.Value)
					}
				}
			default:
				return fmt.Errorf("model3d_usage.budget_limits[%s] 不能约束 Offering %q 的 %s 参数 %q",
					limit.Semantic, id, parameter.Type, parameter.Name)
			}
		}
	}
	return nil
}

// checkOverridesWithinBudget refuses a purpose override of a bounded parameter
// that is over the purpose's own budget (#129): the purpose would otherwise
// report its own value as over budget on every step.
func checkOverridesWithinBudget(usage ChatModel3DUsageSchema, profile ChatModel3DUsageProfile,
	offering schemacontract.Offering, overrides map[string]json.RawMessage) error {
	for _, parameter := range offering.Parameters {
		value, overridden := overrides[parameter.Name]
		limit, bounded := usage.BudgetLimit(parameter.Semantic)
		if !overridden || !bounded {
			continue
		}
		maximum, declared := limit.Maximum(profile.Budget)
		if !declared {
			continue
		}
		if amount, measured := limit.Measure(offering, parameter, value, overrides); measured && amount > maximum {
			return fmt.Errorf("参数 %q 的值 %s 超出用途预算 %s %v", parameter.Name, value, limit.Bound, maximum)
		}
	}
	return nil
}

// validateModelReviewProductionOfferings checks the fix capabilities declared
// by model_review.inspect.production against the built Offerings. A capability
// must exist in at least one Offering; a named parameter must be public (or
// fixed to the requested value) and accept the value. Disabled Offerings count
// here because they are declarations; the runtime hint filters them out until
// they are enabled.
func validateModelReviewProductionOfferings(review ChatModelReviewSchema, byID generationMap) error {
	for _, fix := range review.Inspect.Production.Fixes {
		for optionIndex, option := range fix.Options {
			for candidateIndex, candidate := range option.Capabilities {
				if !modelReviewFixCapabilityDeclared(candidate, byID) {
					return fmt.Errorf(
						"model_review.inspect.production.fixes[%s].options[%d].capabilities[%d] 的能力 %q 没有支持该修复的 Offering",
						fix.Check, optionIndex, candidateIndex, candidate.Capability,
					)
				}
			}
		}
	}
	return nil
}

func modelReviewFixCapabilityDeclared(candidate ChatModelInspectFixCapabilitySchema, byID generationMap) bool {
	for _, offering := range byID {
		if string(offering.Capability) != candidate.Capability {
			continue
		}
		if candidate.Parameter == "" {
			return true
		}
		parameter, exists := offeringParameter(offering.Parameters, candidate.Parameter)
		if !exists {
			continue
		}
		if parameter.Fixed {
			if modelReviewParameterDefaultMatches(parameter, candidate.Value) {
				return true
			}
			continue
		}
		if !offering.AgentParameterAllowed(parameter) {
			continue
		}
		if modelReviewPlaceholder.MatchString(candidate.Value) {
			// The value is a purpose bound ({maximum}) known only when the
			// check runs (#275): a public parameter that takes numbers can
			// take it. Whether the number is in range is decided then.
			if modelReviewParameterTakesNumbers(parameter) {
				return true
			}
			continue
		}
		if modelReviewParameterAccepts(parameter, candidate.Value) {
			return true
		}
	}
	return false
}

// modelReviewParameterTakesNumbers reports whether a parameter can be given the
// number a fix computes from a purpose bound: a number parameter, or a select
// whose options are numbers (a texture side chosen from a list).
func modelReviewParameterTakesNumbers(parameter schemacontract.Parameter) bool {
	switch parameter.Type {
	case "number":
		return true
	case "select":
		for _, option := range parameter.Options {
			if _, err := strconv.ParseFloat(option.Value, 64); err == nil {
				return true
			}
		}
	}
	return false
}

func modelReviewParameterAccepts(parameter schemacontract.Parameter, value string) bool {
	switch parameter.Type {
	case "select":
		for _, option := range parameter.Options {
			if option.Value == value {
				return true
			}
		}
		return false
	case "boolean":
		return value == "true" || value == "false"
	case "number":
		number, err := strconv.ParseFloat(value, 64)
		if err != nil || (parameter.Integer && number != math.Trunc(number)) {
			return false
		}
		return (parameter.Minimum == nil || number >= *parameter.Minimum) &&
			(parameter.Maximum == nil || number <= *parameter.Maximum)
	default:
		return true
	}
}

func modelReviewParameterDefaultMatches(parameter schemacontract.Parameter, value string) bool {
	switch parameter.Type {
	case "select", "text":
		var text string
		return json.Unmarshal(parameter.Default, &text) == nil && text == value
	case "boolean":
		var flag bool
		return json.Unmarshal(parameter.Default, &flag) == nil && strconv.FormatBool(flag) == value
	default:
		return false
	}
}

func checkRecommendedShape(offering schemacontract.Offering, shape, viewsArgument string) error {
	switch shape {
	case "text-to-3d":
		if offering.Capability != schemacontract.TextTo3D {
			return fmt.Errorf("Offering %q 的能力是 %q，不是 text-to-3d", offering.ID, offering.Capability)
		}
	case "image-to-3d":
		if offering.Capability != schemacontract.ImageTo3D {
			return fmt.Errorf("Offering %q 的能力是 %q，不是 image-to-3d", offering.ID, offering.Capability)
		}
	case "multiview-to-3d":
		if offering.Capability != schemacontract.ImageTo3D {
			return fmt.Errorf("Offering %q 的能力是 %q，不是 image-to-3d", offering.ID, offering.Capability)
		}
		// #752: an ordered multiview Offering (Meshy 7.1 multiview) takes no
		// view argument; its declaration is what makes it a multiview shape.
		if spec, ok := offering.MultiviewSpec(schemacontract.MultiviewDefaults{}); ok && !spec.Legacy && spec.Mode == schemacontract.MultiviewOrdered {
			return nil
		}
		parameter, exists := offeringParameter(offering.Parameters, viewsArgument)
		if viewsArgument == "" || !exists || parameter.Type != "string-array" {
			return fmt.Errorf("Offering %q 未声明多视图参数 %q", offering.ID, viewsArgument)
		}
	default:
		return fmt.Errorf("未知输入形态 %q", shape)
	}
	return nil
}

// simulateProfileParameters validates each override as a public Agent
// parameter and freezes the whole Offering input with the override applied.
// Missing required runtime inputs are filled with typed placeholders; the
// extra-credit consent is set the way the Agent path sets it, because the
// approval card, not this table, is where the person agrees to the cost.
func simulateProfileParameters(offering schemacontract.Offering, overrides map[string]json.RawMessage) error {
	return simulateOfferingOverrides(offering, overrides, offering.AgentParameterAllowed, false)
}

// simulateSketchParameters validates the concept sketch's per-Offering
// overrides (#360). Unlike a profile override, a sketch value may fix a
// parameter only the person can set (adjustment_policy "user"), and a null
// override omits the parameter instead of freezing it.
func simulateSketchParameters(offering schemacontract.Offering, overrides map[string]json.RawMessage) error {
	return simulateOfferingOverrides(offering, overrides, offering.OverrideParameterAllowed, true)
}

func simulateOfferingOverrides(
	offering schemacontract.Offering,
	overrides map[string]json.RawMessage,
	allowed func(schemacontract.Parameter) bool,
	omitNull bool,
) error {
	if len(overrides) == 0 {
		return nil
	}
	values := make(map[string]json.RawMessage, len(overrides))
	for name, raw := range overrides {
		parameter, exists := offeringParameter(offering.Parameters, name)
		if !exists {
			return fmt.Errorf("参数 %q 不属于 Offering %q", name, offering.ID)
		}
		if !allowed(parameter) {
			return fmt.Errorf("参数 %q 不是可公开调整的参数", name)
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			if omitNull {
				continue
			}
			return fmt.Errorf("参数 %q 不能用 null 覆盖", name)
		}
		normalized, err := ValidateHarnessParameter(parameter, raw)
		if err != nil {
			return fmt.Errorf("参数 %q: %w", name, err)
		}
		values[name] = normalized
	}
	// Every overridden name is one of the Offering's parameters.
	simulated := make(map[string]json.RawMessage, len(offering.Parameters))
	for name, raw := range values {
		simulated[name] = raw
	}
	for _, parameter := range offering.Parameters {
		if _, exists := simulated[parameter.Name]; exists || parameter.Fixed {
			continue
		}
		if !parameter.Required || len(bytes.TrimSpace(parameter.Default)) > 0 {
			continue
		}
		placeholder, err := requiredParameterPlaceholder(parameter)
		if err != nil {
			return err
		}
		simulated[parameter.Name] = placeholder
	}
	// An Offering whose input is "one of these sources" (a counted input rule,
	// none of the sources required on its own) gets the first one of the rule as
	// a placeholder, so the missing source does not mask the override check.
	for _, rule := range offering.InputRules {
		if len(rule.ForbiddenWhen) > 0 || rule.MaxTotalItems > 0 || rule.Minimum <= 0 {
			continue
		}
		present := 0
		for _, name := range rule.Parameters {
			if _, exists := simulated[name]; exists {
				present++
			}
		}
		for _, name := range rule.Parameters {
			if present >= rule.Minimum {
				break
			}
			parameter, exists := offeringParameter(offering.Parameters, name)
			if !exists || parameter.Fixed {
				continue
			}
			placeholder, err := requiredParameterPlaceholder(parameter)
			if err != nil {
				return err
			}
			simulated[name] = placeholder
			present++
		}
	}
	if consent := offering.ExtraConsentParameter(); consent != "" {
		simulated[consent] = json.RawMessage(`true`)
	}
	raw, err := json.Marshal(simulated)
	if err != nil {
		return err
	}
	frozen, err := normalizeInput(offering, raw)
	if err != nil {
		return fmt.Errorf("模拟冻结失败: %w", err)
	}
	var actual map[string]json.RawMessage
	if err := json.Unmarshal(frozen, &actual); err != nil {
		return err
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !sameJSONValue(actual[name], values[name]) {
			return fmt.Errorf("参数 %q 的覆盖被 Offering 规则改写或丢弃", name)
		}
	}
	return nil
}

// requiredParameterPlaceholder makes a value that passes the parameter's own
// declaration, so a required runtime input does not mask the override check.
func requiredParameterPlaceholder(parameter schemacontract.Parameter) (json.RawMessage, error) {
	switch parameter.Type {
	case "text", "select", "asset", "task":
		if parameter.Type == "select" && len(parameter.Options) > 0 {
			return json.Marshal(parameter.Options[0].Value)
		}
		return json.Marshal("simulated")
	case "boolean":
		return json.RawMessage(`false`), nil
	case "number":
		if len(parameter.Options) > 0 {
			number, err := strconv.ParseFloat(parameter.Options[0].Value, 64)
			if err != nil {
				return nil, fmt.Errorf("参数 %q 的选项 %q 不是数字", parameter.Name, parameter.Options[0].Value)
			}
			return json.Marshal(number)
		}
		number := 1.0
		if parameter.Minimum != nil {
			number = *parameter.Minimum
		}
		if parameter.Integer {
			number = float64(int(number))
		}
		return json.Marshal(number)
	case "string-array", "asset-array":
		count := parameter.MinItems
		if count < 1 {
			count = 1
		}
		items := make([]string, 0, count)
		for index := 0; index < count; index++ {
			items = append(items, fmt.Sprintf("simulated-%d", index+1))
		}
		return json.Marshal(items)
	default:
		return nil, fmt.Errorf("参数 %q 使用无法模拟的类型 %q", parameter.Name, parameter.Type)
	}
}

// sameJSONValue compares two encoded JSON values by shape and value, so
// 20000 and 20000.0 are the same override.
func sameJSONValue(left, right json.RawMessage) bool {
	var a, b any
	decoder := json.NewDecoder(bytes.NewReader(left))
	decoder.UseNumber()
	if decoder.Decode(&a) != nil {
		return false
	}
	decoder = json.NewDecoder(bytes.NewReader(right))
	decoder.UseNumber()
	if decoder.Decode(&b) != nil {
		return false
	}
	if reflect.DeepEqual(a, b) {
		return true
	}
	leftNumber, leftOK := a.(json.Number)
	rightNumber, rightOK := b.(json.Number)
	if !leftOK || !rightOK {
		return false
	}
	leftValue, leftErr := leftNumber.Float64()
	rightValue, rightErr := rightNumber.Float64()
	return leftErr == nil && rightErr == nil && leftValue == rightValue
}
