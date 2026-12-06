package hyper3d_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// riggingListEntry is one download list entry; url "" is replaced by the test
// server's own address plus /u/<name>, anything else is sent as given.
type riggingListEntry struct{ name, url string }

// observeRiggingList polls a finished Rigging task whose download list is
// exactly list, until the Attempt completes, fails or has been polled 20 times.
func observeRiggingList(t *testing.T, list []riggingListEntry) generation.Observation {
	t.Helper()
	step := nativeCandidate(t, riggingOffering)
	step.AssetHosts = []string{"127.0.0.1"}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/status":
			_, _ = io.WriteString(w, `{"jobs":[{"status":"Done"}]}`)
		case "/api/v2/download":
			items := make([]map[string]string, 0, len(list))
			for _, entry := range list {
				link := entry.url
				if link == "" {
					link = server.URL + "/u/" + entry.name
				}
				items = append(items, map[string]string{"name": entry.name, "url": link})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"list": items})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	port := adapter(t, server.URL+"/api/v2", server.Client(), nil)
	opaque := json.RawMessage(`{"task_uuid":"task-uuid","subscription_key":"key"}`)
	for poll := 1; poll <= 20; poll++ {
		result, err := port.Observe(context.Background(), generation.ObserveRequest{
			TaskID: "task", AttemptID: "attempt", Offering: step,
			Job: generation.UpstreamJob{ProviderID: "hyper3d", RemoteID: "task-uuid"}, Opaque: opaque,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Phase != generation.UpstreamRunning {
			return result
		}
		opaque = result.Opaque
	}
	t.Fatal("the list was polled without bound")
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
			result := observeRiggingList(t, list)
			if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 ||
				!strings.HasSuffix(result.Artifacts[0].Locator, "/"+tc.want) {
				t.Fatalf("result = %s, want %s", describeRigging(result), tc.want)
			}
		})
	}
	// Only negated names and nothing else that says rig: nothing tells the
	// model apart, so the Attempt fails saying why instead of guessing.
	result := observeRiggingList(t, []riggingListEntry{{name: "UnRigged.glb"}, {name: "not_rigged.glb"}})
	if result.Phase != generation.UpstreamFailed || result.Failure == nil || !strings.Contains(result.Failure.SafeDetail, "多个") {
		t.Fatalf("result = %s", describeRigging(result))
	}
}

// #848: an upper-case acronym that runs into a camel-case word (RIGModel) still
// holds the word rig.
func TestRiggingAcronymFollowedByACamelCaseWordIsRig(t *testing.T) {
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
			result := observeRiggingList(t, list)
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
	result := observeRiggingList(t, []riggingListEntry{{name: "model_rigged.GLB"}, {name: "preview.webp"}})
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
	result := observeRiggingList(t, []riggingListEntry{{name: "a.glb"}, {name: "b.glb", url: "relative/b.glb"}})
	if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 || !strings.HasSuffix(result.Artifacts[0].Locator, "/a.glb") {
		t.Fatalf("a GLB without an address made the choice ambiguous: %s", describeRigging(result))
	}
	result = observeRiggingList(t, []riggingListEntry{{name: "a.glb", url: " "}, {name: "model_rigged.glb"}, {name: "b.glb"}})
	if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 || !strings.HasSuffix(result.Artifacts[0].Locator, "/model_rigged.glb") {
		t.Fatalf("result = %s", describeRigging(result))
	}
	result = observeRiggingList(t, []riggingListEntry{{name: "source.glb"}, {name: "model_rigged.glb", url: "relative/model_rigged.glb"}})
	if result.Phase != generation.UpstreamFailed || len(result.Artifacts) != 0 || result.Failure == nil ||
		!strings.Contains(result.Failure.SafeDetail, "地址无效") {
		t.Fatalf("the plain GLB was taken for the rigged model: %s", describeRigging(result))
	}
	// Several plain GLBs beside an undeliverable rig entry are not "ambiguous":
	// the failure names the address.
	result = observeRiggingList(t, []riggingListEntry{{name: "a.glb"}, {name: "b.glb"}, {name: "model_rigged.glb", url: "relative/model_rigged.glb"}})
	if result.Phase != generation.UpstreamFailed || result.Failure == nil || !strings.Contains(result.Failure.SafeDetail, "地址无效") {
		t.Fatalf("result = %s", describeRigging(result))
	}
	// An undeliverable rig entry beside another deliverable rig entry: the two
	// cannot be told apart, so the deliverable one is not taken for it.
	result = observeRiggingList(t, []riggingListEntry{{name: "model_rigged.glb", url: "relative/model_rigged.glb"}, {name: "rig_preview.glb"}})
	if result.Phase != generation.UpstreamFailed || len(result.Artifacts) != 0 || result.Failure == nil ||
		!strings.Contains(result.Failure.SafeDetail, "多个") {
		t.Fatalf("another rig GLB was taken for the undeliverable one: %s", describeRigging(result))
	}
	// The same name listed first without and then with a usable address is
	// delivered from the usable entry.
	result = observeRiggingList(t, []riggingListEntry{{name: "model_rigged.glb", url: "relative/model_rigged.glb"}, {name: "model_rigged.glb"}})
	if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 || !strings.HasSuffix(result.Artifacts[0].Locator, "/model_rigged.glb") {
		t.Fatalf("result = %s", describeRigging(result))
	}
}
