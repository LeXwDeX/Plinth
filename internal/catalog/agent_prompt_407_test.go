package catalog_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #407: the shipped system prompt states the product situation, who the person
// is, what a good result means and who decides what. It does not hand the model
// a persona: a role sentence says nothing the model cannot infer and pushes the
// rules that follow out of the way.
func TestShippedSystemPromptStatesTheSituationInsteadOfAPersona(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	prompt := product.Application().Chat.Agent.SystemPrompt
	for _, forbidden := range []string{"你是 Plinth", "美术总监", "你的角色", "扮演"} {
		if strings.Contains(prompt, forbidden) {
			t.Errorf("the system prompt still sets a persona with %q", forbidden)
		}
	}
	for _, want := range []string{
		"Plinth 是多模型创作平台",
		"用户多是美术、设计或独立开发者",
		"做得好不好只看一件事",
		"决定权：",
		"提问：",
		"自检后交付：",
		"事实与边界：",
		"表达：",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the system prompt lacks %q", want)
		}
	}
	// Each rule lives once (#407): the removed duplicates stay out.
	for _, moved := range []string{
		"propose_production_plan", "kind=next_step", "switchable_operations",
		"topology.inconsistent_winding_edges", "skin_bind_pose",
		"【生产账本】", "设定摘要", "update_session_notes",
		"final_prompt", "prompt_note", "确认制作简报",
		// Second pass: tool mechanics and injected-block rules.
		"find_history_images", "偏好摘要", "已否决", "一次一张卡",
	} {
		if strings.Contains(prompt, moved) {
			t.Errorf("the system prompt repeats %q, which lives in a tool description or an injected block", moved)
		}
	}
}

// #407 review: the 2D craft brief must not offer an image edit for removing a
// background. The remove_background tool says why: an image edit changes the
// picture and does not reliably produce real transparency, so the two rules
// would contradict each other.
func TestShippedImageCraftKeepsBackgroundRemovalOnItsTool(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := product.Application()
	var production string
	for _, prompt := range app.Chat.Agent.CraftPrompts {
		if prompt.ID == "image2d_production" {
			production = prompt.Text
		}
	}
	if production == "" {
		t.Fatal("the image2d_production craft brief is missing")
	}
	for _, contradiction := range []string{"去背景、局部修改用图生图", "去背景用图生图", "图生图或 remove_background"} {
		if strings.Contains(production, contradiction) {
			t.Errorf("the 2D craft brief offers an image edit for background removal: %q", contradiction)
		}
	}
	if !strings.Contains(production, "要真正去掉背景时用 remove_background") {
		t.Error("the 2D craft brief does not send background removal to remove_background")
	}
	var described bool
	for _, tool := range app.Chat.Tools {
		if tool.Name == "remove_background" {
			described = described || strings.Contains(tool.Description, "real transparency")
		}
	}
	if !described {
		t.Error("the remove_background description no longer says an image edit gives no real transparency")
	}
	prompt := app.Chat.Agent.SystemPrompt
	if !strings.Contains(prompt, "除停用后换用继任模型外，用户锁定的模型不能被换成别的") {
		t.Error("the system prompt does not reconcile the lock with the retired-model successor")
	}
	if !strings.Contains(prompt, "自检以真实调用为据") {
		t.Error("the system prompt states self-check records for 2D too")
	}
}

// #407 second pass: the 2D craft texts repeat none of the rules the system prompt
// states, and the prompt and the craft briefs together stay below the size they
// had before the pass (7814 characters: 2084 + 5730). The ceilings are not a
// target to fill; a rule added to one place should come out of another.
//
// #548: the Skill directory joins the resident context. The ceiling counts
// the routing sentence (a craft brief), the directory template and both
// directory caps at their worst case, and stays at 8000: a directory that
// does not fit gets smaller caps. The ceiling was raised once, from 7500 to 8000 (2026-11-30, #775: the
// transparent-background rule for 2D), on the maintainer's instruction.
func TestShippedPromptAndCraftStayShortAndStateRulesOnce(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chat := product.Application().Chat
	agent := chat.Agent
	system := utf8.RuneCountInString(agent.SystemPrompt)
	total := system
	for _, prompt := range agent.CraftPrompts {
		total += utf8.RuneCountInString(prompt.Text)
		if prompt.ID != "image2d" && prompt.ID != "image2d_production" {
			continue
		}
		for _, repeated := range []string{"修正轮数有上限", "自检与修正上限", "model_choice 说明模型来源"} {
			if strings.Contains(prompt.Text, repeated) {
				t.Errorf("craft %q repeats %q, which the system prompt states", prompt.ID, repeated)
			}
		}
	}
	if system > 2000 {
		t.Errorf("the system prompt is %d characters, want at most 2000", system)
	}
	directory := chat.Skills.Directory
	if !directory.Enabled() {
		t.Fatal("the Skill directory is not declared")
	}
	frame := utf8.RuneCountInString(strings.ReplaceAll(directory.Template, "{entries}", ""))
	worst := total + frame + directory.MaxSystemCharacters + directory.MaxPersonalCharacters
	if worst > 8000 {
		t.Errorf("the system prompt, craft briefs and the full Skill directory are %d characters together, want at most 8000", worst)
	}
	// Moving the three-view brief into its Skills must shrink what a person
	// without personal Skills carries every turn, not just move it (the
	// resident total was 7489 before #548).
	listed := 0
	for _, skill := range chat.Skills.SystemSkills {
		listed += utf8.RuneCountInString(catalog.SkillDirectoryEntry(skill, directory))
	}
	if resident := total + frame + listed; resident >= 7489 {
		t.Errorf("the resident context is %d characters with the system Skills listed, want less than the 7489 before #548", resident)
	}
}
