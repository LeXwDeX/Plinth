package agenttools

import (
	"context"
	"encoding/json"
	"strings"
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

// #759 review: a set_params value the person's panel value overrides does not
// apply, and the result says so instead of reporting success: the Agent reads
// which parameter, the person's value and that the person changes it on the
// panel (Product Schema wording, in the turn's language).
func TestSetParamsReportsAValueThePersonOverrides(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const image = "tripo/tripo-v3.1-full/image-to-3d"
	template := product.Application().Chat.SessionParameters.AgentValueOverridden
	if template == "" {
		t.Fatal("the default Catalog declares no agent_value_overridden wording")
	}
	params := agentparams.NewPersistentParameterStore(nil, nil)
	if err := params.SetUserOffering(testScope, image, map[string]json.RawMessage{"texture": json.RawMessage(`false`)}); err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(product.Application())
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(Config{Params: params, Generate: &fakeGenerate{}, Offerings: func() []generation.Offering { return product.List("") },
		ParameterOverridden: template, Texts: texts})
	if err != nil {
		t.Fatal(err)
	}
	call := func(locale, arguments string) string {
		t.Helper()
		result, err := e.Execute(context.Background(), chat.ToolCommand{OwnerID: testOwner, SessionID: "s1", Options: chat.TurnOptions{Locale: locale}, Call: agents.ToolCall{
			Name: ToolSetParams, Arguments: json.RawMessage(arguments),
		}}, nil)
		if err != nil || result.Error != "" {
			t.Fatalf("%+v %v", result, err)
		}
		return result.AgentContent
	}
	content := call("", `{"offering_id":"`+image+`","params":{"texture":true,"auto_size":true}}`)
	want := strings.NewReplacer("{parameter}", "生成纹理", "{value}", "false").Replace(template)
	if !strings.Contains(content, want) {
		t.Fatalf("set_params overridden by the person reads %q, want it to contain %q", content, want)
	}
	if strings.Contains(content, "自动缩放") || strings.Count(content, "{") > 0 {
		t.Fatalf("a value that applies is reported as overridden, or a placeholder is left: %q", content)
	}
	if english := call("en", `{"offering_id":"`+image+`","params":{"texture":true}}`); !strings.Contains(english, "the person's value applies") {
		t.Fatalf("English turn reads %q", english)
	}
	if plain := call("", `{"offering_id":"`+image+`","params":{"auto_size":false}}`); plain != "parameters updated" {
		t.Fatalf("a value that applies reads %q", plain)
	}
}
