package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// #626: a Meshy 7.5 text-to-3D step in manual mode shows one approval card
// with the frozen Meshy-native quote (preview + refine 30, 8K refine 5, Ultra
// geometry 5) instead of a legacy credit estimate; approving it submits one
// task whose input carries the card's consent and freezes the same quote.
func TestMeshyNativeQuoteApprovalCardBindsTheGrant(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	stack := newExtraCreditStack(t)
	stack.model = "meshy-7.5"
	session := stack.newSession("manual")
	stack.ask(session, extraCreditPrompt)

	cards := stack.cards(session)
	if len(cards) != 1 {
		t.Fatalf("manual mode must show exactly one approval card, got %+v", cards)
	}
	card := cards[0]
	if card.Capability != "text-to-3d" || card.NativeQuote == nil || card.NativeQuote.Unit != "meshy.credit" ||
		card.NativeQuote.BaseAmount != "30" || card.NativeQuote.ExtraAmount != "10" || card.NativeQuote.TotalAmount != "40" ||
		card.EstimatedCredits != 0 || card.BaseCredits != 0 || card.ExtraCredits != 0 {
		t.Fatalf("the Meshy 7.5 card must freeze native 30 + 10 = 40, not a legacy estimate: %+v", card)
	}
	components := map[string]string{}
	for _, item := range card.NativeQuote.Components {
		components[item.ID] = item.Amount
	}
	if len(components) != 2 || components["texture_8k"] != "5" || components["ultra_geometry"] != "5" {
		t.Fatalf("approved components = %+v", card.NativeQuote)
	}
	if stack.tasks(session) != 0 {
		t.Fatal("nothing may be submitted before the person approves")
	}

	stack.decide(card, executiongrant.Approve)
	deadline := time.Now().Add(10 * time.Second)
	for stack.tasks(session) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := stack.tasks(session); got != 1 {
		t.Fatalf("approval must submit exactly one task, got %d", got)
	}
	var input, offering, nativeQuote string
	if err := stack.database.QueryRow(`SELECT input_json, offering_json, COALESCE(native_quote_json,'') FROM generation_tasks WHERE owner_id='owner-a' AND session_id=?`, session).
		Scan(&input, &offering, &nativeQuote); err != nil {
		t.Fatal(err)
	}
	var values map[string]any
	if err := json.Unmarshal([]byte(input), &values); err != nil || values["authorize_extra_credits"] != true {
		t.Fatalf("the task must carry the consent the card decided: %v %v", values, err)
	}
	var frozen schemacontract.NativeQuote
	if err := json.Unmarshal([]byte(nativeQuote), &frozen); err != nil || frozen.Unit != "meshy.credit" ||
		frozen.TotalAmount != card.NativeQuote.TotalAmount || frozen.ExtraAmount != card.NativeQuote.ExtraAmount {
		t.Fatalf("frozen task quote %s differs from approved card %+v: %v", nativeQuote, card.NativeQuote, err)
	}
	var task schemacontract.Offering
	if err := json.Unmarshal([]byte(offering), &task); err != nil || task.ID != "meshy/meshy-7.5/text-to-3d" {
		t.Fatalf("task offering = %s (%v)", task.ID, err)
	}
	var status, decidedBy string
	if err := stack.database.QueryRow(`SELECT status, COALESCE(decided_by,'') FROM execution_grants WHERE owner_id='owner-a' AND request_id=?`, card.RequestID).Scan(&status, &decidedBy); err != nil ||
		status != "bound" || decidedBy != "owner-a" {
		t.Fatalf("grant = %q decided by %q (%v), want bound by the person", status, decidedBy, err)
	}
}
