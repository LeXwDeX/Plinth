package generationtool_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1094: a tool that declares model_argument decides its model by the lock,
// the Agent, the purpose and the default (#810); the workspace picker's value
// is a display value. A custom Catalog that still declares require_user_model
// on such a tool must not have the preflight refuse the call with
// model_required just because the picker is empty. A tool without a
// model_argument keeps the refusal.
func TestPreflightDoesNotRequireTheWorkspaceModelOfAModelArgumentTool1094(t *testing.T) {
	t.Parallel()
	h := newWorkspaceModelHarness(t)
	tool := h.tool(t, "refine_image")
	if tool.ModelArgument == "" {
		t.Fatal("refine_image must declare a model argument")
	}
	tool.RequireUserModel = true
	tool.ModelRequiredMessage = "pick a model in the workspace first"
	executor := h.executor(t)

	command := h.command(tool, generation.TextToImage, "", nil, "call-1")
	if message := executor.SelectionError(command); message != "" {
		t.Fatalf("the preflight refused a model-argument tool with an empty picker: %q", message)
	}
	result, err := executor.Execute(context.Background(), command, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.NoSubmission || result.Error != "" || h.gateway.submitted.OfferingID == "" {
		t.Fatalf("the call did not run on the layered choice: result=%+v submitted=%+v", result, h.gateway.submitted)
	}

	// A tool without a model argument still has only the picker to read.
	tool.ModelArgument = ""
	command = h.command(tool, generation.TextToImage, "", nil, "call-2")
	command.Options = chat.TurnOptions{CreativeDomain: "image"}
	if message := executor.SelectionError(command); message != tool.ModelRequiredMessage {
		t.Fatalf("a tool without a model argument lost its refusal: %q", message)
	}
}
