package generationtool_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #753: a picture was put on the board after the last turn, the person only
// said "this one", and the Agent built the 3D model from an older picture of
// the conversation without looking at the board. The server hands such a call
// back to the Agent once per reply.

const (
	reply753  = "turn-a"
	round0Of  = reply753 + "_tool_0"
	round0Two = reply753 + "_tool_1"
	round1Of  = reply753 + "_r1_tool_0"
	round2Of  = reply753 + "_r2_tool_0"
)

type choices753 struct {
	chat.ChoiceStore
	cards []chat.Choice
	err   error
}

func (store choices753) ListChoices(context.Context, string, string, int) ([]chat.Choice, error) {
	return store.cards, store.err
}

type board753 struct {
	t       *testing.T
	schema  catalog.ChatSchema
	gateway *fakeGateway
	choices choices753
	groups  *fakeThreeViews
	texts   *catalog.TextLocalizer
	command chat.ToolCommand
	log     bytes.Buffer
}

// newBoard753 is the failing case itself: an earlier message holds @img1 and
// @img2, the person now says "this one", the board holds a new picture, and
// the reply's first call names @img1.
func newBoard753(t *testing.T) *board753 {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	fixture := &board753{t: t, schema: application.Chat, groups: groupOfFour()}
	if fixture.texts, err = catalog.NewTextLocalizer(application); err != nil {
		t.Fatal(err)
	}
	fixture.gateway = &fakeGateway{submittedTask: true}
	for _, id := range []string{meshyImageTo3D, multiviewOffering} {
		offering, found := product.Get(generation.OfferingID(id))
		if !found {
			t.Fatalf("no Offering %q", id)
		}
		offering.NativePricing = nil
		fixture.gateway.offerings = append(fixture.gateway.offerings, offering)
	}
	user := application.Chat.Roles.User
	fixture.command = chat.ToolCommand{
		OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: reply753,
		History: []chat.Message{
			{ID: "user-1", Role: user, Content: "两张参考图", ImageURLs: []string{"old-url", "back-url"},
				Attachments: []chat.Attachment{
					{Handle: "@img1", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, ImageSlot: 1},
					{Handle: "@img2", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, ImageSlot: 2}}},
			{ID: "assistant-1", Role: application.Chat.Roles.Assistant, Content: "收到。"},
			{ID: "user-2", Role: user, Content: "把这张做成 3D"},
		},
		Options: chat.TurnOptions{CanvasContext: &chat.CanvasContext{Total: 1, OffConversation: 1,
			Layers: []chat.CanvasLayerContext{{ID: "n1", Type: "image", Handle: "@canvas1", AddedAfterLastTurn: true,
				Picture: &chat.Attachment{Kind: chat.AttachmentKindImage, URL: "board-url"}}}}},
	}
	fixture.call(round0Of, "create_model_3d_from_image", `{"prompt":"model","reference_handles":["@img1"]}`)
	return fixture
}

func (fixture *board753) call(id, tool, arguments string) {
	fixture.t.Helper()
	fixture.command.Call = agents.ToolCall{ID: id, Name: tool, Arguments: []byte(arguments)}
	for _, candidate := range fixture.schema.Tools {
		if candidate.Name == tool {
			fixture.command.Tool = candidate
			return
		}
	}
	fixture.t.Fatalf("no tool %q", tool)
}

func (fixture *board753) run() chat.ToolResult {
	fixture.t.Helper()
	fixture.gateway.submitted = generation.SubmitCommand{}
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	executor, err := generationtool.New(generationtool.Config{
		Gateway: fixture.gateway, References: &countingReferences{}, Chat: fixture.schema, Choices: fixture.choices,
		Texts: fixture.texts, Logger: slog.New(slog.NewTextHandler(&fixture.log, nil)), InputAssetRoute: "/api/v1/assets/{assetID}",
		Clock: func() time.Time { return now },
		Sleep: func(_ context.Context, wait time.Duration) error { now = now.Add(wait); return nil },
	})
	if err != nil {
		fixture.t.Fatal(err)
	}
	executor.SetThreeViews(fixture.groups)
	result, err := executor.Execute(context.Background(), fixture.command, func(chat.ToolObservation) error { return nil })
	if err != nil {
		fixture.t.Fatalf("execute: %v (%+v)", err, result)
	}
	return result
}

func (fixture *board753) wantHandedBack(name string) {
	fixture.t.Helper()
	result := fixture.run()
	want := strings.ReplaceAll(fixture.schema.CanvasLayers.NewPictureCorrection, "{tool}", fixture.schema.CanvasLayers.ToolName)
	if result.Error != want || want == "" || !result.NoSubmission || !result.NotFailure || result.Failed || result.TaskID != "" ||
		fixture.gateway.submitted.OfferingID != "" {
		fixture.t.Errorf("%s: %+v submitted %q; want the call handed back", name, result, fixture.gateway.submitted.OfferingID)
	}
}

func (fixture *board753) wantSubmitted(name string) {
	fixture.t.Helper()
	if result := fixture.run(); result.TaskID == "" || fixture.gateway.submitted.OfferingID == "" {
		fixture.t.Errorf("%s: %+v; want the step to run", name, result)
	}
}

func TestOldPictureWithANewBoardPictureIsHandedBack_753(t *testing.T) {
	t.Parallel()
	fixture := newBoard753(t)
	fixture.wantHandedBack("single picture")
	// A replay of the same call after a restart decides the same.
	fixture.wantHandedBack("replay")

	logged := fixture.log.String()
	for _, want := range []string{"session_id=session-a", "assistant_message_id=" + reply753, "tool=create_model_3d_from_image"} {
		if !strings.Contains(logged, want) {
			t.Errorf("log lacks %q: %s", want, logged)
		}
	}
	for _, private := range []string{"这张", "old-url", "board-url", "prompt"} {
		if strings.Contains(logged, private) {
			t.Errorf("log holds %q: %s", private, logged)
		}
	}

	fixture = newBoard753(t)
	fixture.call(round0Of, "create_model_3d_from_views", `{"reference_handles":["@img1","@img2"],"reference_views":["front","back"]}`)
	fixture.wantHandedBack("several views")
	fixture.call(round0Of, "create_model_3d_from_views", `{"three_view_group":"run-1"}`)
	fixture.wantHandedBack("a three-view group the Agent named")
	fixture.call(round0Of, "create_model_3d_from_image", `{"prompt":"model","reference_image_indices":[1]}`)
	fixture.wantHandedBack("a picture named by its index")

	fixture = newBoard753(t)
	fixture.command.Options.Locale = "en"
	if result := fixture.run(); !strings.Contains(result.Error, "Call view_canvas once") || strings.Contains(result.Error, "{tool}") {
		t.Errorf("English correction = %q", result.Error)
	}
}

// Only the pictures a call sends count: a board handle written in the prompt, or
// beside a group that replaces the handles, sends no board picture.
func TestBoardHandleOutsideTheReferencesIsHandedBack_753(t *testing.T) {
	t.Parallel()
	const single, views = "create_model_3d_from_image", "create_model_3d_from_views"
	for name, call := range map[string][2]string{
		"single picture":                {single, `{"prompt":"model @canvas1","reference_handles":["@img1"]}`},
		"picture by index":              {single, `{"prompt":"model @canvas1","reference_image_indices":[1]}`},
		"several views":                 {views, `{"prompt":"model @canvas1","reference_handles":["@img1","@img2"],"reference_views":["front","back"]}`},
		"three-view group":              {views, `{"prompt":"model @canvas1","three_view_group":"run-1"}`},
		"group beside an unused handle": {views, `{"three_view_group":"run-1","reference_handles":["@canvas1"]}`},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newBoard753(t)
			fixture.call(round0Of, call[0], call[1])
			fixture.wantHandedBack(name)
			fixture.command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: call[0], Arguments: []byte(call[1])}}
			fixture.command.Call.ID = round1Of
			fixture.wantSubmitted("the same call in the next round")
		})
	}
}

// The first turn of a production-list item the person returned carries the
// person's own note (#962), so it is checked like a message they sent.
func TestReturnedItemsFirstTurnIsHandedBack_753(t *testing.T) {
	t.Parallel()
	fixture := newBoard753(t)
	fixture.command.Options.AssetListItemID = "item-1"
	fixture.command.History[2].Content = "清单项被打回。说明：用画板上新放的这张重做"
	fixture.wantHandedBack("a returned item's first turn")

	// The item's references ride on the turn as its selection (#328); the person
	// did not pick them for this turn.
	reference := chat.Attachment{Handle: "@img3", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, URL: "item-url"}
	fixture.command.Options.Selection = []chat.Attachment{reference}
	fixture.command.History[2].Attachments = []chat.Attachment{reference}
	fixture.call(round0Of, "create_model_3d_from_image", `{"prompt":"model","reference_handles":["@img3"]}`)
	fixture.wantHandedBack("a returned item's first turn with the item's references")
	fixture.command.History[2].ServerGenerated = true
	fixture.wantSubmitted("the item's own round with its references")
}

func TestEachConditionOfTheBoardCheckLetsTheCallRun_753(t *testing.T) {
	t.Parallel()
	last := func(fixture *board753) *chat.Message { return &fixture.command.History[2] }
	layer := func(fixture *board753) *chat.CanvasLayerContext {
		return &fixture.command.Options.CanvasContext.Layers[0]
	}
	for name, change := range map[string]func(*board753){
		"the correction is blank":    func(f *board753) { f.schema.CanvasLayers.NewPictureCorrection = " " },
		"the board reading is off":   func(f *board753) { f.schema.CanvasLayers.ToolName = "" },
		"no board snapshot":          func(f *board753) { f.command.Options.CanvasContext = nil },
		"the picture was there":      func(f *board753) { layer(f).AddedAfterLastTurn = false },
		"the new layer is a note":    func(f *board753) { layer(f).Type, layer(f).Handle, layer(f).Picture = "text", "", nil },
		"the picture is unreadable":  func(f *board753) { layer(f).Unreadable, layer(f).Handle, layer(f).Picture = true, "", nil },
		"the turn has an attachment": func(f *board753) { last(f).ImageURLs = []string{"attached-url"} },
		"the turn has a selection": func(f *board753) {
			f.command.Options.Selection = []chat.Attachment{{Kind: chat.AttachmentKindImage, URL: "selected-url"}}
		},
		"the person picked pictures by index": func(f *board753) { f.command.Options.ReferenceImageIndices = []int{1} },
		"the person names a picture":          func(f *board753) { last(f).Content = "用 @img1 做成 3D" },
		"the person names a board picture":    func(f *board753) { last(f).Content = "@canvas1 先不管，做刚才那张" },
		"the turn answers a direction card": func(f *board753) {
			f.command.ChoiceScope = &chat.ChoiceScope{Step: &chat.ChoiceStep{Tool: "create_model_3d_from_image"}}
		},
		"the turn answers another card": func(f *board753) {
			f.choices.cards = []chat.Choice{{ID: "card", State: chat.ChoiceAnswered, AnswerSource: chat.ChoiceAnsweredOnCard, AnswerMessageID: "user-2"}}
		},
		"the cards cannot be read":            func(f *board753) { f.choices.err = errors.New("unreadable") },
		"the turn continues an approved plan": func(f *board753) { f.command.Options.PlanContinuation = "plan-1" },
		"the turn runs a production-list item": func(f *board753) {
			f.command.Options.AssetListItemID = "item-1"
			last(f).ServerGenerated = true
		},
		"the reply looked at the board": func(f *board753) {
			f.command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: "view_canvas", Arguments: []byte(`{}`)}}
			f.command.Call.ID = round1Of
		},
		"the call names the board picture": func(f *board753) {
			f.call(round0Of, "create_model_3d_from_image", `{"prompt":"model","reference_handles":["@canvas1"]}`)
		},
		"the call names the board picture as its only handle": func(f *board753) {
			f.call(round0Of, "create_model_3d_from_image", `{"prompt":"model","reference_handles":"@Canvas1"}`)
		},
		"the views name the board picture": func(f *board753) {
			f.call(round0Of, "create_model_3d_from_views", `{"reference_handles":["@canvas1","@img2"],"reference_views":["front","back"]}`)
		},
		"the person asked with the views button": func(f *board753) {
			f.call(round0Of, "create_model_3d_from_views", `{"three_view_group":"run-1"}`)
			f.command.Options.Multiview = &chat.MultiviewRequest{Group: "run-1", Model: "tripo-v3.1-multiview", Views: []chat.MultiviewView{
				{View: "front", TaskID: "task-front", AssetID: "asset-front"}, {View: "back", AssetID: "upload-back"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newBoard753(t)
			change(fixture)
			fixture.wantSubmitted(name)
			if strings.Contains(fixture.log.String(), "board") {
				t.Errorf("logged a hand-back: %s", fixture.log.String())
			}
		})
	}

	// A model mention names no picture, and an older card was not answered now.
	fixture := newBoard753(t)
	last(fixture).Content = "像 @model1 那样，把这张做成 3D"
	fixture.choices.cards = []chat.Choice{{ID: "card", State: chat.ChoiceAnswered, AnswerSource: chat.ChoiceAnsweredOnCard, AnswerMessageID: "user-1"}}
	fixture.wantHandedBack("neither a picture handle nor this turn's card")
}

// The canvas turn binds its own snapshot, so it is refused or run by its own rules.
func TestCanvasTurnIsNotHandedBack_753(t *testing.T) {
	t.Parallel()
	fixture := newBoard753(t)
	fixture.command.Options.InputSource = fixture.schema.Context.CanvasInputSource
	if result := fixture.run(); strings.Contains(result.Error+result.AgentContent, "view_canvas") {
		t.Fatalf("canvas turn = %+v", result)
	}
}

// Other paid tools that read a picture are not checked.
func TestOnlyImageTo3DToolsAreHandedBack_753(t *testing.T) {
	t.Parallel()
	fixture := newBoard753(t)
	fixture.call(round0Of, "refine_image", `{"prompt":"redraw","reference_handles":["@img1"]}`)
	result := fixture.run()
	if result.NotFailure || strings.Contains(result.Error, "view_canvas") {
		t.Fatalf("refine_image = %+v", result)
	}
}

// Once per reply goes by the round, not by the number of calls: calls made side
// by side are all handed back, and the next round runs.
func TestBoardCheckCountsRoundsNotCalls_753(t *testing.T) {
	t.Parallel()
	old := `{"prompt":"model","reference_handles":["@img1"]}`
	const single = "create_model_3d_from_image"
	fixture := newBoard753(t)
	fixture.call(round0Two, single, old)
	fixture.command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: single, Arguments: []byte(old)}}
	fixture.wantHandedBack("the second of two parallel calls")

	fixture.call(round1Of, single, old)
	fixture.command.EarlierCalls = append(fixture.command.EarlierCalls, chat.ToolCall{ID: round0Two, Name: single, Arguments: []byte(old)})
	fixture.wantSubmitted("the same call in the next round")
	fixture.call(round1Of, "create_model_3d_from_views", `{"reference_handles":["@img1","@img2"],"reference_views":["front","back"]}`)
	fixture.wantSubmitted("the other image-to-3D tool in the next round")

	// A look at the board made side by side with the call came too late for it:
	// the Agent chose the picture before it read the result.
	fixture = newBoard753(t)
	fixture.call(round0Two, single, old)
	fixture.command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: "view_canvas", Arguments: []byte(`{}`)}}
	fixture.wantHandedBack("a look in the same round")
	fixture.call(round1Of, single, old)
	fixture.command.EarlierCalls = append(fixture.command.EarlierCalls, chat.ToolCall{ID: round0Two, Name: single, Arguments: []byte(old)})
	fixture.wantSubmitted("the round after the look")

	// Earlier rounds that did something else, or whose call was refused for
	// another reason, did not use up the one hand-back.
	for name, earlier := range map[string]chat.ToolCall{
		"another tool":            {ID: round0Of, Name: "inspect_image", Arguments: []byte(old)},
		"another paid tool":       {ID: round0Of, Name: "refine_image", Arguments: []byte(old)},
		"an unknown handle":       {ID: round0Of, Name: single, Arguments: []byte(`{"prompt":"model","reference_handles":["@img9"]}`)},
		"broken arguments":        {ID: round0Of, Name: single, Arguments: []byte(`{"prompt":`)},
		"a board picture's model": {ID: round0Of, Name: single, Arguments: []byte(`{"prompt":"model","reference_handles":["@canvas1"]}`)},
	} {
		fixture := newBoard753(t)
		fixture.command.Call.ID = round1Of
		fixture.command.EarlierCalls = []chat.ToolCall{earlier}
		fixture.wantHandedBack(name)
		fixture.command.Call.ID = round2Of
		fixture.command.EarlierCalls = append(fixture.command.EarlierCalls, chat.ToolCall{ID: round1Of, Name: single, Arguments: []byte(old)})
		fixture.wantSubmitted(name + ", then the round after the hand-back")
	}
}

// Under a round bound, a call is handed back only while the reply still has a
// round to look at the board and one to call again.
func TestBoardCheckLeavesRoomUnderTheRoundBound_753(t *testing.T) {
	t.Parallel()
	fixture := newBoard753(t)
	fixture.schema.Agent.MaxToolRoundsPerTurn = 4
	fixture.command.Call.ID = round1Of
	fixture.wantHandedBack("two rounds left")
	fixture.command.Call.ID = round2Of
	fixture.wantSubmitted("one round left")
	fixture.schema.Agent.MaxToolRoundsPerTurn = 0
	fixture.wantHandedBack("no bound")
}

// A call that already has its Task is only observed.
func TestBoundCallIsNotHandedBack_753(t *testing.T) {
	t.Parallel()
	fixture := newBoard753(t)
	fixture.command.BoundTaskID = "configured-task"
	fixture.gateway.tasks = []generation.Task{{ID: "configured-task", OwnerID: "owner-a", SessionID: "session-a", State: generation.TaskSucceeded, Offering: fixture.gateway.offerings[0],
		Input: json.RawMessage(`{}`), Assets: []generation.Asset{{ID: "model-thumb", Role: "thumbnail"}}}}
	fixture.gateway.tasks = append(fixture.gateway.tasks, fixture.gateway.tasks[0])
	if result := fixture.run(); result.TaskID != "configured-task" || fixture.gateway.submitted.OfferingID != "" {
		t.Fatalf("bound call = %+v", result)
	}
}

// A step already frozen for approval resumes as it is, whatever the board holds.
func TestPreparedStepIsNotHandedBack_753(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, err := sqlitetest.Open(filepath.Join(t.TempDir(), "board.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	now := time.Now().UTC()
	if _, err := repo.CreateSession(ctx, chat.Session{ID: "session-a", OwnerID: "owner-a", OwnerName: "Owner",
		Title: "test", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.StartTurn(ctx, "owner-a",
		chat.Message{ID: "user-2", SessionID: "session-a", Role: "user", Content: "model", CreatedAt: now},
		chat.Message{ID: reply753, SessionID: "session-a", Role: "assistant", Content: "pending", CreatedAt: now},
		chat.Event{SessionID: "session-a", Data: map[string]any{"type": "message.created"}, CreatedAt: now},
		chat.Stream{SessionID: "session-a", Status: "active"},
		chat.Turn{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: reply753,
			State: "running", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	fixture := newBoard753(t)
	fixture.command.Tool.IdempotencyKeyTemplate = "agent:{session_id}:{call_id}"
	// This gateway freezes no picture list; "preserve" asks for no proof of it.
	fixture.gateway.offerings[0].ReferenceSelectionPolicy = "preserve"
	gateway := &grantGateway{fakeGateway: fixture.gateway, repo: repo}
	executor, err := generationtool.New(generationtool.Config{Gateway: gateway, References: &countingReferences{},
		Operations: repo, Grants: &executiongrant.Service{Grants: repo, Prepared: repo}, Chat: fixture.schema,
		StopRequested: func(context.Context, string, string, string) (bool, error) { return false, nil }})
	if err != nil {
		t.Fatal(err)
	}
	board := fixture.command.Options.CanvasContext
	if result, err := executor.Execute(ctx, fixture.command, nil); err != nil || !result.NotFailure || gateway.preparedCount != 0 {
		t.Fatalf("new call = %+v prepared=%d %v; want it handed back before anything is frozen", result, gateway.preparedCount, err)
	}
	fixture.command.Options.CanvasContext = nil
	for _, name := range []string{"first run", "resume"} {
		result, err := executor.Execute(ctx, fixture.command, nil)
		if err != nil || result.NotFailure || gateway.preparedCount != 1 ||
			awaitedMessage(result.AgentContent) != fixture.schema.Agent.ConsentWaitingContent {
			t.Fatalf("%s = %+v prepared=%d %v", name, result, gateway.preparedCount, err)
		}
		fixture.command.Options.CanvasContext = board
	}
}
