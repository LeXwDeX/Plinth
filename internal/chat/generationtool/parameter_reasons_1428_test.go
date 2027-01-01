package generationtool_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1428: a model writes parameter_reasons as a JSON string that holds the
// object. The call used to fail before its submission; it runs like the object.
func TestParameterReasonsWrittenAsAJSONStringRun1428(t *testing.T) {
	t.Parallel()
	for name, arguments := range map[string]string{
		"object":          `{"prompt":"go","parameter_reasons":{"face_limit":"game budget"}}`,
		"string":          `{"prompt":"go","parameter_reasons":"{\"face_limit\":\"game budget\"}"}`,
		"string, spaces":  `{"prompt":"go","parameter_reasons":" {\"face_limit\": \"game budget\"}\n"}`,
		"string, empty":   `{"prompt":"go","parameter_reasons":"{}"}`,
		"null, as before": `{"prompt":"go","parameter_reasons":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			executor, command, gateway, _ := policyHarness(t, sessionMode{mode: "auto"}, "refine_image", "text-to-image")
			command.Call.Arguments = json.RawMessage(arguments)
			result, err := executor.Execute(context.Background(), command, nil)
			if err != nil || gateway.submitCount != 1 {
				t.Fatalf("result = %+v, err = %v, submits = %d", result, err, gateway.submitCount)
			}
		})
	}
}

// Any other shape is refused before anything is prepared or submitted, with a
// reason that names the argument and never repeats what the model wrote.
func TestUnreadableParameterReasonsStopBeforeTheSubmission1428(t *testing.T) {
	t.Parallel()
	for name, value := range map[string]string{
		"plain text":            `"leaky secret prompt"`,
		"string with a list":    `"[\"leaky secret prompt\"]"`,
		"string cut short":      `"{\"face_limit\":\"leaky secret prompt"`,
		"string holding a null": `"null"`,
		"list":                  `["leaky secret prompt"]`,
		"value not a string":    `{"face_limit":{"leaky secret prompt":1}}`,
	} {
		t.Run(name, func(t *testing.T) {
			executor, command, gateway, repo := policyHarness(t, sessionMode{mode: "auto"}, "refine_image", "text-to-image")
			command.Call.Arguments = json.RawMessage(`{"prompt":"go","parameter_reasons":` + value + `}`)
			result, err := executor.Execute(context.Background(), command, nil)
			var invalid *chat.ToolArgumentsError
			if !errors.As(err, &invalid) || !strings.Contains(invalid.Reason, "parameter_reasons") || strings.Contains(err.Error(), "leaky") {
				t.Fatalf("err = %v", err)
			}
			if !result.NoSubmission || result.TaskID != "" || gateway.submitCount != 0 {
				t.Fatalf("result = %+v, submits = %d", result, gateway.submitCount)
			}
			if _, err := repo.LoadAgentOperation(context.Background(), command.OwnerID, command.SessionID,
				command.AssistantMessageID, command.Call.ID); err == nil {
				t.Fatal("an operation was stored for a call that was refused")
			}
		})
	}
}

// The other arguments of a generation call that the tool itself has to read
// name what is wrong the same way.
func TestUnreadableMappedArgumentsNameTheArgument1428(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		semantic  string
		parameter generation.Parameter
	}{
		"asset":       {"configured-asset", generation.Parameter{Name: "picture", Type: "asset"}},
		"source task": {"source-task-from-image-handle", generation.Parameter{Name: "source", Type: "task", Semantic: generation.SemanticSourceTask}},
	} {
		t.Run(name, func(t *testing.T) {
			executor, command, gateway, _ := policyHarness(t, sessionMode{mode: "auto"}, "refine_image", "text-to-image")
			gateway.offerings[0].Parameters = append(gateway.offerings[0].Parameters, test.parameter)
			command.Tool.ArgumentMappings = map[string]string{"configured_argument": test.semantic}
			command.Tool.OverrideMappings = map[string]string{test.semantic: test.parameter.Name}
			command.Call.Arguments = json.RawMessage(`{"prompt":"go","configured_argument":{"leaky":1}}`)
			result, err := executor.Execute(context.Background(), command, nil)
			var invalid *chat.ToolArgumentsError
			if !errors.As(err, &invalid) || !strings.HasPrefix(invalid.Reason, "configured_argument must be") {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if !result.NoSubmission || gateway.submitCount != 0 {
				t.Fatalf("result = %+v, submits = %d", result, gateway.submitCount)
			}
		})
	}
}

// An empty or null asset argument usually means there is none: the reason says
// to leave it out, so the Agent does not make up an asset to fill it.
func TestEmptyAssetArgumentIsToldToBeLeftOut1428(t *testing.T) {
	t.Parallel()
	for _, value := range []string{`""`, `null`} {
		t.Run(value, func(t *testing.T) {
			executor, command, gateway, _ := policyHarness(t, sessionMode{mode: "auto"}, "refine_image", "text-to-image")
			gateway.offerings[0].Parameters = append(gateway.offerings[0].Parameters, generation.Parameter{Name: "picture", Type: "asset"})
			command.Tool.ArgumentMappings = map[string]string{"configured_argument": "configured-asset"}
			command.Tool.OverrideMappings = map[string]string{"configured-asset": "picture"}
			command.Call.Arguments = json.RawMessage(`{"prompt":"go","configured_argument":` + value + `}`)
			result, err := executor.Execute(context.Background(), command, nil)
			var invalid *chat.ToolArgumentsError
			if !errors.As(err, &invalid) || !strings.Contains(invalid.Reason, "leave the argument out") {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if !result.NoSubmission || gateway.submitCount != 0 {
				t.Fatalf("result = %+v, submits = %d", result, gateway.submitCount)
			}
		})
	}
}
