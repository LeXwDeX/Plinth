package generationtool_test

import (
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// boardOf is the artboard snapshot of a canvas turn that flattens the given
// layers; sources are the verified Tasks of its generated picture layers.
func boardOf(rig *purposeRig, layers int, sources ...string) chat.TurnOptions {
	return chat.TurnOptions{
		InputSource: rig.schema.Context.CanvasInputSource,
		Selection: []chat.Attachment{{Handle: "@img9", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleCanvas,
			AssetID: "board", URL: "/api/v1/input-assets/board",
			Canvas: &chat.CanvasLayout{Width: 2048, Height: 2048, Layers: layers, Sources: sources}}},
	}
}

// #809 (replaces the #631 stand-ins): on an explicit canvas turn the artboard
// snapshot the person sent leads the references, however little the board
// holds. Whether the board "is only" one named version is not a reason to send
// something else: the layer count and sources are the client's description of
// the board, not a switch for what the model receives. Pictures the Agent
// names follow the snapshot; the purpose numbering, the frozen references and
// the Agent's reference_handles stay one list.
func TestCanvasTurnSnapshotLeadsWhateverTheBoardHolds(t *testing.T) {
	t.Parallel()
	const board, pose, outfit = "/api/v1/input-assets/board", "/api/v1/tasks/task-pose/assets/pose", "/api/v1/input-assets/outfit"
	for name, test := range map[string]struct {
		options   func(*purposeRig) chat.TurnOptions
		arguments string
		want      []string
		purpose   string // the position the stated purpose is numbered at
		wantItem  string
	}{
		// The board holds nothing but the version the Agent names (#631 used to drop the snapshot here).
		"one layer of the named version": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 1, "task-pose") },
			`{"prompt":"p","reference_handles":["@img3"],"reference_purposes":{"@img3":"the original pouch"}}`, []string{board, pose}, "2", "the original pouch"},
		// ... the Agent names the board's own handle, both, or nothing (#631 1.9.1 swapped the snapshot for v1).
		"board handle": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 1, "task-pose") },
			`{"prompt":"p","reference_handles":["@img9"],"reference_purposes":{"@img9":"the pouch"}}`, []string{board}, "1", "the pouch"},
		"board and version": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 1, "task-pose") },
			`{"prompt":"p","reference_handles":["@img9","@img3"]}`, []string{board, pose}, "", ""},
		"nothing named": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 1, "task-pose") },
			`{"prompt":"p"}`, []string{board}, "", ""},
		"another picture only": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 1, "task-pose") },
			`{"prompt":"p","reference_handles":["@img7"]}`, []string{board, outfit}, "", ""},
		// A board with more, or less known, than the named picture is no different.
		"two layers": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 2, "task-pose") },
			`{"prompt":"p","reference_handles":["@img3"],"reference_purposes":{"@img3":"the original pouch"}}`, []string{board, pose}, "2", "the original pouch"},
		"another picture": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 1, "task-other") },
			`{"prompt":"p","reference_handles":["@img3"],"reference_purposes":{"@img3":"the original pouch"}}`, []string{board, pose}, "2", "the original pouch"},
		"unverified layers": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 1) },
			`{"prompt":"p","reference_handles":["@img3"],"reference_purposes":{"@img3":"the original pouch"}}`, []string{board, pose}, "2", "the original pouch"},
		"unknown layer count": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 0, "task-pose") },
			`{"prompt":"p","reference_handles":["@img3"],"reference_purposes":{"@img3":"the original pouch"}}`, []string{board, pose}, "2", "the original pouch"},
		"board of a picture the session does not show": {func(rig *purposeRig) chat.TurnOptions { return boardOf(rig, 1, "task-other") },
			`{"prompt":"p"}`, []string{board}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newPurposeRig(t, 4)
			rig.run(t, chat.ToolCommand{Options: test.options(rig)}, test.arguments)
			if got := rig.resolver.urls; !slices.Equal(got, test.want) {
				t.Fatalf("frozen references = %v; want %v", got, test.want)
			}
			if test.purpose != "" {
				if got := rig.submittedPrompt(t); got != rig.expectedPrompt(rig.item(test.purpose, test.wantItem), "p") {
					t.Fatalf("prompt = %q; the purpose must be numbered %s", got, test.purpose)
				}
			}
		})
	}
	// Whatever pictures the history holds for the layer's Task (here two), the snapshot is sent as it is.
	rig := newPurposeRig(t, 4)
	history := poseAndOutfitHistory(rig.schema)
	history[1].ImageURLs = append(history[1].ImageURLs, "/api/v1/tasks/task-pose/assets/pose-b")
	history[1].Attachments = append(history[1].Attachments, chat.Attachment{Handle: "@img4", Kind: chat.AttachmentKindImage,
		Role: chat.AttachmentRoleGenerated, TaskID: "task-pose", AssetID: "pose-b", ImageSlot: 2})
	rig.run(t, chat.ToolCommand{History: history, Options: boardOf(rig, 1, "task-pose")}, `{"prompt":"p"}`)
	if got := rig.resolver.urls; !slices.Equal(got, []string{board}) {
		t.Fatalf("frozen references = %v; want the board alone", got)
	}
}
