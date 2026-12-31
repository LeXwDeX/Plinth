package webui_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/transport/webui"
)

// The user guide (#1470) is a page of its own when the Catalog declares it, and unknown to the host when it does not.
func TestHostServesHelpPageOnlyWhenDeclared(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		help string
		want int
	}{{"/help", http.StatusOK}, {"", http.StatusNotFound}} {
		application := product.Application()
		application.Runtime.Frontend.ClientRoutes.Help = test.help
		handler, err := webui.New(webui.Config{
			Assets:      fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(`<html><body>{{.Title}}</body></html>`)}},
			Application: application,
			API:         http.NotFoundHandler(),
		})
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/help?chapter=03-image-2d", nil))
		if response.Code != test.want {
			t.Fatalf("help %q: status = %d, want %d", test.help, response.Code, test.want)
		}
	}
}
