package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// sunburst1447 takes style Skills and is not the model an unnamed step runs; seedream1447 takes none.
const (
	sunburst1447 = "gpt-image-2.6-sunburst"
	seedream1447 = "doubao-seedream-5-5-261028"
)

// The block a picked instruction Skill gets in the Agent's context; its text is also in the Skill directory's summary.
const howtoBlock1447 = "【所选做法技能】"

// noStyleNote1447 is in the note a step carries when it ran without the style Skill of its turn.
const noStyleNote1447 = "没有套用这个画风"

// more posts one message, or a plan decision, in the rig's session and returns what went upstream until its turn ended.
func (rig *skillRig) more(method, target string, body map[string]any, status int) []upstreamBody {
	rig.t.Helper()
	database := openRawAppDatabase(rig.t, rig.app.config.DatabasePath)
	state := rig.app.schema.Chat.State
	count := func() (all, ended int) {
		_ = database.QueryRow(`SELECT COUNT(*), COALESCE(SUM(state IN (?,?)), 0) FROM go_chat_turns WHERE session_id=?`,
			state.TurnDone, state.TurnError, rig.session).Scan(&all, &ended)
		return all, ended
	}
	before, _ := count()
	rig.mu.Lock()
	rig.bodies = nil
	rig.mu.Unlock()
	encoded, _ := json.Marshal(body)
	rig.request(method, "/api/"+target, string(encoded), status)
	waitForChat(rig.t, "the continued turn to end", func() (bool, string) {
		all, ended := count()
		return all == before+1 && ended == all, fmt.Sprintf("turns=%d ended=%d", all, ended)
	})
	rig.mu.Lock()
	defer rig.mu.Unlock()
	return slices.Clone(rig.bodies)
}

// card runs a turn with the Skill that opens a direction card, one option naming the step's model.
func (rig *skillRig) card(skill, model string) (choiceID string, opening []upstreamBody) {
	rig.t.Helper()
	step := map[string]string{"tool": "refine_image", "capability": "text-to-image"}
	if model != "" {
		step["model"] = model
	}
	arguments, _ := json.Marshal(map[string]any{"kind": "next_step", "question": "下一步？", "options": []map[string]any{
		{"id": "draw", "label": "画出来", "step": step}, {"id": "stop", "label": "先不画"}}})
	opening = rig.send("", skill, "ask [[fake:tool:ask_choice "+string(arguments)+"]]")
	var listed struct {
		Choices []struct {
			ID    string `json:"id"`
			State string `json:"state"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rig.request(http.MethodGet, "/api/v1/chat/sessions/"+rig.session+"/choices", "", http.StatusOK).Body.Bytes(), &listed); err != nil ||
		len(listed.Choices) != 1 || listed.Choices[0].State != string(chat.ChoicePending) {
		rig.t.Fatalf("choices = %+v, %v", listed, err)
	}
	return listed.Choices[0].ID, opening
}

// answer clicks the card's option the way the page does: the request names no Skill of its own, or another one.
func (rig *skillRig) answer(choiceID, content, pageSkill string) []upstreamBody {
	rig.t.Helper()
	message := map[string]any{"content": content, rig.app.schema.Chat.API.Fields.ChoiceAnswer: map[string]any{"choice_id": choiceID, "option_id": "draw"}}
	if pageSkill != "" {
		message["_skill"] = map[string]string{"id": pageSkill, "name": "client name"}
	}
	return rig.more(http.MethodPost, "chat/sessions/"+rig.session+"/messages", message, http.StatusAccepted)
}

// plan runs a turn with the Skill that proposes a one-step plan, and approves it. The plan's title carries the call the
// fake Agent makes in the turn that runs the plan.
func (rig *skillRig) plan(skill, offering string, between func()) []upstreamBody {
	rig.t.Helper()
	arguments, _ := json.Marshal(map[string]any{"title": drawFox1447,
		"steps":   []map[string]any{{"capability": "text-to-image", "model": offering, "purpose": "主图"}},
		"budgets": []map[string]any{{"unit": "legacy.credits", "amount": 20}}})
	var session struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rig.request(http.MethodPost, "/api/chat/sessions", `{}`, http.StatusCreated).Body.Bytes(), &session); err != nil {
		rig.t.Fatal(err)
	}
	rig.session = session.ID
	rig.request(http.MethodPut, "/api/v1/chat/sessions/"+rig.session+"/approval", `{"approvalMode":"budget"}`, http.StatusOK)
	rig.more(http.MethodPost, "chat/sessions/"+rig.session+"/messages", map[string]any{
		"content": "plan [[fake:script:propose_production_plan " + string(arguments) + "|done]]", "_skill": map[string]string{"id": skill, "name": "x"}}, http.StatusAccepted)
	var budgetID string
	if err := openRawAppDatabase(rig.t, rig.app.config.DatabasePath).QueryRow(
		`SELECT id FROM production_budgets WHERE session_id=? AND state='pending'`, rig.session).Scan(&budgetID); err != nil {
		rig.t.Fatalf("no plan waits for approval: %v", err)
	}
	if between != nil {
		between()
	}
	return rig.more(http.MethodPut, "v1/chat/sessions/"+rig.session+"/budgets/"+budgetID, map[string]any{"decision": "approve"}, http.StatusOK)
}

func (rig *skillRig) remove(skill string) {
	rig.t.Helper()
	target := strings.ReplaceAll(rig.app.schema.Chat.Skills.Creation.ItemRoute, "{skillID}", skill)
	rig.request(http.MethodDelete, target, "", http.StatusNoContent)
}

func carrying1447(rounds []upstreamBody, text string) (count int) {
	for _, round := range rounds {
		if strings.Contains(round.body, text) {
			count++
		}
	}
	return count
}

// #1447: the turn that answers a card or runs an approved plan works with the
// instruction Skill of the turn that asked, in every round, whatever the page
// has picked by then; the picture prompt never carries it.
func TestContinuedTurnKeepsTheInstructionSkill1447(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	for name, run := range map[string]func() []upstreamBody{
		"card answer": func() []upstreamBody {
			choice, _ := rig.card(rig.howto, sunburst1447)
			return rig.answer(choice, drawFox1447, "")
		},
		"another Skill picked meanwhile": func() []upstreamBody {
			choice, _ := rig.card(rig.howto, sunburst1447)
			return rig.answer(choice, drawFox1447, rig.style)
		},
		"approved plan": func() []upstreamBody { return rig.plan(rig.howto, "openai/gpt-image-2/text-to-image", nil) },
	} {
		rounds, pictures := split1447(run())
		if len(rounds) < 2 || carrying1447(rounds, howtoBlock1447) != len(rounds) {
			t.Errorf("%s: %d of %d Agent rounds carry the instruction body", name, carrying1447(rounds, howtoBlock1447), len(rounds))
		}
		if len(pictures) != 1 || strings.Contains(pictures[0].body, "HOWTO-BODY") || strings.Contains(pictures[0].body, styleBody1447) {
			t.Errorf("%s: picture requests = %+v", name, pictures)
		}
	}
	if strings.Contains(rig.logs.String(), "HOWTO-BODY") {
		t.Error("the instruction body is in the logs")
	}
}

// #1447, #321: the system Skill that binds a tool is one request; the turn after its card does not ask for it again.
func TestContinuedTurnDoesNotRepeatAToolSkill1447(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	const directive = "【所选技能】"
	choice, opening := rig.card("system-three-view", sunburst1447)
	if rounds, _ := split1447(opening); carrying1447(rounds, directive) == 0 {
		t.Fatal("the opening turn does not carry the tool Skill: the test checks nothing")
	}
	rounds, pictures := split1447(rig.answer(choice, drawFox1447, ""))
	if len(rounds) == 0 || carrying1447(rounds, directive) != 0 || len(pictures) != 1 {
		t.Fatalf("%d of %d rounds ask for the tool Skill again, %d pictures", carrying1447(rounds, directive), len(rounds), len(pictures))
	}
}

// #1447: a style Skill goes on where the decided model takes it. Where it does
// not, the step runs on that model without the style and the Agent is told;
// nothing is refused and no other model runs.
func TestContinuedTurnAppliesTheStyleSkillOnlyWhereTheDecidedModelTakesIt1447(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	card := func(model string) func() []upstreamBody {
		return func() []upstreamBody {
			choice, _ := rig.card(rig.style, model)
			return rig.answer(choice, drawFox1447, "")
		}
	}
	for name, test := range map[string]struct {
		run     func() []upstreamBody
		model   string
		applied bool
	}{
		"card, model takes it":         {card(sunburst1447), sunburst1447, true},
		"card, model does not take it": {card(seedream1447), seedream1447, false},
		"plan, model takes it": {func() []upstreamBody {
			return rig.plan(rig.style, "openai/gpt-image-2/text-to-image", nil)
		}, sunburst1447, true},
		"plan, model does not take it": {func() []upstreamBody {
			return rig.plan(rig.style, "jimeng/seedream-5-5/text-to-image", nil)
		}, seedream1447, false},
	} {
		rounds, pictures := split1447(test.run())
		if len(pictures) != 1 || rig.tasks() != 1 || strings.Contains(pictures[0].body, styleBody1447) != test.applied ||
			strings.Contains(pictures[0].body, `"quality":"max"`) != test.applied {
			t.Errorf("%s: %d tasks, picture requests = %+v", name, rig.tasks(), pictures)
			continue
		}
		var model string
		if err := openRawAppDatabase(t, rig.app.config.DatabasePath).QueryRow(
			`SELECT json_extract(offering_json, '$.model_id') FROM generation_tasks WHERE session_id=?`, rig.session).Scan(&model); err != nil || model != test.model {
			t.Errorf("%s: ran on %q (%v), want %q", name, model, err, test.model)
		}
		if told := strings.Contains(rounds[len(rounds)-1].body, noStyleNote1447); told == test.applied {
			t.Errorf("%s: the Agent is told the style is missing = %v", name, told)
		}
	}
}

// #1447: a Skill deleted while the card or the plan waited leaves the turn as without one.
func TestContinuedTurnGoesOnWithoutADeletedSkill1447(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for name, pick := range map[string]func(*skillRig) string{
		"instruction": func(rig *skillRig) string { return rig.howto },
		"style":       func(rig *skillRig) string { return rig.style },
	} {
		rig := newSkillRig(t)
		choice, _ := rig.card(pick(rig), sunburst1447)
		rig.remove(pick(rig))
		rounds, pictures := split1447(rig.answer(choice, drawFox1447, ""))
		if len(pictures) != 1 || rig.tasks() != 1 || carrying1447(rounds, howtoBlock1447)+carrying1447(rounds, "【所选风格技能】")+carrying1447(pictures, "BODY-1447") != 0 {
			t.Errorf("%s, card: %d tasks, %d pictures", name, rig.tasks(), len(pictures))
		}
	}
	rig := newSkillRig(t)
	rounds, pictures := split1447(rig.plan(rig.style, "openai/gpt-image-2/text-to-image", func() { rig.remove(rig.style) }))
	if len(pictures) != 1 || rig.tasks() != 1 || carrying1447(rounds, howtoBlock1447)+carrying1447(rounds, "【所选风格技能】")+carrying1447(pictures, "BODY-1447") != 0 {
		t.Errorf("style, plan: %d tasks, %d pictures", rig.tasks(), len(pictures))
	}
}
