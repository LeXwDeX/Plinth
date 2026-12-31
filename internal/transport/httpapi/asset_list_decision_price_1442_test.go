package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
)

// The steps of a confirmed list run without a card for each price, so a list
// that costs something else than the page showed is not started (#1442). The
// detail's own figures decide; a rejection and a caller that sends no price do
// not compare it, and repeating a decision already made is not refused.
func TestAssetListDecisionRefusesAPriceNotSeen1442(t *testing.T) {
	t.Parallel()
	harness, _ := decisionVersionHarness(t)
	offerings := []string{"meshy/meshy-7.5/text-to-3d", "gone/offering"}
	next := 0
	harness.seed = assetListSeedServiceWith(t, harness.repository, func() time.Time { return time.Now().UTC() },
		func(string) string { next++; return offerings[(next-1)%len(offerings)] })
	list := harness.propose(t, "owner-a", harness.projectID, harness.sessionID, "Priced", append(defaultListItem(), assetlist.ItemInput{Kind: "character", Name: "Rival"}))
	var detail struct {
		PriceTotals []map[string]string `json:"price_totals"`
		Unpriced    int                 `json:"unpriced_step_count"`
	}
	read := grantTestRequest(t, harness.handler, harness.cookie, http.MethodGet,
		assetListRoute(assetListItemRoute, harness.projectID, list.ID), "", "")
	if err := json.Unmarshal(read.Body.Bytes(), &detail); err != nil || len(detail.PriceTotals) != 1 || detail.Unpriced != 1 {
		t.Fatalf("detail = %+v, err %v", detail, err)
	}
	shown, _ := json.Marshal(detail.PriceTotals)
	detail.PriceTotals[0]["amount"] = "1"
	older, _ := json.Marshal(detail.PriceTotals)
	body := func(decision string, totals []byte, unpriced int) string {
		return fmt.Sprintf(`{"decision":%q,"expected_version":0,"expected_price":{"price_totals":%s,"unpriced_step_count":%d}}`, decision, totals, unpriced)
	}
	for _, decision := range []string{"confirm", "replace"} {
		for name, stale := range map[string]string{
			"another total": body(decision, older, 1), "another unpriced count": body(decision, shown, 0), "no price": body(decision, []byte("[]"), 0),
		} {
			response := harness.decide(t, list.ID, stale)
			var problem struct {
				Code   string `json:"code"`
				Detail string `json:"detail"`
			}
			if response.Code != http.StatusConflict || json.Unmarshal(response.Body.Bytes(), &problem) != nil || problem.Code != "asset_list_price_changed" || problem.Detail != "清单的预估费用变了，这次操作没有执行；请看过最新费用后再点一次。" {
				t.Fatalf("%s with %s = %d %s", decision, name, response.Code, response.Body.String())
			}
			if harness.hasRun(t, list.ID) {
				t.Fatalf("%s with %s started the list", decision, name)
			}
		}
	}
	// A list that changed as well is refused as changed, not for its price.
	changed := strings.Replace(body("confirm", older, 1), `"expected_version":0`, `"expected_version":7`, 1)
	if response := harness.decide(t, list.ID, changed); response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"conflict"`) {
		t.Fatalf("confirm of another version = %d %s", response.Code, response.Body.String())
	}
	if response := harness.decide(t, list.ID, body("confirm", shown, 1)); response.Code != http.StatusOK || !harness.hasRun(t, list.ID) {
		t.Fatalf("confirm at the shown price = %d %s", response.Code, response.Body.String())
	}
	if response := harness.decide(t, list.ID, body("confirm", older, 1)); response.Code != http.StatusOK {
		t.Fatalf("repeated confirm = %d %s", response.Code, response.Body.String())
	}
	rejected := harness.propose(t, "owner-a", harness.projectID, harness.sessionID, "Rejected", defaultListItem())
	if response := harness.decide(t, rejected.ID, body("reject", older, 7)); response.Code != http.StatusOK {
		t.Fatalf("reject = %d %s", response.Code, response.Body.String())
	}
}
