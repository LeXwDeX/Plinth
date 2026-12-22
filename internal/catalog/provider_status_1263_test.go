package catalog

import "testing"

func TestProviderStatusIsOptionalAndValidated1263(t *testing.T) {
	t.Parallel()
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	policy := *application.ProviderStatus
	if policy.WindowSeconds != 600 || policy.MinimumSamples != 5 || policy.FailureRatePercent != 30 {
		t.Fatalf("default policy = %+v", policy)
	}
	// A Catalog from before the section declares neither part.
	older := application
	older.ProviderStatus, older.Runtime.HTTP.Routes.ProviderStatus = nil, ""
	if err := ValidateApplicationSchema(older); err != nil {
		t.Fatalf("a Catalog without the section: %v", err)
	}
	if older.Public().ProviderStatus != nil {
		t.Fatal("the section is projected although it is not declared")
	}
	for name, mutate := range map[string]func(*ApplicationSchema){
		"route without section": func(a *ApplicationSchema) { a.ProviderStatus = nil },
		"section without route": func(a *ApplicationSchema) { a.Runtime.HTTP.Routes.ProviderStatus = "" },
		"no window":             func(a *ApplicationSchema) { a.ProviderStatus.WindowSeconds = 0 },
		"no sample":             func(a *ApplicationSchema) { a.ProviderStatus.MinimumSamples = 0 },
		"rate over 100":         func(a *ApplicationSchema) { a.ProviderStatus.FailureRatePercent = 101 },
		"cache over window":     func(a *ApplicationSchema) { a.ProviderStatus.CacheSeconds = 601 },
		"no timeout":            func(a *ApplicationSchema) { a.ProviderStatus.ReadTimeoutSeconds = 0 },
		"closed faster than open": func(a *ApplicationSchema) {
			a.ProviderStatus.RefreshMilliseconds = a.ProviderStatus.OpenRefreshMilliseconds - 1
		},
	} {
		broken, section := application, policy
		broken.ProviderStatus = &section
		mutate(&broken)
		if err := ValidateApplicationSchema(broken); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
