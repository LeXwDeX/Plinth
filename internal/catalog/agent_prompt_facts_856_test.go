package catalog_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #856: the Agent-facing texts say what the server really does. Each test
// below pins one of the six contradictions the prompt survey found, so a
// later edit cannot bring the old wording back.

func loadApplication856(t *testing.T) catalog.ApplicationSchema {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	return product.Application()
}

func containsAll856(t *testing.T, name, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s lacks %q: %s", name, want, text)
		}
	}
}

func containsNone856(t *testing.T, name, text string, absent ...string) {
	t.Helper()
	for _, bad := range absent {
		if strings.Contains(text, bad) {
			t.Errorf("%s still carries %q: %s", name, bad, text)
		}
	}
}

// 1. #810: the server states which model ran and why at the end of the reply,
// so the prompt tells the Agent not to say it; the locked-model refusal does not
// push the model choice onto the person by default.
func TestModelConflictTextsMatchTheServerClosingLine856(t *testing.T) {
	app := loadApplication856(t)
	prompt := app.Chat.Agent.SystemPrompt
	containsAll856(t, "system prompt", prompt, "服务端会写在回复末尾，你不用说明，也不要自己写这一行",
		"除停用后换用继任模型外，用户锁定的模型不能被换成别的", "别把平台内部的模式、服务或参数推给用户决定")
	containsNone856(t, "system prompt", prompt, "开了模型选择卡", "没开卡才一句话问", "服务端会拒绝并要你先问用户保留哪个",
		"服务端会在对话里开模型选择卡", "你不再另问")
	if size := utf8.RuneCountInString(prompt); size > 2000 {
		t.Errorf("the system prompt is %d characters, want at most 2000", size)
	}
	messages := app.Chat.Presentation.Messages
	containsAll856(t, "model_used_note", messages.ModelUsedNote, "{models}")
	containsAll856(t, "model_choice_conflict", messages.ModelChoiceConflict,
		"用 {locked} 重做这次调用", "不要为改用 {requested} 去问用户", "只有用户自己说想换成 {requested} 时")
	containsNone856(t, "model_choice_conflict", messages.ModelChoiceConflict, "请先让用户在本会话里重新选择模型。")
	english := app.Localization.Bundles["en"].Fields
	containsAll856(t, "English model_choice_conflict", english["chat.presentation.messages.model_choice_conflict"],
		"redo this call with {locked}", "do not ask the user about switching to {requested}")
	for _, key := range []string{"model_used_note", "model_used_item", "model_used_separator", "model_used_basis_user",
		"model_used_basis_agent", "model_used_basis_profile", "model_used_basis_inferred", "model_used_basis_default"} {
		if english["chat.presentation.messages."+key] == "" {
			t.Errorf("the English bundle lacks %s", key)
		}
	}
	// The cards of the retired workspace conflict are gone from both languages.
	for _, key := range []string{"model_choice_card", "model_choice_card_question", "model_choice_workspace_conflict"} {
		if _, exists := english["chat.presentation.messages."+key]; exists {
			t.Errorf("the English bundle still carries %s", key)
		}
	}
}

// 2. The three-view receipts use the three mode names the person sees, and the
// candidates block no longer talks about a "budget production plan" nor
// invites a plan the auto and approve modes forbid.
func TestModeNamesAndCandidatesWordingAreCurrent856(t *testing.T) {
	app := loadApplication856(t)
	messages := app.Chat.ThreeView.Messages
	for name, text := range map[string]string{
		"agent_started": messages.AgentStarted, "agent_started_continuing": messages.AgentStartedContinuing,
		"agent_started_unmetered": messages.AgentStartedUnmetered, "agent_started_continuing_unmetered": messages.AgentStartedContinuingUnmetered,
	} {
		containsNone856(t, name, text, "预算方式")
		if !strings.Contains(text, "审批方式") {
			t.Errorf("%s does not name the approve mode: %s", name, text)
		}
	}
	// #808: the strict mode continues after the person approved the front view, so the receipt of a group the
	// server does not carry on names the cases of the approve and strict modes that ask step by step.
	containsAll856(t, "agent_started", messages.AgentStarted, "审批方式或严格（逐步批准）方式下需要用户逐步批准的步骤")
	candidates := app.Chat.Candidates.ContextTemplate
	containsAll856(t, "candidates", candidates, "只有用户明确要求制作计划时才用", "不要为了候选主动提议计划")
	containsNone856(t, "candidates", candidates, "预算制制作计划")
	containsAll856(t, "English candidates", app.Localization.Bundles["en"].Fields["chat.candidates.context_template"],
		"only when the person explicitly asks for a production plan")
}

// 3. The auto description names the exceptions that still show a card, in step
// with consent_recharge_content ("whatever the mode").
func TestAutoModeTextNamesTheRechargeCardException856(t *testing.T) {
	app := loadApplication856(t)
	var auto, budget string
	for _, mode := range app.Chat.ApprovalPolicy.Prompt.Modes {
		switch mode.ID {
		case "auto":
			auto = mode.Description
		case "budget":
			budget = mode.Description
		}
	}
	containsAll856(t, "auto mode text", auto, "只有两种例外", "重复上一次已计费或可能已计费、没有拿到结果的同类步骤会出批准卡", "满 {checkpoint} 步")
	containsAll856(t, "budget mode text", budget, "重复上一次已计费或可能已计费、没有拿到结果的同类步骤同样先出批准卡")
	containsAll856(t, "consent_recharge_content", app.Chat.Agent.ConsentRechargeContent, "无论会话的批准方式是什么")
}

// 4. The approval window is the Schema's number: the Agent-facing mode texts
// carry the {checkpoint} placeholder, the static texts carry no number at all,
// and the interface tooltips (which the frontend shows as written) carry the
// Schema's number, not a copy that can drift.
func TestApprovalWindowIsBoundToTheSchema856(t *testing.T) {
	app := loadApplication856(t)
	policy := app.Chat.ApprovalPolicy
	for _, mode := range policy.Prompt.Modes {
		if (mode.ID == "auto" || mode.ID == "budget") && !strings.Contains(mode.Description, "{checkpoint}") {
			t.Errorf("mode %s does not take its window from the Schema: %s", mode.ID, mode.Description)
		}
	}
	containsAll856(t, "budget context_template", policy.Budget.ContextTemplate, "满 {checkpoint} 步")

	literal := regexp.MustCompile(`满\s*\d+\s*步|(?i:every\s+\d+\s+approved|after\s+every\s+\d+|reaches\s+\d+\s+approved)`)
	texts := map[string]string{"system prompt": app.Chat.Agent.SystemPrompt}
	for _, mode := range policy.Prompt.Modes {
		texts["mode "+mode.ID] = mode.Description
	}
	texts["budget context_template"] = policy.Budget.ContextTemplate
	english := app.Localization.Bundles["en"].Fields
	for _, tool := range app.Chat.Tools {
		texts["tool "+tool.Name] = tool.Description
	}
	// propose_production_plan and the other plan tools are Agent tools.
	for _, tool := range app.Chat.AgentTools {
		texts["agent tool "+tool.Name] = tool.Description
	}
	for _, skill := range app.Chat.Skills.SystemSkills {
		texts["skill "+skill.ID] = skill.Prompt
		texts["English skill "+skill.ID] = english["chat.skills.system_skills[id="+skill.ID+"].prompt"]
	}
	for name, text := range texts {
		if found := literal.FindString(text); found != "" {
			t.Errorf("%s writes the approval window as a number (%q); use {checkpoint} or leave the number out", name, found)
		}
	}

	// The tooltips are static interface text: their number must equal the
	// Schema window of their mode.
	zh := regexp.MustCompile(`满\s*(\d+)\s*步`)
	en := regexp.MustCompile(`every\s+(\d+)\s+approved steps`)
	messages := app.Content.Messages
	checked := 0
	for mode, key := range map[string]string{"auto": "ui.workspace.approval.tooltip_auto", "budget": "ui.workspace.approval.tooltip_budget"} {
		window := policy.GenerationCheckpoint[mode]
		if window <= 0 {
			t.Fatalf("approval_policy.generation_checkpoint[%s] = %d", mode, window)
		}
		for label, text := range map[string]string{
			"zh " + key: messages[key], "en " + key: app.Localization.Bundles["en"].Messages[key],
		} {
			pattern := zh
			if strings.HasPrefix(label, "en ") {
				pattern = en
			}
			match := pattern.FindStringSubmatch(text)
			if match == nil {
				t.Errorf("%s does not state the approval window: %q", label, text)
				continue
			}
			if got, _ := strconv.Atoi(match[1]); got != window {
				t.Errorf("%s says %d, the Schema window of %s is %d", label, got, mode, window)
			}
			checked++
		}
	}
	if checked != 4 {
		t.Errorf("checked %d tooltips, want 4", checked)
	}
}

// A text that names {checkpoint} for a mode with no declared window cannot
// load, so the placeholder never renders as 0.
func TestCheckpointPlaceholderNeedsADeclaredWindow856(t *testing.T) {
	for name, mutate := range map[string]func(*catalog.ApplicationSchema){
		"auto description without an auto window": func(a *catalog.ApplicationSchema) {
			delete(a.Chat.ApprovalPolicy.GenerationCheckpoint, "auto")
		},
		"budget context without a budget window": func(a *catalog.ApplicationSchema) {
			a.Chat.ApprovalPolicy.GenerationCheckpoint = map[string]int{"auto": 100}
			for index := range a.Chat.ApprovalPolicy.Prompt.Modes {
				a.Chat.ApprovalPolicy.Prompt.Modes[index].Description = strings.ReplaceAll(
					a.Chat.ApprovalPolicy.Prompt.Modes[index].Description, "{checkpoint}", "100")
			}
		},
		// The texts the budget block inserts are filled with the same window.
		"no-plan text without a budget window": func(a *catalog.ApplicationSchema) {
			a.Chat.ApprovalPolicy.GenerationCheckpoint = map[string]int{"auto": 100}
			for index := range a.Chat.ApprovalPolicy.Prompt.Modes {
				a.Chat.ApprovalPolicy.Prompt.Modes[index].Description = strings.ReplaceAll(
					a.Chat.ApprovalPolicy.Prompt.Modes[index].Description, "{checkpoint}", "100")
			}
			a.Chat.ApprovalPolicy.Budget.ContextTemplate = strings.ReplaceAll(
				a.Chat.ApprovalPolicy.Budget.ContextTemplate, "{checkpoint}", "100")
			a.Chat.ApprovalPolicy.Budget.NoPlanText += "每满 {checkpoint} 步确认一次。"
		},
		// The shared approval template is not filled per mode.
		"approval context template": func(a *catalog.ApplicationSchema) {
			a.Chat.ApprovalPolicy.Prompt.ContextTemplate += "{checkpoint}"
		},
	} {
		t.Run(name, func(t *testing.T) {
			app := loadApplication856(t)
			// The window map is shared with the loaded catalog; work on a copy.
			copied := map[string]int{}
			for mode, count := range app.Chat.ApprovalPolicy.GenerationCheckpoint {
				copied[mode] = count
			}
			app.Chat.ApprovalPolicy.GenerationCheckpoint = copied
			modes := append([]catalog.ChatApprovalPromptMode(nil), app.Chat.ApprovalPolicy.Prompt.Modes...)
			app.Chat.ApprovalPolicy.Prompt.Modes = modes
			mutate(&app)
			if err := catalog.ValidateApplicationSchema(app); err == nil || !strings.Contains(err.Error(), "{checkpoint}") {
				t.Fatalf("ValidateApplicationSchema = %v, want a {checkpoint} error", err)
			}
		})
	}
}

// 5. Both forms of the approval source read the same: the three-view receipt
// carries the approval=policy / approval=human field spelling the system prompt
// teaches, followed by its meaning.
func TestApprovalSourceSpellingMatchesTheSystemPrompt856(t *testing.T) {
	app := loadApplication856(t)
	containsAll856(t, "system prompt", app.Chat.Agent.SystemPrompt, "approval=policy", "human 才是用户在卡上批准")
	messages := app.Chat.ThreeView.Messages
	containsAll856(t, "approval_policy", messages.ApprovalPolicy, "approval=policy", "不是用户点的批准")
	containsAll856(t, "approval_human", messages.ApprovalHuman, "approval=human", "用户已在批准卡上批准")
}

// 6. The board stays out of a turn by default (#644): a pointing word with no
// picture sends the Agent to the history first and only then to a read-only,
// user-visible view_canvas fallback; the explicit toggle stays the way to ask.
func TestSkillDirectiveGivesTheReadOnlyBoardFallback856(t *testing.T) {
	app := loadApplication856(t)
	directive := app.Chat.Skills.ToolDirectiveTemplate
	containsAll856(t, "tool directive", directive, "先查历史图片与项目资产", "只读调用 view_canvas 看画板兜底",
		"只在这种情况下看", "回复里要对用户说明", "以画板为主", "不要先让用户描述")
	containsNone856(t, "tool directive", directive, "没有图时，先查历史图片与项目资产，都没有就明说没看到图")
	containsAll856(t, "English tool directive", app.Localization.Bundles["en"].Fields["chat.skills.tool_directive_template"],
		"read-only look at the board with view_canvas as the fallback", "tell the user what you saw")
	// The directive says to follow the picked Skill's own instructions, so a
	// system Skill that skipped the fallback would override it; both defer to
	// the #753 board line's order when it is present.
	containsAll856(t, "tool directive", directive, "系统上下文里有画板一行时按它的顺序先看画板")
	english := app.Localization.Bundles["en"].Fields
	for _, skill := range app.Chat.Skills.SystemSkills {
		containsAll856(t, "skill "+skill.ID, skill.Prompt, "只读调用 view_canvas 看画板兜底", "系统上下文里有画板一行时按它的顺序先看画板")
		containsAll856(t, "English skill "+skill.ID, english["chat.skills.system_skills[id="+skill.ID+"].prompt"],
			"read-only look at the board with view_canvas as the fallback", "follow its order and look at the board first")
	}
}
