package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/administration"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/modeldelivery"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1081: one Convert run reads the same wherever it is counted. The approval's
// frozen quote, the amount a production plan estimates and reserves, the
// session total and the usage statistics all say 1 meshy.credit, and a Convert
// Task or grant frozen before the change stays 1 legacy credit on its own line.
func TestConvertCostsTheSameInApprovalBudgetAndUsage1081(t *testing.T) {
	ctx := context.Background()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	convert, ok := product.Get("meshy/processing/convert")
	if !ok {
		t.Fatal("missing meshy convert")
	}
	quote, err := convert.DefaultNativeQuote(json.RawMessage(`{"source_task":"task-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	want := schema.NativeAmount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Amount: "1"}
	wantAmount := budget.Amount{Unit: want.Unit, UnitLabel: want.UnitLabel, Micros: 1_000_000}

	// Approval and budget: the frozen snapshot reserves what the plan estimated.
	approved := executiongrant.PreparedSnapshot{NativeQuote: quote}.BudgetAmount()
	if approved != wantAmount || budget.EstimateOffering(convert) != approved {
		t.Fatalf("approval %+v, plan estimate %+v, want %+v", approved, budget.EstimateOffering(convert), wantAmount)
	}
	// A grant prepared before the change keeps its legacy amount.
	if old := (executiongrant.PreparedSnapshot{EstimatedCredits: 1}).BudgetAmount(); old.Unit != budget.LegacyUnit || old.Decimal() != "1" {
		t.Fatalf("legacy grant reserves %+v, want 1 legacy credit", old)
	}

	// Statistics: one Task of each era.
	r := openApprovalRepo(t)
	createApprovalSession(t, r, "s", "owner", chat.Session{})
	insert := func(id string, offering schema.Offering, native *schema.NativeQuote) {
		t.Helper()
		encoded, err := json.Marshal(offering)
		if err != nil {
			t.Fatal(err)
		}
		var quoteJSON any
		if native != nil {
			value, err := json.Marshal(native)
			if err != nil {
				t.Fatal(err)
			}
			quoteJSON = string(value)
		}
		if _, err := r.db.Exec(`INSERT INTO generation_tasks(id,owner_id,capability,offering_json,input_json,request_hash,state,version,
 created_at,updated_at,session_id,native_quote_json,native_quote_required)
 VALUES(?,'owner','format-conversion',?,'{"source_task":"task-1"}',?,'SUCCEEDED',1,'2026-12-22T00:00:00Z','2026-12-22T00:00:00Z','s',?,?)`,
			id, string(encoded), id, quoteJSON, native != nil); err != nil {
			t.Fatal(err)
		}
	}
	before := convert
	before.NativePricing, before.EstimatedCredits, before.Revision = nil, 1, "2026-12-09.1017.1"
	insert("before", before, nil)
	insert("after", convert, quote)

	check := func(place string, legacy int, totals []schema.NativeAmount) {
		t.Helper()
		if legacy != 1 || len(totals) != 2 {
			t.Fatalf("%s: legacy %d totals %+v, want 1 legacy credit and 1 meshy.credit apart", place, legacy, totals)
		}
		for _, total := range totals {
			if total != want && (total.Unit != budget.LegacyUnit || total.Amount != "1") {
				t.Fatalf("%s: total %+v", place, total)
			}
		}
	}
	session, _, err := r.Session(ctx, "owner", "s")
	if err != nil {
		t.Fatal(err)
	}
	check("session", session.EstimatedCredits, session.PriceTotals)
	service, err := administration.NewUsageService(administration.UsageServiceConfig{
		Repository: r, Now: func() time.Time { return time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC) }, DefaultDays: 7,
		DatePattern: `^\d{4}-\d{2}-\d{2}$`, DateLayout: "2006-01-02", Timezone: "UTC",
		SucceededStates: []string{"SUCCEEDED"}, FailedStates: []string{"FAILED"},
	})
	if err != nil {
		t.Fatal(err)
	}
	usage, err := service.Summarize(ctx, administration.UsageRequest{UserID: "owner"})
	if err != nil || len(usage) != 1 {
		t.Fatalf("usage = %+v, %v", usage, err)
	}
	check("usage", usage[0].EstimatedCredits, usage[0].PriceTotals)
}

// The record keeps what was spent per unit, and a value it cannot read is an
// error, never "nothing spent".
func TestAutoCompletionRecordKeepsTheNativeSpend1081(t *testing.T) {
	ctx := context.Background()
	r := openApprovalRepo(t)
	spent := []budget.Amount{
		{Unit: "meshy.credit", UnitLabel: "Meshy credits", Micros: 1_500_000},
		{Unit: "tripo.credit", UnitLabel: "Tripo credits", Micros: 5_000_000},
	}
	if err := r.SaveAutoCompletionRecord(ctx, modeldelivery.AutoCompletionRecord{
		TaskID: "task-1", OwnerID: "owner", State: modeldelivery.AutoStateConverting, PaidRuns: 2, PaidNative: spent,
	}); err != nil {
		t.Fatal(err)
	}
	got, exists, err := r.AutoCompletionRecord(ctx, "task-1")
	if err != nil || !exists || len(got.PaidNative) != 2 || got.PaidNative[0] != spent[0] || got.PaidNative[1] != spent[1] {
		t.Fatalf("record = %+v exists=%v err=%v", got, exists, err)
	}
	for _, broken := range []string{`{`, `[{"unit":"meshy.credit","unit_label":"Meshy credits","amount":"x"}]`} {
		if _, err := r.db.Exec(`UPDATE model_delivery_auto_completions SET paid_native_json=? WHERE task_id='task-1'`, broken); err != nil {
			t.Fatal(err)
		}
		if _, _, err := r.AutoCompletionRecord(ctx, "task-1"); err == nil {
			t.Fatalf("paid_native_json %s was read as no spend", broken)
		}
	}
}

// 0122 over a row an older binary wrote: the paid run and its legacy credits
// stay, so the upgraded reconciler does not pay for the same Task again.
func TestMigration0122KeepsThePaidRunOfAnOlderRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "older.db")
	r, err := openTestRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`ALTER TABLE model_delivery_auto_completions DROP COLUMN paid_native_json`,
		`INSERT INTO model_delivery_auto_completions (task_id, owner_id, state, attempts, paid_runs, paid_credits, next_run_at, first_run_at, updated_at)
 VALUES ('task-1','owner','pending',1,1,1,'2026-12-20T00:00:00Z','2026-12-20T00:00:00Z','2026-12-20T00:00:00Z')`,
	} {
		if _, err := r.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	applyMigration0122(t, r.db)
	record, exists, err := r.AutoCompletionRecord(context.Background(), "task-1")
	if err != nil || !exists || record.PaidRuns != 1 || record.PaidCredits != 1 || len(record.PaidNative) != 0 {
		t.Fatalf("record = %+v exists=%v err=%v", record, exists, err)
	}
	_ = r.Close()
}

func applyMigration0122(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, migration := range migrations() {
		if migration.version != 122 {
			continue
		}
		if !strings.Contains(migration.sql, "paid_native_json") {
			t.Fatalf("migration 122 = %s", migration.sql)
		}
		if _, err := db.Exec(migration.sql); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("migration 122 is not registered")
}
