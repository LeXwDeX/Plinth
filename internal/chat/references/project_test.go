package references_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/references"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// projectRegistration accepts exactly one owner project's registered picture.
type projectRegistration struct {
	ownerID, projectID, taskID, assetID string
}

func (registration projectRegistration) RegisteredPicture(
	_ context.Context, ownerID, projectID, taskID, assetID string,
) (bool, error) {
	return ownerID == registration.ownerID && projectID == registration.projectID &&
		taskID == registration.taskID && assetID == registration.assetID, nil
}

func TestProjectRegistrationAllowsAnotherSessionTaskPictureOnlyWhenStored(t *testing.T) {
	ctx := context.Background()
	picture := []byte("\x89PNG\r\n\x1a\nproject-standard-picture")
	inputs := &storedInputs{assets: map[generation.AssetID]generation.InputAsset{}, bodies: map[generation.AssetID][]byte{}}
	tasks := &fakeTasks{
		tasks: map[generation.TaskID]generation.Task{
			"task-other": {ID: "task-other", OwnerID: "owner-a", SessionID: "session-b"},
			"task-owner": {ID: "task-owner", OwnerID: "owner-b", SessionID: "session-b"},
		},
		contents: map[string]generation.AssetContent{
			"task-other/asset-a": {Body: io.NopCloser(bytes.NewReader(picture)), MediaType: "image/png", Size: int64(len(picture))},
			"task-owner/asset-a": {Body: io.NopCloser(bytes.NewReader(picture)), MediaType: "image/png", Size: int64(len(picture))},
		},
	}
	resolver := limitedResolver(t, inputs, resolverLimits{
		upload: 1024, vision: 1024, tasks: tasks,
		project: projectRegistration{ownerID: "owner-a", projectID: "prj_1", taskID: "task-other", assetID: "asset-a"},
	})
	reference := "/configured/tasks/task-other/assets/asset-a"
	ids, err := resolver.Resolve(ctx, references.ReferenceScope{
		Owner: "owner-a", SessionID: "session-a", ProjectID: "prj_1",
	}, []string{reference})
	if err != nil || len(ids) != 1 || inputs.uploads != 1 {
		t.Fatalf("registered project picture ids=%v err=%v uploads=%d", ids, err, inputs.uploads)
	}
	// The exact pair is required: another project, no project and another
	// owner are all refused. A registered project picture is readable from
	// any session of that project.
	for name, scope := range map[string]references.ReferenceScope{
		"another project": {Owner: "owner-a", SessionID: "session-a", ProjectID: "prj_2"},
		"no project":      {Owner: "owner-a", SessionID: "session-a"},
		"other owner":     {Owner: "owner-b", SessionID: "session-a", ProjectID: "prj_1"},
	} {
		_, err := resolver.Resolve(ctx, scope, []string{reference})
		if !errors.Is(err, references.ErrUnsupportedReference) {
			t.Errorf("%s err = %v", name, err)
		}
	}
	// The same session needs no registration.
	ids, err = resolver.Resolve(ctx, references.ReferenceScope{
		Owner: "owner-a", SessionID: "session-b",
	}, []string{reference})
	if err != nil || len(ids) != 1 {
		t.Fatalf("own session ids=%v err=%v", ids, err)
	}
	// A foreign owner's Task is never read, even with a project registration
	// for another task.
	_, err = resolver.Resolve(ctx, references.ReferenceScope{
		Owner: "owner-b", SessionID: "session-a", ProjectID: "prj_1",
	}, []string{"/configured/tasks/task-other/assets/asset-a"})
	if !errors.Is(err, references.ErrUnsupportedReference) {
		t.Fatalf("foreign owner task err = %v", err)
	}
}

type failingProjectRegistration struct{}

func (failingProjectRegistration) RegisteredPicture(context.Context, string, string, string, string) (bool, error) {
	return false, errors.New("project store unavailable")
}

func TestProjectRegistrationFailureFailsClosed(t *testing.T) {
	ctx := context.Background()
	picture := []byte("\x89PNG\r\n\x1a\npicture")
	inputs := &storedInputs{assets: map[generation.AssetID]generation.InputAsset{}, bodies: map[generation.AssetID][]byte{}}
	tasks := &fakeTasks{
		tasks: map[generation.TaskID]generation.Task{
			"task-other": {ID: "task-other", OwnerID: "owner-a", SessionID: "session-b"},
		},
		contents: map[string]generation.AssetContent{
			"task-other/asset-a": {Body: io.NopCloser(bytes.NewReader(picture)), MediaType: "image/png", Size: int64(len(picture))},
		},
	}
	resolver := limitedResolver(t, inputs, resolverLimits{
		upload: 1024, vision: 1024, tasks: tasks, project: failingProjectRegistration{},
	})
	if _, err := resolver.Resolve(ctx, references.ReferenceScope{
		Owner: "owner-a", SessionID: "session-a", ProjectID: "prj_1",
	}, []string{"/configured/tasks/task-other/assets/asset-a"}); err == nil {
		t.Fatal("a failing project registration must refuse the reference")
	}
}

// #1283: a claim about another session's Task picture holds only for the
// exact pair the owner's project registers; VerifyAttachment refuses it still.
func TestVerifyProjectPictureAcceptsOnlyTheRegisteredPicture1283(t *testing.T) {
	ctx := context.Background()
	inputs := &storedInputs{assets: map[generation.AssetID]generation.InputAsset{}, bodies: map[generation.AssetID][]byte{}}
	tasks := &fakeTasks{tasks: map[generation.TaskID]generation.Task{
		"task-other": {ID: "task-other", OwnerID: "owner-a", SessionID: "session-b",
			Assets: []generation.Asset{{ID: "asset-a"}, {ID: "asset-b"}}},
	}}
	registration := projectRegistration{ownerID: "owner-a", projectID: "prj_1", taskID: "task-other", assetID: "asset-a"}
	resolver := limitedResolver(t, inputs, resolverLimits{upload: 1024, vision: 1024, tasks: tasks, project: registration})
	url := "/configured/tasks/task-other/assets/asset-a"
	image := chat.AttachmentKindImage

	for name, ref := range map[string]chat.AttachmentRef{
		"by URL": {Kind: image, URL: url, TaskID: "task-other", ImageSlot: 2},
		"by IDs": {Kind: image, TaskID: "task-other", AssetID: "asset-a", ImageSlot: 2},
	} {
		got, err := resolver.VerifyProjectPicture(ctx, "owner-a", "prj_1", ref)
		want := chat.Attachment{Kind: image, Role: chat.AttachmentRoleGenerated, TaskID: "task-other", AssetID: "asset-a", URL: url, ImageSlot: 2}
		if err != nil || got != want {
			t.Errorf("%s = %+v, %v", name, got, err)
		}
		if _, err := resolver.VerifyAttachment(ctx, "owner-a", "session-a", ref); !errors.Is(err, chat.ErrAttachmentRejected) {
			t.Errorf("%s: the session rule must stay strict, got %v", name, err)
		}
	}
	if inputs.uploads != 0 {
		t.Errorf("verifying copied %d assets", inputs.uploads)
	}
	for name, probe := range map[string]struct {
		owner, project string
		ref            chat.AttachmentRef
	}{
		"another asset of the Task": {"owner-a", "prj_1", chat.AttachmentRef{Kind: image, TaskID: "task-other", AssetID: "asset-b"}},
		"another project":           {"owner-a", "prj_2", chat.AttachmentRef{Kind: image, URL: url}},
		"no project":                {"owner-a", "", chat.AttachmentRef{Kind: image, URL: url}},
		"another owner":             {"owner-b", "prj_1", chat.AttachmentRef{Kind: image, URL: url}},
		"URL and Task disagree":     {"owner-a", "prj_1", chat.AttachmentRef{Kind: image, URL: url, TaskID: "task-x"}},
		"capture claim":             {"owner-a", "prj_1", chat.AttachmentRef{Kind: image, URL: url, CaptureID: "capture"}},
		"model claim":               {"owner-a", "prj_1", chat.AttachmentRef{Kind: chat.AttachmentKindModel, URL: url}},
		"foreign host":              {"owner-a", "prj_1", chat.AttachmentRef{Kind: image, URL: "https://example.invalid" + url}},
	} {
		if got, err := resolver.VerifyProjectPicture(ctx, probe.owner, probe.project, probe.ref); !errors.Is(err, chat.ErrAttachmentRejected) {
			t.Errorf("%s = %+v, %v", name, got, err)
		}
	}
	// A registration does not outlive its Task or vouch for another owner's.
	for name, stored := range map[string]map[generation.TaskID]generation.Task{
		"deleted Task": {},
		"foreign Task": {"task-other": {ID: "task-other", OwnerID: "owner-b", Assets: []generation.Asset{{ID: "asset-a"}}}},
	} {
		tasks.tasks = stored
		if _, err := resolver.VerifyProjectPicture(ctx, "owner-a", "prj_1", chat.AttachmentRef{Kind: image, URL: url}); !errors.Is(err, chat.ErrAttachmentRejected) {
			t.Errorf("%s err = %v", name, err)
		}
	}
	failing := limitedResolver(t, inputs, resolverLimits{upload: 1024, vision: 1024, tasks: tasks, project: failingProjectRegistration{}})
	if _, err := failing.VerifyProjectPicture(ctx, "owner-a", "prj_1", chat.AttachmentRef{Kind: image, URL: url}); !errors.Is(err, chat.ErrAttachmentRejected) {
		t.Errorf("failing registration err = %v", err)
	}
}

// #1283: a visual anchor stored from another session's registered picture is
// read for the Agent by the rule a generation reads it by; an unregistered
// asset, another project, no project and another owner still get nothing.
func TestVisualAnchorReadsARegisteredProjectPicture1283(t *testing.T) {
	ctx := context.Background()
	picture := []byte("\x89PNG\r\n\x1a\nanchor picture")
	content := func() generation.AssetContent {
		return generation.AssetContent{Body: io.NopCloser(bytes.NewReader(picture)), MediaType: "image/png", Size: int64(len(picture))}
	}
	tasks := &fakeTasks{
		tasks: map[generation.TaskID]generation.Task{"task-other": {ID: "task-other", OwnerID: "owner-a", SessionID: "session-b"}},
		contents: map[string]generation.AssetContent{
			"task-other/asset-a": content(), "task-other/asset-b": content(),
		},
	}
	inputs := &storedInputs{assets: map[generation.AssetID]generation.InputAsset{}, bodies: map[generation.AssetID][]byte{}}
	resolver := limitedResolver(t, inputs, resolverLimits{upload: 1024, vision: 1024, tasks: tasks,
		project: projectRegistration{ownerID: "owner-a", projectID: "prj_1", taskID: "task-other", assetID: "asset-a"}})
	url := "/configured/tasks/task-other/assets/asset-"
	for name, probe := range map[string]struct{ owner, project, reference string }{
		"another asset":   {"owner-a", "prj_1", url + "b"},
		"another project": {"owner-a", "prj_2", url + "a"},
		"no project":      {"owner-a", "", url + "a"},
		"another owner":   {"owner-b", "prj_1", url + "a"},
	} {
		if _, ok := resolver.OpenVisionReference(ctx, generation.OwnerID(probe.owner), "session-a", probe.project, probe.reference); ok {
			t.Errorf("%s: the picture must not reach the model", name)
		}
	}
	if _, ok := resolver.OpenVisionReference(ctx, "owner-a", "session-a", "prj_1", url+"a"); !ok {
		t.Error("the registered picture must reach the model")
	}
}
