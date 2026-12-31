package tripo

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/upstreampool"
)

// Every conversion of the shipped Tripo connection queues through the pool the
// upstream counts it in, whatever job it converts (#1439): before the Task
// succeeds, after it, as the export of a processing step and as a public Task.
// A connection that names no conversion pool keeps the Offering's own.
func TestEveryConversionQueuesThroughModelProcessing1439(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	var connection catalog.ProviderConnectionSchema
	for _, declared := range product.Application().Runtime.ProviderConnections {
		if declared.AdapterKey == "tripo.v3" {
			connection = declared
		}
	}
	var routes []generation.Offering
	for _, offering := range product.List("") {
		if offering.AdapterKey == "tripo.v3" {
			routes = append(routes, offering)
		}
	}
	build := func(conversionPool string) (*Adapter, *upstreampool.Manager) {
		pool := upstreampool.New(upstreampool.Options{})
		for name, declared := range connection.Concurrency.Pools {
			pool.Register("tripo.v3", name, upstreampool.PoolConfig{Limit: declared.Default})
		}
		adapter, err := New(Config{BaseURL: "https://openapi.tripo3d.ai/v3", APIKey: "tripo-key", OfferingRoutes: routes,
			Pool: pool, ConversionPoolID: conversionPool})
		if err != nil {
			t.Fatal(err)
		}
		return adapter, pool
	}
	adapter, pool := build(connection.Concurrency.ConversionPool)
	custom, _ := build("")
	paths := map[string]int{}
	for _, offering := range routes {
		options, err := adapter.optionsFor(offering)
		if err != nil {
			t.Fatal(err)
		}
		if options.ConvertEndpoint == "" && offering.Capability != generation.FormatConversion {
			continue
		}
		switch {
		case offering.Capability == generation.FormatConversion:
			paths["public"]++
		case offering.Capability == generation.TextTo3D || offering.Capability == generation.ImageTo3D:
			paths["generation"]++
		default:
			paths["processing"]++
		}
		if got := adapter.poolIDFor(offering); got != TripoPoolName || !adapter.poolEnabled(offering) {
			t.Errorf("%s converts through pool %q, want %q", offering.ID, got, TripoPoolName)
		}
		if got := custom.poolIDFor(offering); got != options.Pool {
			t.Errorf("%s without a conversion pool uses %q, want its own %q", offering.ID, got, options.Pool)
		}
		adapter.readoptPool(offering, generation.AttemptID(offering.ID))
	}
	total := 0
	for _, stats := range pool.Stats().Pools {
		if stats.Pool != TripoPoolName && stats.Held != 0 {
			t.Errorf("pool %s holds %d conversions", stats.Pool, stats.Held)
		}
		total += stats.Held
	}
	if paths["public"] == 0 || paths["processing"] == 0 || paths["generation"] == 0 || total != paths["public"]+paths["processing"]+paths["generation"] {
		t.Fatalf("paths = %v, held %d", paths, total)
	}
}
