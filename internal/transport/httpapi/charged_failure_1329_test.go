package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1329: the task detail and the conversation say the same about a job that
// failed and reports a charge or leaves it open (#1360), in both languages, and the person may retry it
// in one step. A failure stored before the field existed reads as it did.
func TestChargedFailureReadsTheSameInTheTaskAndTheConversation(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{generation: &generation.Module{}, application: application, texts: texts}
	const stored = `{"class":"upstream_unavailable","retryable":false,"detail":"Tripo 任务状态为 failed","upstream_code":"1001"`
	for _, locale := range []string{"", "en"} {
		plain := s.messageIn(locale, "failure.upstream_unavailable")
		for raw, charged := range map[string]bool{stored + `,"charged":true}`: true, stored + `,"charge_unconfirmed":true}`: true, stored + `}`: false} {
			task := generation.Task{ID: "task", State: generation.TaskFailed, Offering: generation.Offering{AdapterKey: "tripo.v3", CreditsMetered: true}}
			if err := json.Unmarshal([]byte(raw), &task.Failure); err != nil {
				t.Fatal(err)
			}
			got := s.newTaskResponse(locale, task).Failure
			localize := func(text string) string { return texts.Text(locale, text) }
			spoken := generationtool.PublicTaskFailureText(application.Chat, "", task, func(key string) string { return s.messageIn(locale, key) }, localize)
			want := plain
			if charged {
				want = spoken
			}
			if got.Detail != want || got.Detail == plain == charged || !got.UserRetryable || got.Retryable || got.Ambiguous {
				t.Errorf("%q charged %v: failure = %+v, want detail %q", locale, charged, got, want)
			}
			// An event and a lineage node carry the failure without its Task.
			if event := s.publicFailure(locale, task.Failure); event.Detail != got.Detail {
				t.Errorf("%q charged %v: event detail = %q", locale, charged, event.Detail)
			}
		}
	}
}
