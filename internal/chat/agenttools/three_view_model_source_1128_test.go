package agenttools

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// Without a generation executor the three-view tool reads the workspace's
// selected model. That value is "the person's explicit choice" only when the
// session holds the explicit lock for it; the selector's default value is
// reported as a default (#1128). A lock that names no usable Offering is
// refused, not replaced by the selector's value (#1156).
func TestThreeViewFallbackModelSourceFollowsTheExplicitLock(t *testing.T) {
	executor := &Executor{skillOfferings: referenceSelectionOfferings{}}
	base := chat.TurnOptions{CreativeDomain: "image", AIModel: "selected-image-model"}
	locked := base
	locked.ExplicitModelImage = "selected-image-model"
	otherLock := base
	otherLock.ExplicitModelImage = "another-model"
	for name, c := range map[string]struct {
		options chat.TurnOptions
		source  string // empty: refused, no Offering
	}{
		"selector default shown, no lock":     {base, "default"},
		"explicit lock on the same model":     {locked, "user"},
		"lock on a model no Offering carries": {otherLock, ""},
	} {
		t.Run(name, func(t *testing.T) {
			offering, use := executor.threeViewModel(chat.ToolCommand{Options: c.options})
			if c.source == "" {
				if offering.ID != "" || use != nil {
					t.Fatalf("offering=%q use=%+v, want a refusal", offering.ID, use)
				}
				return
			}
			if offering.ID != "selected-image-offering" || use == nil || use.Source != c.source {
				t.Fatalf("offering=%q use=%+v, want source %q", offering.ID, use, c.source)
			}
		})
	}
	if offering, use := executor.threeViewModel(chat.ToolCommand{Options: chat.TurnOptions{CreativeDomain: "image"}}); offering.ID != "" || use != nil {
		t.Fatalf("no selected model: %q %+v", offering.ID, use)
	}
}

// providerModelOfferings declares a provider, so the "provider/model" pair the
// Catalog also shows can name the Offering (#1133).
type providerModelOfferings struct{}

func (providerModelOfferings) Offerings(generation.Capability) []generation.Offering {
	return []generation.Offering{{ID: "selected-image-offering", ProviderID: "acme", ModelID: "selected-image-model", Enabled: true}}
}
func (providerModelOfferings) OfferingAvailable(generation.OfferingID) bool { return true }

// The selector value and the lock may each name the model as "provider/model";
// both are matched by chat.ModelNameMatches, so the lock still marks it user.
func TestThreeViewFallbackModelSourceMatchesProviderModelNames(t *testing.T) {
	executor := &Executor{skillOfferings: providerModelOfferings{}}
	for name, c := range map[string]struct {
		selected, lock, source string // source empty: the lock is refused
	}{
		"selector and lock in provider/model form": {"acme/selected-image-model", "acme/selected-image-model", "user"},
		"selector provider/model, lock model id":   {"acme/selected-image-model", "selected-image-model", "user"},
		"selector model id, lock provider/model":   {"selected-image-model", "acme/selected-image-model", "user"},
		"selector provider/model, no lock":         {"acme/selected-image-model", "", "default"},
		"lock names another provider":              {"acme/selected-image-model", "other/selected-image-model", ""},
	} {
		t.Run(name, func(t *testing.T) {
			options := chat.TurnOptions{CreativeDomain: "image", AIModel: c.selected, ExplicitModelImage: c.lock}
			offering, use := executor.threeViewModel(chat.ToolCommand{Options: options})
			if c.source == "" {
				if offering.ID != "" || use != nil {
					t.Fatalf("offering=%q use=%+v, want a refusal", offering.ID, use)
				}
				return
			}
			if offering.ID != "selected-image-offering" || use == nil || use.Source != c.source {
				t.Fatalf("offering=%q use=%+v, want source %q", offering.ID, use, c.source)
			}
		})
	}
}

// twoModelOfferings has a selector model and a second one the person can lock;
// that second one is unavailable when otherUnavailable is set.
type twoModelOfferings struct{ otherUnavailable bool }

func (twoModelOfferings) Offerings(generation.Capability) []generation.Offering {
	return []generation.Offering{
		{ID: "selected-image-offering", ProviderID: "acme", ModelID: "selected-image-model", Enabled: true},
		{ID: "locked-image-offering", ProviderID: "acme", ModelID: "locked-image-model", Enabled: true},
	}
}
func (o twoModelOfferings) OfferingAvailable(id generation.OfferingID) bool {
	return !(o.otherUnavailable && id == "locked-image-offering")
}

// The fallback path resolves the person's explicit lock first, as the
// generation tool's choice does (#1133): a lock on another model runs that
// model and is the person's own choice, "provider/model" included. A lock that
// names no usable Offering (unknown, disabled or unavailable) is refused with
// no Offering, as chat.ResolveModel refuses it as unavailable; the selector's
// value does not stand in for it (#1156).
func TestThreeViewFallbackModelLockOutranksTheSelectorValue(t *testing.T) {
	for name, c := range map[string]struct {
		offerings twoModelOfferings
		lock      string
		wantID    generation.OfferingID // empty: refused
		source    string
	}{
		"lock on another model":                     {twoModelOfferings{}, "locked-image-model", "locked-image-offering", "user"},
		"lock as provider/model":                    {twoModelOfferings{}, "acme/locked-image-model", "locked-image-offering", "user"},
		"lock as offering id":                       {twoModelOfferings{}, "locked-image-offering", "locked-image-offering", "user"},
		"lock names nothing in the list is refused": {twoModelOfferings{}, "unknown-model", "", ""},
		"locked model is not available is refused":  {twoModelOfferings{otherUnavailable: true}, "locked-image-model", "", ""},
		"no lock keeps the selector value":          {twoModelOfferings{}, "", "selected-image-offering", "default"},
	} {
		t.Run(name, func(t *testing.T) {
			executor := &Executor{skillOfferings: c.offerings}
			options := chat.TurnOptions{CreativeDomain: "image", AIModel: "selected-image-model", ExplicitModelImage: c.lock}
			offering, use := executor.threeViewModel(chat.ToolCommand{Options: options})
			if c.wantID == "" {
				if offering.ID != "" || use != nil {
					t.Fatalf("offering=%q use=%+v, want a refusal", offering.ID, use)
				}
				return
			}
			if offering.ID != c.wantID || use == nil || use.Source != c.source {
				t.Fatalf("offering=%q use=%+v, want %q with source %q", offering.ID, use, c.wantID, c.source)
			}
		})
	}
}

// A turn plan freezes the lock as it applies to image-to-image, as the
// generation tool reads it (planModelLock): a session lock on another
// capability's model is not this step's lock, so it is neither refused nor
// run; the plan's own lock is (#1156).
func TestThreeViewFallbackModelReadsThePlanLock(t *testing.T) {
	executor := &Executor{skillOfferings: twoModelOfferings{}}
	plan := func(lock string) *chat.TurnPlan {
		return &chat.TurnPlan{Domains: []chat.TurnPlanDomain{{Domain: "image", Capability: string(generation.ImageToImage), Lock: lock}}}
	}
	for name, c := range map[string]struct {
		plan   *chat.TurnPlan
		wantID generation.OfferingID
		source string
	}{
		"plan drops a lock of another capability": {plan(""), "selected-image-offering", "default"},
		"plan keeps the lock for the capability":  {plan("locked-image-model"), "locked-image-offering", "user"},
		"no plan reads the session lock":          {nil, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			options := chat.TurnOptions{CreativeDomain: "image", AIModel: "selected-image-model",
				ExplicitModelImage: "text-only-model", TurnPlan: c.plan}
			offering, use := executor.threeViewModel(chat.ToolCommand{Options: options})
			if c.wantID == "" {
				if offering.ID != "" || use != nil {
					t.Fatalf("offering=%q use=%+v, want a refusal", offering.ID, use)
				}
				return
			}
			if offering.ID != c.wantID || use == nil || use.Source != c.source {
				t.Fatalf("offering=%q use=%+v, want %q with source %q", offering.ID, use, c.wantID, c.source)
			}
		})
	}
}
