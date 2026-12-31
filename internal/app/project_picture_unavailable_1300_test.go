package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/project"
)

// storageDown1300 is a key that makes every Task read of the fixture fail like a storage outage.
const storageDown1300 generation.TaskID = "storage-down"

func (fixture *projectPictureFixture1283) unavailable1300(t *testing.T, sessionID string, want ...string) {
	t.Helper()
	layers, err := fixture.chat.UnavailableCanvasLayers(context.Background(), "owner-a", sessionID)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(layers)
	if !slices.Equal(layers, want) {
		t.Fatalf("unavailable layers = %v, want %v", layers, want)
	}
}

// #1300: a picture on the board stops reaching the Agent when its registration
// goes, or when the session moves to another project. The board names exactly
// those layers, and registering the picture again makes it usable again.
func TestBoardNamesThePicturesTheAgentDoesNotGet1300(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fixture := newProjectPictureFixture1283(t)
	fixture.save(t, "owner-a", fixture.boardID, fixture.frame(),
		pictureNode1283("asset", "asset-task", 1), pictureNode1283("style", "style-task", 2),
		node709{id: "words", kind: "text", z: 3, data: map[string]any{"text": "note"}})
	fixture.unavailable1300(t, fixture.session)

	assets, err := fixture.projects.ListAssets(ctx, "owner-a", fixture.projectID)
	if err != nil || len(assets) != 1 {
		t.Fatalf("assets = %+v err=%v", assets, err)
	}
	if err := fixture.projects.DeleteAsset(ctx, "owner-a", fixture.projectID, assets[0].ID); err != nil {
		t.Fatal(err)
	}
	fixture.unavailable1300(t, fixture.session, "asset")
	if options, _ := fixture.send(t, fixture.session, claim1283("asset-task")); len(options.Selection) != 0 {
		t.Fatalf("the Agent still gets the picture: %+v", options.Selection)
	}

	if _, err := fixture.projects.CreateAsset(ctx, "owner-a", fixture.projectID, project.AssetInput{Kind: "character", Name: "Role A",
		Images: []project.Reference{{TaskID: "asset-task", AssetID: "asset-task-asset"}}}); err != nil {
		t.Fatal(err)
	}
	fixture.unavailable1300(t, fixture.session)

	other, err := fixture.projects.Create(ctx, "owner-a", "Other")
	if err != nil {
		t.Fatal(err)
	}
	for _, projectID := range []string{other.ID, ""} {
		if _, err := fixture.chat.SetSessionProject(ctx, "owner-a", fixture.session, projectID); err != nil {
			t.Fatal(err)
		}
		fixture.unavailable1300(t, fixture.session, "asset", "style")
	}
	if _, err := fixture.chat.UnavailableCanvasLayers(ctx, "owner-b", fixture.session); !errors.Is(err, chat.ErrSessionNotFound) {
		t.Fatalf("another owner's session: %v", err)
	}
}

// #1300: a board sent as the turn's picture records the Task of a project
// picture another session made, and still no picture the project does not name.
func TestBoardSnapshotRecordsProjectSources1300(t *testing.T) {
	t.Parallel()
	fixture := newProjectPictureFixture1283(t)
	fixture.save(t, "owner-a", fixture.boardID, fixture.frame(), pictureNode1283("asset", "asset-task", 1))
	snapshot := fixture.upload(t, "owner-a")
	ctx := context.Background()
	assistant, err := fixture.chat.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: fixture.session, Content: "改这张画板",
		Options: chat.TurnOptions{InputSource: fixture.application.Chat.Context.CanvasInputSource},
		Selection: []chat.AttachmentRef{{Kind: chat.AttachmentKindImage, URL: snapshot, CanvasLayers: 4,
			CanvasSources: []string{pictureURL1283("asset-task"), pictureURL1283("loose-task"), pictureURL1283("their-task")}}}})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := fixture.chat.GetTurn(ctx, "owner-a", fixture.session, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(turn.Options.Selection) != 1 || turn.Options.Selection[0].Canvas == nil ||
		!slices.Equal(turn.Options.Selection[0].Canvas.Sources, []string{"asset-task"}) {
		t.Fatalf("selection = %+v", turn.Options.Selection)
	}
}

// Picking and rejecting stay with the session's own pictures (#1300): a project
// picture of another session is refused as a candidate, so the page can say why.
func TestProjectPictureIsNotACandidate1300(t *testing.T) {
	t.Parallel()
	fixture := newProjectPictureFixture1283(t)
	ctx := context.Background()
	if _, err := fixture.chat.PickCandidate(ctx, "owner-a", fixture.session, claim1283("asset-task")); !errors.Is(err, chat.ErrPickRejected) {
		t.Fatalf("pick = %v", err)
	}
	if _, err := fixture.chat.RecordRejection(ctx, "owner-a", fixture.session, claim1283("asset-task"), "", ""); !errors.Is(err, chat.ErrPreferenceRejected) {
		t.Fatalf("rejection = %v", err)
	}
}

// A storage outage is an error, not a picture the Agent does not get (#1300).
func TestStorageOutageNamesNoPicture1300(t *testing.T) {
	t.Parallel()
	fixture := newProjectPictureFixture1283(t)
	fixture.save(t, "owner-a", fixture.boardID, fixture.frame(), pictureNode1283("asset", "asset-task", 1))
	fixture.unavailable1300(t, fixture.session)
	fixture.tasks[storageDown1300] = generation.Task{}
	layers, err := fixture.chat.UnavailableCanvasLayers(context.Background(), "owner-a", fixture.session)
	if !errors.Is(err, chat.ErrAttachmentUnverified) || len(layers) != 0 {
		t.Fatalf("layers = %v err = %v", layers, err)
	}
	delete(fixture.tasks, storageDown1300)
	fixture.unavailable1300(t, fixture.session)
}
