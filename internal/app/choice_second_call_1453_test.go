package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// #1453: when the Agent answers a direction card with its one paid step twice
// in the same round, the second call is refused but the first one's picture and
// its model still reach the reply, and it is submitted once.
func TestTheChosenStepIsDeliveredWhenItsRepeatIsRefused1453(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	choice, _ := rig.card("", sunburst1447)
	rounds, pictures := split1447(rig.answer(choice, drawFox1447+` [[fake:tool:refine_image {"prompt":"a red fox again"}]]`, ""))
	if len(pictures) != 1 || rig.tasks() != 1 {
		t.Fatalf("%d picture requests, %d tasks; want the chosen step once", len(pictures), rig.tasks())
	}
	var messages []struct {
		Content     string `json:"content"`
		Attachments []struct {
			Kind string `json:"kind"`
		} `json:"attachments"`
	}
	body := rig.request(http.MethodGet, "/api/chat/sessions/"+rig.session+"/messages", "", http.StatusOK).Body.Bytes()
	if err := json.Unmarshal(body, &messages); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	reply := messages[len(messages)-1]
	if len(reply.Attachments) != 1 || !strings.Contains(reply.Content, "本次使用的模型") {
		t.Fatalf("reply = %+v; want the picture and its model", reply)
	}
	// The Agent reads both answers, each on its own call.
	if last := rounds[len(rounds)-1].body; strings.Count(last, `"role":"tool"`) != 2 || strings.Count(last, "没有提交") != 1 {
		t.Fatalf("last round = %s; want the picture's receipt and one refusal", last)
	}
}

// #1445: the person picked the model on the card. When the Agent writes that
// model in its call as well, the closing line still names the person's choice;
// a model only the Agent named stays the Agent's.
func TestTheModelPickedOnACardIsThePersonsChoice1445(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	call := `draw [[fake:tool:refine_image {"prompt":"a red fox","model":"` + sunburst1447 + `"}]]`
	messages := rig.app.schema.Chat.Presentation.Messages
	for name, test := range map[string]struct {
		run   func()
		basis string
	}{
		"picked on the card": {func() {
			choice, _ := rig.card("", sunburst1447)
			rig.answer(choice, call, "")
		}, messages.ModelUsedBasisUser},
		"named by the Agent alone": {func() { rig.send("", "", call) }, messages.ModelUsedBasisAgent},
	} {
		test.run()
		body := rig.request(http.MethodGet, "/api/chat/sessions/"+rig.session+"/messages", "", http.StatusOK).Body.String()
		if rig.tasks() != 1 || test.basis == "" || !strings.Contains(body, "（"+test.basis+"）") {
			t.Errorf("%s: %d tasks, messages = %s; want the basis %q", name, rig.tasks(), body, test.basis)
		}
	}
}

// #1445: the person picked another model on the card, so the Agent's own model
// neither runs nor reads as the person's choice.
func TestAnotherModelThanThePickedOneIsNotThePersonsChoice1445(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	choice, _ := rig.card("", "gemini-nano-banana-3")
	rig.answer(choice, `draw [[fake:tool:refine_image {"prompt":"a red fox","model":"`+sunburst1447+`"}]]`, "")
	body := rig.request(http.MethodGet, "/api/chat/sessions/"+rig.session+"/messages", "", http.StatusOK).Body.String()
	basis := rig.app.schema.Chat.Presentation.Messages.ModelUsedBasisUser
	if rig.tasks() != 0 || strings.Contains(body, "（"+basis+"）") {
		t.Fatalf("tasks = %d, messages = %s; want none and no %q", rig.tasks(), body, basis)
	}
}
