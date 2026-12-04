package catalog_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func TestJimengOfferingsDeclareUpstreamAssetHosts(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const want = "ark-content-generation-v2-cn-beijing.tos-cn-beijing.volces.com"
	// The retired Seedream 4.5 Offerings (#840) and the enabled Seedream 5.5 ones.
	for _, id := range []string{
		"jimeng/seedream-4-5/text-to-image", "jimeng/seedream-4-5/image-to-image",
		"jimeng/seedream-5-5/text-to-image", "jimeng/seedream-5-5/image-to-image",
	} {
		o, ok := c.Get(generation.OfferingID(id))
		if !ok {
			t.Fatal(id)
		}
		found := false
		for _, host := range o.AssetHosts {
			if host == want {
				found = true
			}
		}
		if !found {
			t.Fatalf(
				"%s asset_hosts missing %s: %v",
				id,
				want,
				o.AssetHosts,
			)
		}
	}
}
