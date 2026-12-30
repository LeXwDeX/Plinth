package catalog

import (
	"encoding/json"
	"testing"
)

// An empty kinds means every kind; the page reads its length, so it must reach
// the page as a list, not null (#1474).
func TestReturnReasonKindsReachThePageAsAList_1474(t *testing.T) {
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(product.Application().Public())
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		AssetList struct {
			Review struct {
				ReturnReasons []struct {
					ID    string          `json:"id"`
					Kinds json.RawMessage `json:"kinds"`
				} `json:"return_reasons"`
			} `json:"review"`
		} `json:"asset_list"`
	}
	if err := json.Unmarshal(encoded, &page); err != nil {
		t.Fatal(err)
	}
	reasons := page.AssetList.Review.ReturnReasons
	if len(reasons) == 0 {
		t.Fatal("no return reasons")
	}
	for _, reason := range reasons {
		if len(reason.Kinds) == 0 || reason.Kinds[0] != '[' {
			t.Errorf("%s: kinds = %s", reason.ID, reason.Kinds)
		}
	}
}
