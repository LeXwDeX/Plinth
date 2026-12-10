package tripo_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/tripo"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	tripov3 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/tripo/v3"
)

// tripoFakeRecorder forwards to the Tripo v3 fake and keeps what the adapter sent
// on the private upload-then-create path: the file token the fake issued for each
// POST /files upload and the JSON body of every other POST by its path under the
// fake's prefix, so a test can tell the create carries the token of its own upload.
type tripoFakeRecorder struct {
	mu     sync.Mutex
	tokens []string
	posts  map[string][]map[string]any
	server *httptest.Server
}

func newTripoFakeRecorder(t *testing.T) *tripoFakeRecorder {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, tripov3.Version())
	if err != nil {
		t.Fatal(err)
	}
	recorder := &tripoFakeRecorder{posts: map[string][]map[string]any{}}
	recorder.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, tripov3.Prefix)
		if r.Method == http.MethodPost && path == "/files" {
			response := httptest.NewRecorder()
			fake.ServeHTTP(response, r)
			var envelope struct {
				Data struct {
					FileToken string `json:"file_token"`
				} `json:"data"`
			}
			_ = json.Unmarshal(response.Body.Bytes(), &envelope)
			recorder.mu.Lock()
			recorder.tokens = append(recorder.tokens, envelope.Data.FileToken)
			recorder.mu.Unlock()
			for key, values := range response.Header() {
				w.Header()[key] = values
			}
			w.WriteHeader(response.Code)
			_, _ = w.Write(response.Body.Bytes())
			return
		}
		if r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			recorder.mu.Lock()
			recorder.posts[path] = append(recorder.posts[path], body)
			recorder.mu.Unlock()
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(recorder.server.Close)
	return recorder
}

// adapter is the adapter under test, reading the source asset from inputs.
func (r *tripoFakeRecorder) adapter(t *testing.T, inputs generation.InputAssetResolver) *tripo.Adapter {
	t.Helper()
	errorMapping, statusMapping := declaredTripoMappings(t)
	adapter, err := tripo.New(tripo.Config{
		BaseURL: r.server.URL + tripov3.Prefix, APIKey: "fixture-key", HTTPClient: r.server.Client(), AllowHTTPAssets: true,
		InputAssets: inputs, ErrorMapping: errorMapping, StatusMapping: statusMapping,
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

// sent answers the file tokens the fake issued so far and the bodies POSTed on path.
func (r *tripoFakeRecorder) sent(path string) (tokens []string, bodies []map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.tokens...), append([]map[string]any(nil), r.posts[path]...)
}

// #626: the uploaded-GLB conversion is priced natively (a flat tripo.credit 5)
// and carries no legacy cost declaration. A task frozen before that still carries
// the cost declaration (uploadedConversionOffering) and runs the same wire.
func TestUploadedConversionRunsOnANativePriceWithoutALegacyCost626(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("tripo/format-conversion/uploaded-glb-to-stl")
	if !ok || offering.NativePricing == nil || offering.Cost != nil {
		t.Fatalf("default offering = %+v", offering)
	}
	// The fixture supplies the frozen request and the source bytes; the adapter runs against the Tripo v3 fake.
	f := uploadedConversionFixtureFor(t, offering, "")
	upstream := newTripoFakeRecorder(t)
	f.adapter = upstream.adapter(t, f.inputs)
	prepared, err := f.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), &recordingCheckpointer{}), f.request)
	if tokens, _ := upstream.sent("/models/convert"); err != nil || len(tokens) != 1 || tokens[0] == "" {
		t.Fatalf("upload failed: %v (issued tokens %v)", err, tokens)
	}
	accepted, err := uploadedResume(t, f, prepared.Opaque, &recordingCheckpointer{})
	tokens, converts := upstream.sent("/models/convert")
	if err != nil || accepted.Job == nil || len(tokens) != 1 || len(converts) != 1 {
		t.Fatalf("conversion not accepted: %#v %v (tokens %v converts %v)", accepted, err, tokens, converts)
	}
	if converts[0]["input"] != tokens[0] || converts[0]["format"] != "STL" || len(converts[0]) != 2 {
		t.Fatalf("conversion body = %#v", converts[0])
	}
}

// An Offering that declares neither a native price nor a legacy cost is
// refused before any byte is read or sent (fail closed: the amount is unknown).
func TestUploadedConversionWithoutAnyPriceDeclarationSendsNothing626(t *testing.T) {
	offering := uploadedConversionOffering()
	offering.Cost = nil
	f := uploadedConversionFixtureFor(t, offering, "")
	cp := &recordingCheckpointer{}
	if _, err := f.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), cp), f.request); err == nil {
		t.Fatal("an unpriced conversion was accepted")
	}
	if f.inputs.opens.Load() != 0 || f.uploads.Load() != 0 || f.converts.Load() != 0 || cp.count() != 0 {
		t.Fatal("an unpriced conversion read or sent the source")
	}
}

// A different format on a natively priced Offering is still rejected: the fixed
// select, not the legacy cost declaration, pins STL.
func TestUploadedConversionNativePriceStillPinsTheFixedFormat626(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("tripo/format-conversion/uploaded-glb-to-stl")
	if !ok || offering.NativePricing == nil {
		t.Fatalf("default offering = %+v", offering)
	}
	f := uploadedConversionFixtureFor(t, offering, "")
	f.request.Input = json.RawMessage(`{"source_asset":"owned-upload","format":"obj"}`)
	cp := &recordingCheckpointer{}
	if _, err := f.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), cp), f.request); err == nil ||
		f.inputs.opens.Load() != 0 || f.uploads.Load() != 0 || f.converts.Load() != 0 || cp.count() != 0 {
		t.Fatalf("a non-STL request was dispatched (%v)", err)
	}
}

// The fixed format must also be among the select's declared options, as the
// legacy planner required (conversionFormatDeclared); otherwise nothing is sent.
func TestUploadedConversionNativePriceRequiresADeclaredOption626(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("tripo/format-conversion/uploaded-glb-to-stl")
	if !ok || offering.NativePricing == nil {
		t.Fatalf("default offering = %+v", offering)
	}
	parameters := append([]generation.Parameter(nil), offering.Parameters...)
	for i := range parameters {
		if parameters[i].Name == "format" {
			parameters[i].Options = nil
		}
	}
	offering.Parameters = parameters
	f := uploadedConversionFixtureFor(t, offering, "")
	cp := &recordingCheckpointer{}
	if _, err := f.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), cp), f.request); err == nil ||
		f.inputs.opens.Load() != 0 || f.uploads.Load() != 0 || f.converts.Load() != 0 || cp.count() != 0 {
		t.Fatalf("a format outside the declared options was dispatched (%v)", err)
	}
	var provider *generation.ProviderError
	if _, err := f.adapter.Start(context.Background(), f.request); !errors.As(err, &provider) || provider.Failure == nil ||
		provider.Failure.Class != generation.FailureRejected || provider.Failure.Retryable {
		t.Fatalf("err = %v, want the legacy planner's non-retryable rejection", err)
	}
}
