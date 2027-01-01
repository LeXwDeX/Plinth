package app

import (
	"net/http"
	"strings"
	"testing"
)

// #1456: the receipt of a three-view group tells the Agent that the person's
// style Skill was not used for it, in the turn's language; an instruction Skill,
// which the turn does follow, is not reported.
func TestAThreeViewReceiptSaysTheStyleSkillWasNotUsed1456(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	messages := rig.app.schema.Chat.Skills.Directory.Messages
	note, _, _ := strings.Cut(strings.ReplaceAll(messages.ThreeViewNotApplied, "{name}", "修图"), "：")
	if note == "" {
		t.Fatal("the Catalog declares no note")
	}
	for name, test := range map[string]struct {
		skill string
		told  int
	}{"style": {rig.style, 1}, "instruction": {rig.howto, 0}} {
		rig.send(sunburst1447, "", drawFox1447)
		bodies := rig.more(http.MethodPost, "chat/sessions/"+rig.session+"/messages", map[string]any{
			"content": `views [[fake:tool:create_three_view {"reference_handles":["@img1"]}]]`,
			"_skill":  map[string]string{"id": test.skill, "name": "x"}}, http.StatusAccepted)
		rounds, _ := split1447(bodies)
		last := rounds[len(rounds)-1].body
		if rig.tasks() < 2 || strings.Count(last, note) != test.told {
			t.Errorf("%s: %d tasks, the note is there %d times, want %d: %s", name, rig.tasks(), strings.Count(last, note), test.told, last)
		}
	}
}
