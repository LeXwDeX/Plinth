package app

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/canvas"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/references"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/project"
)

// tasks1283 holds finished picture Tasks; delete removes one like a purge does.
type tasks1283 map[generation.TaskID]generation.Task

func (tasks tasks1283) Get(_ context.Context, owner generation.OwnerID, id generation.TaskID) (generation.Task, error) {
	if _, down := tasks[storageDown1300]; down {
		return generation.Task{}, &generation.Error{Code: generation.ErrUnavailable}
	}
	task, found := tasks[id]
	if !found || task.OwnerID != owner {
		return generation.Task{}, &generation.Error{Code: generation.ErrNotFound}
	}
	return task, nil
}

func (tasks tasks1283) OpenAsset(ctx context.Context, owner generation.OwnerID, id generation.TaskID, _ generation.AssetID) (generation.AssetContent, error) {
	if _, err := tasks.Get(ctx, owner, id); err != nil {
		return generation.AssetContent{}, err
	}
	return generation.AssetContent{Body: io.NopCloser(strings.NewReader("picture")), MediaType: "image/png", Size: 7}, nil
}

type projectPictureFixture1283 struct {
	*boardFixture709
	tasks     tasks1283
	projects  *project.Service
	projectID string
	session   string
	boardID   string
}

func loadApplication1283(t *testing.T) catalog.ApplicationSchema {
	t.Helper()
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	return loaded.Application()
}

func pictureURL1283(taskID string) string {
	return "/api/v1/tasks/" + taskID + "/assets/" + taskID + "-asset"
}

// newProjectPictureFixture1283 opens a session of owner-a's project. The
// project registers "asset-task" as an asset and "style-task" as a style
// reference; "loose-task" belongs to another session and is not registered,
// and "their-task" is another owner's although the project names it.
func newProjectPictureFixture1283(t *testing.T) *projectPictureFixture1283 {
	t.Helper()
	fixture := &projectPictureFixture1283{tasks: tasks1283{}}
	for id, owner := range map[string]string{
		"asset-task": "owner-a", "style-task": "owner-a", "loose-task": "owner-a", "their-task": "owner-b",
	} {
		fixture.tasks[generation.TaskID(id)] = generation.Task{ID: generation.TaskID(id), OwnerID: generation.OwnerID(owner),
			SessionID: "another-session", State: generation.TaskSucceeded,
			Assets: []generation.Asset{{ID: generation.AssetID(id + "-asset"), Role: "image", MediaType: "image/png", StorageKey: "k"}}}
	}
	fixture.boardFixture709 = newBoardFixture709(t, func(repository *sqlite.Repository, resolver *references.Config, config *chat.ServiceConfig) {
		application := loadApplication1283(t)
		profiles, imageProfiles := project.PurposeProfiles(application.Chat)
		var err error
		fixture.projects, err = project.New(repository.ProjectRepository(), project.Config{
			Schema: *application.Project, Profiles: profiles, ImageProfiles: imageProfiles, Sources: acceptingAssetSource{},
		})
		if err != nil {
			t.Fatal(err)
		}
		resolver.Tasks, resolver.ProjectReferences = fixture.tasks, repository.ProjectRepository()
		config.CanvasInputSource = application.Chat.Context.CanvasInputSource
		config.Projects = newProjectChatSource(fixture.projects, *application.Project, application.Runtime.HTTP.Routes)
	})
	ctx := context.Background()
	created, err := fixture.projects.Create(ctx, "owner-a", "Star Harbor")
	if err != nil {
		t.Fatal(err)
	}
	fixture.projectID = created.ID
	if _, err := fixture.projects.CreateAsset(ctx, "owner-a", created.ID, project.AssetInput{Kind: "character", Name: "Role A",
		Images: []project.Reference{{TaskID: "asset-task", AssetID: "asset-task-asset"}, {TaskID: "their-task", AssetID: "their-task-asset"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.projects.SetStyleGuide(ctx, "owner-a", created.ID, project.StyleGuide{Enabled: true, Text: "ink",
		References: []project.Reference{{TaskID: "style-task", AssetID: "style-task-asset"}}}); err != nil {
		t.Fatal(err)
	}
	fixture.session, fixture.boardID = fixture.open(t, created.ID)
	return fixture
}

func (fixture *projectPictureFixture1283) frame() *canvas.Frame {
	return &canvas.Frame{Width: 1024, Height: 1024, CoordinateVersion: fixture.application.Canvas.Defaults.CoordinateVersion}
}

func (fixture *projectPictureFixture1283) open(t *testing.T, projectID string) (sessionID, boardID string) {
	t.Helper()
	ctx := context.Background()
	session, err := fixture.chat.CreateSessionInProject(ctx, "owner-a", "Owner A", "board", projectID)
	if err != nil {
		t.Fatal(err)
	}
	board, _, err := fixture.canvas.GetOrCreateProjectForSession(ctx, "owner-a", session.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	return session.ID, board.ID
}

// send starts a turn with the current objects the page claims and returns the
// turn's frozen options and the stored user message.
func (fixture *projectPictureFixture1283) send(t *testing.T, sessionID string, claims ...chat.AttachmentRef) (chat.TurnOptions, chat.Message) {
	t.Helper()
	ctx := context.Background()
	fixture.now = fixture.now.Add(time.Minute)
	assistant, err := fixture.chat.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: sessionID, Content: "照这张画", Selection: claims})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := fixture.chat.GetTurn(ctx, "owner-a", sessionID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.chat.FinishTurn(ctx, assistant.ID, false); err != nil {
		t.Fatal(err)
	}
	history, err := fixture.chat.ListMessages(ctx, "owner-a", sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for index := len(history) - 1; index >= 0; index-- {
		if history[index].Role == fixture.application.Chat.Roles.User {
			return turn.Options, history[index]
		}
	}
	t.Fatal("the user message was not stored")
	return chat.TurnOptions{}, chat.Message{}
}

func claim1283(taskID string) chat.AttachmentRef {
	return chat.AttachmentRef{Kind: chat.AttachmentKindImage, URL: pictureURL1283(taskID), TaskID: taskID, AssetID: taskID + "-asset"}
}

func pictureNode1283(id, taskID string, z int) node709 {
	return node709{id: id, kind: "image", z: z, data: map[string]any{"imageUrl": pictureURL1283(taskID), "taskId": taskID}}
}

// #1283: a picture another session made reaches the Agent both as the current
// object and as a board layer when the session's project registers it.
func TestProjectPictureOnTheBoardReachesTheAgent1283(t *testing.T) {
	t.Parallel()
	for _, taskID := range []string{"asset-task", "style-task"} {
		t.Run(taskID, func(t *testing.T) {
			fixture := newProjectPictureFixture1283(t)
			fixture.save(t, "owner-a", fixture.boardID, fixture.frame(), pictureNode1283("layer", taskID, 1))

			options, message := fixture.send(t, fixture.session, claim1283(taskID))
			if len(options.Selection) != 1 || options.Selection[0].TaskID != taskID ||
				options.Selection[0].URL != pictureURL1283(taskID) || options.Selection[0].Handle != "@img1" {
				t.Fatalf("selection = %+v", options.Selection)
			}
			if len(message.Attachments) != 1 || message.Attachments[0].Handle != "@img1" {
				t.Fatalf("stored attachments = %+v", message.Attachments)
			}
			layer := options.CanvasContext.Layers[0]
			if layer.Unreadable || layer.Picture == nil || layer.Handle == "" || !layer.InConversation {
				t.Fatalf("layer = %+v", layer)
			}
			picture, matched, err := chat.ResolveCanvasHandle(fixture.application.Chat.CanvasLayers, options, layer.Handle)
			if err != nil || !matched || picture.URL != pictureURL1283(taskID) {
				t.Fatalf("canvas handle = %+v matched=%v err=%v", picture, matched, err)
			}
		})
	}
}

// Putting the picture on the board again and sending it again, with the board
// read back from storage each time, keeps the one handle and copies no asset.
func TestProjectPicturePlacedTwiceKeepsOneHandle1283(t *testing.T) {
	t.Parallel()
	fixture := newProjectPictureFixture1283(t)
	fixture.save(t, "owner-a", fixture.boardID, fixture.frame(),
		pictureNode1283("first", "asset-task", 1), pictureNode1283("second", "asset-task", 2))
	for turn := 1; turn <= 2; turn++ {
		options, message := fixture.send(t, fixture.session, claim1283("asset-task"), claim1283("asset-task"))
		if len(options.Selection) != 1 || options.Selection[0].Handle != "@img1" {
			t.Fatalf("turn %d selection = %+v", turn, options.Selection)
		}
		if want := 2 - turn; len(message.Attachments) != want {
			t.Fatalf("turn %d attachments = %+v", turn, message.Attachments)
		}
		for _, layer := range options.CanvasContext.Layers {
			if layer.Unreadable || layer.Picture == nil || layer.Picture.AssetID != "asset-task-asset" {
				t.Fatalf("turn %d layer = %+v", turn, layer)
			}
		}
	}
	_, count, err := fixture.inputs.ListOwnedInputAssets(context.Background(), "owner-a", 1, 10)
	if err != nil || count != 0 {
		t.Fatalf("input assets after placing = %d err=%v", count, err)
	}
}

// A picture the project does not register, another owner's picture, a deleted
// picture and a session outside the project get nothing.
func TestPictureOutsideTheProjectStaysUnreadable1283(t *testing.T) {
	t.Parallel()
	refused := func(t *testing.T, fixture *projectPictureFixture1283, sessionID, boardID, taskID string) {
		t.Helper()
		fixture.save(t, "owner-a", boardID, fixture.frame(), pictureNode1283("layer", taskID, 1))
		options, message := fixture.send(t, sessionID, claim1283(taskID))
		if len(options.Selection) != 0 || len(message.Attachments) != 0 {
			t.Fatalf("selection = %+v attachments = %+v", options.Selection, message.Attachments)
		}
		if layer := options.CanvasContext.Layers[0]; !layer.Unreadable || layer.Picture != nil || layer.Handle != "" {
			t.Fatalf("layer = %+v", layer)
		}
	}
	for _, taskID := range []string{"loose-task", "their-task"} {
		t.Run(taskID, func(t *testing.T) {
			fixture := newProjectPictureFixture1283(t)
			refused(t, fixture, fixture.session, fixture.boardID, taskID)
		})
	}
	t.Run("deleted", func(t *testing.T) {
		fixture := newProjectPictureFixture1283(t)
		delete(fixture.tasks, "asset-task")
		refused(t, fixture, fixture.session, fixture.boardID, "asset-task")
	})
	t.Run("session outside the project", func(t *testing.T) {
		fixture := newProjectPictureFixture1283(t)
		sessionID, boardID := fixture.open(t, "")
		refused(t, fixture, sessionID, boardID, "asset-task")
	})
}
