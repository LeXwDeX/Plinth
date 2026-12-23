package chat_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1081: the submitted list says what all its steps would cost, per unit, before
// any of them runs. A step without a usable quote is named, not guessed, and a
// custom Catalog without the new wording still gets the plain reply.
func TestProposeAssetListEstimatesTheWholeList1081(t *testing.T) {
	arguments := `{"title":"骑士与剑","items":[
		{"kind":"character","name":"Knight","description":"red coat"},
		{"kind":"prop","name":"Sword","description":"blade"},
		{"kind":"prop","name":"Shield","description":"round"}]}`
	propose := func(t *testing.T, withWording bool) (map[string]any, string) {
		t.Helper()
		schema := defaultAssetListSchema(t)
		if !withWording {
			schema.Messages.ProposedEstimate, schema.Messages.ProposedUnpriced = "", ""
		}
		step := 0
		offerings := []string{"meshy/meshy-7.1/text-to-3d", "meshy/processing/convert", "gemini/gemini-nano-banana-3/text-to-image"}
		service := newAssetListProposalService(t, newAssetListRepo(), schema, func(config *assetlist.Config) {
			config.ResolveStep = func(capability string) (assetlist.RouteStep, error) {
				id := offerings[step%len(offerings)]
				step++
				return assetlist.RouteStep{Capability: capability, OfferingID: id, Available: true}, nil
			}
			config.ResolveStepFor = nil
		})
		product := loadShippedCatalog1081(t)
		service.SetProductionPlans(chat.ProductionPlanPolicy{
			Budget:    shippedBudgetSchema(t),
			Offerings: func() []generation.Offering { return product },
			Store:     &recordingProductionPlans{},
		})
		result, err := service.ProposeAssetList(context.Background(), assetListCommand(arguments))
		if err != nil || result.Error != "" {
			t.Fatalf("proposal = %+v, %v", result, err)
		}
		var content map[string]any
		if err := json.Unmarshal([]byte(result.AgentContent), &content); err != nil {
			t.Fatal(err)
		}
		message, _ := content["message"].(string)
		return content, message
	}

	content, message := propose(t, true)
	totals, _ := content["price_totals"].([]any)
	if len(totals) != 1 || content["unpriced_step_count"] != float64(1) {
		t.Fatalf("content = %v, want one Meshy total and one unpriced step", content)
	}
	total := totals[0].(map[string]any)
	if total["unit"] != "meshy.credit" || total["amount"] == "" {
		t.Fatalf("total = %v", total)
	}
	if want := total["amount"].(string) + " Meshy credits"; !strings.Contains(message, want) || !strings.Contains(message, "1 步") ||
		strings.Contains(message, "{") {
		t.Fatalf("message %q does not state %q and the unpriced step", message, want)
	}

	content, message = propose(t, false)
	if content["price_totals"] == nil || strings.Contains(message, "Meshy credits") {
		t.Fatalf("without the wording: %v", content)
	}
}

func loadShippedCatalog1081(t *testing.T) []generation.Offering {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	return product.List("")
}
