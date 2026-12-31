package generationtool_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func refusalHarness(t *testing.T, prepareErr error) (*processingHarness, *bytes.Buffer) {
	h := newProcessingHarness(t, "auto", func(h *processingHarness) []generation.Task {
		return []generation.Task{meshyImageTask(h)}
	})
	h.gateway.prepareErr = prepareErr
	var logs bytes.Buffer
	h.config.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	var err error
	if h.executor, err = generationtool.New(h.config); err != nil {
		t.Fatal(err)
	}
	return h, &logs
}

// #321 A: a step the Provider refuses reaches the Agent with the Provider's
// own reason, so the Agent repeats it instead of guessing one, and the server
// logs the refusal with the call it belongs to.
func TestProviderRefusalReasonReachesTheAgentAndTheLog(t *testing.T) {
	t.Parallel()
	const reason = "来源 GLB 文件头声明的长度与实际字节数不一致，文件可能不完整"
	refused := &generation.Error{Code: generation.ErrInvalidInput, Operation: "validate_provider_input", Detail: "输入未通过供给项校验",
		Cause: &generation.ProviderError{Failure: &generation.Failure{Class: generation.FailureInvalidInput, SafeDetail: reason}}}
	h, logs := refusalHarness(t, refused)
	result, _ := h.run("process_model", `{"step":"mesh-segmentation","source_task_id":"meshy71-1"}`)
	content := h.content(result)
	message, _ := content["error"].(string)
	if !result.NoSubmission || content["success"] != false || !strings.Contains(message, reason) {
		t.Fatalf("refusal = %v", content)
	}
	if !strings.Contains(logs.String(), "process_model") || !strings.Contains(logs.String(), reason) || !strings.Contains(logs.String(), "session-a") {
		t.Fatalf("refusal not logged: %s", logs.String())
	}
}

// A server condition (no room for the upload copy) is said as such: nothing
// was submitted and it can be retried; the Agent does not blame the model.
func TestUnavailableProviderReasonReachesTheAgent(t *testing.T) {
	t.Parallel()
	const reason = "服务端暂时无法写入模型文件的上传副本（临时空间不足或不可写），没有提交，可稍后重试"
	unavailable := &generation.Error{Code: generation.ErrUnavailable, Operation: "validate_provider_input", Detail: "输入未通过供给项校验",
		Cause: &generation.ProviderError{Failure: &generation.Failure{Class: generation.FailureTransport, Retryable: true, SafeDetail: reason}}}
	h, logs := refusalHarness(t, unavailable)
	result, _ := h.run("process_model", `{"step":"mesh-segmentation","source_task_id":"meshy71-1"}`)
	content := h.content(result)
	message, _ := content["error"].(string)
	if !result.NoSubmission || content["success"] != false || !strings.Contains(message, reason) {
		t.Fatalf("unavailable = %+v %v", result, content)
	}
	if !strings.Contains(logs.String(), reason) {
		t.Fatalf("not logged: %s", logs.String())
	}
}

// #1017: a processing step whose source the official page refuses (a remesh of a
// retexture that kept its quads) is refused by the kernel with the Schema's own
// text. The Agent repeats that reason and its way on, and does not guess another
// combination; nothing was submitted and no plan was created.
func TestSourceRuleRefusalOfAProcessingStepReachesTheAgentVerbatim(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	remesh, _ := product.Get("meshy/processing/remesh")
	var reason string
	for _, parameter := range sourceTaskParametersOf(remesh) {
		if len(parameter.SourceInputRules) > 0 {
			reason = parameter.SourceInputRules[0].Message
		}
	}
	if reason == "" {
		t.Fatal("meshy/processing/remesh declares no source rule")
	}
	refused := &generation.Error{Code: generation.ErrInvalidInput, Operation: "resolve_task_dependencies", Detail: reason, UserFacing: true}
	h, _ := refusalHarness(t, refused)
	result, _ := h.run("process_model", `{"step":"remesh","source_task_id":"meshy71-1"}`)
	content := h.content(result)
	message, _ := content["error"].(string)
	if !result.NoSubmission || content["success"] != false || !strings.Contains(message, reason) {
		t.Fatalf("refusal = %v", content)
	}
	for _, want := range []string{"保留了四边面的换贴图任务", "这一步没有提交，也没有扣积分", "三角面拓扑"} {
		if !strings.Contains(message, want) {
			t.Errorf("the refusal %q does not say %q", message, want)
		}
	}
}

func sourceTaskParametersOf(offering generation.Offering) []generation.Parameter {
	var parameters []generation.Parameter
	for _, parameter := range offering.Parameters {
		if parameter.Semantic == generation.SemanticSourceTask {
			parameters = append(parameters, parameter)
		}
	}
	return parameters
}
