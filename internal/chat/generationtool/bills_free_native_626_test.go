package generationtool

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #626 declares the free checks (Meshy printability analysis, Tripo rig check) as a native price of 0. They
// bill nothing, so the "which model do you want" confirmation that guards a paid step must not stop them (#700).
func TestAFreeNativePriceIsNotABillingStep(t *testing.T) {
	t.Parallel()
	native := func(base string, components ...schema.NativePriceComponent) generation.Offering {
		return generation.Offering{NativePricing: &schema.NativePricing{
			Version: 1, Unit: "tripo.credit", UnitLabel: "Tripo credits", BaseAmount: base, Components: components}}
	}
	for name, test := range map[string]struct {
		offering generation.Offering
		want     bool
	}{
		"free native price":                 {native("0"), false},
		"paid native price":                 {native("25"), true},
		"free base with a priced component": {native("0", schema.NativePriceComponent{ID: "x", Label: "x", Amount: "5"}), true},
		"legacy credits":                    {generation.Offering{EstimatedCredits: 5}, true},
		"legacy free":                       {generation.Offering{}, false},
		"legacy cost declaration":           {generation.Offering{Cost: &schema.CostDeclaration{}}, true},
	} {
		if got := bills(test.offering); got != test.want {
			t.Errorf("%s: bills = %v, want %v", name, got, test.want)
		}
	}
}
