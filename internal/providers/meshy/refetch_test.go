package meshy_test

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// The upstream refetch path (#295): after the Task ended, the kernel reads the
// accepted Meshy task (GET) once more with paid dispatch denied, then downloads
// the signed result URL. No create (POST) is ever sent. A v2 Offering reads the
// task on the unified task route (#835), a pre-#835 declaration on its endpoint
// (the fake serves both routes for the one task).
func TestMeshyRefetchReadsTheAcceptedTaskWithoutCreate(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	adapter, request := startedTextTo3D(t, upstream, "", "")
	fake := legacyFake{t: t, upstream: upstream}
	// Read the accepted task to its end, as the first Task did; the refetch is
	// the read that follows it.
	for i := 0; i < 2; i++ {
		fake.do("GET", "/openapi/v2/tasks/"+request.Job.RemoteID, nil)
	}
	endpointRoute := request.Offering
	endpointRoute.ProviderOptions = json.RawMessage(`{"endpoint":"text-to-3d","api_version":"v2","model_parameter":"ai_model","result_assets":[{"path":"model_urls","role":"model","mode":"map"}]}`)
	created := upstream.posts
	ctx := generation.WithDeniedDispatchCheckpointer(context.Background())
	for name, offering := range map[string]generation.Offering{
		"unified task route": request.Offering,
		"endpoint route":     endpointRoute,
	} {
		t.Run(name, func(t *testing.T) {
			refetch := request
			refetch.Offering = offering
			observed, err := adapter.Observe(ctx, refetch)
			if err != nil {
				t.Fatal(err)
			}
			if observed.Phase != generation.UpstreamCompleted || len(observed.Artifacts) == 0 {
				t.Fatalf("refetch observation = %#v", observed)
			}
			body, _, err := adapter.OpenAsset(ctx, generation.OpenAssetRequest{Offering: offering, Claim: observed.Artifacts[0]})
			if err != nil {
				t.Fatal(err)
			}
			defer body.Close()
			if content, _ := io.ReadAll(body); len(content) == 0 {
				t.Fatal("the refetched model is empty")
			}
		})
	}
	if upstream.posts != created {
		t.Fatalf("refetch sent %d create requests", upstream.posts-created)
	}
	for _, line := range upstream.requestLog() {
		if strings.HasPrefix(line, "DELETE ") {
			t.Fatalf("refetch sent %q", line)
		}
	}
}
