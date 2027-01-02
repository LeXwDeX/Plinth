package catalog_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

func TestHelpRouteIsOptionalAndItsOwnPage(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for help, valid := range map[string]bool{"/help": true, "": true, "help": false, "//evil.test": false, "/": false, "/login": false, "/account": false} {
		application := product.Application()
		application.Runtime.Frontend.ClientRoutes.Help = help
		if err := catalog.ValidateApplicationSchema(application); (err == nil) != valid {
			t.Errorf("help %q: err = %v, want valid %v", help, err, valid)
		}
	}
}
