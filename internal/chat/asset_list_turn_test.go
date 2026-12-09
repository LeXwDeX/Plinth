package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/project"
)

const (
	itemTurnOwnerID   = "owner-a"
	itemTurnProjectID = "project-a"
	itemTurnListID    = "alist_1"
	itemTurnItemID    = "aitem_1"
	itemTurnSessionID = "session-item-turn"
)

// itemTurnRuns answers ItemByID for the item-turn tests; the embedded nil
// interface keeps the rest of assetlist.RunStore out of the fixture.
type itemTurnRuns struct {
	assetlist.RunStore
	items map[string]assetlist.Item
	err   error
}

func itemTurnRunsKey(ownerID, listID, itemID string) string {
	return ownerID + "/" + listID + "/" + itemID
}

func (runs *itemTurnRuns) ItemByID(_ context.Context, ownerID, listID, itemID string) (assetlist.Item, error) {
	if runs.err != nil {
		return assetlist.Item{}, runs.err
	}
	item, found := runs.items[itemTurnRunsKey(ownerID, listID, itemID)]
	if !found {
		return assetlist.Item{}, assetlist.ErrNotFound
	}
	return item, nil
}

// RunSummaries keeps list reads undecorated in this fixture.
func (runs *itemTurnRuns) RunSummaries(_ context.Context, _, _ string) (map[string]assetlist.RunSummary, error) {
	return nil, nil
}

func workingItemTurnItem() assetlist.Item {
	return assetlist.Item{
		ID: itemTurnItemID, OwnerID: itemTurnOwnerID, SessionID: itemTurnSessionID,
		State: assetlist.StateWorking, Name: "Knight",
		References: []project.Reference{{TaskID: "task-1", AssetID: "asset-1"}},
	}
}

func itemTurnRunsWith(item assetlist.Item) *itemTurnRuns {
	return &itemTurnRuns{items: map[string]assetlist.Item{
		itemTurnRunsKey(itemTurnOwnerID, itemTurnListID, item.ID): item,
	}}
}

// newItemTurnService builds the chat service over the runs fixture and one
// item sub-session in the project.
func newItemTurnService(
	t *testing.T,
	runs assetlist.RunStore,
	repository chat.Repository,
) *chat.Service {
	t.Helper()
	return newItemTurnServiceWith(t, runs, repository, nil)
}

// newItemTurnServiceWith additionally installs the attachment handle policy
// and the verifier (which may also resolve the item's references, #328).
func newItemTurnServiceWith(
	t *testing.T,
	runs assetlist.RunStore,
	repository chat.Repository,
	verifier chat.AttachmentVerifier,
) *chat.Service {
	t.Helper()
	schema := defaultAssetListSchema(t)
	listService, err := assetlist.New(assetlist.Config{
		Repository:      newAssetListRepo(),
		Schema:          schema,
		ProjectMaxItems: 20,
		Runs:            runs,
	})
	if err != nil {
		t.Fatal(err)
	}
	service := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
		config.Handles = chat.HandlePolicy{Prefixes: map[string]string{chat.AttachmentKindImage: "@img"}}
		config.Attachments = verifier
	})
	service.SetAssetLists(chat.AssetListPolicy{
		Service: listService, Schema: schema, StepsEnabled: true,
	})
	return service
}

func newItemTurnRepository() *memoryChatRepository {
	repository := newMemoryChatRepository()
	repository.sessions[itemTurnSessionID] = chat.Session{
		ID: itemTurnSessionID, OwnerID: itemTurnOwnerID, ProjectID: itemTurnProjectID,
	}
	return repository
}

func itemTurnInput(continuation string) chat.StartItemTurnInput {
	return chat.StartItemTurnInput{
		OwnerID: itemTurnOwnerID, SessionID: itemTurnSessionID,
		ProjectID: itemTurnProjectID, ListID: itemTurnListID, ItemID: itemTurnItemID,
		Continuation: continuation,
	}
}

// StartItemTurn records the runner's continuation as the user message, the
// assistant placeholder, and freezes the item and its references with the
// turn, including across the options JSON round trip of persistence.
func TestStartItemTurnFreezesTheItemAndItsReferences(t *testing.T) {
	repository := newItemTurnRepository()
	service := newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), repository)
	ctx := context.Background()

	assistant, options, err := service.StartItemTurn(ctx, itemTurnInput("  继续第 1 步  "))
	if err != nil {
		t.Fatal(err)
	}
	if assistant.ID == "" || assistant.SessionID != itemTurnSessionID ||
		assistant.Role != "configured-assistant" || assistant.Content != "configured-pending" {
		t.Fatalf("assistant placeholder = %+v", assistant)
	}
	messages := repository.messages[itemTurnSessionID]
	if len(messages) != 2 || messages[0].Role != "configured-user" || messages[0].Content != "继续第 1 步" {
		t.Fatalf("stored messages = %+v", messages)
	}
	if options.AssetListItemID != itemTurnItemID || len(options.AssetListReferences) != 1 ||
		options.AssetListReferences[0].TaskID != "task-1" || options.AssetListReferences[0].AssetID != "asset-1" {
		t.Fatalf("returned options = %+v", options)
	}
	stored, err := service.GetTurn(ctx, itemTurnOwnerID, itemTurnSessionID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Options.AssetListItemID != itemTurnItemID ||
		len(stored.Options.AssetListReferences) != 1 ||
		stored.Options.AssetListReferences[0] != (project.Reference{TaskID: "task-1", AssetID: "asset-1"}) {
		t.Fatalf("stored turn options = %+v", stored.Options)
	}
	if stored.Options.ProjectID != itemTurnProjectID {
		t.Fatalf("stored project = %q; want %q", stored.Options.ProjectID, itemTurnProjectID)
	}
	encoded, err := json.Marshal(stored.Options)
	if err != nil {
		t.Fatal(err)
	}
	var decoded chat.TurnOptions
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.AssetListItemID != itemTurnItemID || len(decoded.AssetListReferences) != 1 ||
		decoded.AssetListReferences[0].AssetID != "asset-1" {
		t.Fatalf("round-tripped options = %+v", decoded)
	}
	if !strings.Contains(string(encoded), `"AssetListItemID":"`+itemTurnItemID+`"`) ||
		!strings.Contains(string(encoded), `"AssetListReferences"`) {
		t.Fatalf("options JSON misses the frozen marks: %s", encoded)
	}
}

// An item the owner does not have in the named list is refused with the
// item-specific error, never a session error.
func TestStartItemTurnRefusesAForeignItem(t *testing.T) {
	service := newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), newItemTurnRepository())
	ctx := context.Background()
	input := itemTurnInput("go")
	input.OwnerID = "owner-b"
	if _, _, err := service.StartItemTurn(ctx, input); !errors.Is(err, chat.ErrAssetListItemNotFound) {
		t.Fatalf("foreign owner = %v; want ErrAssetListItemNotFound", err)
	}
	input = itemTurnInput("go")
	input.ItemID = "aitem_missing"
	if _, _, err := service.StartItemTurn(ctx, input); !errors.Is(err, chat.ErrAssetListItemNotFound) {
		t.Fatalf("missing item = %v; want ErrAssetListItemNotFound", err)
	}
}

// The item must be the sub-session of this very session and still working.
func TestStartItemTurnRefusesAMismatchedOrFinishedItem(t *testing.T) {
	ctx := context.Background()
	otherSession := workingItemTurnItem()
	otherSession.SessionID = "session-other"
	service := newItemTurnService(t, itemTurnRunsWith(otherSession), newItemTurnRepository())
	if _, _, err := service.StartItemTurn(ctx, itemTurnInput("go")); !errors.Is(err, chat.ErrAssetListItemSessionMismatch) {
		t.Fatalf("foreign session item = %v; want ErrAssetListItemSessionMismatch", err)
	}

	todo := workingItemTurnItem()
	todo.State = assetlist.StateTodo
	service = newItemTurnService(t, itemTurnRunsWith(todo), newItemTurnRepository())
	if _, _, err := service.StartItemTurn(ctx, itemTurnInput("go")); !errors.Is(err, chat.ErrAssetListItemNotWorking) {
		t.Fatalf("todo item = %v; want ErrAssetListItemNotWorking", err)
	}
}

// The stored session, not the runner's claim, decides the project; an
// unknown session is ErrSessionNotFound.
func TestStartItemTurnRefusesASessionOutsideTheProject(t *testing.T) {
	ctx := context.Background()
	repository := newItemTurnRepository()
	service := newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), repository)
	input := itemTurnInput("go")
	input.ProjectID = "project-b"
	if _, _, err := service.StartItemTurn(ctx, input); !errors.Is(err, chat.ErrAssetListItemProjectMismatch) {
		t.Fatalf("foreign project = %v; want ErrAssetListItemProjectMismatch", err)
	}

	repository.sessions[itemTurnSessionID] = chat.Session{
		ID: itemTurnSessionID, OwnerID: itemTurnOwnerID, ProjectID: itemTurnProjectID,
	}
	repository.sessions["session-unknown"] = chat.Session{
		ID: "session-unknown", OwnerID: itemTurnOwnerID, ProjectID: itemTurnProjectID,
	}
	item := workingItemTurnItem()
	item.SessionID = "session-unknown"
	service = newItemTurnService(t, itemTurnRunsWith(item), repository)
	input = itemTurnInput("go")
	input.SessionID = ""
	if _, _, err := service.StartItemTurn(ctx, input); !errors.Is(err, chat.ErrAssetListItemSessionMismatch) {
		t.Fatalf("empty session = %v; want ErrAssetListItemSessionMismatch", err)
	}
	delete(repository.sessions, itemTurnSessionID)
	service = newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), repository)
	if _, _, err := service.StartItemTurn(ctx, itemTurnInput("go")); !errors.Is(err, chat.ErrSessionNotFound) {
		t.Fatalf("unknown session = %v; want ErrSessionNotFound", err)
	}
}

// activeTurnRepository fails the turn write the way an already-running turn
// does; the other repository reads delegate.
type activeTurnRepository struct {
	chat.Repository
}

func (activeTurnRepository) StartTurn(
	context.Context, string, chat.Message, chat.Message, chat.Event, chat.Stream, chat.Turn,
) (chat.Message, chat.Event, error) {
	return chat.Message{}, chat.Event{}, chat.ErrTurnActive
}

// An active turn of the session is surfaced, not swallowed.
func TestStartItemTurnSurfacesAnActiveTurn(t *testing.T) {
	repository := newItemTurnRepository()
	service := newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), activeTurnRepository{repository})
	if _, _, err := service.StartItemTurn(context.Background(), itemTurnInput("go")); !errors.Is(err, chat.ErrTurnActive) {
		t.Fatalf("active turn = %v; want ErrTurnActive", err)
	}
}

// A request that carries the server-only marks has them replaced before the
// turn is stored: StartTurn (the request entry) cannot forge an item turn.
func TestStartTurnClearsClientSuppliedAssetListMarks(t *testing.T) {
	repository := newItemTurnRepository()
	service := newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), repository)
	ctx := context.Background()
	assistant, err := service.StartTurn(ctx, chat.StartTurn{
		OwnerID: itemTurnOwnerID, SessionID: itemTurnSessionID, Content: "hello",
		Options: chat.TurnOptions{
			AssetListItemID:     "aitem_forged",
			AssetListReferences: []project.Reference{{TaskID: "task-forged", AssetID: "asset-forged"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := service.GetTurn(ctx, itemTurnOwnerID, itemTurnSessionID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Options.AssetListItemID != "" || len(stored.Options.AssetListReferences) != 0 {
		t.Fatalf("client marks survived = %+v", stored.Options)
	}
}

// A deployment without the asset-list workflow refuses item turns.
func TestStartItemTurnWithoutAssetLists(t *testing.T) {
	service := newChatService(t, newItemTurnRepository())
	if _, _, err := service.StartItemTurn(context.Background(), itemTurnInput("go")); !errors.Is(err, chat.ErrAssetListTurnUnavailable) {
		t.Fatalf("unavailable = %v; want ErrAssetListTurnUnavailable", err)
	}
}

// itemTurnAttachments is the reference resolver stub of the item-turn tests:
// the real resolver maps the stored references to platform attachments, while
// these tests check that StartItemTurn passes exactly the frozen references
// and that the assigned handle reaches the Agent.
type itemTurnAttachments struct {
	attachments []chat.Attachment
	references  []project.Reference
	calls       int
	err         error
}

func (refs *itemTurnAttachments) VerifyAttachment(
	context.Context, string, string, chat.AttachmentRef,
) (chat.Attachment, error) {
	return chat.Attachment{}, chat.ErrAttachmentRejected
}

func (refs *itemTurnAttachments) ItemReferenceAttachments(
	_ context.Context, _ string, references []project.Reference,
) ([]chat.Attachment, error) {
	refs.calls++
	refs.references = append([]project.Reference(nil), references...)
	if refs.err != nil {
		return nil, refs.err
	}
	return append([]chat.Attachment(nil), refs.attachments...), nil
}

// A crop-reference item starts with both pictures its model needs: the crop
// (identity and composition reference) and the source scene (style reference),
// each carrying the service-assigned role and its own handle (#331).
func TestStartItemTurnInjectsCropAndSourceSceneAttachments(t *testing.T) {
	repository := newItemTurnRepository()
	item := workingItemTurnItem()
	item.References = []project.Reference{{InputAssetID: "crop_1"}}
	resolver := &itemTurnAttachments{attachments: []chat.Attachment{{
		Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleCrop,
		AssetID: "crop_1", URL: "/configured/inputs/crop_1",
	}, {
		Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleSourceScene,
		AssetID: "scene_1", URL: "/configured/inputs/scene_1",
	}}}
	service := newItemTurnServiceWith(t, itemTurnRunsWith(item), repository, resolver)
	_, options, err := service.StartItemTurn(context.Background(), itemTurnInput("开始"))
	if err != nil {
		t.Fatal(err)
	}
	if resolver.calls != 1 || len(resolver.references) != 1 ||
		resolver.references[0] != (project.Reference{InputAssetID: "crop_1"}) {
		t.Fatalf("resolver calls=%d references=%+v", resolver.calls, resolver.references)
	}
	want := []struct{ handle, role, assetID string }{
		{"@img1", chat.AttachmentRoleCrop, "crop_1"},
		{"@img2", chat.AttachmentRoleSourceScene, "scene_1"},
	}
	if len(options.Selection) != len(want) {
		t.Fatalf("selection = %+v", options.Selection)
	}
	for index, expected := range want {
		got := options.Selection[index]
		if got.Handle != expected.handle || got.Role != expected.role || got.AssetID != expected.assetID {
			t.Fatalf("selection[%d] = %+v; want %+v", index, got, expected)
		}
	}
	messages := repository.messages[itemTurnSessionID]
	if len(messages) != 2 || len(messages[0].Attachments) != len(want) {
		t.Fatalf("user message attachments = %+v", messages)
	}
	for index, expected := range want {
		got := messages[0].Attachments[index]
		if got.Handle != expected.handle || got.Role != expected.role || got.AssetID != expected.assetID {
			t.Fatalf("message attachment[%d] = %+v; want %+v", index, got, expected)
		}
	}
}

// The item sub-session starts with its frozen references as handled
// attachments: the stored turn and the user message carry the same handle, so
// the Agent can name @imgN and the ordinary handle lookup returns the picture
// URL the generation reference resolver accepts.
func TestStartItemTurnInjectsTheFrozenReferencesAsHandledAttachments(t *testing.T) {
	repository := newItemTurnRepository()
	resolver := &itemTurnAttachments{attachments: []chat.Attachment{{
		Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleGenerated,
		TaskID: "task-1", AssetID: "asset-1",
		URL: "/configured/tasks/task-1/assets/asset-1",
	}}}
	service := newItemTurnServiceWith(t, itemTurnRunsWith(workingItemTurnItem()), repository, resolver)
	assistant, options, err := service.StartItemTurn(context.Background(), itemTurnInput("继续"))
	if err != nil {
		t.Fatal(err)
	}
	if resolver.calls != 1 || len(resolver.references) != 1 ||
		resolver.references[0] != (project.Reference{TaskID: "task-1", AssetID: "asset-1"}) {
		t.Fatalf("resolver calls=%d references=%+v", resolver.calls, resolver.references)
	}
	if len(options.Selection) != 1 || options.Selection[0].Handle != "@img1" ||
		options.Selection[0].URL != "/configured/tasks/task-1/assets/asset-1" ||
		options.Selection[0].TaskID != "task-1" || options.Selection[0].AssetID != "asset-1" {
		t.Fatalf("frozen selection = %+v", options.Selection)
	}
	messages := repository.messages[itemTurnSessionID]
	if len(messages) != 2 || len(messages[0].Attachments) != 1 ||
		messages[0].Attachments[0].Handle != "@img1" || messages[0].Attachments[0].ImageSlot != 0 {
		t.Fatalf("user message attachments = %+v", messages)
	}
	stored, err := service.GetTurn(context.Background(), itemTurnOwnerID, itemTurnSessionID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(stored.Options)
	if err != nil {
		t.Fatal(err)
	}
	var decoded chat.TurnOptions
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Selection) != 1 || decoded.Selection[0].Handle != "@img1" ||
		decoded.Selection[0].URL != "/configured/tasks/task-1/assets/asset-1" {
		t.Fatalf("round-tripped selection = %+v", decoded.Selection)
	}
	policy, _ := handlePolicyForTest(t)
	resolved, err := policy.ResolveHandles(messages, decoded.Selection, []string{"@img1"}, chat.AttachmentKindImage)
	if err != nil || len(resolved) != 1 ||
		resolved[0].URL != "/configured/tasks/task-1/assets/asset-1" {
		t.Fatalf("handle resolution = %+v, %v", resolved, err)
	}
}

// StartTurn is the request entry and never reaches the item resolver: a
// request cannot attach the references of an item it does not run.
func TestStartTurnNeverInjectsItemReferences(t *testing.T) {
	repository := newItemTurnRepository()
	resolver := &itemTurnAttachments{attachments: []chat.Attachment{{
		Kind: chat.AttachmentKindImage, AssetID: "asset-forged",
	}}}
	service := newItemTurnServiceWith(t, itemTurnRunsWith(workingItemTurnItem()), repository, resolver)
	assistant, err := service.StartTurn(context.Background(), chat.StartTurn{
		OwnerID: itemTurnOwnerID, SessionID: itemTurnSessionID, Content: "hello",
		Options: chat.TurnOptions{
			AssetListItemID:     "aitem_forged",
			AssetListReferences: []project.Reference{{TaskID: "task-forged", AssetID: "asset-forged"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolver.calls != 0 {
		t.Fatalf("the request path called the item resolver %d times", resolver.calls)
	}
	stored, err := service.GetTurn(context.Background(), itemTurnOwnerID, itemTurnSessionID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Options.Selection) != 0 || stored.Options.AssetListItemID != "" ||
		len(stored.Options.AssetListReferences) != 0 {
		t.Fatalf("client-supplied item context survived: %+v", stored.Options)
	}
}

// A reference that cannot be mapped fails the start instead of silently
// running the item without its source pictures.
func TestStartItemTurnSurfacesAnUnresolvableReference(t *testing.T) {
	resolver := &itemTurnAttachments{err: errors.New("reference store unavailable")}
	service := newItemTurnServiceWith(t, itemTurnRunsWith(workingItemTurnItem()), newItemTurnRepository(), resolver)
	_, _, err := service.StartItemTurn(context.Background(), itemTurnInput("go"))
	if err == nil || !strings.Contains(err.Error(), "reference store unavailable") {
		t.Fatalf("error = %v", err)
	}
}

// The self-check limits count from the person's latest message (#873). The
// text the production-list runner composes for each item turn is stored as a
// user message too, but nobody wrote it: it must not move the start (#962).
func TestSelfCheckTurnStartIgnoresServerStartedItemTurns(t *testing.T) {
	repository := newItemTurnRepository()
	service := newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), repository)
	ctx := context.Background()
	personAt := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	repository.messages[itemTurnSessionID] = []chat.Message{{
		ID: "person-1", SessionID: itemTurnSessionID, Role: "configured-user",
		Content: "做这个清单项", CreatedAt: personAt,
	}}

	assistant, _, err := service.StartItemTurn(ctx, itemTurnInput("继续第 1 步"))
	if err != nil {
		t.Fatal(err)
	}
	stored := repository.messages[itemTurnSessionID]
	if len(stored) != 3 || stored[1].Role != "configured-user" || !stored[1].ServerGenerated {
		t.Fatalf("the item turn's user message is not marked server-generated: %+v", stored)
	}
	since, err := service.SelfCheckTurnStart(ctx, itemTurnOwnerID, itemTurnSessionID)
	if err != nil || !since.Equal(personAt) {
		t.Fatalf("since = %v, %v; want the person's message at %v, not the runner's continuation", since, err, personAt)
	}

	// The person writes in the item's session once the turn is over: that
	// message starts the count again.
	if err := repository.UpdateTurnState(ctx, assistant.ID, "configured-turn-done", "", personAt); err != nil {
		t.Fatal(err)
	}
	next, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: itemTurnOwnerID, SessionID: itemTurnSessionID, Content: "再查一轮"})
	if err != nil {
		t.Fatal(err)
	}
	stored = repository.messages[itemTurnSessionID]
	if len(stored) != 5 || stored[3].ServerGenerated || next.ID != stored[4].ID {
		t.Fatalf("the person's message is marked server-generated: %+v", stored)
	}
	since, err = service.SelfCheckTurnStart(ctx, itemTurnOwnerID, itemTurnSessionID)
	if err != nil || !since.Equal(stored[3].CreatedAt) {
		t.Fatalf("since = %v, %v; want the person's new message at %v", since, err, stored[3].CreatedAt)
	}
}

// A session the runner drove from its first turn has no message of a person:
// the whole record counts, as for a session without any user message.
func TestSelfCheckTurnStartWithOnlyServerMessagesCountsTheWholeRecord(t *testing.T) {
	repository := newItemTurnRepository()
	service := newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), repository)
	ctx := context.Background()
	if _, _, err := service.StartItemTurn(ctx, itemTurnInput("继续第 1 步")); err != nil {
		t.Fatal(err)
	}
	since, err := service.SelfCheckTurnStart(ctx, itemTurnOwnerID, itemTurnSessionID)
	if err != nil || !since.IsZero() {
		t.Fatalf("since = %v, %v; want zero", since, err)
	}
}

// The turn that reworks an item the person returned is the person's doing
// (#962): its message starts the self-check count again, unlike a plain
// continuation.
func TestSelfCheckTurnStartCountsFromAPersonInitiatedItemTurn(t *testing.T) {
	repository := newItemTurnRepository()
	service := newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), repository)
	ctx := context.Background()
	personAt := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	repository.messages[itemTurnSessionID] = []chat.Message{{
		ID: "person-1", SessionID: itemTurnSessionID, Role: "configured-user",
		Content: "做这个清单项", CreatedAt: personAt,
	}}
	input := itemTurnInput("返工：风格不对")
	input.PersonInitiated = true
	if _, _, err := service.StartItemTurn(ctx, input); err != nil {
		t.Fatal(err)
	}
	stored := repository.messages[itemTurnSessionID]
	if len(stored) != 3 || stored[1].ServerGenerated {
		t.Fatalf("a rework turn's message is marked server-generated: %+v", stored)
	}
	since, err := service.SelfCheckTurnStart(ctx, itemTurnOwnerID, itemTurnSessionID)
	if err != nil || !since.Equal(stored[1].CreatedAt) || since.Equal(personAt) {
		t.Fatalf("since = %v, %v; want the rework message at %v", since, err, stored[1].CreatedAt)
	}
}
