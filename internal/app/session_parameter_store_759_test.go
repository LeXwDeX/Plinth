package app

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
)

// #759: the session parameter store runs with the bounds the Product Schema
// declares, not with a constant compiled into the store.
func TestParameterStoreUsesTheSchemaBounds(t *testing.T) {
	t.Parallel()
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	config := loaded.Application().Chat.SessionParameters
	config.StoreMaxRows, config.StoreMaxBytes = config.StoreMaxRows+7, config.StoreMaxBytes+11
	store := agentparams.NewPersistentParameterStore(nil, nil)
	configureParameterStore(store, config, loaded)
	if rows, bytes := store.Limits(); rows != config.StoreMaxRows || bytes != config.StoreMaxBytes {
		t.Fatalf("store bounds %d rows, %d bytes; Schema declares %d, %d", rows, bytes, config.StoreMaxRows, config.StoreMaxBytes)
	}
}
