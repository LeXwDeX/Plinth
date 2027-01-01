package httpapi_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
	"github.com/LeXwDeX/Plinth/internal/providers/tripo"
)

// limitedTripo runs on the Mock but checks inputs as the real Tripo adapter does.
type limitedTripo struct {
	*mock.Adapter
	check *tripo.Adapter
}

func (a *limitedTripo) ValidateInput(ctx context.Context, request generation.InputValidationRequest) error {
	if request.Offering.SourceModelLimit == nil {
		return nil
	}
	return a.check.ValidateInput(ctx, request)
}

// #1495: an external Agent's step on a source over the limit is refused with the reason in the
// caller's language; no Task and no approved step exist afterwards.
func TestMCPProcessModelRefusesASourceOverTheLimit1495(t *testing.T) {
	t.Parallel()
	document := strings.ReplaceAll(string(catalog.DefaultDocument()), `"max_bytes": 150000000`, `"max_bytes": 100`)
	product, err := catalog.Load(bytes.NewReader([]byte(document)))
	if err != nil {
		t.Fatal(err)
	}
	check, err := tripo.New(tripo.Config{BaseURL: "https://example.invalid/v3", APIKey: "test"})
	if err != nil {
		t.Fatal(err)
	}
	f := newMCPFixtureWithProviders(t, nil, product, map[string]generation.ProviderPort{"tripo.v3": &limitedTripo{mock.New(), check}})
	key := f.issueKey("owner-a", "generate")
	model := f.call(key, "create_model", map[string]any{"prompt": "a barrel", "asset": "Barrel", "service": "tripo/tripo-v3.1-full/text-to-3d", "idempotency_key": idem("model")})
	modelID := taskID(t, model)
	if done := f.finish("owner-a", modelID); done.State != generation.TaskSucceeded {
		t.Fatalf("model = %+v", done)
	}
	tasks := f.countRows(`SELECT COUNT(*) FROM generation_tasks`)
	grants := f.countRows(`SELECT COUNT(*) FROM execution_grants`)
	refused := f.call(key, "process_model", map[string]any{"operation": "rigging", "source_task_id": modelID, "asset": "Barrel",
		"service": "tripo/processing/rigging-v3", "idempotency_key": idem("rig")})
	if !refused.isError || refused.problemCode() != "input_refused" {
		t.Fatalf("answer = %s", refused.raw)
	}
	for _, want := range []string{"没有扣积分", "重新生成"} {
		if !strings.Contains(refused.text[0], want) {
			t.Errorf("%q lacks %q", refused.text[0], want)
		}
	}
	if f.countRows(`SELECT COUNT(*) FROM generation_tasks`) != tasks || f.countRows(`SELECT COUNT(*) FROM execution_grants`) != grants {
		t.Fatal("the refused step left a task or a grant")
	}
}
