package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

func TestSessionLifecycleIsOwnerScopedAndUsesConfiguredDefault(t *testing.T) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	ctx := context.Background()

	created, err := service.CreateSession(
		ctx,
		"owner-a",
		"Configured Owner",
		"   ",
	)
	if err != nil {
		t.Fatal(err)
	}
	if created.Title != "configured default title" {
		t.Fatalf("title = %q", created.Title)
	}
	if _, err := service.RenameSession(
		ctx,
		"owner-b",
		created.ID,
		"not allowed",
	); !errors.Is(err, chat.ErrSessionNotFound) {
		t.Fatalf("cross-owner rename error = %v", err)
	}
	updated, err := service.RenameSession(
		ctx,
		"owner-a",
		created.ID,
		"  configured title  ",
	)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "configured title" {
		t.Fatalf("updated title = %q", updated.Title)
	}

	other, err := service.CreateSession(
		ctx,
		"owner-b",
		"Other",
		"other title",
	)
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := service.ListSessions(ctx, "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].ID != created.ID {
		t.Fatalf("owner-a sessions = %#v; other = %#v", sessions, other)
	}
	if err := service.DeleteSession(ctx, "owner-b", created.ID); !errors.Is(
		err,
		chat.ErrSessionNotFound,
	) {
		t.Fatalf("cross-owner delete error = %v", err)
	}
	if err := service.DeleteSession(ctx, "owner-a", created.ID); err != nil {
		t.Fatal(err)
	}
}

func TestListSessionsPageReportsTheOwnerAndSearchTotal(t *testing.T) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	ctx := context.Background()
	for _, title := range []string{"cat one", "cat two", "dog"} {
		if _, err := service.CreateSession(ctx, "owner-a", "Owner", title); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.CreateSession(ctx, "owner-b", "Other", "cat three"); err != nil {
		t.Fatal(err)
	}
	page, err := service.ListSessionsPage(ctx, "owner-a", chat.SessionListQuery{Search: "cat", Limit: 1})
	if err != nil || len(page.Sessions) != 1 || page.Total != 2 {
		t.Fatalf("page = %d sessions, total %d: %v", len(page.Sessions), page.Total, err)
	}
	empty, err := service.ListSessionsPage(ctx, "owner-a", chat.SessionListQuery{Search: "missing", Limit: 10})
	if err != nil || len(empty.Sessions) != 0 || empty.Total != 0 {
		t.Fatalf("empty page = %d sessions, total %d: %v", len(empty.Sessions), empty.Total, err)
	}
	if _, err := service.ListSessionsPage(ctx, "owner-a", chat.SessionListQuery{Search: "cat", Limit: 0}); !errors.Is(err, chat.ErrInvalidSessionPage) {
		t.Fatalf("invalid limit error = %v", err)
	}
}

func TestStartTurnPersistsConfiguredRolesPendingStateAndCreatedEvent(
	t *testing.T,
) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	ctx := context.Background()
	session, err := service.CreateSession(
		ctx,
		"owner-a",
		"Owner",
		"chat",
	)
	if err != nil {
		t.Fatal(err)
	}

	assistant, err := service.StartTurn(ctx, chat.StartTurn{
		OwnerID:   "owner-a",
		SessionID: session.ID,
		Content:   " configured content ",
		ImageURLs: []string{"/configured/image"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if assistant.Role != "configured-assistant" ||
		assistant.Content != "configured-pending" {
		t.Fatalf("assistant = %#v", assistant)
	}
	messages, err := repository.ListMessages(
		ctx,
		"owner-a",
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 ||
		messages[0].Role != "configured-user" ||
		messages[0].Content != "configured content" {
		t.Fatalf("messages = %#v", messages)
	}
	events, found, err := repository.ListEvents(
		ctx,
		"owner-a",
		session.ID,
		0,
	)
	if err != nil || !found {
		t.Fatalf("events found=%t error=%v", found, err)
	}
	if len(events) != 1 ||
		events[0].Data["configured-kind"] != "configured-message-created" ||
		events[0].Data["configured-message"] != assistant.ID {
		t.Fatalf("events = %#v", events)
	}
}

func TestStartTurnRejectsSemanticallyEmptyInput(t *testing.T) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	_, err := service.StartTurn(context.Background(), chat.StartTurn{
		OwnerID:   "owner-a",
		SessionID: "session-a",
		Content:   " ",
	})
	if !errors.Is(err, chat.ErrEmptyMessage) {
		t.Fatalf("error = %v", err)
	}
}

// #373: a structured multiview request names the model of its turn, and the
// turn is refused at once when that model is not an available multiview
// Offering: before any message is stored, not after the Agent has run.
func TestStartTurnRefusesAMultiviewRequestForAModelThatTakesNoViews(t *testing.T) {
	ctx := context.Background()
	request := func(model string) *chat.MultiviewRequest {
		return &chat.MultiviewRequest{Model: model, Views: []chat.MultiviewView{
			{View: "front", AssetID: "asset-front"}, {View: "left", AssetID: "asset-left"}}}
	}
	start := func(service *chat.Service, session chat.Session, model string) error {
		_, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "3D",
			Options: chat.TurnOptions{Multiview: request(model)}})
		return err
	}

	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	var asked []string
	service.SetMultiviewModelValid(func(model string) bool {
		asked = append(asked, model)
		return model == "tripo-p2-multiview"
	})
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if err := start(service, session, "rodin-gen-2.5"); !errors.Is(err, chat.ErrMultiviewModelUnavailable) {
		t.Fatalf("a model that takes no views: error = %v", err)
	}
	if err := start(service, session, "missing-model"); !errors.Is(err, chat.ErrMultiviewModelUnavailable) {
		t.Fatalf("an unknown model: error = %v", err)
	}
	messages, err := repository.ListMessages(ctx, "owner-a", session.ID)
	if err != nil || len(messages) != 0 {
		t.Fatalf("a refused request stored messages %#v (%v)", messages, err)
	}
	if err := start(service, session, "tripo-p2-multiview"); err != nil {
		t.Fatalf("an available multiview model was refused: %v", err)
	}
	if want := []string{"rodin-gen-2.5", "missing-model", "tripo-p2-multiview"}; !reflect.DeepEqual(asked, want) {
		t.Fatalf("the check was asked %v, want %v", asked, want)
	}

	// A malformed request stays the shape error, whatever the check says; a
	// turn without a request never asks the check.
	// #752: one view is a valid shape now (an ordered model takes one front
	// picture); a request without any view is still malformed.
	malformed := &chat.MultiviewRequest{Model: "tripo-p2-multiview", Views: []chat.MultiviewView{}}
	other, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: other.ID, Content: "3D",
		Options: chat.TurnOptions{Multiview: malformed}}); !errors.Is(err, chat.ErrInvalidMultiview) {
		t.Fatalf("no view: error = %v", err)
	}
	asked = nil
	if _, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: other.ID, Content: "hello"}); err != nil || len(asked) != 0 {
		t.Fatalf("a plain turn asked the multiview check %v (%v)", asked, err)
	}

	// An assembly without the check (no Catalog) accepts any well-formed request.
	bare := newChatService(t, newMemoryChatRepository())
	bareSession, err := bare.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if err := start(bare, bareSession, "rodin-gen-2.5"); err != nil {
		t.Fatalf("an assembly without the check refused a request: %v", err)
	}
}

// #752 review: a request's shape takes one view, but how few views a model
// takes is the chosen Offering's own bound (its multiview min_items). A request
// with fewer views than that is refused before the turn starts, with or
// without a group, and nothing is stored.
func TestStartTurnRefusesAMultiviewRequestWithFewerViewsThanItsModelTakes(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	service.SetMultiviewModelValid(func(string) bool { return true })
	type asked struct {
		model string
		views int
	}
	var checks []asked
	service.SetMultiviewViewsFit(func(request chat.MultiviewRequest) bool {
		checks = append(checks, asked{request.Model, len(request.Views)})
		return request.Model == "meshy-7.5-multiview" || len(request.Views) >= 2
	})
	start := func(request *chat.MultiviewRequest) error {
		session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
		if err != nil {
			t.Fatal(err)
		}
		_, err = service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "3D",
			Options: chat.TurnOptions{Multiview: request}})
		return err
	}
	front := chat.MultiviewView{View: "front", TaskID: "task-front", AssetID: "asset-front"}
	for _, request := range []*chat.MultiviewRequest{
		{Model: "tripo-v3.1-multiview", Views: []chat.MultiviewView{front}},
		{Group: "run-1", Model: "tripo-v3.1-multiview", Views: []chat.MultiviewView{front}},
	} {
		if err := start(request); !errors.Is(err, chat.ErrInvalidMultiview) {
			t.Fatalf("one view for a labelled model (group %q): error = %v", request.Group, err)
		}
	}
	sessions, err := service.ListSessions(ctx, "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range sessions {
		if messages, _ := repository.ListMessages(ctx, "owner-a", session.ID); len(messages) != 0 {
			t.Fatalf("a refused request stored messages %#v", messages)
		}
	}
	if err := start(&chat.MultiviewRequest{Group: "run-1", Model: "meshy-7.5-multiview", Views: []chat.MultiviewView{front}}); err != nil {
		t.Fatalf("one front for an ordered model was refused: %v", err)
	}
	want := []asked{{"tripo-v3.1-multiview", 1}, {"tripo-v3.1-multiview", 1}, {"meshy-7.5-multiview", 1}}
	if !reflect.DeepEqual(checks, want) {
		t.Fatalf("the views check was asked %v, want %v", checks, want)
	}
}

func TestListMessagesHealsStaleOrphanUsingConfiguredPresentation(
	t *testing.T,
) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{
		OwnerID:   "owner-a",
		SessionID: session.ID,
		Content:   "create",
	})
	if err != nil {
		t.Fatal(err)
	}
	assistant.CreatedAt = time.Date(
		2026,
		7,
		26,
		9,
		58,
		0,
		0,
		time.UTC,
	)
	assistant.ToolCalls = []chat.ToolCall{{
		ID:        "call-a",
		Name:      "tool-a",
		Arguments: []byte(`{"configured-prompt":"paint a castle"}`),
	}}
	if err := service.UpdateMessage(ctx, "owner-a", assistant); err != nil {
		t.Fatal(err)
	}
	if err := repository.UpdateTurnState(
		ctx,
		assistant.ID,
		"configured-turn-done",
		"",
		assistant.CreatedAt,
	); err != nil {
		t.Fatal(err)
	}

	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 ||
		messages[1].Content != "configured interrupted paint" {
		t.Fatalf("messages = %#v", messages)
	}
}

// The self-check counters count from the person's latest message (#873). Late
// approval results are posted as assistant messages without a user message, so
// the scan pages back past them instead of falling back to the whole record.
func TestSelfCheckTurnStartPagesPastAssistantOnlyMessages(t *testing.T) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if since, err := service.SelfCheckTurnStart(ctx, "owner-a", session.ID); err != nil || !since.IsZero() {
		t.Fatalf("empty session since = %v, %v", since, err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "create"})
	if err != nil {
		t.Fatal(err)
	}
	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil || len(messages) != 2 || messages[1].ID != assistant.ID {
		t.Fatalf("messages = %#v, %v", messages, err)
	}
	user := messages[0]
	for index := range 20 {
		if _, _, err := service.PostAssistantMessage(ctx, "owner-a", chat.Message{
			ID:        "late-result-" + strconv.Itoa(index),
			SessionID: session.ID,
			Content:   "approval result",
			CreatedAt: user.CreatedAt.Add(time.Duration(index+1) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	since, err := service.SelfCheckTurnStart(ctx, "owner-a", session.ID)
	if err != nil || !since.Equal(user.CreatedAt) || since.IsZero() {
		t.Fatalf("since = %v, %v; want the user message at %v", since, err, user.CreatedAt)
	}
	if _, err := service.SelfCheckTurnStart(ctx, "owner-b", session.ID); !errors.Is(err, chat.ErrSessionNotFound) {
		t.Fatalf("foreign session error = %v", err)
	}
}

func TestListMessagesPageHealsStaleOrphanAndRejectsBadQueries(
	t *testing.T,
) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{
		OwnerID:   "owner-a",
		SessionID: session.ID,
		Content:   "create",
	})
	if err != nil {
		t.Fatal(err)
	}
	assistant.CreatedAt = time.Date(2026, 7, 26, 9, 58, 0, 0, time.UTC)
	assistant.ToolCalls = []chat.ToolCall{{
		ID:        "call-a",
		Name:      "tool-a",
		Arguments: []byte(`{"configured-prompt":"paint a castle"}`),
	}}
	if err := service.UpdateMessage(ctx, "owner-a", assistant); err != nil {
		t.Fatal(err)
	}
	if err := repository.UpdateTurnState(ctx, assistant.ID, "configured-turn-done", "", assistant.CreatedAt); err != nil {
		t.Fatal(err)
	}

	page, err := service.ListMessagesPage(ctx, "owner-a", session.ID, chat.MessageListQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 || page.Messages[0].ID != assistant.ID ||
		page.Messages[0].Content != "configured interrupted paint" || page.NextCursor == "" {
		t.Fatalf("page = %#v", page)
	}
	older, err := service.ListMessagesPage(ctx, "owner-a", session.ID, chat.MessageListQuery{Before: page.NextCursor, Limit: 1})
	if err != nil || len(older.Messages) != 1 || older.Messages[0].Content != "create" || older.NextCursor != "" {
		t.Fatalf("older page = %#v, %v", older, err)
	}
	if _, err := service.ListMessagesPage(ctx, "owner-a", session.ID, chat.MessageListQuery{}); !errors.Is(err, chat.ErrInvalidMessagePage) {
		t.Fatalf("zero limit error = %v", err)
	}
	if _, err := service.ListMessagesPage(ctx, "owner-b", session.ID, chat.MessageListQuery{Limit: 1}); !errors.Is(err, chat.ErrSessionNotFound) {
		t.Fatalf("foreign session error = %v", err)
	}
}

func TestListMessagesPreservesPlaceholderForRecoverableTurn(
	t *testing.T,
) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{
		OwnerID:   "owner-a",
		SessionID: session.ID,
		Content:   "create",
	})
	if err != nil {
		t.Fatal(err)
	}
	assistant.CreatedAt = time.Date(
		2026,
		7,
		26,
		9,
		58,
		0,
		0,
		time.UTC,
	)
	if err := service.UpdateMessage(ctx, "owner-a", assistant); err != nil {
		t.Fatal(err)
	}

	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 ||
		messages[1].Content != "configured-pending" {
		t.Fatalf("messages = %#v", messages)
	}
}

func TestListMessagesKeepsOrphanedPersistedImages(
	t *testing.T,
) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{
		OwnerID:   "owner-a",
		SessionID: session.ID,
		Content:   "create",
	})
	if err != nil {
		t.Fatal(err)
	}
	assistant.ImageURLs = []string{"/configured/persisted-image"}
	if err := service.UpdateMessage(ctx, "owner-a", assistant); err != nil {
		t.Fatal(err)
	}
	if err := repository.UpdateTurnState(
		ctx,
		assistant.ID,
		"configured-turn-error",
		"",
		assistant.CreatedAt,
	); err != nil {
		t.Fatal(err)
	}

	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 ||
		messages[1].Content != "" ||
		len(messages[1].ImageURLs) != 1 ||
		messages[1].ImageURLs[0] != "/configured/persisted-image" {
		t.Fatalf("messages = %#v", messages)
	}
}

func TestDurableStreamReplaysThenPublishesConfiguredEvents(t *testing.T) {
	repository := newMemoryChatRepository()
	service := newChatService(t, repository)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartTurn(ctx, chat.StartTurn{
		OwnerID:   "owner-a",
		SessionID: session.ID,
		Content:   "hello",
	}); err != nil {
		t.Fatal(err)
	}

	subscription, err := service.Subscribe(
		ctx,
		"owner-a",
		session.ID,
		0,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if subscription.Status != "configured-active" ||
		len(subscription.Replay) != 1 {
		t.Fatalf("subscription = %#v", subscription)
	}
	configured := chat.Event{
		SessionID: session.ID,
		Data: map[string]any{
			"configured-kind": "configured-text",
		},
	}
	stored, err := service.AppendEvent(ctx, configured)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case received := <-subscription.Events:
		if received.ID != stored.ID ||
			received.Data["configured-kind"] != "configured-text" {
			t.Fatalf("received = %#v", received)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for configured event")
	}
	if err := service.FinishStream(ctx, session.ID, repository.streams[session.ID].AssistantMessageID, false); err != nil {
		t.Fatal(err)
	}
}

// configuredEndReasons are the turn end reasons every test service declares
// (#328). They differ from the shipped strings, so a literal hardcoded in the
// service cannot pass.
var configuredEndReasons = catalog.ChatTurnEndReasonsSchema{
	Completed:        "configured-end-completed",
	AwaitingApproval: "configured-end-awaiting-approval",
	Stopped:          "configured-end-stopped",
	Background:       "configured-end-background",
	Error:            "configured-end-error",
	EmptyResponse:    "configured-end-empty-response",
	InlineImage:      "configured-end-inline-image",
}

func newChatService(
	t *testing.T,
	repository chat.Repository,
) *chat.Service {
	t.Helper()
	return newChatServiceWith(t, repository, nil)
}

// configuredThinkingProfiles is the chat.agent.thinking of the test service:
// one model family whose plaintext reasoning the vendor requires back, so a
// turn of "configured-model" has a thinking contract to freeze (#377).
func configuredThinkingProfiles() *catalog.ChatThinkingSchema {
	return &catalog.ChatThinkingSchema{
		Enabled: true,
		ModelProfiles: []catalog.ChatThinkingModelProfile{{
			ModelPrefixes:     []string{"configured-model"},
			RequestFields:     map[string]json.RawMessage{"thinking": json.RawMessage(`{"type":"enabled"}`)},
			ReasoningPassback: true,
			ThinkingKind:      catalog.ChatThinkingPlaintext,
		}},
	}
}

// newChatServiceWith builds the configured test service and lets a test
// adjust the config (handle syntax, attachment verifier) before it is used.
func newChatServiceWith(
	t *testing.T,
	repository chat.Repository,
	adjust func(*chat.ServiceConfig),
) *chat.Service {
	t.Helper()
	current := time.Date(2026, 7, 26, 10, 0, 0, 0, time.UTC)
	sequence := 0
	config := chat.ServiceConfig{
		Repository: repository,
		// The thinking profile of the deployment's model: plaintext reasoning the
		// vendor requires back, which is what a turn freezes with itself (#377).
		Models: chat.ModelPolicy{
			Model:    "configured-model",
			Thinking: configuredThinkingProfiles(),
		},
		ApprovalPolicy: approvalpolicy.New("manual", []string{"auto", "manual"},
			[]string{"text-to-3d"}, []string{"text-to-3d", "text-to-image"}),
		Clock: func() time.Time { return current },
		NewID: func(kind string) string {
			sequence++
			return kind + "-configured-" + string(rune('0'+sequence))
		},
		DefaultTitle:    "configured default title",
		UserRole:        "configured-user",
		AssistantRole:   "configured-assistant",
		PendingContent:  "configured-pending",
		StreamActive:    "configured-active",
		StreamDone:      "configured-done",
		StreamError:     "configured-error",
		TurnQueued:      "configured-turn-queued",
		TurnRunning:     "configured-turn-running",
		TurnWaitingTask: "configured-turn-waiting-task",
		TurnDone:        "configured-turn-done",
		TurnError:       "configured-turn-error",
		TurnEndReasons:  configuredEndReasons,
		PlaceholderHealing: chat.PlaceholderHealingPolicy{
			StaleAfter:                time.Minute,
			PromptArgument:            "configured-prompt",
			PromptPreviewCharacters:   5,
			InterruptedMessage:        "configured interrupted",
			InterruptedPromptTemplate: "configured interrupted {prompt}",
		},
		StreamCleanupTTL:     time.Minute,
		SubscriberBufferSize: 8,
		EventFields: chat.EventFieldPolicy{
			Type:      "configured-kind",
			MessageID: "configured-message",
		},
		EventTypes: chat.EventTypePolicy{
			MessageCreated: "configured-message-created",
		},
	}
	if adjust != nil {
		adjust(&config)
	}
	service, err := chat.NewService(config)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

type memoryChatRepository struct {
	mu       sync.RWMutex
	sessions map[string]chat.Session
	messages map[string][]chat.Message
	events   map[string][]chat.Event
	streams  map[string]chat.Stream
	turns    map[string]chat.Turn
	notes    map[string]string
	picks    map[string]chat.Attachment
	// visionExcluded holds the pictures a session remembers as refused (#522).
	visionExcluded map[string][]string
	// preferences holds the session's preference rows, active and inactive,
	// in insertion order; ListPreferences returns the active ones newest first.
	preferences map[string][]chat.Preference
	// interposeBrief simulates a concurrent writer landing between the read and
	// the conditional replace; it runs under the repository lock (#103 review
	// C5).
	interposeBrief func(current chat.ProductionBrief) (chat.ProductionBrief, bool)
	// turnKeys holds the Idempotency-Key records of keyed sends (#665), by
	// owner, session and key, with the same rules as go_chat_turn_keys.
	turnKeys map[memoryTurnKeyID]chat.TurnKey
}

type memoryTurnKeyID struct{ owner, session, key string }

func newMemoryChatRepository() *memoryChatRepository {
	return &memoryChatRepository{
		sessions:    map[string]chat.Session{},
		messages:    map[string][]chat.Message{},
		events:      map[string][]chat.Event{},
		streams:     map[string]chat.Stream{},
		turns:       map[string]chat.Turn{},
		preferences: map[string][]chat.Preference{},
	}
}

func (r *memoryChatRepository) ListSessions(
	_ context.Context,
	ownerID string,
) ([]chat.Session, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []chat.Session
	for _, session := range r.sessions {
		if session.OwnerID == ownerID {
			session.Messages = len(r.messages[session.ID])
			result = append(result, session)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].UpdatedAt.After(result[j].UpdatedAt)
	})
	return result, nil
}

func (r *memoryChatRepository) ListSessionsPage(
	ctx context.Context,
	ownerID string,
	query chat.SessionListQuery,
) (chat.SessionPage, error) {
	sessions, err := r.ListSessions(ctx, ownerID)
	if err != nil {
		return chat.SessionPage{}, err
	}
	var filtered []chat.Session
	for _, session := range sessions {
		if strings.Contains(strings.ToLower(session.Title), strings.ToLower(query.Search)) {
			filtered = append(filtered, session)
		}
	}
	total := len(filtered)
	if len(filtered) > query.Limit {
		filtered = filtered[:query.Limit]
	}
	return chat.SessionPage{Sessions: filtered, Total: total}, nil
}

func (r *memoryChatRepository) CreateSession(
	_ context.Context,
	session chat.Session,
) (chat.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[session.ID] = session
	return session, nil
}

func (r *memoryChatRepository) RenameSession(
	_ context.Context,
	ownerID string,
	sessionID string,
	title string,
	updatedAt time.Time,
) (chat.Session, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.Session{}, false, nil
	}
	session.Title = title
	session.TitleSource = chat.TitleSourceUser
	session.UpdatedAt = updatedAt
	r.sessions[sessionID] = session
	return session, true, nil
}

func (r *memoryChatRepository) ApplyAutoTitle(
	_ context.Context,
	ownerID string,
	sessionID string,
	title string,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID || session.TitleSource != chat.TitleSourcePending {
		return false, nil
	}
	session.Title = title
	session.TitleSource = chat.TitleSourceAuto
	r.sessions[sessionID] = session
	return true, nil
}

func (r *memoryChatRepository) Session(
	_ context.Context,
	ownerID string,
	sessionID string,
) (chat.Session, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.Session{}, false, nil
	}
	return session, true, nil
}

func (r *memoryChatRepository) SetSessionApprovalMode(
	_ context.Context,
	ownerID string,
	sessionID string,
	mode string,
) (chat.Session, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.Session{}, false, nil
	}
	session.ApprovalMode = mode
	r.sessions[sessionID] = session
	return session, true, nil
}

func (r *memoryChatRepository) SetSessionAgentScope(
	_ context.Context,
	ownerID string,
	sessionID string,
	scope string,
) (chat.Session, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.Session{}, false, nil
	}
	session.AgentScope = scope
	r.sessions[sessionID] = session
	return session, true, nil
}

func (r *memoryChatRepository) SessionAgentScope(
	_ context.Context,
	ownerID string,
	sessionID string,
) (string, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return "", false, nil
	}
	return session.AgentScope, true, nil
}

func (r *memoryChatRepository) SessionBrief(
	_ context.Context,
	ownerID string,
	sessionID string,
) (chat.ProductionBrief, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.ProductionBrief{}, false, nil
	}
	return session.Brief, true, nil
}

func (r *memoryChatRepository) ReplaceSessionBrief(
	_ context.Context,
	ownerID string,
	sessionID string,
	expected chat.ProductionBrief,
	next chat.ProductionBrief,
) (bool, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return false, false, nil
	}
	if r.interposeBrief != nil {
		if next, changed := r.interposeBrief(session.Brief); changed {
			session.Brief = next
			r.sessions[sessionID] = session
		}
	}
	if !reflect.DeepEqual(session.Brief, expected) {
		return true, true, nil
	}
	session.Brief = next
	r.sessions[sessionID] = session
	return true, false, nil
}

func (r *memoryChatRepository) SessionExplicitModel3D(
	_ context.Context,
	ownerID string,
	sessionID string,
) (string, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return "", false, nil
	}
	return session.ExplicitModel3D, true, nil
}

func (r *memoryChatRepository) SetSessionExplicitModel3D(
	_ context.Context,
	ownerID string,
	sessionID string,
	model string,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return false, nil
	}
	session.ExplicitModel3D = model
	r.sessions[sessionID] = session
	return true, nil
}

func (r *memoryChatRepository) SessionExplicitModelImage(
	_ context.Context,
	ownerID string,
	sessionID string,
) (string, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return "", false, nil
	}
	return session.ExplicitModelImage, true, nil
}

func (r *memoryChatRepository) SetSessionExplicitModelImage(
	_ context.Context,
	ownerID string,
	sessionID string,
	model string,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return false, nil
	}
	session.ExplicitModelImage = model
	r.sessions[sessionID] = session
	return true, nil
}

func (r *memoryChatRepository) SessionNotes(
	_ context.Context,
	ownerID string,
	sessionID string,
) (string, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return "", false, nil
	}
	return r.notes[sessionID], true, nil
}

func (r *memoryChatRepository) SetSessionNotes(
	_ context.Context,
	ownerID string,
	sessionID string,
	notes string,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return false, nil
	}
	if r.notes == nil {
		r.notes = map[string]string{}
	}
	r.notes[sessionID] = notes
	return true, nil
}

func (r *memoryChatRepository) StyleLock(
	_ context.Context,
	ownerID string,
	sessionID string,
) (chat.StyleLock, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.StyleLock{}, false, nil
	}
	lock := session.StyleLock
	lock.References = append([]string(nil), lock.References...)
	return lock, true, nil
}

func (r *memoryChatRepository) SetStyleLock(
	_ context.Context,
	ownerID string,
	sessionID string,
	lock chat.StyleLock,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return false, nil
	}
	lock.References = append([]string(nil), lock.References...)
	session.StyleLock = lock
	r.sessions[sessionID] = session
	return true, nil
}

func (r *memoryChatRepository) SetSessionProject(
	_ context.Context,
	ownerID string,
	sessionID string,
	projectID string,
) (chat.Session, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.Session{}, false, nil
	}
	session.ProjectID = projectID
	r.sessions[sessionID] = session
	return session, true, nil
}

func (r *memoryChatRepository) SessionProject(
	_ context.Context,
	ownerID string,
	sessionID string,
) (string, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return "", false, nil
	}
	return session.ProjectID, true, nil
}

func (r *memoryChatRepository) VisualAnchors(
	_ context.Context,
	ownerID string,
	sessionID string,
) ([]chat.VisualAnchor, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return nil, false, nil
	}
	return cloneTestAnchors(session.VisualAnchors), true, nil
}

func (r *memoryChatRepository) SetVisualAnchors(
	_ context.Context,
	ownerID string,
	sessionID string,
	anchors []chat.VisualAnchor,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return false, nil
	}
	session.VisualAnchors = cloneTestAnchors(anchors)
	r.sessions[sessionID] = session
	return true, nil
}

func cloneTestAnchors(anchors []chat.VisualAnchor) []chat.VisualAnchor {
	result := make([]chat.VisualAnchor, 0, len(anchors))
	for _, anchor := range anchors {
		anchor.References = append([]string(nil), anchor.References...)
		result = append(result, anchor)
	}
	return result
}

func (r *memoryChatRepository) SessionPick(
	_ context.Context,
	ownerID string,
	sessionID string,
) (chat.Attachment, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.Attachment{}, false, nil
	}
	return r.picks[sessionID], true, nil
}

func (r *memoryChatRepository) SetSessionPick(
	_ context.Context,
	ownerID string,
	sessionID string,
	pick chat.Attachment,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return false, nil
	}
	if r.picks == nil {
		r.picks = map[string]chat.Attachment{}
	}
	r.picks[sessionID] = pick
	return true, nil
}

func (r *memoryChatRepository) ListPreferences(
	_ context.Context,
	ownerID string,
	sessionID string,
) ([]chat.Preference, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return nil, false, nil
	}
	var result []chat.Preference
	for index := len(r.preferences[sessionID]) - 1; index >= 0; index-- {
		preference := r.preferences[sessionID][index]
		if preference.Active {
			preference.Alternatives = append([]string(nil), preference.Alternatives...)
			result = append(result, preference)
		}
	}
	sort.SliceStable(result, func(left, right int) bool {
		if !result[left].CreatedAt.Equal(result[right].CreatedAt) {
			return result[left].CreatedAt.After(result[right].CreatedAt)
		}
		return result[left].ID > result[right].ID
	})
	return result, true, nil
}

func (r *memoryChatRepository) PutPreference(
	_ context.Context,
	ownerID string,
	sessionID string,
	preference chat.Preference,
) (chat.Preference, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.Preference{}, false, nil
	}
	stored := preference
	stored.Alternatives = append([]string(nil), preference.Alternatives...)
	if stored.TaskID != "" && stored.AssetID != "" {
		kept := r.preferences[sessionID][:0]
		for _, current := range r.preferences[sessionID] {
			replace := current.Active && current.TaskID == stored.TaskID && current.AssetID == stored.AssetID
			if replace && !stored.Explicit {
				replace = !current.Explicit && current.Source == stored.Source
			}
			if !replace {
				kept = append(kept, current)
			}
		}
		r.preferences[sessionID] = kept
	}
	r.preferences[sessionID] = append(r.preferences[sessionID], stored)
	return stored, true, nil
}

func (r *memoryChatRepository) UpdatePreference(
	_ context.Context,
	ownerID string,
	sessionID string,
	preferenceID string,
	edit chat.PreferenceEdit,
) (chat.Preference, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return chat.Preference{}, false, nil
	}
	for index := range r.preferences[sessionID] {
		preference := r.preferences[sessionID][index]
		if preference.ID != preferenceID {
			continue
		}
		if edit.Direction != nil {
			preference.Direction = *edit.Direction
		}
		if edit.ReasonPreset != nil {
			preference.ReasonPreset = *edit.ReasonPreset
		}
		if edit.ReasonText != nil {
			preference.ReasonText = *edit.ReasonText
		}
		if edit.Active != nil {
			preference.Active = *edit.Active
		}
		preference.UserEdited = true
		preference.UpdatedAt = r.nowForTest()
		r.preferences[sessionID][index] = preference
		return preference, true, nil
	}
	return chat.Preference{}, false, nil
}

func (r *memoryChatRepository) DeletePreference(
	_ context.Context,
	ownerID string,
	sessionID string,
	preferenceID string,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return false, nil
	}
	for index := range r.preferences[sessionID] {
		preference := r.preferences[sessionID][index]
		if preference.ID == preferenceID && preference.Active {
			preference.Active = false
			r.preferences[sessionID][index] = preference
			return true, nil
		}
	}
	return false, nil
}

// nowForTest keeps the memory repository's updated_at monotonic enough for
// tests that only distinguish before and after.
func (r *memoryChatRepository) nowForTest() time.Time {
	return time.Now()
}

func (r *memoryChatRepository) DeleteSession(
	_ context.Context,
	ownerID string,
	sessionID string,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, found := r.sessions[sessionID]
	if !found || session.OwnerID != ownerID {
		return false, nil
	}
	delete(r.sessions, sessionID)
	delete(r.notes, sessionID)
	delete(r.picks, sessionID)
	delete(r.preferences, sessionID)
	delete(r.messages, sessionID)
	delete(r.events, sessionID)
	for id := range r.turnKeys {
		if id.session == sessionID {
			delete(r.turnKeys, id)
		}
	}
	// The SQLite schema cascades the stream and the turns with the session.
	delete(r.streams, sessionID)
	for id, turn := range r.turns {
		if turn.SessionID == sessionID {
			delete(r.turns, id)
		}
	}
	return true, nil
}

// dropSessionKeepingTurns removes the session and its messages but leaves its
// turn and stream rows: the orphans a database that ran without foreign key
// enforcement keeps behind. The turn runner must never resume them.
func (r *memoryChatRepository) dropSessionKeepingTurns(sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, sessionID)
	delete(r.messages, sessionID)
	delete(r.events, sessionID)
}

func (r *memoryChatRepository) OwnsSession(
	_ context.Context,
	ownerID string,
	sessionID string,
) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.ownsSession(ownerID, sessionID), nil
}

func (r *memoryChatRepository) ownsSession(
	ownerID string,
	sessionID string,
) bool {
	session, found := r.sessions[sessionID]
	return found && session.OwnerID == ownerID
}

func (r *memoryChatRepository) ListMessages(
	_ context.Context,
	ownerID string,
	sessionID string,
) ([]chat.Message, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.ownsSession(ownerID, sessionID) {
		return nil, chat.ErrSessionNotFound
	}
	result := make([]chat.Message, len(r.messages[sessionID]))
	for index, message := range r.messages[sessionID] {
		result[index] = cloneChatMessage(message)
	}
	return result, nil
}

// ListMessagesPage pages by position; the cursor is the index of the oldest
// message already read.
func (r *memoryChatRepository) ListMessagesPage(
	ctx context.Context,
	ownerID string,
	sessionID string,
	query chat.MessageListQuery,
) (chat.MessagePage, error) {
	messages, err := r.ListMessages(ctx, ownerID, sessionID)
	if err != nil {
		return chat.MessagePage{}, err
	}
	end := len(messages)
	if query.Before != "" {
		parsed, err := strconv.Atoi(query.Before)
		if err != nil || parsed < 0 || parsed > len(messages) {
			return chat.MessagePage{}, chat.ErrInvalidMessagePage
		}
		end = parsed
	}
	start := max(end-query.Limit, 0)
	page := chat.MessagePage{Messages: messages[start:end]}
	if start > 0 {
		page.NextCursor = strconv.Itoa(start)
	}
	return page, nil
}

func (r *memoryChatRepository) StartTurn(
	_ context.Context,
	ownerID string,
	user chat.Message,
	assistant chat.Message,
	event chat.Event,
	stream chat.Stream,
	turn chat.Turn,
) (chat.Message, chat.Event, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.ownsSession(ownerID, user.SessionID) {
		return chat.Message{}, chat.Event{}, chat.ErrSessionNotFound
	}
	if record := turn.Key; record != nil {
		// As in SQLite: expired records go, a live one of the same key wins.
		for id, existing := range r.turnKeys {
			if !existing.ExpiresAt.After(record.CreatedAt) {
				delete(r.turnKeys, id)
			}
		}
		id := memoryTurnKeyID{record.OwnerID, record.SessionID, record.Key}
		if existing, taken := r.turnKeys[id]; taken {
			return chat.Message{}, chat.Event{}, &chat.TurnKeyTakenError{Existing: existing}
		}
		if r.turnKeys == nil {
			r.turnKeys = map[memoryTurnKeyID]chat.TurnKey{}
		}
		r.turnKeys[id] = *record
		turn.Key = nil
	}
	r.messages[user.SessionID] = append(
		r.messages[user.SessionID],
		user,
		assistant,
	)
	// As in SQLite (#665), the new turn's events continue the numbering.
	event.ID = nextMemoryEventID(r.events[event.SessionID])
	r.events[event.SessionID] = nil
	r.streams[event.SessionID] = stream
	r.turns[assistant.ID] = turn
	r.events[event.SessionID] = append(r.events[event.SessionID], event)
	return assistant, event, nil
}

func (r *memoryChatRepository) TurnKey(
	_ context.Context, owner, session, key string, now time.Time,
) (chat.TurnKey, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	record, found := r.turnKeys[memoryTurnKeyID{owner, session, key}]
	if !found || !record.ExpiresAt.After(now) {
		return chat.TurnKey{}, false, nil
	}
	return record, true, nil
}

func (r *memoryChatRepository) ReleaseTurnKey(
	_ context.Context, owner, session, key, assistantMessageID string,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := memoryTurnKeyID{owner, session, key}
	if record, found := r.turnKeys[id]; found && record.AssistantMessageID == assistantMessageID {
		delete(r.turnKeys, id)
	}
	return nil
}

func (r *memoryChatRepository) ListSessionTurns(
	_ context.Context,
	ownerID string,
	sessionID string,
	states []string,
) ([]chat.Turn, error) {
	turns, err := r.ListTurns(context.Background(), states)
	if err != nil {
		return nil, err
	}
	filtered := turns[:0]
	for _, turn := range turns {
		if turn.OwnerID == ownerID && turn.SessionID == sessionID {
			filtered = append(filtered, turn)
		}
	}
	return filtered, nil
}

// PlanTaskFacts 让内存仓储也满足 chat.Repository：本测试仓储不建 Task，
// 因此只回报「该会话仍有未结束回合」这一半事实（#410）。
func (r *memoryChatRepository) PlanTaskFacts(
	_ context.Context,
	ownerID string,
	sessionIDs []string,
	activeTurnStates []string,
) (map[string]chat.PlanTaskFacts, error) {
	turns, err := r.ListTurns(context.Background(), activeTurnStates)
	if err != nil {
		return nil, err
	}
	facts := make(map[string]chat.PlanTaskFacts, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		entry := facts[sessionID]
		for _, turn := range turns {
			if turn.OwnerID == ownerID && turn.SessionID == sessionID {
				entry.TurnRunning = true
			}
		}
		facts[sessionID] = entry
	}
	return facts, nil
}

func (r *memoryChatRepository) RecentSessionTurnOptions(
	_ context.Context,
	ownerID string,
	sessionID string,
	limit int,
) ([]chat.TurnOptions, error) {
	r.mu.RLock()
	var turns []chat.Turn
	for _, turn := range r.turns {
		if turn.OwnerID == ownerID && turn.SessionID == sessionID {
			turns = append(turns, turn)
		}
	}
	r.mu.RUnlock()
	sort.Slice(turns, func(i, j int) bool { return turns[i].CreatedAt.After(turns[j].CreatedAt) })
	var result []chat.TurnOptions
	for index, turn := range turns {
		if index >= limit {
			break
		}
		result = append(result, turn.Options)
	}
	return result, nil
}

func (r *memoryChatRepository) ListTurns(
	_ context.Context,
	states []string,
) ([]chat.Turn, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	allowed := map[string]bool{}
	for _, state := range states {
		allowed[state] = true
	}
	var result []chat.Turn
	for _, turn := range r.turns {
		if allowed[turn.State] {
			result = append(result, turn)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result, nil
}

func (r *memoryChatRepository) GetTurn(_ context.Context, ownerID, sessionID, assistantID string) (chat.Turn, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	turn, ok := r.turns[assistantID]
	if !ok || turn.OwnerID != ownerID || turn.SessionID != sessionID {
		return chat.Turn{}, chat.ErrMessageNotFound
	}
	return turn, nil
}

func (r *memoryChatRepository) ListTurnsPage(_ context.Context, states []string, cursor chat.TurnPageCursor, limit int) ([]chat.Turn, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	allowed := map[string]bool{}
	for _, state := range states {
		allowed[state] = true
	}
	var result []chat.Turn
	for _, turn := range r.turns {
		if !allowed[turn.State] || !cursor.CreatedAt.IsZero() &&
			(turn.CreatedAt.Before(cursor.CreatedAt) || turn.CreatedAt.Equal(cursor.CreatedAt) && turn.AssistantMessageID <= cursor.AssistantMessageID) {
			continue
		}
		result = append(result, turn)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].AssistantMessageID < result[j].AssistantMessageID
		}
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	if len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

func (r *memoryChatRepository) CompareAndSwapTurnCheckpoint(_ context.Context, ownerID, sessionID, assistantID string,
	version int64, oldState, newState string, checkpoint chat.TurnCheckpoint, allowStopped bool, updatedAt time.Time,
) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	turn, ok := r.turns[assistantID]
	if !ok || turn.OwnerID != ownerID || turn.SessionID != sessionID || turn.CheckpointVersion != version ||
		turn.State != oldState || turn.StopRequested && !allowStopped {
		return 0, chat.ErrTurnCheckpointConflict
	}
	turn.CheckpointVersion++
	turn.Checkpoint = checkpoint
	turn.State = newState
	turn.UpdatedAt = updatedAt
	r.turns[assistantID] = turn
	return turn.CheckpointVersion, nil
}

func (r *memoryChatRepository) UpdateTurnState(
	_ context.Context,
	assistantMessageID string,
	state string,
	endReason string,
	updatedAt time.Time,
	from ...string,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	turn, found := r.turns[assistantMessageID]
	if !found {
		return chat.ErrMessageNotFound
	}
	if len(from) > 0 && !slices.Contains(from, turn.State) {
		return chat.ErrTurnStateChanged
	}
	turn.State = state
	turn.EndReason = endReason
	turn.UpdatedAt = updatedAt
	r.turns[assistantMessageID] = turn
	return nil
}

func (r *memoryChatRepository) ListSessionTurnIDs(
	_ context.Context,
	ownerID string,
	sessionID string,
	states []string,
) ([]string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	allowed := map[string]bool{}
	for _, state := range states {
		allowed[state] = true
	}
	var result []string
	for _, turn := range r.turns {
		if turn.OwnerID != ownerID || turn.SessionID != sessionID || !allowed[turn.State] {
			continue
		}
		result = append(result, turn.AssistantMessageID)
	}
	return result, nil
}

func (r *memoryChatRepository) FinishTurn(
	_ context.Context,
	assistantMessageID string,
	state string,
	endReason string,
	updatedAt time.Time,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	turn, found := r.turns[assistantMessageID]
	if !found {
		return chat.ErrMessageNotFound
	}
	turn.State = state
	turn.EndReason = endReason
	turn.UpdatedAt = updatedAt
	turn.Checkpoint = turn.Checkpoint.WithoutRequests()
	r.turns[assistantMessageID] = turn
	return nil
}

func (r *memoryChatRepository) RequestTurnStop(
	_ context.Context, ownerID, sessionID string, states []string, updatedAt time.Time,
) (chat.Turn, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	allowed := map[string]bool{}
	for _, state := range states {
		allowed[state] = true
	}
	for id, turn := range r.turns {
		if turn.OwnerID != ownerID || turn.SessionID != sessionID || !allowed[turn.State] {
			continue
		}
		turn.StopRequested = true
		turn.UpdatedAt = updatedAt
		r.turns[id] = turn
		return turn, true, nil
	}
	return chat.Turn{}, false, nil
}

func (r *memoryChatRepository) TurnStopRequested(
	_ context.Context, ownerID, sessionID, assistantMessageID string,
) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	turn, found := r.turns[assistantMessageID]
	if !found || turn.OwnerID != ownerID || turn.SessionID != sessionID {
		return false, chat.ErrMessageNotFound
	}
	return turn.StopRequested, nil
}

func (r *memoryChatRepository) ReadStream(
	_ context.Context,
	ownerID string,
	sessionID string,
	fromID int64,
	now time.Time,
) (chat.Stream, []chat.Event, bool, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.ownsSession(ownerID, sessionID) {
		return chat.Stream{}, nil, false, false, nil
	}
	stream, found := r.streams[sessionID]
	if !found ||
		(stream.CleanupAt != nil && !stream.CleanupAt.After(now)) {
		return chat.Stream{}, nil, true, false, nil
	}
	var result []chat.Event
	for _, event := range r.events[sessionID] {
		if event.ID >= fromID {
			result = append(result, event)
		}
	}
	return stream, result, true, true, nil
}

func (r *memoryChatRepository) FinishStream(
	_ context.Context,
	sessionID string,
	assistantMessageID string,
	status string,
	cleanupAt time.Time,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	stream := r.streams[sessionID]
	if stream.AssistantMessageID != assistantMessageID {
		return chat.ErrStreamNotFound
	}
	stream.Status = status
	stream.CleanupAt = &cleanupAt
	r.streams[sessionID] = stream
	return nil
}

// FinishTurnStream is the repository's one transaction (#1092): under one
// lock the stream ends and gets its done event only while it still belongs to
// the turn and is not finished, and the turn ends either way. A missing turn
// writes nothing.
func (r *memoryChatRepository) FinishTurnStream(
	_ context.Context,
	finish chat.TurnFinish,
) (chat.Event, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	turn, found := r.turns[finish.AssistantMessageID]
	if !found {
		return chat.Event{}, false, chat.ErrMessageNotFound
	}
	var stored chat.Event
	appended := false
	stream, hasStream := r.streams[finish.SessionID]
	if hasStream && stream.AssistantMessageID == finish.AssistantMessageID && stream.CleanupAt == nil {
		if _, sessionFound := r.sessions[finish.SessionID]; !sessionFound {
			return chat.Event{}, false, chat.ErrSessionNotFound
		}
		cleanupAt := finish.CleanupAt
		stream.Status = finish.StreamStatus
		stream.CleanupAt = &cleanupAt
		r.streams[finish.SessionID] = stream
		stored = finish.Done
		stored.ID = nextMemoryEventID(r.events[finish.SessionID])
		r.events[finish.SessionID] = append(r.events[finish.SessionID], stored)
		appended = true
	}
	turn.State = finish.TurnState
	turn.EndReason = finish.EndReason
	turn.UpdatedAt = finish.At
	turn.Checkpoint = turn.Checkpoint.WithoutRequests()
	r.turns[finish.AssistantMessageID] = turn
	return stored, appended, nil
}

func (r *memoryChatRepository) DeleteMessage(
	_ context.Context,
	ownerID string,
	sessionID string,
	messageID string,
) (bool, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.ownsSession(ownerID, sessionID) {
		return false, false, nil
	}
	for index, message := range r.messages[sessionID] {
		if message.ID == messageID {
			r.messages[sessionID] = append(
				r.messages[sessionID][:index],
				r.messages[sessionID][index+1:]...,
			)
			return true, true, nil
		}
	}
	return true, false, nil
}

func (r *memoryChatRepository) UpdateMessage(
	_ context.Context,
	ownerID string,
	message chat.Message,
	updatedAt time.Time,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.ownsSession(ownerID, message.SessionID) {
		return false, nil
	}
	for index, current := range r.messages[message.SessionID] {
		if current.ID == message.ID {
			// Match SQLite serialization: a caller can keep mutating its copy
			// after UpdateMessage without racing a concurrent ListMessages.
			r.messages[message.SessionID][index] = cloneChatMessage(message)
			session := r.sessions[message.SessionID]
			session.UpdatedAt = updatedAt
			r.sessions[message.SessionID] = session
			return true, nil
		}
	}
	return false, nil
}

func (r *memoryChatRepository) InsertMessageIfAbsent(
	_ context.Context,
	ownerID string,
	message chat.Message,
	updatedAt time.Time,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.ownsSession(ownerID, message.SessionID) {
		return false, chat.ErrSessionNotFound
	}
	for _, current := range r.messages[message.SessionID] {
		if current.ID == message.ID {
			return false, nil
		}
	}
	r.messages[message.SessionID] = append(r.messages[message.SessionID], cloneChatMessage(message))
	session := r.sessions[message.SessionID]
	session.UpdatedAt = updatedAt
	r.sessions[message.SessionID] = session
	return true, nil
}

func (r *memoryChatRepository) AppendEvent(
	_ context.Context,
	event chat.Event,
) (chat.Event, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// The events table has a foreign key to the session: a late write for a
	// deleted session fails, as it does in SQLite.
	if _, found := r.sessions[event.SessionID]; !found {
		return chat.Event{}, chat.ErrSessionNotFound
	}
	event.ID = nextMemoryEventID(r.events[event.SessionID])
	r.events[event.SessionID] = append(r.events[event.SessionID], event)
	return event, nil
}

// nextMemoryEventID numbers an event after the session's newest one.
func nextMemoryEventID(events []chat.Event) int64 {
	if len(events) == 0 {
		return 0
	}
	return events[len(events)-1].ID + 1
}

func (r *memoryChatRepository) ListEvents(
	_ context.Context,
	ownerID string,
	sessionID string,
	fromID int64,
) ([]chat.Event, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.ownsSession(ownerID, sessionID) {
		return nil, false, nil
	}
	var result []chat.Event
	for _, event := range r.events[sessionID] {
		if event.ID >= fromID {
			result = append(result, event)
		}
	}
	return result, true, nil
}

func cloneChatMessage(message chat.Message) chat.Message {
	message.ImageURLs = append([]string(nil), message.ImageURLs...)
	message.ToolCalls = append([]chat.ToolCall(nil), message.ToolCalls...)
	return message
}
