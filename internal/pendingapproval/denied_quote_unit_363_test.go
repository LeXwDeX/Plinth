package pendingapproval

import (
	"context"
	"strings"
	"testing"
	"unicode"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

type quoteGateway struct {
	offering generation.Offering
	prepared generation.PreparedInput
}

func (g quoteGateway) Offerings(generation.Capability) []generation.Offering {
	return []generation.Offering{g.offering}
}
func (g quoteGateway) OfferingAvailable(generation.OfferingID) bool { return true }
func (g quoteGateway) GetPreparedInput(context.Context, generation.OwnerID, generation.PreparedInputID) (generation.PreparedInput, error) {
	return g.prepared, nil
}
func (g quoteGateway) SubmitPrepared(context.Context, generation.SubmitPreparedCommand) (generation.Accepted, error) {
	return generation.Accepted{}, nil
}
func (g quoteGateway) Get(context.Context, generation.OwnerID, generation.TaskID) (generation.Task, error) {
	return generation.Task{}, nil
}

// #363, #870: the denial of a native-quote step names the model (Schema copy,
// translated), says the step was not run and how to continue in at most two
// sentences, and repeats none of the frozen amounts, the unit label or the fee
// items: the approval card already showed them.
func TestDeniedNativeExtraRepeatsNoQuoteDetail(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(product.Application())
	if err != nil {
		t.Fatal(err)
	}
	const unit = "火山方舟 Seedream"
	quote := &generation.NativeQuote{Version: 1, Unit: "jimeng.credit", UnitLabel: unit,
		BaseAmount: "10", ExtraAmount: "5", TotalAmount: "15",
		Components: []schemacontract.NativeCharge{{ID: "standard_texture", Label: "标准纹理", Amount: "5"}}}
	gateway := quoteGateway{
		offering: generation.Offering{ID: "fake/offering", Revision: "rev-a", Capability: generation.TextTo3D, ModelName: "Fake Model"},
		prepared: generation.PreparedInput{Capability: generation.TextTo3D, OfferingID: "fake/offering", OfferingRevision: "rev-a", NativeQuote: quote},
	}
	service := &Service{gateway: gateway, texts: texts, schema: product.Application().Chat}
	operation := generationtool.Operation{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
		OfferingID: "fake/offering", OfferingRevision: "rev-a", PreparedInputID: "prepared-a"}

	for _, locale := range []string{"zh", "en"} {
		content, ok := service.deniedExtraCredits(catalog.WithLocale(context.Background(), locale), operation)
		if !ok {
			t.Fatalf("%s: native extra denial not produced", locale)
		}
		if !strings.Contains(content, "Fake Model") {
			t.Fatalf("%s: denial does not name the model: %q", locale, content)
		}
		for _, banned := range []string{unit, "Jimeng", "标准纹理", "Standard texture", "基础金额", "合计", "base amount", "total of"} {
			if strings.Contains(content, banned) {
				t.Fatalf("%s: denial repeats %q: %q", locale, banned, content)
			}
		}
		sentences := strings.Count(content, "。") + strings.Count(content, ".")
		if strings.ContainsFunc(content, unicode.IsDigit) || strings.ContainsAny(content, "{}") || sentences < 1 || sentences > 2 {
			t.Fatalf("%s: denial must be one or two sentences without amounts or fields: %q", locale, content)
		}
	}
	if quote.UnitLabel != unit || quote.Components[0].Label != "标准纹理" {
		t.Fatalf("denial changed the frozen quote: %+v", quote)
	}
}
