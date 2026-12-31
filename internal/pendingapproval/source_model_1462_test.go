package pendingapproval_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/pendingapproval"
)

// #1462: a processing step approved after its turn ended also says which 3D
// model it ran on, from the frozen operation; other steps and an unknown
// version change nothing else.
func TestALateProcessingResultNamesItsSourceModel(t *testing.T) {
	for name, test := range map[string]struct {
		locale, corrected string
		split             bool
		versionsFail      bool
		suffix            string
	}{
		"handle and version": {corrected: "task-model", suffix: "来源模型：@model1（3D v4）。"},
		"English":            {locale: "en", corrected: "task-model", suffix: " Source model: @model1 (3D v4)."},
		"version unreadable": {corrected: "task-model", versionsFail: true, suffix: "来源模型：@model1。"},
		"a part of it":       {corrected: "task-model", split: true, suffix: "来源模型：@model1#3（3D v4）。"},
		"unknown model":      {corrected: "task-gone"},
		"not processing":     {},
	} {
		t.Run(name, func(t *testing.T) {
			w := openWorldWithConfig(t, filepath.Join(t.TempDir(), "source.db"), time.Hour, nil, func(config *pendingapproval.Config) {
				config.ModelVersions = func(context.Context, generation.OwnerID, string) (map[generation.TaskID]int, error) {
					if test.versionsFail {
						return nil, errors.New("unreadable")
					}
					return map[generation.TaskID]int{"task-model": 4}, nil
				}
			})
			w.tool, w.capability, w.sourceModel = "process_model", generation.Remesh, true
			w.locale, w.correctionTaskID = test.locale, test.corrected
			if test.split {
				// #1466: the frozen input names the file of part 3.
				w.gateway.offering.Parameters = append(w.gateway.offering.Parameters, generation.Parameter{
					Name: "source_asset", Type: "asset", Semantic: generation.SemanticSourceAsset})
				w.gateway.taskInput = json.RawMessage(`{"source_asset":"part-3"}`)
				w.gateway.modelTasks = map[generation.TaskID]generation.Task{"task-model": {ID: "task-model", Assets: []generation.Asset{
					{ID: "part-1", Role: "model", Ordinal: 1}, {ID: "part-3", Role: "model", Ordinal: 3}, {ID: "parts", Role: "parts_manifest"}}}}
			}
			_, grant := w.pending("call")
			outcome, handled, err := w.service.Decide(context.Background(), w.operator, grant.RequestID, executiongrant.Approve)
			if err != nil || !handled {
				t.Fatalf("decide handled=%v err=%v", handled, err)
			}
			w.gateway.state = generation.TaskSucceeded
			if _, err := w.service.Sweep(context.Background()); err != nil {
				t.Fatal(err)
			}
			succeeded := w.schema.PendingApprovals.Messages.Succeeded
			if test.locale == "en" {
				succeeded = englishFields(t)["chat.pending_approvals.messages.succeeded"]
			}
			want := strings.ReplaceAll(succeeded, "{model}", "Fake Model") + test.suffix
			if message, _ := w.message(outcome.MessageID); message.Content != want {
				t.Fatalf("content = %q, want %q", message.Content, want)
			}
		})
	}
}
