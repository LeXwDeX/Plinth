package generationtool_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1025: the Meshy retexture step freezes the official native price (10 for a
// 2K or 4K texture, 15 for 8K), with the server's extra-credit consent in the
// frozen input, and the result, the plan estimate and the frozen quote agree.
func TestRetextureStepFreezesTheOfficialNativeQuote1025(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, arguments, total, extra, components string
	}{
		{"2k", `{"source_task_id":"model-1","prompt":"mossy stone","resolution":"2k"}`, "10", "0", ""},
		{"4k", `{"source_task_id":"model-1","prompt":"mossy stone","resolution":"4k"}`, "10", "0", ""},
		{"8k", `{"source_task_id":"model-1","prompt":"mossy stone","resolution":"8k"}`, "15", "5", "texture_8k"},
		{"default", `{"source_task_id":"model-1","prompt":"mossy stone"}`, "15", "5", "texture_8k"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newProcessingHarness(t, "auto", meshyCatalogTasks)
			// Prepare normalizes like the kernel: an 8K step without the
			// server's consent would be refused here.
			h.gateway.normalize = true
			result, observed := h.run("retexture_model", tc.arguments)
			if result.Suspend || result.NoSubmission || h.gateway.submitCount != 1 {
				t.Fatalf("auto retexture did not submit: %+v submits=%d", result, h.gateway.submitCount)
			}
			prepared, err := h.gateway.repo.GetPreparedInput(context.Background(), "owner-a", "prepared-1")
			if err != nil || prepared.NativeQuote == nil || prepared.NativeQuote.Unit != "meshy.credit" ||
				prepared.NativeQuote.BaseAmount != "10" || prepared.NativeQuote.ExtraAmount != tc.extra ||
				prepared.NativeQuote.TotalAmount != tc.total || prepared.EstimatedCredits != 0 {
				t.Fatalf("frozen quote = %+v (legacy %d), %v", prepared.NativeQuote, prepared.EstimatedCredits, err)
			}
			ids := ""
			for _, component := range prepared.NativeQuote.Components {
				ids += component.ID
			}
			if ids != tc.components {
				t.Fatalf("frozen components = %q, want %q", ids, tc.components)
			}
			if h.frozenInput(0)["authorize_extra_credits"] != true {
				t.Fatalf("the Agent step must freeze the server's consent: %v", h.frozenInput(0))
			}
			content := h.content(result)
			quote, _ := content["native_quote"].(map[string]any)
			if quote["unit"] != "meshy.credit" || quote["total_amount"] != tc.total || content["estimated_credits"] != nil {
				t.Fatalf("the result must report the frozen native quote only: %v", content)
			}
			if len(observed) == 0 || observed[0].EstimatedCredits != 0 || observed[0].NativeQuote == nil ||
				observed[0].NativeQuote.TotalAmount != tc.total {
				t.Fatalf("observation = %+v", observed)
			}
		})
	}
}

// In manual mode the card the person decides carries the same quote the Agent
// result, the Offering's default estimate and the plan budget use.
func TestRetextureApprovalCardAndPlanEstimateAgreeWithTheFrozenQuote1025(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "manual", meshyCatalogTasks)
	h.gateway.normalize = true
	result, _ := h.run("retexture_model", `{"source_task_id":"model-1","prompt":"mossy stone"}`)
	if result.Suspend || !result.NoSubmission || h.gateway.submitCount != 0 {
		t.Fatalf("manual retexture must wait on a card: %+v submits=%d", result, h.gateway.submitCount)
	}
	prepared, err := h.gateway.repo.GetPreparedInput(context.Background(), "owner-a", "prepared-1")
	if err != nil || prepared.NativeQuote == nil || prepared.NativeQuote.TotalAmount != "15" || prepared.NativeQuote.ExtraAmount != "5" {
		t.Fatalf("frozen quote = %+v, %v", prepared.NativeQuote, err)
	}
	op, err := h.gateway.repo.LoadAgentOperation(context.Background(), "owner-a", "session-a", "turn-a", "call-1")
	if err != nil || !op.Detached {
		t.Fatalf("operation = %+v, %v", op, err)
	}
	grant, err := h.gateway.repo.GetExecutionGrant(context.Background(), "owner-a", op.GrantRequestID)
	if err != nil || grant.Status != executiongrant.Pending || grant.PreparedInputID != string(prepared.ID) {
		t.Fatalf("grant = %+v, %v", grant, err)
	}

	// The plan budgets the step at the Offering's default estimate: the same 15.
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get(generation.OfferingID("meshy/processing/retexture"))
	if !ok {
		t.Fatal("missing Meshy retexture Offering")
	}
	estimate := budget.EstimateOffering(offering)
	if estimate.Unit != "meshy.credit" || estimate.Micros != 15000000 {
		t.Fatalf("plan estimate = %+v, want 15 meshy.credit", estimate)
	}
}
