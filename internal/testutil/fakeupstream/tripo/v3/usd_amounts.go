package tripov3

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// The USD fields of the Billing page (#837).
//
// The changelog of 2026-12 and the billing page (read 2026-12-04) say that from
// 2026-12-01 the credit fields stay in credits ("balance", "frozen",
// "credits_consumed") and the API adds USD amounts next to them, at 1 credit =
// $0.01, as strings with two decimals:
//
//   - GET /account/balance: currency "USD", balance_amount (balance * 0.01) and
//     frozen_amount (frozen * 0.01);
//   - the task object (GET /tasks/{id}): cost_amount (credits_consumed * 0.01) and
//     currency "USD" (the page says the same for the usage endpoints and the
//     task.completed webhook, which this fake has no route for).
//
// No committed real sample carries them (the samples predate 2026-12-01), so the
// drift tests hold every default answer to the real samples and the fields appear
// only when the request names the scenario word below, like the retention fields of
// files_expiry.go: a key "fake-usd-amounts" or the X-Fake-Scenario header. They are
// constructed from the page (register: tripo-v3/usd-amount-fields).
const scenarioUSDAmounts = "usd-amounts"

// usdSettlementCurrency is the page's currency code.
const usdSettlementCurrency = "USD"

// usdAmount is credits * 0.01 as the page writes it: a string with two decimals.
func usdAmount(credits float64) string {
	return fmt.Sprintf("%.2f", credits*0.01)
}

// showBalanceUSD adds the USD fields to the balance data.
func showBalanceUSD(data map[string]any) {
	balance, _ := data["balance"].(float64)
	frozen, _ := data["frozen"].(float64)
	data["currency"] = usdSettlementCurrency
	data["balance_amount"] = usdAmount(balance)
	data["frozen_amount"] = usdAmount(frozen)
}

// showCostUSD adds cost_amount and currency to a task body that shows
// credits_consumed (the billing already decided which states do).
func (t *task) showCostUSD(data map[string]any) {
	if !t.usdAmounts {
		return
	}
	number, ok := data["credits_consumed"].(json.Number)
	if !ok {
		return
	}
	credits, err := number.Float64()
	if err != nil {
		return
	}
	data["cost_amount"] = usdAmount(credits)
	data["currency"] = usdSettlementCurrency
}

// requestsUSD reports a request that selects the USD fields.
func requestsUSD(r *http.Request) bool { return requestedScenario(r, scenarioUSDAmounts) }
