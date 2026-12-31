package generationtool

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

// #1315: the Agent asks for a transparent background per call. These tests run
// the shipped Catalog's tool and Offerings over the real session store.

const (
	call1315Gemini   = "gemini/gemini-nano-banana-3/image-to-image"
	call1315GPT      = "openai/gpt-image-2/image-to-image"
	call1315Meshy    = "meshy/nano-banana-3/image-to-image"
	call1315Seedream = "jimeng/seedream-5-5/image-to-image"
)

// call1315State is the durable side of the session store: it outlives the
// store that wrote it, like SQLite does over a restart.
type call1315State struct{ values map[string]json.RawMessage }

func (state *call1315State) SaveAgentState(_, _, key string, value json.RawMessage) error {
	state.values[key] = value
	return nil
}

func (state *call1315State) DeleteAgentState(_, _ string, keys ...string) error {
	for _, key := range keys {
		delete(state.values, key)
	}
	return nil
}

func (state *call1315State) LoadAgentState(_, _ string) (map[string]json.RawMessage, error) {
	loaded := make(map[string]json.RawMessage, len(state.values))
	for key, value := range state.values {
		loaded[key] = value
	}
	return loaded, nil
}

func (state *call1315State) PatchOfferingState(_, _ string, _, values map[string]json.RawMessage, deleted []string) error {
	for key, value := range values {
		state.values[key] = value
	}
	for _, key := range deleted {
		delete(state.values, key)
	}
	return nil
}

type call1315Session struct {
	t       *testing.T
	product *catalog.Catalog
	schema  catalog.ChatSchema
	state   *call1315State
	store   *agentparams.Store
}

func newCall1315Session(t *testing.T) *call1315Session {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	session := &call1315Session{t: t, product: product, schema: product.Application().Chat,
		state: &call1315State{values: map[string]json.RawMessage{}}}
	session.restart()
	return session
}

// restart drops the process memory and keeps the durable state.
func (session *call1315Session) restart() {
	session.store = agentparams.NewPersistentStore(session.state, nil)
}

func (session *call1315Session) offering(id string) generation.Offering {
	session.t.Helper()
	offering, found := session.product.Get(generation.OfferingID(id))
	if !found {
		session.t.Fatalf("the default Catalog has no Offering %s", id)
	}
	return offering
}

func (session *call1315Session) executor() *Executor {
	scope := agentparams.ScopeKey("owner", "session")
	return &Executor{
		chat: session.schema, references: measuredReferences{"wide": {1536, 1024}, "large": {3840, 2160}},
		offeringParameters: func(_, _, id string) map[string]json.RawMessage {
			return session.store.OfferingOverrides(scope, id)
		},
		offeringParameterStates: func(_, _, id string) map[string]RememberedParameter {
			states := map[string]RememberedParameter{}
			for name, state := range session.store.OfferingStates(scope, id) {
				if state.Source != "" && len(state.Value) > 0 {
					states[name] = RememberedParameter{Value: state.Value, Source: state.Source}
				}
			}
			return states
		},
	}
}

func (session *call1315Session) tool() catalog.ChatToolSchema {
	session.t.Helper()
	for _, tool := range session.schema.Tools {
		if tool.Name == "refine_image" {
			return tool
		}
	}
	session.t.Fatal("the default Catalog has no refine_image")
	return catalog.ChatToolSchema{}
}

// command is one refine_image call: background "" leaves the argument out.
func (session *call1315Session) command(purpose, background string) chat.ToolCommand {
	arguments := map[string]string{"prompt": "the helmet"}
	if background != "" {
		arguments["background"] = background
	}
	encoded, _ := json.Marshal(arguments)
	command := chat.ToolCommand{OwnerID: "owner", SessionID: "session", Tool: session.tool(),
		Call: agents.ToolCall{ID: "call", Name: "refine_image", Arguments: encoded}}
	if purpose != "" {
		command.Options.ProductionBrief = imageTestBrief(purpose)
	}
	return command
}

// input is the input the call submits, before normalization.
func (session *call1315Session) input(command chat.ToolCommand, id string, references ...string) map[string]any {
	session.t.Helper()
	var arguments map[string]json.RawMessage
	if err := json.Unmarshal(command.Call.Arguments, &arguments); err != nil {
		session.t.Fatal(err)
	}
	raw, _, err := session.executor().buildInput(context.Background(), command, session.offering(id), arguments,
		"the helmet", references, nil, nil, nil)
	if err != nil {
		session.t.Fatal(err)
	}
	var input map[string]any
	if err := json.Unmarshal(raw, &input); err != nil {
		session.t.Fatal(err)
	}
	return input
}

func (session *call1315Session) set(user bool, id, name, value string) {
	session.t.Helper()
	scope, values := agentparams.ScopeKey("owner", "session"), map[string]json.RawMessage{name: json.RawMessage(value)}
	var err error
	if user {
		err = session.store.SetUserOffering(scope, id, values)
	} else {
		err = session.store.SetAgentOffering(scope, id, values, nil)
	}
	if err != nil {
		session.t.Fatal(err)
	}
}

func TestTransparentBackgroundLastsOneCall1315(t *testing.T) {
	t.Parallel()
	for _, id := range []string{call1315Gemini, call1315GPT, call1315Seedream} {
		session := newCall1315Session(t)
		before := session.input(session.command("", ""), id, "wide")
		if got := session.input(session.command("", "transparent"), id, "wide"); got["background"] != "transparent" {
			t.Errorf("%s: background = %v, want transparent for the call that asks for it", id, got["background"])
		}
		// Nothing is written, so whatever ends the batch (a stop, a failure, a
		// restart) cannot leave the value behind.
		if len(session.state.values) != 0 {
			t.Errorf("%s: the call wrote session settings: %v", id, session.state.values)
		}
		for _, restart := range []bool{false, true} {
			if restart {
				session.restart()
			}
			after := session.input(session.command("", ""), id, "wide")
			for _, name := range []string{"background", "size", "image_size"} {
				if after[name] != before[name] {
					t.Errorf("%s restart=%v: ordinary %s = %v, want %v as before the parts", id, restart, name, after[name], before[name])
				}
			}
		}
	}
}

func TestThePersonsBackgroundWinsOverTheCall1315(t *testing.T) {
	t.Parallel()
	session := newCall1315Session(t)
	session.set(true, call1315GPT, "background", `"opaque"`)
	got := session.input(session.command("", "transparent"), call1315GPT, "large")
	if got["background"] != "opaque" || got["size"] != "3840x2160" {
		t.Errorf("pinned opaque: background = %v size = %v, want the person's opaque and no transparent default", got["background"], got["size"])
	}
	// The panel of this very turn counts like the stored pin.
	session = newCall1315Session(t)
	command := session.command("", "transparent")
	command.ExplicitParameters = map[string]json.RawMessage{"background": json.RawMessage(`"auto"`)}
	command.Options.Parameters = command.ExplicitParameters
	if got := session.input(command, call1315Gemini); got["background"] != "auto" || got["image_size"] == "2K" {
		t.Errorf("panel auto: background = %v image_size = %v, want the panel's", got["background"], got["image_size"])
	}
	// A transparent background the person picked stays, whatever a call asks.
	session = newCall1315Session(t)
	session.set(true, call1315Gemini, "background", `"transparent"`)
	for _, background := range []string{"transparent", "auto", ""} {
		if got := session.input(session.command("", background), call1315Gemini); got["background"] != "transparent" {
			t.Errorf("pinned transparent, call %q: background = %v", background, got["background"])
		}
	}
	// A call may put aside a value the Agent itself left in the session.
	session = newCall1315Session(t)
	session.set(false, call1315Gemini, "background", `"transparent"`)
	if got := session.input(session.command("", "auto"), call1315Gemini); got["background"] != "auto" {
		t.Errorf("Agent transparent, call auto: background = %v", got["background"])
	}
}

func TestAModelWithoutTheSettingIgnoresTheBackground1315(t *testing.T) {
	t.Parallel()
	session := newCall1315Session(t)
	if got := session.input(session.command("", "transparent"), call1315Meshy); got["background"] != nil {
		t.Errorf("background = %v on a model that does not declare it", got["background"])
	}
	// A value outside the declared options is dropped, not refused.
	if got := session.input(session.command("", "glass"), call1315Gemini); got["background"] != nil || got["image_size"] == "2K" {
		t.Errorf("undeclared value reached the input: %v", got)
	}
}

func TestTransparentPicturesDefaultTo2K1315(t *testing.T) {
	t.Parallel()
	type set struct {
		user     bool
		id, name string
		value    string
	}
	for _, test := range []struct {
		name, id, purpose, background string
		settings                      []set
		references                    []string
		parameter                     string
		want                          any
	}{
		{"Gemini", call1315Gemini, "", "transparent", nil, []string{"wide"}, "image_size", "2K"},
		{"Gemini over the purpose's 4K", call1315Gemini, "concept_art", "transparent", nil, []string{"wide"}, "image_size", "2K"},
		{"an ordinary picture keeps the purpose's 4K", call1315Gemini, "concept_art", "", nil, []string{"wide"}, "image_size", "4K"},
		{"auto is no transparent picture", call1315Gemini, "concept_art", "auto", nil, nil, "image_size", "4K"},
		{"4K the person asked the Agent for", call1315Gemini, "concept_art", "transparent",
			[]set{{false, call1315Gemini, "image_size", `"4K"`}}, nil, "image_size", "4K"},
		{"4K dropped again", call1315Gemini, "concept_art", "transparent",
			[]set{{false, call1315Gemini, "image_size", `"4K"`}, {false, call1315Gemini, "image_size", `null`}}, nil, "image_size", "2K"},
		{"GPT without a reference shape", call1315GPT, "", "transparent", nil, nil, "size", "2048x2048"},
		// One reference still gives the shape, within 2K's pixels.
		{"GPT keeps the reference's shape", call1315GPT, "", "transparent", nil, []string{"wide"}, "size", "2496x1664"},
		{"GPT comes down from a 4K reference", call1315GPT, "", "transparent", nil, []string{"large"}, "size", "2704x1520"},
		{"an ordinary GPT edit keeps the reference's size", call1315GPT, "", "", nil, []string{"large"}, "size", "3840x2160"},
		{"the size the person fixed", call1315GPT, "", "transparent",
			[]set{{true, call1315GPT, "size", `"3840x2160"`}}, []string{"wide"}, "size", "3840x2160"},
		{"4K set by the Agent on GPT", call1315GPT, "", "transparent",
			[]set{{false, call1315GPT, "size", `"2160x3840"`}}, []string{"wide"}, "size", "2160x3840"},
		{"the icon purpose keeps its square", call1315GPT, "icon_prop", "transparent", nil, []string{"wide"}, "size", "2048x2048"},
	} {
		t.Run(test.name, func(t *testing.T) {
			session := newCall1315Session(t)
			for _, setting := range test.settings {
				session.set(setting.user, setting.id, setting.name, setting.value)
			}
			command := session.command(test.purpose, test.background)
			if got := session.input(command, test.id, test.references...)[test.parameter]; got != test.want {
				t.Fatalf("%s = %v, want %v", test.parameter, got, test.want)
			}
		})
	}
}

// GPT Image forces an opaque background under a mask, so a masked edit is no
// transparent picture and keeps the size it has without the argument.
func TestAMaskedEditGetsNoTransparentDefault1315(t *testing.T) {
	t.Parallel()
	session := newCall1315Session(t)
	masked := session.command("", "transparent")
	masked.Call.Arguments = json.RawMessage(`{"prompt":"the helmet","background":"transparent","mask":"mask"}`)
	if got := session.input(masked, call1315GPT, "large"); got["mask"] == nil || got["size"] != "3840x2160" {
		t.Errorf("the Agent's mask: mask = %v size = %v, want the reference's 3840x2160", got["mask"], got["size"])
	}
	frozen := session.command("", "transparent")
	frozen.Options.SelectionMask = &chat.SelectionMask{MaskAssetID: "mask"}
	if got := session.input(frozen, call1315GPT, "large"); got["mask"] == nil || got["size"] != "3840x2160" {
		t.Errorf("the person's selection: mask = %v size = %v, want the reference's 3840x2160", got["mask"], got["size"])
	}
}

// The 2K value is an advised change on Gemini, so the freeze needs a reason;
// the report credits the values to the call that asked for them.
func TestTheTransparentDefaultIsExplained1315(t *testing.T) {
	t.Parallel()
	session := newCall1315Session(t)
	command := session.command("concept_art", "transparent")
	input, _ := json.Marshal(session.input(command, call1315Gemini))
	executor, offering := session.executor(), session.offering(call1315Gemini)
	reasons, sources, err := executor.parameterReasons(command, offering, input)
	if err != nil {
		t.Fatal(err)
	}
	if want := command.Tool.ArgumentDefaults[0].Reason; reasons["image_size"] != want || sources["image_size"] != "" {
		t.Errorf("image_size reason = %q source = %q, want %q", reasons["image_size"], sources["image_size"], want)
	}
	if _, explained := reasons["background"]; explained {
		t.Error("background is no advised setting; the freeze refuses a reason for it")
	}
	got := map[string]string{}
	for _, parameter := range executor.parameterReport(command, offering, input, nil) {
		got[parameter.Name] = parameter.Source
	}
	if got["background"] != parameterSourceAgent || got["image_size"] != parameterSourceAgent {
		t.Errorf("reported sources = %v, want the Agent's call for both", got)
	}
	// The person's own background is reported as theirs.
	session.set(true, call1315Gemini, "background", `"transparent"`)
	for _, parameter := range session.executor().parameterReport(command, offering, input, nil) {
		if parameter.Name == "background" && parameter.Source != parameterSourceUser {
			t.Errorf("pinned background reported as %q", parameter.Source)
		}
	}
	ordinary := session.command("concept_art", "")
	input, _ = json.Marshal(session.input(ordinary, call1315Gemini))
	if reasons, _, _ := executor.parameterReasons(ordinary, offering, input); reasons["image_size"] == command.Tool.ArgumentDefaults[0].Reason {
		t.Errorf("an ordinary picture carries the transparent reason: %v", reasons)
	}
}

// A transparent picture runs on a model the Schema declares can draw one,
// unless the person's lock or a named model says otherwise.
func TestTransparentCallsPickAnAlphaModel1315(t *testing.T) {
	t.Parallel()
	session := newCall1315Session(t)
	all := session.product.List(generation.ImageToImage)
	alpha := func(offering generation.Offering) bool {
		return offering.Knowledge != nil && offering.Knowledge.AlphaOutput == "native"
	}
	choose := func(command chat.ToolCommand, named, lock string, unavailable ...generation.OfferingID) offeringChoice {
		t.Helper()
		gateway := &choiceTestGateway{offerings: all, unavailable: map[generation.OfferingID]bool{}}
		for _, id := range unavailable {
			gateway.unavailable[id] = true
		}
		executor := session.executor()
		executor.gateway = gateway
		if lock != "" {
			command.Options.ExplicitModelImage = lock
		}
		var arguments map[string]json.RawMessage
		_ = json.Unmarshal(command.Call.Arguments, &arguments)
		if named != "" {
			arguments["model"], _ = json.Marshal(named)
		}
		choice, err := executor.chooseOffering(command, generation.ImageToImage, arguments, modelInput{References: 1}, "")
		if err != nil {
			t.Fatal(err)
		}
		return choice
	}
	for _, purpose := range []string{"", "concept_art", "illustration", "icon_prop", "texture_asset", "model3d_input"} {
		if choice := choose(session.command(purpose, "transparent"), "", ""); !alpha(choice.Offering) {
			t.Errorf("purpose %q: transparent call runs on %s", purpose, choice.Offering.ID)
		}
		// With the purpose's first model gone, its next one cannot draw a
		// transparent picture; another model that can is taken instead.
		if choice := choose(session.command(purpose, "transparent"), "", "", call1315Gemini); !alpha(choice.Offering) {
			t.Errorf("purpose %q without Gemini: transparent call runs on %s", purpose, choice.Offering.ID)
		}
	}
	if choice := choose(session.command("concept_art", ""), "", "", call1315Gemini); choice.Offering.ID != call1315Meshy {
		t.Errorf("ordinary call without Gemini runs on %s, want the purpose's next model as before", choice.Offering.ID)
	}
	if choice := choose(session.command("concept_art", "transparent"), "", call1315Meshy); choice.Offering.ID != call1315Meshy {
		t.Errorf("a locked model was replaced by %s", choice.Offering.ID)
	}
	if choice := choose(session.command("concept_art", "transparent"), call1315Meshy, ""); choice.Offering.ID != call1315Meshy {
		t.Errorf("a named model was replaced by %s", choice.Offering.ID)
	}
	var native []generation.OfferingID
	for _, offering := range all {
		if alpha(offering) {
			native = append(native, offering.ID)
		}
	}
	if choice := choose(session.command("concept_art", "transparent"), "", "", native...); choice.Offering.ID != call1315Meshy {
		t.Errorf("no model draws transparency: the call runs on %s, want the purpose's model and no refusal", choice.Offering.ID)
	}
}
