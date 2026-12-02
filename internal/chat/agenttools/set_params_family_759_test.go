package agenttools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #759: only the person's panel values are kept for the whole model family.
// The Agent's set_params writes the one Offering it names: setting Tripo
// v3.1 text-to-3d leaves the image-to-3d and multiview shapes' Agent layer
// and the person's layer as they were.
func TestSetParamsDoesNotFanOutToTheModelFamily(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const (
		text      = "tripo/tripo-v3.1-full/text-to-3d"
		image     = "tripo/tripo-v3.1-full/image-to-3d"
		multiview = "tripo/tripo-v3.1-multiview/image-to-3d"
	)
	params := agentparams.NewPersistentParameterStore(nil, nil)
	if err := params.SetUserOffering(testScope, image, map[string]json.RawMessage{"texture": json.RawMessage(`false`)}); err != nil {
		t.Fatal(err)
	}
	e, err := New(Config{Params: params, Generate: &fakeGenerate{}, Offerings: func() []generation.Offering { return product.List("") }})
	if err != nil {
		t.Fatal(err)
	}
	result, err := e.Execute(context.Background(), chat.ToolCommand{OwnerID: testOwner, SessionID: "s1", Call: agents.ToolCall{
		Name: ToolSetParams, Arguments: json.RawMessage(`{"offering_id":"` + text + `","params":{"texture":true,"quad":true},"reasons":{"quad":"四边面便于后续编辑"}}`),
	}}, nil)
	if err != nil || result.Error != "" {
		t.Fatalf("%+v %v", result, err)
	}
	if state := params.OfferingStates(testScope, text)["texture"]; state.Source != "agent" || string(state.Value) != "true" {
		t.Fatalf("the named Offering lost the Agent's value: %+v", state)
	}
	agentLayer := func(string) bool { return true } // drops the person's pins, so only the Agent's layer remains
	for _, id := range []string{image, multiview} {
		for _, name := range []string{"texture", "quad"} {
			if state, ok := params.OfferingStatesExcept(testScope, id, agentLayer)[name]; ok {
				t.Fatalf("%s: set_params on %s reached this shape's Agent layer: %s=%+v", id, text, name, state)
			}
		}
	}
	if state := params.OfferingStates(testScope, image)["texture"]; state.Source != "user" || string(state.Value) != "false" {
		t.Fatalf("%s: the person's texture changed: %+v", image, state)
	}
	if state, ok := params.OfferingStates(testScope, multiview)["texture"]; ok {
		t.Fatalf("%s: texture %+v though neither the person nor the Agent set it there", multiview, state)
	}
}
