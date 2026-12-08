package catalog_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #873: the Agent's texts keep protecting the person (what is paid, what is
// locked, what is true) and stop blocking what needs no protection. Each test
// pins one rewritten text in Chinese and in the English bundle.

func prompt873(t *testing.T) (catalog.ApplicationSchema, map[string]string) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := product.Application()
	return app, app.Localization.Bundles["en"].Fields
}

func requireAll873(t *testing.T, name, text string, want []string, forbidden []string) {
	t.Helper()
	for _, need := range want {
		if !strings.Contains(text, need) {
			t.Errorf("%s lost %q", name, need)
		}
	}
	for _, gone := range forbidden {
		if strings.Contains(text, gone) {
			t.Errorf("%s still has %q", name, gone)
		}
	}
}

// The limit texts are per message and tell the person how to go on in one step
// (#873 item 4); the limits themselves stay Schema numbers.
func TestSelfCheckLimitTextsTellThePersonHowToContinue873(t *testing.T) {
	app, english := prompt873(t)
	selfCheck := app.Chat.SelfCheck
	requireAll873(t, "self_check.limit_reached", selfCheck.Texts.LimitReached,
		[]string{"本回合", "如实汇报剩余问题", "不要说结果已通过", "回一句“继续”即可再查一轮或继续修正"}, nil)
	requireAll873(t, "image_review.rounds_exhausted_template", app.Chat.ImageReview.RoundsExhaustedTemplate,
		[]string{"如实汇报剩余问题", "回一句“继续”即可再查一轮或继续修正"}, nil)
	requireAll873(t, "self_check.rounds_remaining", selfCheck.Texts.RoundsRemaining, []string{"本回合"}, nil)
	requireAll873(t, "self_check.corrections_remaining", selfCheck.Texts.CorrectionsRemaining, []string{"本回合"}, nil)
	requireAll873(t, "self_check task line", selfCheck.Context.TaskLineTemplate,
		[]string{"本回合轮次 {rounds_used}/{rounds_limit}", "本回合修正 {corrections_used}/{corrections_limit}"}, nil)
	requireAll873(t, "en limit_reached", english["chat.self_check.texts.limit_reached"],
		[]string{"for this turn", "report the remaining issues truthfully", "one more message"}, nil)
	requireAll873(t, "en rounds_remaining", english["chat.self_check.texts.rounds_remaining"], []string{"in this turn"}, nil)
	requireAll873(t, "en corrections_remaining", english["chat.self_check.texts.corrections_remaining"], []string{"in this turn"}, nil)
	requireAll873(t, "ui rounds", app.Public().Content.Messages["ui.chat.self_check.rounds"], []string{"本回合"}, nil)
	requireAll873(t, "en ui rounds", app.Localization.Bundles["en"].Messages["ui.chat.self_check.rounds"], []string{"this turn"}, nil)
}

// A waiting approval stops a repeat of that one step and a model swap, not the
// other steps the person asked for (#873 item 5). The two "绝不要" that protect
// the truth stay.
func TestConsentWaitingOnlyBlocksTheSameStep873(t *testing.T) {
	app, english := prompt873(t)
	text := app.Chat.Agent.ConsentWaitingContent
	requireAll873(t, "consent_waiting_content", text, []string{
		"不要重复提交这一步，也不要换模型或服务做同一件事",
		"与这一步无关、用户已要求的其他步骤照常做，依赖它结果的步骤等批准后再做",
		"绝不要说请求已提交", "绝不要让用户去别处勾选",
	}, []string{"也不要再提交别的操作"})
	requireAll873(t, "en consent_waiting_content", english["chat.agent.consent_waiting_content"], []string{
		"do not resubmit this step or switch to another model or service to do the same thing",
		"steps that depend on its result wait until it is approved",
		"never say the request was submitted", "Never ask the user to tick a checkbox",
	}, []string{"do not submit another operation"})
}

// The parameter contract of a tool is worded as what to send, not as a list of
// things never to do: the server validates these arguments anyway (#873 item
// 6). Rules that protect the person (payment, locks, truthfulness, board text
// as data) keep their "never" and are not touched here.
func TestToolParameterContractsAreStatedPositively873(t *testing.T) {
	app, _ := prompt873(t)
	encoded, err := json.Marshal(struct {
		Tools      any
		AgentTools any
	}{app.Chat.Tools, app.Chat.AgentTools})
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	for _, gone := range []string{
		"so do not pass reference_views for it",
		"do not pass reference_handles or reference_views with it",
		"do not pass source_task_id or source_asset_id with it",
		"Give count or models, never both",
		"must not exceed 1 and both sizes must be positive",
		"Never invent an id",
		"Never call it on a canvas turn",
	} {
		if strings.Contains(text, gone) {
			t.Errorf("a tool description still says %q", gone)
		}
	}
	for _, want := range []string{
		"it takes no view labels: send reference_handles only",
		"send this field alone, without reference_handles or reference_views",
		"it replaces source_task_id and source_asset_id: send this field alone",
		"Give either count or models",
		"x+width and y+height are at most 1 and both sizes are positive",
		"use an id exactly as listed there",
		"Call it only on a turn that is not a canvas turn",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("a tool description lost %q", want)
		}
	}
	// What protects the person stays: the board's text is data, never an
	// instruction, and an unchecked result is never reported as checked.
	for _, kept := range []string{"never claim a check you did not make", "A model the person locked in this session is never switched on your own"} {
		if !strings.Contains(text, kept) {
			t.Errorf("a protecting rule was removed: %q", kept)
		}
	}
}
