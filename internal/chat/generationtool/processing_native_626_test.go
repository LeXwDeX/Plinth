package generationtool_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// #626 (2026-12-02 batch): a Meshy fixed-price processing step freezes its Meshy
// credits in the prepared input's native quote, with no extra part to approve.
func TestMeshyFixedPriceStepFreezesItsNativeQuote(t *testing.T) {
	h := newProcessingHarness(t, "budget", meshyCatalogTasks)
	result, _ := h.run("process_model", `{"step":"rigging","source_task_id":"model-1","height_meters":1.8}`)
	if result.Suspend || h.gateway.submitCount != 1 {
		t.Fatalf("a fixed-price rigging must run by policy: %+v submits=%d", result, h.gateway.submitCount)
	}
	prepared, err := h.gateway.repo.GetPreparedInput(context.Background(), "owner-a", "prepared-1")
	if err != nil || prepared.NativeQuote == nil || prepared.NativeQuote.Unit != "meshy.credit" ||
		prepared.NativeQuote.BaseAmount != "5" || prepared.NativeQuote.ExtraAmount != "0" || prepared.NativeQuote.TotalAmount != "5" ||
		prepared.EstimatedCredits != 0 {
		t.Fatalf("frozen quote = %+v (legacy %d), %v", prepared.NativeQuote, prepared.EstimatedCredits, err)
	}
	content := h.content(result)
	quote, _ := content["native_quote"].(map[string]any)
	if quote["unit"] != "meshy.credit" || quote["total_amount"] != "5" {
		t.Fatalf("the result must report the Meshy quote: %v", content)
	}
	if h.frozenInput(0)["authorize_extra_credits"] != nil {
		t.Fatalf("a step without extras needs no consent: %v", h.frozenInput(0))
	}
}

// A Tripo geometry step freezes the base price plus 10 per fixed export format,
// and in manual mode that extra part waits on the person's approval card.
func TestTripoGeometryStepFreezesBasePlusEachExport(t *testing.T) {
	h := newProcessingHarness(t, "manual", tripoNativeTasks)
	h.gateway.normalize = true // the kernel freezes the fixed export formats
	result, _ := h.run("process_model",
		`{"step":"remesh","source_task_id":"tripo-model","offering_id":"tripo/geometry/decimate-triangle"}`)
	if result.Suspend || !result.NoSubmission || h.gateway.submitCount != 0 {
		t.Fatalf("manual extra-credit step must wait on a card: %+v submits=%d", result, h.gateway.submitCount)
	}
	prepared, err := h.gateway.repo.GetPreparedInput(context.Background(), "owner-a", "prepared-1")
	// 35 base + 6 exports x 10.
	if err != nil || prepared.NativeQuote == nil || prepared.NativeQuote.Unit != "tripo.credit" ||
		prepared.NativeQuote.BaseAmount != "35" || prepared.NativeQuote.ExtraAmount != "60" || prepared.NativeQuote.TotalAmount != "95" ||
		len(prepared.NativeQuote.Components) != 1 || prepared.NativeQuote.Components[0].ID != "format_conversions" ||
		prepared.EstimatedCredits != 0 {
		t.Fatalf("frozen quote = %+v (legacy %d), %v", prepared.NativeQuote, prepared.EstimatedCredits, err)
	}
	op, err := h.gateway.repo.LoadAgentOperation(context.Background(), "owner-a", "session-a", "turn-a", "call-1")
	if err != nil || !op.Detached {
		t.Fatalf("operation = %+v, %v", op, err)
	}
	grant, err := h.gateway.repo.GetExecutionGrant(context.Background(), "owner-a", op.GrantRequestID)
	if err != nil || grant.Status != executiongrant.Pending || grant.PreparedInputID != string(prepared.ID) {
		t.Fatalf("grant = %+v, %v", grant, err)
	}

	auto := newProcessingHarness(t, "auto", tripoNativeTasks)
	auto.gateway.normalize = true
	result, _ = auto.run("process_model",
		`{"step":"mesh-segmentation","source_task_id":"tripo-model","offering_id":"tripo/geometry/segment"}`)
	content := auto.content(result)
	quote, _ := content["native_quote"].(map[string]any)
	// 40 base + 5 exports x 10.
	if result.Suspend || auto.gateway.submitCount != 1 || quote["unit"] != "tripo.credit" ||
		quote["total_amount"] != "90" || quote["extra_amount"] != "50" {
		t.Fatalf("auto mode must submit the segmentation at its native quote: %v submits=%d", content, auto.gateway.submitCount)
	}
}

// In the "approve" (budget) mode with no production plan, an Agent-started Tripo
// geometry step still waits on a card. Its capability is not in
// manual_approval_capabilities and its native price leaves the legacy estimate
// at 0, so manual_credits_threshold does not apply: the card comes from the
// extra-spend rule alone, because the fixed export formats are always an extra
// part above 0 (#626). Manual mode cards every Agent step, so it cannot tell
// which rule decided; this case can.
func TestBudgetAgentTripoGeometryStepCardsForItsExtraSpend(t *testing.T) {
	for _, tc := range []struct{ step, offering, total, extra string }{
		{"remesh", "tripo/geometry/decimate-triangle", "95", "60"},
		{"mesh-segmentation", "tripo/geometry/segment", "90", "50"},
	} {
		t.Run(tc.offering, func(t *testing.T) {
			h := newProcessingHarness(t, "budget", tripoNativeTasks)
			h.gateway.normalize = true
			result, _ := h.run("process_model",
				`{"step":"`+tc.step+`","source_task_id":"tripo-model","offering_id":"`+tc.offering+`"}`)
			if result.Suspend || !result.NoSubmission || h.gateway.submitCount != 0 {
				t.Fatalf("budget mode submitted an extra-credit Agent step: %+v submits=%d", result, h.gateway.submitCount)
			}
			prepared, err := h.gateway.repo.GetPreparedInput(context.Background(), "owner-a", "prepared-1")
			if err != nil || prepared.NativeQuote == nil || prepared.NativeQuote.TotalAmount != tc.total ||
				prepared.NativeQuote.ExtraAmount != tc.extra || prepared.EstimatedCredits != 0 {
				t.Fatalf("frozen quote = %+v (legacy %d), %v", prepared.NativeQuote, prepared.EstimatedCredits, err)
			}
			op, err := h.gateway.repo.LoadAgentOperation(context.Background(), "owner-a", "session-a", "turn-a", "call-1")
			if err != nil || !op.Detached {
				t.Fatalf("operation = %+v, %v", op, err)
			}
			grant, err := h.gateway.repo.GetExecutionGrant(context.Background(), "owner-a", op.GrantRequestID)
			if err != nil || grant.Status != executiongrant.Pending {
				t.Fatalf("grant = %+v, %v", grant, err)
			}
		})
	}
}
