package sqlite

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1343: the asset list judges a possible charge from the listed Tasks, which
// carry no price declaration: the frozen quote has to tell a zero-price check
// of a metered provider from a paid step, and a Task without one is paid.
func TestListedTasksTellAZeroPriceCheckFromAPaidStep(t *testing.T) {
	ctx := context.Background()
	r := openApprovalRepo(t)
	createApprovalSession(t, r, "s", "owner", chat.Session{})
	failure, err := json.Marshal(generation.Failure{Class: generation.FailureIntegrity})
	if err != nil {
		t.Fatal(err)
	}
	want := map[generation.TaskID]bool{"free": false, "paid": true, "legacy": true}
	for id, amount := range map[string]string{"free": "0", "paid": "25", "legacy": ""} {
		offering := schema.Offering{ID: "tripo/processing/rig-check", CreditsMetered: true}
		var quote any
		if amount != "" {
			offering.NativePricing = &schema.NativePricing{Version: 1, Unit: "tripo.credit", UnitLabel: "Tripo credits", BaseAmount: amount}
			encoded, err := json.Marshal(schema.NativeQuote{Version: 1, Unit: "tripo.credit", UnitLabel: "Tripo credits",
				BaseAmount: amount, ExtraAmount: "0", TotalAmount: amount})
			if err != nil {
				t.Fatal(err)
			}
			quote = string(encoded)
		}
		encoded, err := json.Marshal(offering)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.db.Exec(`INSERT INTO generation_tasks(id,owner_id,capability,offering_json,input_json,request_hash,state,version,created_at,updated_at,session_id,native_quote_json,native_quote_required,failure_json)
			VALUES(?,'owner','process-model',?,'{}',?,'FAILED',1,'2026-12-23T00:00:00Z','2026-12-23T00:00:00Z','s',?,?,?)`,
			id, string(encoded), id, quote, quote != nil, string(failure)); err != nil {
			t.Fatal(err)
		}
	}
	page, err := r.List(ctx, generation.OwnTasks("owner"), generation.ListQuery{SessionID: "s", Limit: 10})
	if err != nil || len(page.Tasks) != len(want) {
		t.Fatalf("tasks = %d, %v", len(page.Tasks), err)
	}
	for _, task := range page.Tasks {
		if got := chat.AssetListFailureReport(task).UserDecisionRequired; got != want[task.ID] {
			t.Errorf("%s: a lost result needs the person = %v, want %v (quote %+v)", task.ID, got, want[task.ID], task.NativeQuote)
		}
	}
}
