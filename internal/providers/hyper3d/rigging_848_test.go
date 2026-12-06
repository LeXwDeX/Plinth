package hyper3d_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	hyper3dapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/hyper3d/api-v2"
)

// riggingListEntry is one download list entry the fake is asked to list
// (hyper3dapiv2.DownloadListHeader). An empty url is the fake's own file route
// for the name; anything else is listed verbatim. With fixAfterReads set, the
// given url is listed for that many reads of the finished list and the fake's
// own route from the next one.
type riggingListEntry struct {
	name, url     string
	fixAfterReads int
}

// riggingListTransport adds DownloadListHeader to the Rigging submission, the
// one request the Adapter sends that carries the list a test wants.
type riggingListTransport struct {
	next http.RoundTripper
	mu   sync.Mutex
	list string
}

func (t *riggingListTransport) set(list string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.list = list
}

func (t *riggingListTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	t.mu.Lock()
	list := t.list
	t.mu.Unlock()
	if request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, "/rigging") && list != "" {
		request = request.Clone(request.Context())
		request.Header.Set(hyper3dapiv2.DownloadListHeader, list)
	}
	return t.next.RoundTrip(request)
}

// riggingListRun is the real Adapter with the shipped Rigging Offering against
// the Hyper3D fake, after a Rodin generation that the Rigging tasks start from.
type riggingListRun struct {
	t         *testing.T
	rodin     *routedRodin
	transport *riggingListTransport
	rigging   generation.Offering
	frozen    json.RawMessage
	deps      map[string]generation.TaskDependency
}

func newRiggingListRun(t *testing.T) *riggingListRun {
	t.Helper()
	run := &riggingListRun{t: t}
	run.rodin = newRoutedRodinVia(t, func(next http.RoundTripper) http.RoundTripper {
		run.transport = &riggingListTransport{next: next}
		return run.transport
	})
	source, ok := run.rodin.product.Get("hyper3d/rodin-gen-2.5/text-to-3d")
	if !ok {
		t.Fatal("Rodin source Offering missing")
	}
	_, sourceInput, err := run.rodin.product.Normalize(source.Capability, source.ID, rodinInputJSON(t, string(source.ID), nil))
	if err != nil {
		t.Fatal(err)
	}
	sourceJob, _ := run.rodin.run(source, sourceInput, nil, nil)
	run.rigging, ok = run.rodin.product.Get(riggingOffering)
	if !ok {
		t.Fatal("Rigging Offering missing")
	}
	_, run.frozen, err = run.rodin.product.Normalize(run.rigging.Capability, run.rigging.ID, json.RawMessage(`{"source_task":"source","bone_template":"human"}`))
	if err != nil {
		t.Fatalf("the Schema refused a valid Rigging input: %v", err)
	}
	run.deps = map[string]generation.TaskDependency{"source_task": {
		TaskID: "source", ProviderID: "hyper3d", Capability: generation.TextTo3D, OfferingID: source.ID, UpstreamJob: sourceJob,
	}}
	return run
}

// observe starts a Rigging task whose finished download list is exactly list and
// polls it until the Attempt completes or fails; the Adapter's own bound on a
// list that never yields the model ends the loop.
func (r *riggingListRun) observe(list []riggingListEntry) generation.Observation {
	r.t.Helper()
	entries := make([]map[string]any, 0, len(list))
	for _, entry := range list {
		item := map[string]any{"name": entry.name}
		if entry.url != "" {
			item["url"] = entry.url
		}
		if entry.fixAfterReads > 0 {
			item["fix_after_reads"] = entry.fixAfterReads
		}
		entries = append(entries, item)
	}
	encoded, err := json.Marshal(entries)
	if err != nil {
		r.t.Fatal(err)
	}
	r.transport.set(string(encoded))
	defer r.transport.set("")
	ctx := context.Background()
	observation, err := r.rodin.port.Start(ctx, generation.StartRequest{
		OwnerID: "owner", TaskID: "rig", AttemptID: "attempt", SubmissionKey: "once", Offering: r.rigging,
		Input: r.frozen, TaskDependencies: r.deps,
	})
	if err != nil || observation.Job == nil {
		r.t.Fatalf("start = %+v, %v", observation, err)
	}
	job := *observation.Job
	for polls := 0; polls < 60; polls++ {
		if observation.Phase == generation.UpstreamCompleted || observation.Phase == generation.UpstreamFailed {
			return observation
		}
		observation, err = r.rodin.port.Observe(ctx, generation.ObserveRequest{
			TaskID: "rig", AttemptID: "attempt", Offering: r.rigging, Input: r.frozen, Job: job, Opaque: observation.Opaque,
		})
		if err != nil {
			r.t.Fatal(err)
		}
	}
	r.t.Fatal("the list was polled without bound")
	return generation.Observation{}
}

// describeRigging is a short account of an observation for a failure message.
func describeRigging(result generation.Observation) string {
	detail := ""
	if result.Failure != nil {
		detail = result.Failure.SafeDetail
	}
	locators := make([]string, 0, len(result.Artifacts))
	for _, claim := range result.Artifacts {
		locators = append(locators, claim.Locator)
	}
	return string(result.Phase) + " " + detail + " " + strings.Join(locators, ",")
}

// #848: a name that says the model is not rigged (UnRigged, not_rigged,
// no_rig, non_rigged) does not carry the word rig, so it is neither the rigged
// model nor a rival of it.
func TestRiggingNameWithANegationIsNotTheRiggedModel(t *testing.T) {
	run := newRiggingListRun(t)
	for name, tc := range map[string]struct {
		list []string
		want string
	}{
		"camel-case un":  {[]string{"UnRigged.glb", "model_rigged.glb"}, "model_rigged.glb"},
		"snake-case un":  {[]string{"un_rigged.glb", "model_rigged.glb"}, "model_rigged.glb"},
		"not":            {[]string{"not_rigged.glb", "rigged.glb"}, "rigged.glb"},
		"no":             {[]string{"model_no_rig.glb", "model_rig.glb"}, "model_rig.glb"},
		"non":            {[]string{"model_non_rigged.glb", "model_rigged.glb"}, "model_rigged.glb"},
		"upper-case not": {[]string{"MODEL_NOT_RIGGED.glb", "MODEL_RIGGED.glb"}, "MODEL_RIGGED.glb"},
	} {
		t.Run(name, func(t *testing.T) {
			list := make([]riggingListEntry, 0, len(tc.list))
			for _, file := range tc.list {
				list = append(list, riggingListEntry{name: file})
			}
			result := run.observe(list)
			if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 ||
				!strings.HasSuffix(result.Artifacts[0].Locator, "/"+tc.want) {
				t.Fatalf("result = %s, want %s", describeRigging(result), tc.want)
			}
		})
	}
	// Only negated names and nothing else that says rig: nothing tells the
	// model apart, so the Attempt fails saying why instead of guessing.
	result := run.observe([]riggingListEntry{{name: "UnRigged.glb"}, {name: "not_rigged.glb"}})
	if result.Phase != generation.UpstreamFailed || result.Failure == nil || !strings.Contains(result.Failure.SafeDetail, "多个") {
		t.Fatalf("result = %s", describeRigging(result))
	}
}

// #848: an upper-case acronym that runs into a camel-case word (RIGModel) still
// holds the word rig.
func TestRiggingAcronymFollowedByACamelCaseWordIsRig(t *testing.T) {
	run := newRiggingListRun(t)
	for name, tc := range map[string]struct {
		list []string
		want string
	}{
		"RIG then word":    {[]string{"model.glb", "RIGModel.glb"}, "RIGModel.glb"},
		"RIGGED then word": {[]string{"model.glb", "RIGGEDModel.glb"}, "RIGGEDModel.glb"},
		"word then RIG":    {[]string{"model.glb", "ModelRIG.glb"}, "ModelRIG.glb"},
	} {
		t.Run(name, func(t *testing.T) {
			list := make([]riggingListEntry, 0, len(tc.list))
			for _, file := range tc.list {
				list = append(list, riggingListEntry{name: file})
			}
			result := run.observe(list)
			if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 ||
				!strings.HasSuffix(result.Artifacts[0].Locator, "/"+tc.want) {
				t.Fatalf("result = %s, want %s", describeRigging(result), tc.want)
			}
		})
	}
}

// #848: the .glb suffix is compared without regard to case, as the file role
// already is, so an upper-case extension is a model file.
func TestRiggingGLBSuffixIsNotCaseSensitive(t *testing.T) {
	run := newRiggingListRun(t)
	result := run.observe([]riggingListEntry{{name: "model_rigged.GLB"}, {name: "preview.webp"}})
	if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 ||
		result.Artifacts[0].Variant != "glb" || !strings.HasSuffix(result.Artifacts[0].Locator, "/model_rigged.GLB") {
		t.Fatalf("result = %s", describeRigging(result))
	}
}

// #848: an entry without a usable address is not a candidate. Two GLBs where
// one has no address are not "indistinguishable"; but when the entry that
// cannot be delivered is the one that says rig, a plain GLB beside it is not
// taken for the rigged model: the Attempt waits and then fails naming the
// address.
func TestRiggingCandidatesNeedAUsableAddress(t *testing.T) {
	run := newRiggingListRun(t)
	result := run.observe([]riggingListEntry{{name: "a.glb"}, {name: "b.glb", url: "relative/b.glb"}})
	if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 || !strings.HasSuffix(result.Artifacts[0].Locator, "/a.glb") {
		t.Fatalf("a GLB without an address made the choice ambiguous: %s", describeRigging(result))
	}
	result = run.observe([]riggingListEntry{{name: "a.glb", url: " "}, {name: "model_rigged.glb"}, {name: "b.glb"}})
	if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 || !strings.HasSuffix(result.Artifacts[0].Locator, "/model_rigged.glb") {
		t.Fatalf("result = %s", describeRigging(result))
	}
	result = run.observe([]riggingListEntry{{name: "source.glb"}, {name: "model_rigged.glb", url: "relative/model_rigged.glb"}})
	if result.Phase != generation.UpstreamFailed || len(result.Artifacts) != 0 || result.Failure == nil ||
		!strings.Contains(result.Failure.SafeDetail, "地址无效") {
		t.Fatalf("the plain GLB was taken for the rigged model: %s", describeRigging(result))
	}
	// Several plain GLBs beside an undeliverable rig entry are not "ambiguous":
	// the failure names the address.
	result = run.observe([]riggingListEntry{{name: "a.glb"}, {name: "b.glb"}, {name: "model_rigged.glb", url: "relative/model_rigged.glb"}})
	if result.Phase != generation.UpstreamFailed || result.Failure == nil || !strings.Contains(result.Failure.SafeDetail, "地址无效") {
		t.Fatalf("result = %s", describeRigging(result))
	}
	// An undeliverable rig entry beside another deliverable rig entry: the two
	// cannot be told apart, so the deliverable one is not taken for it.
	result = run.observe([]riggingListEntry{{name: "model_rigged.glb", url: "relative/model_rigged.glb"}, {name: "rig_preview.glb"}})
	if result.Phase != generation.UpstreamFailed || len(result.Artifacts) != 0 || result.Failure == nil ||
		!strings.Contains(result.Failure.SafeDetail, "多个") {
		t.Fatalf("another rig GLB was taken for the undeliverable one: %s", describeRigging(result))
	}
	// The same name listed first without and then with a usable address is
	// delivered from the usable entry.
	result = run.observe([]riggingListEntry{{name: "model_rigged.glb", url: "relative/model_rigged.glb"}, {name: "model_rigged.glb"}})
	if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 || !strings.HasSuffix(result.Artifacts[0].Locator, "/model_rigged.glb") {
		t.Fatalf("result = %s", describeRigging(result))
	}
}

// #848: a rig entry whose address cannot be delivered is waited for, not
// replaced by the plain GLB beside it, and the wait ends as soon as the list
// carries a usable address: the rigged model is then delivered from it. The
// first reads list the bad address, the later ones the fake's own file route.
func TestRiggingAddressThatRecoversWithPollingIsDelivered(t *testing.T) {
	run := newRiggingListRun(t)
	result := run.observe([]riggingListEntry{
		{name: "source.glb"},
		{name: "model_rigged.glb", url: "relative/model_rigged.glb", fixAfterReads: 3},
	})
	if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 || !strings.HasSuffix(result.Artifacts[0].Locator, "/model_rigged.glb") {
		t.Fatalf("result = %s", describeRigging(result))
	}
	// An address that stays bad is still given up on at the Adapter's bound.
	result = run.observe([]riggingListEntry{{name: "source.glb"}, {name: "model_rigged.glb", url: "relative/model_rigged.glb"}})
	if result.Phase != generation.UpstreamFailed || result.Failure == nil || !strings.Contains(result.Failure.SafeDetail, "地址无效") {
		t.Fatalf("result = %s", describeRigging(result))
	}
}
