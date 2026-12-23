package catalog_test

import (
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1215: Tripo's connection declares one budget for failed tasks with a
// transient code; its Offerings freeze the public half, no other Provider's do.
func TestFailedTaskRetryIsFrozenOnTripoOfferingsOnly(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	tripo := 0
	for _, raw := range defaultCatalogDocument(t)["offerings"].([]any) {
		offering, ok := product.Get(schema.OfferingID(raw.(map[string]any)["id"].(string)))
		if !ok {
			t.Fatalf("missing offering %v", raw.(map[string]any)["id"])
		}
		policy := offering.FailedJobRetry
		if offering.AdapterKey != "tripo.v3" {
			if policy != nil {
				t.Errorf("%s declares %+v", offering.ID, policy)
			}
			continue
		}
		tripo++
		if policy == nil || policy.MaxRetries != 1 || policy.InitialBackoff != time.Second || policy.MaxBackoff != 32*time.Second {
			t.Errorf("%s = %+v, want one retry after 1s", offering.ID, policy)
		}
	}
	if tripo == 0 {
		t.Fatal("no tripo offering found")
	}
	for _, connection := range product.Application().Runtime.ProviderConnections {
		if connection.AdapterKey != "tripo.v3" {
			continue
		}
		// #1329: one of the 5 may follow a child that reports a charge.
		if policy := connection.ErrorMapping.FailedTaskRetry; policy.PrivateMaxRetries != 5 || policy.PrivateMaxChargedRetries != 1 {
			t.Errorf("private budget = %+v, want the 5 resends conversions had, one of them after a charge", policy)
		}
	}
}

func TestFailedTaskRetryDeclarations(t *testing.T) {
	tripoMapping := func(document map[string]any) map[string]any {
		return connectionMap(t, document, "tripo")["error_mapping"].(map[string]any)
	}
	zero := defaultCatalogDocument(t)
	tripoMapping(zero)["failed_task_retry"].(map[string]any)["max_retries"] = 0
	product, err := loadDocument(t, zero)
	if err != nil {
		t.Fatal(err)
	}
	if offering, _ := product.Get("tripo/tripo-v3.1-full/text-to-3d"); offering.FailedJobRetry != nil {
		t.Fatalf("a budget of zero froze %+v", offering.FailedJobRetry)
	}
	// A custom Catalog from before the declaration still loads, and sends no
	// public job again.
	missing := defaultCatalogDocument(t)
	delete(tripoMapping(missing), "failed_task_retry")
	if product, err = loadDocument(t, missing); err != nil {
		t.Fatal(err)
	}
	if offering, _ := product.Get("tripo/tripo-v3.1-full/text-to-3d"); offering.FailedJobRetry != nil {
		t.Fatalf("a Catalog without the declaration froze %+v", offering.FailedJobRetry)
	}
	// #1329: without the charged budget a Catalog still loads, and a child that
	// reports a charge is not sent again.
	uncharged := defaultCatalogDocument(t)
	delete(tripoMapping(uncharged)["failed_task_retry"].(map[string]any), "private_max_charged_retries")
	if _, err = loadDocument(t, uncharged); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(mapping map[string]any){
		"charged over the private budget": func(mapping map[string]any) {
			mapping["failed_task_retry"].(map[string]any)["private_max_charged_retries"] = 6
		},
		"charged negative": func(mapping map[string]any) {
			mapping["failed_task_retry"].(map[string]any)["private_max_charged_retries"] = -1
		},
		"without a code":   func(mapping map[string]any) { delete(mapping, "task_error_code_map") },
		"negative":         func(mapping map[string]any) { mapping["failed_task_retry"].(map[string]any)["max_retries"] = -1 },
		"over the ceiling": func(mapping map[string]any) { mapping["failed_task_retry"].(map[string]any)["private_max_retries"] = 6 },
		"no wait": func(mapping map[string]any) {
			mapping["failed_task_retry"].(map[string]any)["initial_backoff_seconds"] = 0
		},
		"no status": func(mapping map[string]any) { mapping["failed_task_retry"].(map[string]any)["statuses"] = []any{} },
		"live status": func(mapping map[string]any) {
			mapping["failed_task_retry"].(map[string]any)["statuses"] = []any{"running"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			document := defaultCatalogDocument(t)
			change(tripoMapping(document))
			if _, err := loadDocument(t, document); err == nil || !strings.Contains(err.Error(), "failed_task_retry") {
				t.Fatalf("err = %v, want failed_task_retry refused", err)
			}
		})
	}
}
