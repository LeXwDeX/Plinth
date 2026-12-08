package meshy_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #870: Meshy refuses a UV unwrap source over 40,000 faces with a 400. The
// task card and the Agent's tool result both read it as the Schema's upstream
// HTTP error text (status and a Schema reason); the upstream's own words (the
// face limit, the Remesh advice) stay in the private evidence and never reach
// either text.
func TestMeshyUVUnwrapFaceLimitReadsAsSchemaTextWithoutUpstreamWords(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	provider := catalog.ProviderDisplayName(application.Runtime.ProviderConnections, "meshy.v2")

	upstream := newRecordedMeshy(t)
	generated := upstream.finishedSource("image-to-3d", map[string]any{"image_url": "https://example.test/a.png", "target_polycount": 300000})
	_, err = upstream.adapter(t, nil).Start(context.Background(), generation.StartRequest{
		OwnerID: "owner-a", TaskID: "task", AttemptID: "attempt",
		Offering: shippedOffering(t, "meshy/processing/uv-unwrap"),
		Input:    json.RawMessage(`{"source_task":"task-local"}`),
		TaskDependencies: map[string]generation.TaskDependency{"source_task": {
			TaskID: "task-local", Capability: generation.Remesh, ProviderID: "meshy",
			UpstreamJob: generation.UpstreamJob{ProviderID: "meshy", RemoteID: generated},
		}},
	})
	var refused *generation.ProviderError
	if !errors.As(err, &refused) || refused.Failure == nil || refused.Failure.UpstreamStatus != http.StatusBadRequest {
		t.Fatalf("err = %v, want the upstream 400", err)
	}
	failure := refused.Failure
	if !strings.Contains(failure.UpstreamExcerpt, "40,000") {
		t.Fatalf("the private evidence lost the upstream words: %q", failure.UpstreamExcerpt)
	}
	classText := application.Content.Messages["failure."+string(failure.Class)]
	card := generationtool.PublicFailureDetail(application.Chat, provider, failure, classText, nil)
	result := generationtool.LocalizedFailureMessage(application.Chat, provider, true, failure, nil)
	for name, text := range map[string]string{"task card": card, "tool result": result} {
		if !strings.HasPrefix(text, "MeshyAI 网关返回 400，原因：") {
			t.Errorf("%s = %q, want the Schema's upstream HTTP error text", name, text)
		}
		for _, word := range []string{"40,000", "40000", "Remesh", "faces", "exceeds"} {
			if strings.Contains(text, word) {
				t.Errorf("%s = %q carries upstream words (%q)", name, text, word)
			}
		}
	}
}
