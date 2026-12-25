package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// #1429: the optional perspective view, drawn from the front and the left view.
func newPerspectiveFixture(t *testing.T, mode string, includeSource bool) *continuationFixture {
	t.Helper()
	f := newContinuationFixtureOf(t, false, mode, skillrun.StepSpec{Key: "perspective", Label: "Perspective",
		Capability: generation.ImageToImage, OfferingID: "offering-i2i", OfferingRevision: "r7",
		PromptTemplate: "perspective view", PromptParameter: "prompt", SourceParameter: "reference_assets",
		OutputRole: "image", SourceStepKey: "front", AdditionalSourceStepKeys: []string{"left"},
		IncludeSourceAsset: includeSource, Optional: true})
	f.useSchema(t, func(schema *catalog.ChatThreeViewSchema) {
		schema.Multiview.ExcludedViews = []string{"perspective"}
		schema.Consistency.SilhouetteHeightViews = []string{"left", "back", "right"}
	})
	return f
}

// references are the pictures frozen in the step's prepared input, in order.
func (f *continuationFixture) references(t *testing.T, key string) []string {
	t.Helper()
	prepared, err := f.repo.GetPreparedInput(context.Background(), "owner-a", f.step(t, key).PreparedInputID)
	if err != nil {
		t.Fatalf("%s input: %v", key, err)
	}
	var input struct {
		References []string `json:"reference_assets"`
	}
	if err := json.Unmarshal(prepared.NormalizedInput, &input); err != nil {
		t.Fatal(err)
	}
	return input.References
}

func (f *continuationFixture) upload(t *testing.T, id string) {
	t.Helper()
	if _, err := f.repo.db.Exec(`INSERT INTO generation_input_assets
		(id,owner_id,storage_key,media_type,size_bytes,sha256,created_at)
		VALUES (?,'owner-a',?,'image/png',4,?,'2026-01-01T00:00:00Z')`, id, "blobs/"+id, "sha-"+id); err != nil {
		t.Fatal(err)
	}
}

var perspectivePerson = executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}

func TestPerspectiveViewIsMadeLastFromTheFrontAndTheLeft1429(t *testing.T) {
	for _, mode := range []string{"auto", "budget", "manual"} {
		for _, tc := range []struct {
			name     string
			optional []string
			want     string
		}{
			{"not asked for", nil, "left,back"},
			{"perspective", []string{"perspective"}, "left,back,perspective"},
			{"right and perspective", []string{"perspective", "right"}, "left,back,right,perspective"},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				f := newPerspectiveFixture(t, mode, false)
				order, last := f.continueAll(t, tc.optional, f.startFirstView(t, mode))
				if strings.Join(order, ",") != tc.want {
					t.Fatalf("views after the front = %v, want %s", order, tc.want)
				}
				if last.Paused || !last.Group.Complete || last.Group.RequestedViews != len(order)+1 {
					t.Fatalf("final result = %+v", last)
				}
				perspective := slotOf(last.Group, "perspective")
				if !perspective.Optional || !perspective.DisplayOnly || !slices.Equal(perspective.Sources, []string{"front", "left"}) {
					t.Fatalf("perspective slot = %+v", perspective)
				}
				if !slices.Contains(tc.optional, "perspective") {
					if step := f.step(t, "perspective"); step.TaskID != "" {
						t.Fatalf("the perspective view was made without being asked for: %+v", step)
					}
					return
				}
				// asset-0 is the front's picture and asset-1 the left's.
				if got := f.references(t, "perspective"); !slices.Equal(got, []string{"asset-0", "asset-1"}) {
					t.Fatalf("references = %v, want the front, then the left view", got)
				}
			})
		}
	}
}

// The design sheet also keeps the original picture, after the two views.
func TestPerspectiveViewKeepsTheOriginalPictureLast1429(t *testing.T) {
	f := newPerspectiveFixture(t, "auto", true)
	f.continueAll(t, []string{"perspective"}, f.startFrontByPolicy(t))
	if got := f.references(t, "perspective"); !slices.Equal(got, []string{"asset-0", "asset-1", "source-a"}) {
		t.Fatalf("references = %v", got)
	}
}

func TestPerspectiveViewWaitsForTheLeftView1429(t *testing.T) {
	f := newPerspectiveFixture(t, "auto", false)
	ctx := context.Background()
	f.finish(t, f.startFrontByPolicy(t), "asset-front")
	if slot := slotOf(f.group(t), "perspective"); slot.Startable {
		t.Fatalf("startable without the left view: %+v", slot)
	}
	_, err := f.views.Advance(ctx, perspectivePerson, "session-a", f.run.ID, "perspective", threeview.Start, 0)
	if !errors.Is(err, threeview.ErrSourceNotReady) || !errors.Is(err, threeview.ErrConflict) {
		t.Fatalf("start without the left view = %v", err)
	}
	if f.gateway.submits != 1 || f.step(t, "perspective").TaskID != "" {
		t.Fatalf("submissions = %d, want the front only", f.gateway.submits)
	}
	// A picture the person puts in place of the left view opens it, and is used.
	f.upload(t, "left-upload")
	group, err := f.views.Replace(ctx, perspectivePerson, "session-a", f.run.ID, "left", "left-upload")
	if err != nil {
		t.Fatal(err)
	}
	if slot := slotOf(group, "perspective"); !slot.Startable {
		t.Fatalf("not startable after the left view was replaced: %+v", slot)
	}
	if _, err := f.views.Advance(ctx, perspectivePerson, "session-a", f.run.ID, "perspective", threeview.Start, 0); err != nil {
		t.Fatal(err)
	}
	if got := f.references(t, "perspective"); !slices.Equal(got, []string{"asset-front", "left-upload"}) {
		t.Fatalf("references = %v", got)
	}
}

// Replacing the left view leaves a finished perspective view as it is, like the
// other views when the front is replaced; an input frozen but not yet asked for
// is dropped, so the next start uses the new picture.
func TestReplacingTheLeftView1429(t *testing.T) {
	f := newPerspectiveFixture(t, "auto", false)
	ctx := context.Background()
	f.continueAll(t, []string{"perspective"}, f.startFrontByPolicy(t))
	made := f.step(t, "perspective")
	f.upload(t, "left-upload")
	group, err := f.views.Replace(ctx, perspectivePerson, "session-a", f.run.ID, "left", "left-upload")
	if err != nil {
		t.Fatal(err)
	}
	if after := f.step(t, "perspective"); after.OutputAssetID != made.OutputAssetID || after.PreparedInputID != made.PreparedInputID ||
		slotOf(group, "perspective").Status != threeview.Succeeded || !group.Complete {
		t.Fatalf("the finished perspective view changed: %+v -> %+v", made, after)
	}

	frozen := newPerspectiveFixture(t, "auto", false)
	front := frozen.startFrontByPolicy(t)
	frozen.finish(t, front, "asset-front")
	left, err := frozen.views.ContinueWith(ctx, "owner-a", "session-a", frozen.run.ID, front, "turn-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	frozen.finish(t, left.TaskID, "asset-left")
	if _, err := frozen.views.ContinueWith(ctx, "owner-a", "session-a", frozen.run.ID, left.TaskID, "turn-a", nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := frozen.runtime.PrepareStep(ctx, "owner-a", frozen.run.ID, "perspective"); err != nil {
		t.Fatal(err)
	}
	frozen.upload(t, "left-upload")
	if _, err := frozen.views.Replace(ctx, perspectivePerson, "session-a", frozen.run.ID, "left", "left-upload"); err != nil {
		t.Fatal(err)
	}
	if step := frozen.step(t, "perspective"); step.Phase != skillrun.Planned || step.PreparedInputID != "" {
		t.Fatalf("the frozen input outlived the picture it was made from: %+v", step)
	}
	if _, err := frozen.views.Advance(ctx, perspectivePerson, "session-a", frozen.run.ID, "perspective", threeview.Start, 0); err != nil {
		t.Fatal(err)
	}
	if got := frozen.references(t, "perspective"); !slices.Equal(got, []string{"asset-front", "left-upload"}) {
		t.Fatalf("references = %v", got)
	}
}

// A group made before the recipe had the perspective view still reads,
// continues and completes, whatever a new call asks for.
func TestAGroupWithoutThePerspectiveStepStillContinues1429(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	f.useSchema(t, func(schema *catalog.ChatThreeViewSchema) { schema.Multiview.ExcludedViews = []string{"perspective"} })
	order, last := f.continueAll(t, []string{"perspective", "right"}, f.startFrontByPolicy(t))
	if strings.Join(order, ",") != "left,back,right" || last.Paused || !last.Group.Complete || len(last.Group.Slots) != 4 {
		t.Fatalf("order = %v, last = %+v", order, last)
	}
}

func TestAgentToolMakesThePerspectiveViewOnlyWhenAsked1429(t *testing.T) {
	for arguments, want := range map[string]int{
		`{"subject_type":"humanoid"}`:                                                 3,
		`{"subject_type":"humanoid","include_perspective":false}`:                     3,
		`{"subject_type":"humanoid","include_perspective":true}`:                      4,
		`{"subject_type":"humanoid","include_right":true,"include_perspective":true}`: 5,
	} {
		f := newPerspectiveFixture(t, "auto", false)
		executor, command := f.toolFor(t, arguments)
		submits, final := f.runTool(t, executor, command)
		if submits != want || len(final.Pictures) != want || !strings.Contains(final.AgentContent, "completed") {
			t.Fatalf("%s: submissions = %d, final = %+v", arguments, submits, final)
		}
		if made := strings.Contains(final.AgentContent, "Perspective"); made != strings.Contains(arguments, `perspective":true`) {
			t.Fatalf("%s: perspective made = %v, final = %q", arguments, made, final.AgentContent)
		}
	}
}

// Replacing a source view while the perspective view is being made keeps the
// Agent's call alive: Stop still finds the running view, and the replay after it
// finished completes the group with the picture it was approved with.
func TestReplacingASourceWhileThePerspectiveViewRuns1429(t *testing.T) {
	for _, view := range []string{"front", "left"} {
		t.Run(view, func(t *testing.T) {
			f := newPerspectiveFixture(t, "auto", false)
			ctx := context.Background()
			observe := func(chat.ToolObservation) error { return nil }
			executor, command := f.toolFor(t, `{"subject_type":"humanoid","include_perspective":true}`)
			result, err := executor.Execute(ctx, command, observe)
			for i := 0; i < 3 && err == nil; i++ {
				command.BoundTaskID = result.TaskID
				f.finish(t, result.TaskID, "asset-running-"+strconv.Itoa(i))
				result, err = executor.Execute(ctx, command, observe)
			}
			if err != nil || !result.AwaitTask {
				t.Fatalf("perspective: %+v err=%v", result, err)
			}
			f.upload(t, "source-upload")
			if _, err := f.views.Replace(ctx, perspectivePerson, "session-a", f.toolRun(t).ID, view, "source-upload"); err != nil {
				t.Fatal(err)
			}
			command.BoundTaskID = result.TaskID
			if identity, err := executor.TaskIdentityForCall(ctx, command); err != nil || identity.TaskID != result.TaskID {
				t.Fatalf("stop identity = %+v err=%v, want %s", identity, err, result.TaskID)
			}
			f.finish(t, result.TaskID, "asset-running-last")
			if result, err = executor.Execute(ctx, command, observe); err != nil || !strings.Contains(result.AgentContent, "completed") {
				t.Fatalf("replay: %+v err=%v", result, err)
			}
		})
	}
}

// A view that is being started keeps the input its approval is about to name.
func TestReplacingKeepsTheInputOfAViewBeingStarted1429(t *testing.T) {
	f := newPerspectiveFixture(t, "auto", false)
	ctx := context.Background()
	f.continueAll(t, nil, f.startFrontByPolicy(t))
	if _, _, err := f.runtime.PrepareStep(ctx, "owner-a", f.run.ID, "perspective"); err != nil {
		t.Fatal(err)
	}
	f.upload(t, "left-upload")
	if _, err := f.runtime.Runs.ReplaceStepOutput(ctx, skillrun.ReplaceCommand{OwnerID: "owner-a", RunID: f.run.ID,
		StepKey: "left", AssetID: "left-upload", KeepInputs: []string{"perspective"}}); err != nil {
		t.Fatal(err)
	}
	if step := f.step(t, "perspective"); step.Phase != skillrun.Prepared || step.PreparedInputID == "" {
		t.Fatalf("the input was dropped under a start: %+v", step)
	}
}

// The listing holds the newest groups; an older group's view is known by its Task.
func TestSourceOfNamesTheViewTheTaskMade1429(t *testing.T) {
	f := newPerspectiveFixture(t, "auto", false)
	f.continueAll(t, []string{"perspective"}, f.startFrontByPolicy(t))
	source, member, err := threeview.ForGeneration{Service: f.views}.ModelSource(context.Background(), "owner-a", "session-a",
		string(f.step(t, "perspective").TaskID))
	if err != nil || !member || source.View != "perspective" || source.Label != "Perspective" || source.AssetID != "asset-0" {
		t.Fatalf("source = %+v member=%v err=%v", source, member, err)
	}
}
