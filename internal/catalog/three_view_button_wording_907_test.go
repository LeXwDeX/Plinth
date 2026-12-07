package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// strictBullet is the Strict-mode line of a three-view Skill prompt body.
func strictBullet(t *testing.T, body string) string {
	t.Helper()
	for _, line := range strings.Split(strings.ReplaceAll(body, `\n`, "\n"), "\n") {
		if strings.HasPrefix(line, "- 严格（逐步批准）") || strings.HasPrefix(line, "- Strict (approve each step)") {
			return line
		}
	}
	t.Fatalf("no Strict-mode line in %q", body)
	return ""
}

// #907: the words the Skills, the approval tooltip and the Agent receipts use
// for starting a view are the words the card shows. A required view starts
// with "继续生成" (ui.studio.three_view.start); the four-view right view is on
// its own slot with ui.studio.three_view.start_optional, so no text may send
// the person to "继续生成" for it.
func TestThreeViewStartWordsAreTheOnesTheCardShows(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	english := application.Localization.Bundles["en"]
	zhStart := application.Content.Messages["ui.studio.three_view.start"]
	enStart := english.Messages["ui.studio.three_view.start"]
	zhRight := strings.ReplaceAll(application.Content.Messages["ui.studio.three_view.start_optional"], "{view}", "右侧")
	enRight := strings.ReplaceAll(english.Messages["ui.studio.three_view.start_optional"], "{view}",
		english.Fields["chat.skills.recipes[id=image-three-view].steps[key=right].label"])
	if zhStart != "继续生成" || enStart != "Continue generating" || zhRight != "加做右侧（可选）" || enRight != "Add Right (optional)" {
		t.Fatalf("the card's buttons read %q %q / %q %q; update the wording that names them", zhStart, zhRight, enStart, enRight)
	}

	_, bodies := systemSkillBodies(t, application.Chat)
	// The four-view Skill's Strict line names each button on the slot it belongs
	// to; the three-view Skill has no right view to name.
	four := strictBullet(t, bodies["system-four-view"])
	if !strings.Contains(four, zhStart) || !strings.Contains(four, zhRight) {
		t.Errorf("the four-view Strict line does not name both buttons: %q", four)
	}
	if three := strictBullet(t, bodies["system-three-view"]); !strings.Contains(three, zhStart) || strings.Contains(three, zhRight) {
		t.Errorf("the three-view Strict line = %q", three)
	}
	if !strings.Contains(bodies["system-four-view"], "在右侧那格点“"+zhRight+"”。") {
		t.Errorf("the four-view Skill does not send the person to the right slot's button when the right view is left on the card")
	}
	for _, id := range []string{"system-three-view", "system-four-view"} {
		en := english.Fields["chat.skills.system_skills[id="+id+"].prompt"]
		_, enBody, _ := strings.Cut(en, "\n")
		line := strictBullet(t, enBody)
		if !strings.Contains(line, `"`+enStart+`"`) && !strings.Contains(line, `\"`+enStart+`\"`) {
			t.Errorf("%s English Strict line does not name %q: %q", id, enStart, line)
		}
		if strings.Contains(line, `"Continue"`) || strings.Contains(line, `\"Continue\"`) {
			t.Errorf("%s English Strict line names a button the card does not have: %q", id, line)
		}
		if id == "system-four-view" && !strings.Contains(line, enRight) {
			t.Errorf("four-view English Strict line does not name %q: %q", enRight, line)
		}
	}

	tooltip := application.Content.Messages["ui.workspace.approval.tooltip_budget"]
	if !strings.Contains(tooltip, "「"+zhStart+"」") || !strings.Contains(tooltip, "「"+zhRight+"」") {
		t.Errorf("the Approve tooltip does not name both buttons: %q", tooltip)
	}
	if enTooltip := english.Messages["ui.workspace.approval.tooltip_budget"]; !strings.Contains(enTooltip, enRight) {
		t.Errorf("the English Approve tooltip does not name %q: %q", enRight, enTooltip)
	}
	messages := application.Chat.ThreeView.Messages
	for name, text := range map[string]string{"agent_started": messages.AgentStarted, "agent_started_unmetered": messages.AgentStartedUnmetered,
		"admission_full": messages.AdmissionFull} {
		if !strings.Contains(text, zhStart) || !strings.Contains(text, zhRight) {
			t.Errorf("%s does not name both buttons: %q", name, text)
		}
	}
}
