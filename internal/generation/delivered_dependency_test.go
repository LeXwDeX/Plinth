package generation_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	meshyopenapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
)

// Exercise the real one-call Text to 3D HTTP (#835), durable checkpoints,
// materialization, preparation, grant binding, and downstream HTTP with the
// default Catalog. The upstream is the shared Meshy fake (create validation,
// task states and artifacts come from it); the test only records the POST
// bodies. The dependency's remote ID is the single source task.
func TestDeliveredMeshyDependencyFullKernelWire(t *testing.T) {
	ctx := context.Background()
	fake, err := fakeupstream.New(fakeupstream.Config{}, meshyopenapiv1.Version(), meshyopenapiv2.Version())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	posts := map[string][]map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Error(err)
			}
			mu.Lock()
			posts[r.URL.Path] = append(posts[r.URL.Path], body)
			mu.Unlock()
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	config := meshy.Config{BaseURL: server.URL + "/meshy", APIKey: "test", HTTPClient: server.Client(), AllowHTTPAssets: true}
	for _, connection := range c.Application().Runtime.ProviderConnections {
		if connection.AdapterKey == "meshy.v2" {
			config.StatusMapping = connection.StatusMapping
			config.ErrorMapping = connection.ErrorMapping
		}
	}
	adapter, err := meshy.New(config)
	if err != nil {
		t.Fatal(err)
	}
	h := newConfiguredHarness(t, adapter, nil, func(d *generation.Dependencies) {
		registry := providers.NewRegistry()
		if err := registry.Register("meshy.v2", adapter); err != nil {
			t.Fatal(err)
		}
		d.Providers = registry // No lifecycle or resolver fixture wrapper.
		d.Catalog = dependencyLocalCatalog{d.Catalog}
	})
	source, err := h.submitApproved(t, ctx, generation.SubmitCommand{OwnerID: "owner-a", Capability: generation.TextTo3D, OfferingID: "meshy/meshy-7.1/text-to-3d", Input: json.RawMessage(`{"prompt":"a humanoid"}`)})
	if err != nil {
		t.Fatal(err)
	}
	delivered := h.runUntilTerminal(t, "owner-a", source.TaskID)
	if delivered.State != generation.TaskSucceeded {
		t.Fatalf("source state=%s failure=%#v", delivered.State, delivered.Failure)
	}
	before, err := h.repository.Load(ctx, source.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	sourceRemote := before.CurrentAttempt.UpstreamJob.RemoteID
	if sourceRemote == "" || strings.Contains(string(before.CurrentAttempt.Opaque), "refine") {
		t.Fatalf("source attempt=%#v", before.CurrentAttempt)
	}
	mu.Lock()
	oneCall := posts["/meshy/openapi/v2/text-to-3d"]
	mu.Unlock()
	if len(oneCall) != 1 {
		t.Fatalf("one-call creates=%#v", oneCall)
	}
	if _, ok := oneCall[0]["mode"]; ok || oneCall[0]["preview_task_id"] != nil || oneCall[0]["texture_model"] != "meshy-7" {
		t.Fatalf("one-call body=%#v", oneCall[0])
	}
	for _, tc := range []struct {
		cap             generation.Capability
		endpoint, extra string
	}{
		{generation.Remesh, "remesh", ""}, {generation.Retexture, "retexture", `,"prompt":"gold","authorize_extra_credits":true`}, {generation.Rigging, "rigging", ""},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			prepared, err := h.module.PrepareInput(ctx, generation.PrepareInputCommand{OwnerID: "owner-a", SessionID: "generation-test-session:owner-a", Capability: tc.cap, OfferingID: generation.OfferingID("meshy/processing/" + tc.endpoint), Input: json.RawMessage(fmt.Sprintf(`{"source_task":%q%s}`, source.TaskID, tc.extra))})
			if err != nil {
				t.Fatal(err)
			}
			if len(prepared.Dependencies) != 1 || prepared.Dependencies[0].RemoteID != sourceRemote {
				t.Fatalf("dependencies=%#v", prepared.Dependencies)
			}
			cmd := authorizePrepared(t, ctx, h.repository, prepared, "wire-"+tc.endpoint)
			if _, err = h.module.SubmitPrepared(ctx, cmd); err != nil {
				t.Fatal(err)
			}
			h.reconcile(t)
			mu.Lock()
			// Remesh and Retexture create on the v2 routes since #944; Rigging is still v1.
			version := "v1"
			if tc.endpoint != "rigging" {
				version = "v2"
			}
			bodies := posts["/meshy/openapi/"+version+"/"+tc.endpoint]
			mu.Unlock()
			if len(bodies) != 1 || bodies[0]["input_task_id"] != sourceRemote {
				t.Fatalf("wire bodies=%#v", bodies)
			}
		})
	}
	after, err := h.repository.Load(ctx, source.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Task.State != generation.TaskSucceeded || after.CurrentAttempt.UpstreamJob.RemoteID != sourceRemote || string(after.CurrentAttempt.Opaque) != string(before.CurrentAttempt.Opaque) {
		t.Fatal("source terminal/checkpoint mutated")
	}
}

// Only the asset host is changed for the isolated HTTP test server.
type dependencyLocalCatalog struct{ generation.Catalog }

func (c dependencyLocalCatalog) Get(id generation.OfferingID) (generation.Offering, bool) {
	o, ok := c.Catalog.Get(id)
	o.AssetHosts = []string{"127.0.0.1"}
	return o, ok
}
func (c dependencyLocalCatalog) Normalize(cap generation.Capability, id generation.OfferingID, input json.RawMessage) (generation.Offering, json.RawMessage, error) {
	o, p, err := c.Catalog.Normalize(cap, id, input)
	o.AssetHosts = []string{"127.0.0.1"}
	return o, p, err
}
