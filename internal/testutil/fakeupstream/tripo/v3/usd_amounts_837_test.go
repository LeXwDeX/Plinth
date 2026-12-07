package tripov3

import (
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #837: the USD fields of the Billing page and the 2026-12 changelog (read
// 2026-12-04). They appear only when the request names the usd-amounts scenario
// (usd_amounts.go); every default answer stays the real samples'.
const usdKey = "fake-usd-amounts"

func TestUSDFieldsAreOptInAndLeaveTheDefaultAnswersAlone(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{AccountConcurrencyLimit: -1})
	_, _, balance := f.do(http.MethodGet, "/account/balance", key, nil)
	data := field(t, balance, "data").(map[string]any)
	for _, name := range []string{"currency", "balance_amount", "frozen_amount"} {
		if _, has := data[name]; has {
			t.Fatalf("the default balance shows %s: %v", name, data)
		}
	}
	_, done := f.finish(f.create("/generation/text-to-model", textBody(), key), key)
	task := field(t, done, "data").(map[string]any)
	for _, name := range []string{"cost_amount", "currency"} {
		if _, has := task[name]; has {
			t.Fatalf("the default task shows %s: %v", name, task)
		}
	}
}

func TestUSDFieldsOfTheBalanceAndOfATask(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{AccountConcurrencyLimit: -1})
	_, _, balance := f.do(http.MethodGet, "/account/balance", usdKey, nil)
	data := field(t, balance, "data").(map[string]any)
	// Credits stay numbers; the USD amounts are two-decimal strings at 1 credit = $0.01.
	if data["balance"] != fixedBalance || data["frozen"] != 0.0 {
		t.Fatalf("the credit fields changed: %v", data)
	}
	if data["currency"] != "USD" || data["balance_amount"] != "50.00" || data["frozen_amount"] != "0.00" {
		t.Fatalf("USD balance fields = %v, want USD, 50.00 and 0.00", data)
	}

	// A text task with a texture is 20 credits: 0.20 USD; the queued poll already
	// shows the frozen price, like credits_consumed.
	id := f.create("/generation/text-to-model", textBody(), usdKey)
	_, _, queued := f.do(http.MethodGet, "/tasks/"+id, usdKey, nil)
	queuedTask := field(t, queued, "data").(map[string]any)
	if queuedTask["status"] != statusQueued || queuedTask["credits_consumed"] != 20.0 ||
		queuedTask["cost_amount"] != "0.20" || queuedTask["currency"] != "USD" {
		t.Fatalf("queued task = %v, want 20 credits, 0.20 and USD", queuedTask)
	}
	_, _, frozenBalance := f.do(http.MethodGet, "/account/balance", usdKey, nil)
	if frozen := field(t, frozenBalance, "data", "frozen_amount"); frozen != "0.20" {
		t.Fatalf("frozen_amount while the task runs = %v, want 0.20", frozen)
	}
	_, done := f.finish(id, usdKey)
	task := field(t, done, "data").(map[string]any)
	if task["credits_consumed"] != 20.0 || task["cost_amount"] != "0.20" || task["currency"] != "USD" {
		t.Fatalf("finished task = %v", task)
	}

	// The failed poll of the real sample shows no credits_consumed, so there is
	// nothing to convert: cost_amount follows credits_consumed and is absent too.
	failed := f.create("/generation/text-to-model", textBody(), usdKey, fakeupstream.ScenarioHeader, string(fakeupstream.ScenarioTaskFailed))
	_, failedBody := f.finish(failed, usdKey)
	failedTask := field(t, failedBody, "data").(map[string]any)
	if _, has := failedTask["credits_consumed"]; has || failedTask["status"] != statusFailed {
		t.Fatalf("failed task = %v", failedTask)
	}
	for _, name := range []string{"cost_amount", "currency"} {
		if _, has := failedTask[name]; has {
			t.Fatalf("a failed task without credits_consumed shows %s: %v", name, failedTask)
		}
	}
}

func TestUSDAmountIsCreditsTimesOneCent(t *testing.T) {
	for credits, want := range map[float64]string{0: "0.00", 5: "0.05", 10: "0.10", 25: "0.25", 100: "1.00", 130: "1.30", 5000: "50.00", 2.5: "0.03"} {
		if got := usdAmount(credits); got != want {
			t.Errorf("usdAmount(%v) = %q, want %q", credits, got, want)
		}
	}
}
