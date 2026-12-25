package mock

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/agents"
)

// 本文件让 mock Agent 按用户这句话的意图选工具，而不是每次都调 refine_image。
// 关键词是测试用词表（写死在 mock 里，不进 Product Schema）；工具名与参数
// 沿用 Schema 声明的真实工具契约，所以后面的批准、冻结、提交、结果卡都走
// 真实路径。请求里没有某个工具时，对应意图退回默认路径。
// 仅 AGENT_MODE=mock 会构造本适配器。

const (
	toolRefineImage          = "refine_image"
	toolCreateConceptSketch  = "create_concept_sketch"
	toolRemoveBackground     = "remove_background"
	toolCreateModel3D        = "create_model_3d"
	toolCreateModelFromImg   = "create_model_3d_from_image"
	toolRetextureModel       = "retexture_model"
	toolProcessModel         = "process_model"
	toolConvertModelFormat   = "convert_model_format"
	toolPlanProcessing       = "plan_model_processing"
	toolCreateThreeView      = "create_three_view"
	toolCreateMultiview      = "create_multiview_images"
	toolModelFromViews       = "create_model_3d_from_views"
	toolEditMultiview        = "edit_multiview_images"
	toolUpdateSessionNotes   = "update_session_notes"
	toolUpdateBrief          = "update_production_brief"
	toolAskChoice            = "ask_choice"
	toolCreativeLabDesign    = "create_creative_lab_design"
	toolCreativeLabBuild     = "build_creative_lab_item"
	toolUseSkill             = "use_skill"
	selectionMarker          = "当前选中对象："
	sessionNotesOpenMarker   = "<<<SESSION_NOTES>>>"
	preferencesOpenMarker    = "<<<PREFERENCES>>>"
	selectedAlias            = "@selected"
	defaultAnimationActionID = 0
)

var (
	// #548: "读 Skill <name>" reads one Skill of the directory with use_skill;
	// "skill=<name>" passes a style Skill on the 2D generation call.
	skillReadPattern     = regexp.MustCompile(`读\s*Skill[\s:：]*([a-z0-9][a-z0-9-]*)`)
	skillArgumentPattern = regexp.MustCompile(`skill=([a-z0-9][a-z0-9-]*)`)
	imageHandlePattern   = regexp.MustCompile(`@img\d+`)
	modelHandlePattern   = regexp.MustCompile(`@model\d+`)
	// selectionItemPattern is a listed item of the selection block ("- @model1（3D 模型）…"), see
	// selection_item_template in the Schema.
	selectionItemPattern = regexp.MustCompile(`(?m)^- (@(?:img|model)\d+)`)
	rememberPrefix       = regexp.MustCompile(`^[\s，,：:]*(请)?(帮我)?(记住|设定)[\s，,：:]*`)
	polycountPattern     = regexp.MustCompile(`(\d+)\s*(万)?\s*面`)
	uploadedPattern      = regexp.MustCompile(`句柄\s*(@img\d+)[：:]\s*用户上传`)
	// labeledImageHandlePattern reads the handle of a picture label the server
	// appends to a message ("[历史图片 N，句柄 @imgN：…]", "[图片 句柄 @imgN：…]").
	labeledImageHandlePattern = regexp.MustCompile(`句柄\s*@img(\d+)[：:]`)
	// 只有明确的编辑动词才把四视角请求当作编辑；“保持/再来/继续”是新的一组。
	// 多张视角图生成 3D：句中既有 3D 词又有视角词，且手上至少有两张图。
	viewsTo3DPattern     = regexp.MustCompile(`(?i)(3d|模型|建模)`)
	viewsWordPattern     = regexp.MustCompile(`三视图|四视图|多视图|多视角|四视角|视角图|各视角`)
	multiviewEditPattern = regexp.MustCompile(`编辑|修改|改成|换成|改为`)
	editVerbPattern      = regexp.MustCompile(`换成|改成|改为|改一下|调成|调整|重画|重绘|同一|保持|按.*(重画|画)|再来|继续`)
	formatWordPattern    = regexp.MustCompile(`(?i)(gltf|glb|fbx|obj|usdz|stl|3mf)`)
	// 3D 制作开工的说法：还没有制作简报时，mock 先用选择卡问用途（#103）。
	startMakingPattern = regexp.MustCompile(`开始制作|开始做|开工`)
	// 2D 绘制意图与已经说清的规格（画幅、尺寸、透明背景等）：没有制作简报时也直接出图，不先问用途（#964）；
	// 规格已说清时连数量卡也不开。
	drawingIntentPattern = regexp.MustCompile(`画一|画个|画张|绘制|立绘|插画|图标|贴图|概念图|海报|封面|出图|生成.*(图|插画|立绘|图标)`)
	// “画一张/一幅…”要的是图：句里再提 3D 只是以后的用途或画风（#964）。
	drawPicturePattern       = regexp.MustCompile(`(画|绘制)[^，。,；]{0,3}[张幅]`)
	explicitImageSpecPattern = regexp.MustCompile(`\d+\s*[:：]\s*\d+|\d+\s*[x×]\s*\d+|透明背景|背景透明|纯色背景|白色背景|尺寸|像素|竖版|横版|方形`)
	// #242：开放需求先发散。只匹配测试用的开放说法；明确规格或参考图
	// 不走这里，直接 refine_image。
	openConceptPattern = regexp.MustCompile(`森林守卫|概念方向|先给几个方向|发散|探索方向|explore concepts`)
	// #360：服务端把数量卡的答复追加在用户消息后，mock 按其中的 N 画 N 张。
	conceptQuantityAnswerPattern = regexp.MustCompile(`chose (\d+) concept sketch`)
	imageWorkspaceMarker         = "本轮用户正在 2D 图片工作区"
	modelWorkspaceMarker         = "本轮用户正在 3D 模型工作区"
	// #374：直接点名要方向卡的测试用词。固定了功能时，该功能的工具做不了的请求不需要这些词，也会开卡。
	nextStepPattern = regexp.MustCompile(`下一步怎么走|下一步做什么|(?i)\bnext step\b`)
	// 固定了功能的回合，服务端在系统上下文里放一段带这个键的快照 JSON（internal/chat 的 harnessPrompt）；
	// mock 只认这个键，不读模板文字，所以中英文回合都认得出。
	functionSnapshotMarker = `"executable_tools"`
)

// multiviewPrompts 是四视角编辑里视角词到 edit_multiview_images 参数的对应，按 front、left、back、right 排列。
var multiviewPrompts = []struct {
	word      string
	parameter string
}{
	{"正面", "front_prompt"}, {"左", "left_prompt"}, {"背面", "back_prompt"}, {"右", "right_prompt"},
}

// animationActions 是常见动作词到 Meshy 官方动作库 action_id 的对应（见 Offering 的
// action_id 选项）：0 Idle、33 Chair_Sit_Idle_M、290 Wave_One_Hand、30 Casual_Walk、14 Run_02。
var animationActions = []struct {
	word string
	id   int
}{
	{"待机", 0}, {"坐", 33}, {"挥手", 290}, {"走", 30}, {"跑", 14},
}

// creativeLabTemplates 是 Creative Lab 模板词到 create_creative_lab_design 的
// template 取值（Offering model_id）的对应；“潮玩”“积木”排在“手办”前，
// 让“潮玩手办”“积木手办”落到各自模板。
var creativeLabTemplates = []struct {
	word     string
	template string
}{
	{"钥匙扣", "creative-lab-keychain-prototype"},
	{"冰箱贴", "creative-lab-fridge-magnet-prototype"},
	{"潮玩", "creative-lab-vinyl-figure-prototype"},
	{"积木", "creative-lab-brick-figure-prototype"},
	{"手办", "creative-lab-figure-prototype"},
	{"灯罩", "creative-lab-lamp-prototype"},
	{"键帽", "creative-lab-keycap-prototype"},
	{"像素拼图", "creative-lab-fidget-pixel-prototype"},
	{"像素解压", "creative-lab-fidget-pixel-prototype"},
	{"折叠玩具", "creative-lab-fidget-collapsible-generate"},
	{"折叠解压", "creative-lab-fidget-collapsible-generate"},
}

// creativeLabBuildPattern 是“把预览做成可打印成品”的说法。
var creativeLabBuildPattern = regexp.MustCompile(`做成成品|构建成品|生成成品|打印模型|做成可打印`)

type selection struct {
	images []string
	models []string
}

// currentSelection 取出系统说明里“当前选中对象”一节列出的句柄。
func (adapter *Adapter) currentSelection(messages []agents.Message) selection {
	var found selection
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if message.Role == adapter.userRole || message.Role == adapter.toolRole {
			continue
		}
		// The preferences and session notes follow the selection, hold user-written text
		// and their frames warn about the very phrase that marks it, so both are cut off
		// before the marker is looked for.
		content := message.Content
		for _, marker := range []string{preferencesOpenMarker, sessionNotesOpenMarker} {
			if cut := strings.Index(content, marker); cut >= 0 {
				content = content[:cut]
			}
		}
		// The marker keeps its colon: the harness block also names the bare phrase.
		position := strings.LastIndex(content, selectionMarker)
		if position < 0 {
			continue
		}
		// Only the listed items are selected objects: the block's explanation names example handles
		// (@img5, @model2) that are not (#1038). The items are the lines right after the marker's
		// line; the first other line ends the list, so later blocks (brief, project, self-check,
		// pending choices) that hold "- @imgN" lines of their own are not read as the selection.
		var items strings.Builder
		for _, line := range strings.Split(content[position:], "\n")[1:] {
			match := selectionItemPattern.FindStringSubmatch(line)
			if match == nil {
				break
			}
			items.WriteString(match[1])
			items.WriteString("\n")
		}
		found.images = uniqueMatches(imageHandlePattern, items.String())
		found.models = uniqueMatches(modelHandlePattern, items.String())
		return found
	}
	return found
}

// earlierModel is the first model handle the conversation shows that is not
// selected now (system text excluded).
func (adapter *Adapter) earlierModel(messages []agents.Message, selected []string) string {
	for _, message := range messages {
		if message.Role != adapter.userRole && message.Role != "assistant" {
			continue
		}
		for _, handle := range modelHandlePattern.FindAllString(message.Content, -1) {
			if !slices.Contains(selected, handle) {
				return handle
			}
		}
	}
	return ""
}

// uploadedHandles 取出用户这一轮上传的图片句柄（标签里写着“用户上传”）。
func (adapter *Adapter) uploadedHandles(messages []agents.Message) []string {
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if message.Role != adapter.userRole {
			continue
		}
		var combined strings.Builder
		combined.WriteString(message.Content)
		for _, part := range message.Parts {
			combined.WriteString("\n")
			combined.WriteString(part.Text)
		}
		var handles []string
		for _, match := range uploadedPattern.FindAllStringSubmatch(combined.String(), -1) {
			handles = append(handles, match[1])
		}
		return handles
	}
	return nil
}

func uniqueMatches(pattern *regexp.Regexp, text string) []string {
	var result []string
	seen := map[string]bool{}
	for _, match := range pattern.FindAllString(text, -1) {
		if !seen[match] {
			seen[match] = true
			result = append(result, match)
		}
	}
	return result
}

func (adapter *Adapter) hasTool(request agents.Request, name string) bool {
	for _, tool := range request.Tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}

// withheld reports whether the session's Agent scope hides the tool from this
// turn: the tool exists, but this turn's Agent has not been offered it.
func (adapter *Adapter) withheld(request agents.Request, name string) bool {
	for _, withheld := range request.ScopeWithheld {
		if withheld == name {
			return true
		}
	}
	return false
}

// wants is the intent test of route: a keyword picks its tool whether the tool
// is offered or only withheld by the scope, so a request the scope forbids is
// recognised (and refused by Stream) instead of falling through to another
// tool that happens to be offered.
func (adapter *Adapter) wants(request agents.Request, name string) bool {
	return adapter.hasTool(request, name) || adapter.withheld(request, name)
}

func hasImagePart(messages []agents.Message, userRole string) bool {
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role != userRole {
			continue
		}
		for _, part := range messages[index].Parts {
			if part.URL != "" {
				return true
			}
		}
		return false
	}
	return false
}

// variantPattern 匹配“出 3 个天气：雪夜、正午、雾”这类要几个变体的说法。
var variantPattern = regexp.MustCompile(`[:：]\s*([^，。,.:：\n]+(?:[、，,][^，。,.:：\n]+)+)\s*$`)

// seriesProjectPattern recognises a request that continues a project's
// established series or reuses its style (#240). The server attaches the
// project's style references, so no handle is sent.
var seriesProjectPattern = regexp.MustCompile(`同系列|沿用项目|项目风格|项目资产|系列一致`)

type plannedCall struct {
	name      string
	arguments map[string]any
}

// withSkillCalls follows the routing sentence of the system context (#548): a
// three-view or four-view request reads the matching Skill with use_skill
// before create_three_view, in the same round. "读 Skill <name>" reads the
// named Skill first; "skill=<name>" passes a style Skill on the 2D generation
// call. Without use_skill offered the calls are unchanged. A view Skill the
// person picked for the turn (#611) is already in the system context, so a
// view request reads no Skill at all, as the turn block says.
func (adapter *Adapter) withSkillCalls(request agents.Request, text string, calls []plannedCall) []plannedCall {
	if !adapter.hasTool(request, toolUseSkill) {
		return calls
	}
	if match := skillArgumentPattern.FindStringSubmatch(text); match != nil {
		for _, call := range calls {
			if call.name == toolRefineImage || call.name == toolCreateConceptSketch {
				call.arguments["skill"] = match[1]
			}
		}
	}
	name := ""
	if match := skillReadPattern.FindStringSubmatch(text); match != nil {
		name = match[1]
	} else if len(calls) > 0 && calls[0].name == toolCreateThreeView && pickedSkill(request.Messages) == "" {
		name = "three-view"
		if strings.Contains(text, "四视图") {
			name = "four-view"
		}
	}
	if name == "" {
		return calls
	}
	return append([]plannedCall{{name: toolUseSkill, arguments: map[string]any{"name": name}}}, calls...)
}

// routeCalls 在 route 的基础上把“列了几个变体”的改图请求拆成每个变体一次
// 工具调用，每次的提示词带上自己的变体名，结果因此各不相同。
func (adapter *Adapter) routeCalls(request agents.Request, text string) []plannedCall {
	if calls := adapter.conceptDirectionCalls(request, text); len(calls) > 0 {
		return calls
	}
	if nextStepPattern.MatchString(text) {
		if calls := adapter.nextStepCalls(request); len(calls) > 0 {
			return calls
		}
	}
	name, arguments := adapter.route(request, text)
	if name == "" {
		// #374: no tool of the fixed function can do this request, so the real Agent asks the way forward on a
		// direction card instead of calling a tool the function does not allow. Without a fixed function the old
		// default path stays.
		if functionFixed(request.Messages) {
			return adapter.nextStepCalls(request)
		}
		return nil
	}
	if name == toolRefineImage && !explicitImageSpecPattern.MatchString(text) {
		if match := variantPattern.FindStringSubmatch(strings.TrimSpace(text)); match != nil {
			variants := splitVariants(match[1])
			if len(variants) >= 2 && len(variants) <= 6 {
				calls := make([]plannedCall, 0, len(variants))
				for _, variant := range variants {
					copied := map[string]any{}
					for key, value := range arguments {
						copied[key] = value
					}
					copied["prompt"] = text + "（变体：" + variant + "）"
					calls = append(calls, plannedCall{name: name, arguments: copied})
				}
				return calls
			}
		}
	}
	return []plannedCall{{name: name, arguments: arguments}}
}

func splitVariants(list string) []string {
	var variants []string
	for _, piece := range regexp.MustCompile(`[、，,]`).Split(list, -1) {
		if piece = strings.TrimSpace(piece); piece != "" {
			variants = append(variants, piece)
		}
	}
	return variants
}

// conceptDirectionCalls answers an open 2D request with the shipped flow
// (#242, #360, #873), with or without a production brief (#964): the first
// reply draws 1 image with refine_image and then offers the quantity card,
// which blocks nothing; once the person answers it,
// the reply after the answer draws exactly that many sketches and, for two or
// more, opens one concept direction card whose options carry the sketch
// handles and the exact refine_image arguments. The sketch handles follow the
// highest picture handle the session already shows (the default picture of
// the first reply included), because HandlePolicy.Assign numbers pictures
// across the whole session; a message that already has a clear brief or
// explicit specs goes straight to refine_image instead.
func (adapter *Adapter) conceptDirectionCalls(request agents.Request, text string) []plannedCall {
	if !adapter.wants(request, toolCreateConceptSketch) || !adapter.wants(request, toolAskChoice) {
		return nil
	}
	if workspaceDomain(request.Messages) != "image" {
		return nil
	}
	match := conceptQuantityAnswerPattern.FindStringSubmatch(text)
	if match == nil {
		if !openConceptPattern.MatchString(text) || explicitImageSpecPattern.MatchString(text) || startsModelJob(request, text) {
			return nil
		}
		card := plannedCall{name: toolAskChoice, arguments: map[string]any{"kind": "concept_quantity"}}
		if !adapter.wants(request, toolRefineImage) {
			return []plannedCall{card}
		}
		return []plannedCall{{name: toolRefineImage, arguments: map[string]any{"prompt": text}}, card}
	}
	count, err := strconv.Atoi(match[1])
	if err != nil || count < 1 {
		count = 1
	}
	directions := []struct {
		id, label, description, prompt string
	}{
		{"realistic", "写实", "真实材质、自然光与可信比例",
			"photorealistic game concept art, natural materials, soft studio lighting"},
		{"cartoon", "卡通", "明快轮廓、夸张比例与高饱和配色",
			"stylized cartoon concept art, bold clean outlines, exaggerated proportions, vivid colors"},
		{"low_poly", "低多边形", "几何切面、简洁色块与风格化造型",
			"low-poly stylized concept art, faceted geometry, flat color blocks"},
		{"watercolor", "水彩", "湿画法晕染、纸张纹理与柔和边缘",
			"watercolor concept art, wet-on-wet washes, visible paper grain, soft edges"},
	}
	if count > len(directions) {
		count = len(directions)
	}
	directions = directions[:count]
	shown := highestImageHandle(request.Messages)
	options := make([]map[string]any, 0, len(directions))
	calls := make([]plannedCall, 0, len(directions)+1)
	for index, direction := range directions {
		calls = append(calls, plannedCall{name: toolCreateConceptSketch,
			arguments: map[string]any{"prompt": text + " — " + direction.prompt}})
		options = append(options, map[string]any{
			"id":          direction.id,
			"label":       direction.label,
			"description": direction.description,
			"thumbnail":   fmt.Sprintf("@img%d", shown+index+1),
			"arguments": map[string]any{
				"prompt": direction.prompt + ". Subject: " + text,
				"reference_handles": []string{
					fmt.Sprintf("@img%d", shown+index+1),
				},
			},
		})
	}
	if count < 2 {
		return calls
	}
	calls = append(calls, plannedCall{name: toolAskChoice, arguments: map[string]any{
		"kind":     "concept_direction",
		"question": "想沿着哪个方向深入？",
		"options":  options,
	}})
	return calls
}

// startsModelJob reports whether the message starts a 3D job that has no
// production brief yet (#103). In the 2D workspace a drawing request or an open
// concept request ("开始制作森林守卫，先给几个方向") is not one (#964), unless it
// asks for a 3D result ("把这张立绘做成 3D 模型").
func startsModelJob(request agents.Request, text string) bool {
	if !briefMissing(request.Messages) || !startMakingPattern.MatchString(text) {
		return false
	}
	drawing := drawingIntentPattern.MatchString(text) || openConceptPattern.MatchString(text)
	return workspaceDomain(request.Messages) != "image" || !drawing ||
		(viewsTo3DPattern.MatchString(text) && !drawsPicture(request, text))
}

// drawsPicture reports a 2D workspace request for a picture ("画一张立绘，以后要做
// 3D"): naming 3D beside it does not make it a 3D step.
func drawsPicture(request agents.Request, text string) bool {
	return workspaceDomain(request.Messages) == "image" && drawPicturePattern.MatchString(text)
}

// highestImageHandle is the largest @img number the picture labels of the
// messages name ("句柄 @imgN："); 0 when they name none. Only labels count: the
// system prompt and tool descriptions write example handles such as @img3 that
// name no picture of the session.
func highestImageHandle(messages []agents.Message) int {
	highest := 0
	note := func(text string) {
		for _, match := range labeledImageHandlePattern.FindAllStringSubmatch(text, -1) {
			if number, err := strconv.Atoi(match[1]); err == nil && number > highest {
				highest = number
			}
		}
	}
	for _, message := range messages {
		note(message.Content)
		for _, part := range message.Parts {
			note(part.Text)
		}
	}
	return highest
}

// functionFixed reports whether the system context says a function is fixed in
// this turn (#374): the server puts the function's snapshot there.
// pickedSkillPattern reads the turn block of a Skill the person picked
// (#611), which names it by its standard name.
var pickedSkillPattern = regexp.MustCompile(`(?:【所选技能】|\[Selected Skill\])[^\n]*?[（(]([a-z0-9][a-z0-9-]*)[）)]`)

// pickedSkill is the standard name of the Skill the person picked for the
// turn, read from the system context's turn block (#611); "" without one.
func pickedSkill(messages []agents.Message) string {
	for _, message := range messages {
		if message.Role != "system" {
			continue
		}
		if match := pickedSkillPattern.FindStringSubmatch(message.Content); match != nil {
			return match[1]
		}
	}
	return ""
}

func functionFixed(messages []agents.Message) bool {
	for _, message := range messages {
		if message.Role == "system" && strings.Contains(message.Content, functionSnapshotMarker) {
			return true
		}
	}
	return false
}

// nextStepCalls opens the direction card (#374) like the real Agent does when
// the person wants something the fixed function cannot do: one card, two
// options. Under a fixed function the first option clears the function
// selection, which the page saves before it sends the answer, and the second
// keeps the function. Asked for by its words without a fixed function there is
// nothing to clear: both directions are paid, so each names its step (#1202)
// when this turn offers the tool; the server refuses a step it does not.
func (adapter *Adapter) nextStepCalls(request agents.Request) []plannedCall {
	if !adapter.wants(request, toolAskChoice) {
		return nil
	}
	arguments := map[string]any{"kind": "next_step"}
	if functionFixed(request.Messages) {
		arguments["recommended"] = "clear_selection"
		arguments["options"] = []map[string]any{
			{"id": "clear_selection", "label": "清空功能选择", "description": "回到自由模式，所有工具重新可用，再继续这次的请求。",
				"action": map[string]any{"type": "clear_operation"}},
			{"id": "keep_function", "label": "保持当前功能", "description": "继续用当前固定的功能，这次的请求先不做。"},
		}
	} else {
		arguments["recommended"] = "concept_first"
		options := []map[string]any{
			{"id": "concept_first", "label": "先出概念图", "description": "先画一张低成本概念图，确认方向后再建模。"},
			{"id": "model_now", "label": "直接做 3D 模型", "description": "跳过概念图，按现有内容直接建模。"},
		}
		if adapter.hasTool(request, toolCreateConceptSketch) {
			options[0]["step"] = map[string]any{"tool": toolCreateConceptSketch, "capability": "text-to-image"}
		}
		if adapter.hasTool(request, toolCreateModelFromImg) {
			options[1]["step"] = map[string]any{"tool": toolCreateModelFromImg, "capability": "image-to-3d"}
		}
		arguments["options"] = options
	}
	return []plannedCall{{name: toolAskChoice, arguments: arguments}}
}

// route 返回 (工具名, 参数)；空工具名表示没有命中关键词，走默认路径。
func (adapter *Adapter) route(request agents.Request, text string) (string, map[string]any) {
	lower := strings.ToLower(text)
	chosen := selection{}
	if len(request.Messages) > 0 {
		chosen = adapter.currentSelection(request.Messages)
	}
	imageHandle := firstOr(imageHandlePattern.FindString(text), "")
	modelHandle := firstOr(modelHandlePattern.FindString(text), "")
	if modelHandle == "" && len(chosen.models) > 0 {
		modelHandle = chosen.models[0]
	}
	uploads := adapter.uploadedHandles(request.Messages)
	imageFromSelection := ""
	if len(chosen.images) > 0 {
		imageFromSelection = chosen.images[0]
	}
	switch {
	case adapter.wants(request, toolUpdateSessionNotes) &&
		(strings.Contains(text, "记住") || strings.HasPrefix(strings.TrimSpace(text), "设定")):
		notes := strings.TrimSpace(rememberPrefix.ReplaceAllString(text, ""))
		if notes == "" {
			notes = strings.TrimSpace(text)
		}
		return toolUpdateSessionNotes, map[string]any{"notes": notes}

	case adapter.wants(request, toolAskChoice) && startsModelJob(request, text):
		// #103: a new 3D job has no production brief yet; the mock asks the
		// purpose on the generic card, whose options the server builds. A 2D
		// drawing request asks no purpose before its first picture (#964).
		return toolAskChoice, map[string]any{"kind": "usage_profile"}

	case adapter.wants(request, toolModelFromViews) && directedMultiview(request) != nil:
		// 本轮带着用户的结构化多视图请求（#65）：系统上下文写明了工具、组和模型，
		// 图片与视角由服务端绑定，Agent 只照着调用。
		return toolModelFromViews, directedMultiview(request)

	case adapter.wants(request, toolModelFromViews) && viewsTo3DPattern.MatchString(text) && viewsWordPattern.MatchString(text) &&
		len(viewHandles(text, uploads, chosen.images)) >= 2:
		// 同一物体的多张视角图：句中点名的句柄优先，其次随这句话上传的图，最后是当前选中的图；最多 4 张。
		return toolModelFromViews, map[string]any{"model": "tripo-v3.1-multiview", "reference_handles": viewHandles(text, uploads, chosen.images)}

	case adapter.wants(request, toolModelFromViews) && viewsTo3DPattern.MatchString(text) && viewsWordPattern.MatchString(text) &&
		listedThreeViewGroup(request) != "":
		// 用户在三视图卡片上推进了视角，再让 Agent 用三视图生成 3D（#630）：
		// 运行 ID 取自系统上下文的本会话三视图组（最新的一组），不是某个视角的 Task ID。
		return toolModelFromViews, map[string]any{"model": "tripo-v3.1-multiview", "three_view_group": listedThreeViewGroup(request)}

	case adapter.wants(request, toolEditMultiview) && strings.Contains(text, "四视角") &&
		!strings.Contains(text, "生成") && multiviewEditPattern.MatchString(text):
		// 来源是该四视角组里的一张图（句柄或当前选中），服务端解析为它的公开 Task；
		// 句中点名的视角各带一条说明，没点名时只改正面。
		args := map[string]any{"source_task": firstOr(imageHandle, firstOr(imageFromSelection, selectedAlias))}
		for _, view := range multiviewPrompts {
			if strings.Contains(text, view.word) {
				args[view.parameter] = text
			}
		}
		if len(args) == 1 {
			args["front_prompt"] = text
		}
		return toolEditMultiview, args

	case adapter.wants(request, toolCreateMultiview) && strings.Contains(text, "四视角"):
		// 恰好一张参考图：点名的句柄、当前选中，或随这句话上传的图。
		upload := ""
		if len(uploads) > 0 {
			upload = uploads[len(uploads)-1]
		}
		handle := firstOr(imageHandle, firstOr(imageFromSelection, firstOr(upload, selectedAlias)))
		return toolCreateMultiview, map[string]any{"reference_handles": []string{handle}}

	case adapter.wants(request, toolCreateThreeView) &&
		(strings.Contains(text, "三视图") || (strings.Contains(text, "四视图") && pickedSkill(request.Messages) != "")):
		// #611: with a view Skill picked by hand, a four-view request goes to
		// the same tool; the picked Skill's text says how.
		handle := firstOr(imageHandle, firstOr(imageFromSelection, selectedAlias))
		args := map[string]any{"reference_handles": []string{handle}}
		if strings.Contains(text, "透视图") { // #1429: only a request that says so
			args["include_perspective"] = true
		}
		return toolCreateThreeView, args

	case adapter.wants(request, toolRetextureModel) &&
		(strings.Contains(text, "换贴图") || strings.Contains(text, "重贴图") || strings.Contains(lower, "retexture")):
		args := map[string]any{"source_task_id": firstOr(modelHandle, selectedAlias)}
		if imageHandle != "" {
			// 风格参考图与文字描述二选一：有图用图。
			args["reference_handles"] = []string{imageHandle}
		} else {
			args["prompt"] = text
		}
		return toolRetextureModel, args

	case adapter.wants(request, toolPlanProcessing) &&
		(strings.Contains(text, "重拓扑") || strings.Contains(lower, "retopo") || strings.Contains(lower, "remesh")) &&
		(strings.Contains(text, "绑骨") || strings.Contains(lower, "rig")) &&
		(strings.Contains(text, "动画") || strings.Contains(lower, "animat")):
		return toolPlanProcessing, map[string]any{
			"source_task_id": firstOr(modelHandle, selectedAlias),
			"steps": []map[string]any{
				{"capability": "remesh", "parameters": map[string]any{}},
				{"capability": "rigging", "parameters": map[string]any{}},
				{"capability": "animation", "parameters": map[string]any{"action_id": animationAction(text)}},
			},
		}

	case adapter.wants(request, toolProcessModel) && strings.Contains(text, "原模型") &&
		modelHandlePattern.FindString(text) == "" && adapter.earlierModel(request.Messages, chosen.models) != "":
		// "用原模型": the answer to the tool's proposal of the model the selected one was made from
		// (#321 H), without its handle and without a service; the tool keeps to the service named.
		return toolProcessModel, map[string]any{"step": "mesh-segmentation", "source_task_id": adapter.earlierModel(request.Messages, chosen.models)}

	case adapter.wants(request, toolProcessModel) && strings.Contains(text, "再分割一次") &&
		modelHandlePattern.FindString(text) == "" && adapter.earlierModel(request.Messages, chosen.models) != "":
		// "再分割一次" with the previous result selected: like the real Agent on dev-test, the mock
		// goes back to the session's first model; the tool asks before that paid step (#321 D).
		return toolProcessModel, map[string]any{"step": "mesh-segmentation", "source_task_id": adapter.earlierModel(request.Messages, chosen.models)}

	case adapter.wants(request, toolProcessModel) &&
		(strings.Contains(text, "模型分割") || strings.Contains(text, "分割") || strings.Contains(text, "分件") || strings.Contains(lower, "segment")):
		// The service is not named here: with several compatible ones the tool asks on a card (#321).
		return toolProcessModel, map[string]any{"step": "mesh-segmentation", "source_task_id": firstOr(modelHandle, selectedAlias)}

	case adapter.wants(request, toolProcessModel) &&
		(strings.Contains(text, "动画") || strings.Contains(text, "绑骨") || strings.Contains(text, "重拓扑") ||
			strings.Contains(lower, "retopo") || strings.Contains(lower, "remesh")):
		args := map[string]any{"source_task_id": firstOr(modelHandle, selectedAlias)}
		switch {
		case strings.Contains(text, "动画"):
			args["step"] = "animation"
			args["action_id"] = animationAction(text)
		case strings.Contains(text, "绑骨"):
			args["step"] = "rigging"
		default:
			args["step"] = "remesh"
			if match := polycountPattern.FindStringSubmatch(text); match != nil {
				count := atoi(match[1])
				if match[2] != "" {
					count *= 10000
				}
				if count > 0 {
					args["target_polycount"] = count
				}
			}
		}
		return toolProcessModel, args

	case adapter.wants(request, toolRemoveBackground) &&
		(strings.Contains(text, "去背景") || strings.Contains(text, "抠图")):
		args := map[string]any{}
		if imageHandle != "" {
			args["reference_handles"] = []string{imageHandle}
		}
		return toolRemoveBackground, args

	case adapter.wants(request, toolCreativeLabBuild) && creativeLabBuildPattern.MatchString(text):
		// 来源是同一会话里的设计预览图（句柄或当前选中），服务端据它配对成品构建。
		return toolCreativeLabBuild, map[string]any{"source_task": firstOr(imageHandle, firstOr(imageFromSelection, selectedAlias))}

	case adapter.wants(request, toolCreativeLabDesign) && creativeLabTemplate(text) != "":
		upload := ""
		if len(uploads) > 0 {
			upload = uploads[len(uploads)-1]
		}
		args := map[string]any{"template": creativeLabTemplate(text)}
		if handle := firstOr(imageHandle, firstOr(imageFromSelection, upload)); handle != "" {
			args["reference_handles"] = []string{handle}
		}
		return toolCreativeLabDesign, args

	case adapter.wants(request, toolConvertModelFormat) &&
		(strings.Contains(text, "格式转换") || strings.Contains(text, "转换格式") ||
			strings.Contains(text, "转换成") || strings.Contains(text, "转换为") ||
			strings.Contains(text, "转成") || strings.Contains(lower, "convert format") ||
			strings.Contains(lower, "convert to") || strings.Contains(lower, "convert ")) &&
		formatWordPattern.MatchString(lower):
		return toolConvertModelFormat, map[string]any{
			"source_task_id": firstOr(modelHandle, selectedAlias),
			"format":         formatWordPattern.FindString(lower),
		}

	case !drawsPicture(request, text) &&
		(strings.Contains(lower, "3d") || strings.Contains(text, "模型") || strings.Contains(text, "建模")):
		reference := firstOr(imageHandle, imageFromSelection)
		if adapter.wants(request, toolCreateModelFromImg) &&
			(reference != "" || hasImagePart(request.Messages, adapter.userRole)) {
			args := map[string]any{"prompt": text}
			if reference != "" {
				args["reference_handles"] = []string{reference}
			}
			return toolCreateModelFromImg, args
		}
		if adapter.wants(request, toolCreateModel3D) {
			return toolCreateModel3D, map[string]any{"prompt": text}
		}

	case adapter.wants(request, toolRefineImage) &&
		((drawingIntentPattern.MatchString(text) && explicitImageSpecPattern.MatchString(text)) ||
			seriesProjectPattern.MatchString(text)):
		// #242: a fully specified request goes straight to refine_image; it
		// does not need concept directions. #240: "a character from the same
		// series" reuses the project's style guide automatically; the server
		// attaches the project style pictures, so the mock names no handle.
		return toolRefineImage, map[string]any{"prompt": text}

	case adapter.wants(request, toolRefineImage) && imageHandle != "":
		return toolRefineImage, map[string]any{"prompt": text, "reference_handles": []string{imageHandle}}

	case adapter.wants(request, toolRefineImage) && (len(uploads) > 0 || (imageFromSelection != "" && editVerbPattern.MatchString(text))):
		// 用户上传了图，或在选中的图上提了修改要求：上传图和选中图一起当参考。
		references := append([]string(nil), uploads...)
		if imageFromSelection != "" {
			references = append(references, imageFromSelection)
		}
		return toolRefineImage, map[string]any{"prompt": text, "reference_handles": references}
	}
	return "", nil
}

// viewHandles picks the pictures of a multi-view request: handles named in the
// sentence, else this turn's uploads, else the current selection (at most 4).
func viewHandles(text string, uploads, selected []string) []string {
	for _, candidates := range [][]string{uniqueMatches(imageHandlePattern, text), uploads, selected} {
		if len(candidates) >= 2 {
			return candidates[:min(len(candidates), 4)]
		}
	}
	return nil
}

func creativeLabTemplate(text string) string {
	for _, entry := range creativeLabTemplates {
		if strings.Contains(text, entry.word) {
			return entry.template
		}
	}
	return ""
}

func firstOr(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func atoi(text string) int {
	value := 0
	for _, r := range text {
		if r < '0' || r > '9' {
			return 0
		}
		value = value*10 + int(r-'0')
	}
	return value
}

func animationAction(text string) int {
	for _, action := range animationActions {
		if strings.Contains(text, action.word) {
			return action.id
		}
	}
	return defaultAnimationActionID
}

// basedOnHandle 找出上一次工具调用所基于的对象句柄，用于总结第一行的“基于 @imgN”。
func (adapter *Adapter) basedOnHandle(messages []agents.Message) string {
	chosen := adapter.currentSelection(messages)
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if len(message.ToolCalls) == 0 {
			continue
		}
		var arguments struct {
			ReferenceHandles []string `json:"reference_handles"`
			SourceTaskID     string   `json:"source_task_id"`
		}
		_ = json.Unmarshal(message.ToolCalls[0].Arguments, &arguments)
		handle := ""
		if len(arguments.ReferenceHandles) > 0 {
			handle = arguments.ReferenceHandles[0]
		} else if strings.HasPrefix(arguments.SourceTaskID, "@") {
			handle = arguments.SourceTaskID
		}
		// 参考里有当前选中的图，就以它为“基于”的对象；否则取第一个参考。
		if len(chosen.images) > 0 {
			for _, reference := range arguments.ReferenceHandles {
				if reference == chosen.images[0] {
					return reference
				}
			}
		}
		if handle == selectedAlias {
			switch {
			case len(chosen.images) > 0 && message.ToolCalls[0].Name != toolProcessModel && message.ToolCalls[0].Name != toolRetextureModel:
				return chosen.images[0]
			case len(chosen.models) > 0:
				return chosen.models[0]
			}
			return ""
		}
		if handle == "" {
			// 工具调用没带任何参考：不能说“基于”某个对象。
			if name := message.ToolCalls[0].Name; (name == toolProcessModel || name == toolRetextureModel) && len(chosen.models) > 0 {
				return chosen.models[0]
			}
			return ""
		}
		return handle
	}
	return ""
}

// briefMissing reports whether the system context says this session has no
// production brief yet (#103). The Schema renders that as the brief's empty
// text; the mock only reads the marker, not the full template.
func briefMissing(messages []agents.Message) bool {
	for _, message := range messages {
		if message.Role == "system" && strings.Contains(message.Content, "尚未建立制作简报") {
			return true
		}
	}
	return false
}

// workspaceDomain reads the Schema's domain context from the system message:
// "image", "model-3d", or empty when the turn names no workspace.
func workspaceDomain(messages []agents.Message) string {
	for _, message := range messages {
		if message.Role != "system" {
			continue
		}
		switch {
		case strings.Contains(message.Content, imageWorkspaceMarker):
			return "image"
		case strings.Contains(message.Content, modelWorkspaceMarker):
			return "model-3d"
		}
	}
	return ""
}

// multiviewDirectivePattern reads the model, and the group when there is one,
// from the Schema's multiview turn directive (#65) in the system context.
var (
	multiviewDirectiveGroup = regexp.MustCompile(`three_view_group 填 ([^\s，。,]+)`)
	multiviewDirectiveModel = regexp.MustCompile(`model 填 ([^\s，。,]+)`)
)

// listedThreeViewGroup reads the newest group's run ID from the Schema's
// groups block of the system context (#630), or "" when it carries none.
var listedThreeViewGroupPattern = regexp.MustCompile(`【本会话三视图组】[^\n]*\n- ([^\s：:]+)[：:]`)

func listedThreeViewGroup(request agents.Request) string {
	for _, message := range request.Messages {
		if message.Role != "system" {
			continue
		}
		if group := listedThreeViewGroupPattern.FindStringSubmatch(message.Content); group != nil {
			return group[1]
		}
	}
	return ""
}

// directedMultiview is the call a turn with a structured multiview request
// asks for, or nil when the system context carries no such directive.
func directedMultiview(request agents.Request) map[string]any {
	for _, message := range request.Messages {
		if message.Role != "system" {
			continue
		}
		model := multiviewDirectiveModel.FindStringSubmatch(message.Content)
		if model == nil {
			continue
		}
		arguments := map[string]any{"model": model[1]}
		if group := multiviewDirectiveGroup.FindStringSubmatch(message.Content); group != nil {
			arguments["three_view_group"] = group[1]
		}
		return arguments
	}
	return nil
}
