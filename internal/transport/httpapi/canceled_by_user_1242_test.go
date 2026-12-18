package httpapi

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1242: a Task the person stopped reads the Schema's own sentence on the card,
// the stream and the external MCP; one the upstream refused or cancelled keeps
// the upstream text.
func TestCanceledByUserIsNotAnUpstreamRefusal(t *testing.T) {
	t.Parallel()
	server, application, _ := localizedTestServer(t)
	stopped := generation.Task{ID: "task-1", State: generation.TaskCanceled, Failure: &generation.Failure{
		Class: generation.FailureRejected, SafeDetail: "任务已取消，尚未向上游提交",
		Reason: generation.FailureReasonCanceledByUser,
	}}
	zh := application.Content.Messages[generation.FailureReasonCanceledByUser]
	if zh == "" || zh == application.Content.Messages["failure.rejected"] {
		t.Fatalf("the default Catalog has no own text for a person's cancellation: %q", zh)
	}
	if got := server.publicTaskFailure("", stopped).Detail; got != zh {
		t.Fatalf("zh detail = %q, want %q", got, zh)
	}
	en := application.Localization.Bundles["en"].Messages[generation.FailureReasonCanceledByUser]
	if got := server.publicTaskFailure("en", stopped).Detail; en == "" || got != en {
		t.Fatalf("en detail = %q, want %q", got, en)
	}
	if view, _ := server.mcpTaskView("", stopped); view.Failure == nil || view.Failure.Detail != zh {
		t.Fatalf("mcp view = %+v", view.Failure)
	}
	upstream := generation.Task{ID: "task-2", State: generation.TaskCanceled, Failure: &generation.Failure{
		Class: generation.FailureRejected, SafeDetail: "上游任务已取消",
	}}
	if got := server.publicTaskFailure("", upstream).Detail; got != application.Content.Messages["failure.rejected"] {
		t.Fatalf("an upstream cancellation reads %q", got)
	}
}
