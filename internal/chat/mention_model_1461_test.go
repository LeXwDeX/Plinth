package chat_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #1461: a 3D model written with `@` that has no handle yet is verified like a
// picture, gets a @modelN handle and is stored on the message, so the
// reference names the same model after a reload.
func TestMentionOfAModelGetsAStableModelHandle(t *testing.T) {
	verifier := &recordingVerifier{held: map[string]map[string]bool{}, models: map[string]bool{"task-a": true, "task-b": true}}
	service, repository, _ := newHandleService(t, verifier)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	verifier.held["owner-a/"+session.ID] = map[string]bool{"task-a": true, "task-b": true}
	model := func(token, task string) chat.MentionRef {
		return chat.MentionRef{Token: token, Ref: chat.AttachmentRef{Kind: chat.AttachmentKindModel, TaskID: task}}
	}
	send := func(content string, mentions ...chat.MentionRef) (chat.Message, chat.TurnOptions) {
		t.Helper()
		assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: content, Mentions: mentions,
			Options: chat.TurnOptions{UnavailableModels: []string{"@client-claim"}}})
		if err != nil {
			t.Fatal(err)
		}
		turn, err := repository.GetTurn(ctx, "owner-a", session.ID, assistant.ID)
		if err != nil {
			t.Fatal(err)
		}
		messages, err := service.ListMessages(ctx, "owner-a", session.ID)
		if err != nil {
			t.Fatal(err)
		}
		for index := range messages {
			if messages[index].ID == assistant.ID {
				return messages[index-1], turn.Options
			}
		}
		t.Fatal("turn message missing")
		return chat.Message{}, chat.TurnOptions{}
	}

	user, options := send("把@3Dv2减面，@3Dv3 绑骨", model("@3Dv2", "task-b"), model("@3Dv3", "task-a"))
	if user.Content != "把@model1减面，@model2 绑骨" {
		t.Fatalf("content = %q", user.Content)
	}
	tasks := map[string]string{}
	for _, attachment := range user.Attachments {
		tasks[attachment.Handle] = attachment.Kind + ":" + attachment.TaskID
	}
	if !reflect.DeepEqual(tasks, map[string]string{"@model1": "model:task-b", "@model2": "model:task-a"}) {
		t.Fatalf("attachments = %v", tasks)
	}
	if len(options.UnavailableModels) != 0 || len(options.Selection) != 0 {
		t.Fatalf("options = %+v", options)
	}
}

// A model that is gone, or belongs to someone else, stays plain text without
// its ID, and the turn keeps the fact for the Agent.
func TestMentionOfAnUnavailableModelIsToldToTheAgent(t *testing.T) {
	verifier := &recordingVerifier{held: map[string]map[string]bool{}, models: map[string]bool{"foreign": true}}
	service, repository, _ := newHandleService(t, verifier)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "给 @3Dv9 换贴图，参考 @图层1",
		Mentions: []chat.MentionRef{
			{Token: "@3Dv9", Ref: chat.AttachmentRef{Kind: chat.AttachmentKindModel, TaskID: "foreign"}},
			{Token: "@图层1", Ref: chat.AttachmentRef{Kind: chat.AttachmentKindImage, TaskID: "foreign-picture"}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := repository.GetTurn(ctx, "owner-a", session.ID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(turn.Options.UnavailableModels, []string{"@3Dv9"}) {
		t.Fatalf("unavailable = %v", turn.Options.UnavailableModels)
	}
	messages, _ := service.ListMessages(ctx, "owner-a", session.ID)
	if messages[0].Content != "给 @3Dv9 换贴图，参考 @图层1" || len(messages[0].Attachments) != 0 {
		t.Fatalf("message = %+v", messages[0])
	}
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	if text := product.Application().Chat.Context.UnavailableModelTemplate; !strings.Contains(text, "{tokens}") {
		t.Fatalf("template = %q", text)
	}
}

// A version name typed by hand, or sent again after its model was gone, has no
// claim: it is reported too, and a name that was resolved is not.
func TestAModelNameWithoutAClaimIsUnavailable(t *testing.T) {
	verifier := &recordingVerifier{held: map[string]map[string]bool{}, models: map[string]bool{"task-a": true}}
	service, repository, _ := newHandleService(t, verifier)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	verifier.held["owner-a/"+session.ID] = map[string]bool{"task-a": true}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID,
		Content:  "把@3Dv1减面，再给 @3Dv9 换贴图，a@3Dv7 与 3D v5 不算",
		Mentions: []chat.MentionRef{{Token: "@3Dv1", Ref: chat.AttachmentRef{Kind: chat.AttachmentKindModel, TaskID: "task-a"}}}})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := repository.GetTurn(ctx, "owner-a", session.ID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(turn.Options.UnavailableModels, []string{"@3Dv9"}) {
		t.Fatalf("unavailable = %v", turn.Options.UnavailableModels)
	}
}

// Regenerating or editing the last round deletes the message that gave a model
// its handle; the text sent again names the model by that handle with a claim,
// and gets a handle of the same model back.
func TestAReplacedRoundKeepsItsMentionedModel(t *testing.T) {
	verifier := &recordingVerifier{held: map[string]map[string]bool{}, models: map[string]bool{"task-b": true}}
	service, repository, _ := newHandleService(t, verifier)
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	verifier.held["owner-a/"+session.ID] = map[string]bool{"task-b": true}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "把 @model2 减面",
		Mentions: []chat.MentionRef{{Token: "@model2", Ref: chat.AttachmentRef{Kind: chat.AttachmentKindModel, TaskID: "task-b"}}}})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := repository.GetTurn(ctx, "owner-a", session.ID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if user := messages[0]; user.Content != "把 @model1 减面" || len(user.Attachments) != 1 || user.Attachments[0].TaskID != "task-b" ||
		user.Attachments[0].Handle != "@model1" || len(turn.Options.UnavailableModels) != 0 {
		t.Fatalf("message = %+v, unavailable = %v", user, turn.Options.UnavailableModels)
	}
}
