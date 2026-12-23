package catalog

import (
	"maps"
	"slices"
	"strings"
	"testing"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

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
		"unknown failure class": func(a *ApplicationSchema) {
			a.ProviderStatus.UserFailureClasses = []schemacontract.FailureClass{"refused"}
		},
		"repeated failure class": func(a *ApplicationSchema) {
			a.ProviderStatus.UserFailureClasses = []schemacontract.FailureClass{"invalid_input", "invalid_input"}
		},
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

// #1289: which failures the person's own request causes is declared, and a
// Catalog from before the field stays valid.
func TestProviderStatusDeclaresUserFailureClasses1289(t *testing.T) {
	t.Parallel()
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	want := []schemacontract.FailureClass{schemacontract.FailureInvalidInput, schemacontract.FailureContentRejected, schemacontract.FailureSourceExpired}
	if got := application.ProviderStatus.UserFailureClasses; !slices.Equal(got, want) {
		t.Fatalf("user_failure_classes = %v, want %v", got, want)
	}
	section := *application.ProviderStatus
	section.UserFailureClasses = nil
	application.ProviderStatus = &section
	if err := ValidateApplicationSchema(application); err != nil {
		t.Fatalf("a Catalog without the field: %v", err)
	}
}

// #1289: a Catalog that declares the section but leaves out one of its texts is
// refused by name, instead of showing a blank; without the section none is asked for.
func TestProviderStatusNeedsItsTexts1289(t *testing.T) {
	t.Parallel()
	const prefix = "ui.workspace.provider_status."
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	application.Localization = nil // only the default copy is under test
	texts := application.Content.Messages
	var declared []string
	for key := range texts {
		if name, ok := strings.CutPrefix(key, prefix); ok {
			declared = append(declared, name)
		}
	}
	if got, want := slices.Sorted(slices.Values(declared)), slices.Sorted(slices.Values(providerStatusMessages)); !slices.Equal(got, want) {
		t.Fatalf("the default Catalog declares %v, the validation asks for %v", got, want)
	}
	for _, name := range providerStatusMessages {
		broken := application
		broken.Content.Messages = maps.Clone(texts)
		delete(broken.Content.Messages, prefix+name)
		if err := validateProviderStatus(broken); err == nil || !strings.Contains(err.Error(), prefix+name) {
			t.Errorf("without %s: err = %v", name, err)
		}
		broken.ProviderStatus, broken.Runtime.HTTP.Routes.ProviderStatus = nil, ""
		if err := validateProviderStatus(broken); err != nil {
			t.Errorf("without the section and %s: %v", name, err)
		}
	}
}
