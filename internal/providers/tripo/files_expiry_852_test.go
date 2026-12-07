package tripo

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
	tripov3 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/tripo/v3"
)

// #852, #861: the native processing and rig-check paths read the same task
// object as every other Tripo path, so a finished task whose files are gone
// (files_expired true, no output; #836) must come back as the completed-but-
// expired observation that the kernel ends with the Schema's text, not as a
// protocol error. The task objects come from the Tripo v3 fake's files-expired,
// files-gone and files-retention scenarios (register entries tripo-v3/files-expired,
// tripo-v3/files-gone, tripo-v3/files-retention-fields, all constructed from the
// official Task Lifecycle page); the shipped Product Schema's Offerings run
// through the real adapter, so no protocol response is written by hand here.

// scenarioOn makes the fake create every task POSTed to endpoint under the
// scenario; the source task of the stack stays an ordinary one.
func (s *rigStack) scenarioOn(endpoint, scenario string) {
	s.recorder.scenario = func(path, _ string) string {
		if path == "POST "+tripov3.Prefix+"/"+endpoint {
			return scenario
		}
		return ""
	}
}

// startShipped freezes a shipped Offering's input and starts it on the stack's
// source model.
func (s *rigStack) startShipped(capability generation.Capability, offeringID, input string) (generation.StartRequest, generation.Observation) {
	s.t.Helper()
	offering, normalized := s.normalize(capability, offeringID, input)
	request := generation.StartRequest{
		OwnerID: "owner", TaskID: "expired-task", AttemptID: "expired-attempt", SubmissionKey: "expired-key",
		Offering: offering, Input: normalized,
		TaskDependencies: map[string]generation.TaskDependency{"source_task": {
			TaskID: "source", OfferingID: "tripo/tripo-v3.1-full/text-to-3d", Capability: generation.TextTo3D, ProviderID: "tripo",
			UpstreamJob: generation.UpstreamJob{ProviderID: "tripo", RemoteID: s.source},
		}},
	}
	accepted, err := s.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), &rigCheckPermit{}), request)
	if err != nil || accepted.Job == nil {
		s.t.Fatalf("%s: the adapter or the fake refused the step: %v", offeringID, err)
	}
	return request, accepted
}

// hasNativeConversions reports whether the Offering's declaration exports
// files after the step, which decides the path the expiry has to short-cut.
func hasNativeConversions(t *testing.T, offering generation.Offering) bool {
	t.Helper()
	var options providerOptions
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	return options.NativeConversion != nil
}

// observeSettled observes until the fake's task has left its queued and running
// polls.
func (s *rigStack) observeSettled(request generation.StartRequest, accepted generation.Observation) (generation.Observation, error) {
	s.t.Helper()
	observed, err := s.adapter.Observe(context.Background(), rigObserve(request, accepted))
	for i := 0; i < 8 && err == nil && observed.Phase != generation.UpstreamCompleted && observed.Phase != generation.UpstreamFailed; i++ {
		observed, err = s.adapter.Observe(context.Background(), rigObserve(request, accepted))
	}
	return observed, err
}

func wantExpired(t *testing.T, observed generation.Observation, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("an expired result is not a protocol error: %v", err)
	}
	if observed.Phase != generation.UpstreamCompleted || !observed.ResultExpired || len(observed.Artifacts) != 0 || observed.Failure != nil {
		t.Fatalf("observation = %#v", observed)
	}
}

func TestNativeProcessingWithConversionsReportsExpiredResult(t *testing.T) {
	for _, step := range []struct {
		capability generation.Capability
		offering   string
		endpoint   string
		input      string
	}{
		{generation.Rigging, "tripo/processing/rigging-v3", "animations/rig", `{"source_task":"source","authorize_extra_credits":true}`},
		{generation.Retexture, "tripo/processing/texture", "models/texture", `{"source_task":"source","authorize_extra_credits":true,"prompt":"blue coat"}`},
	} {
		t.Run(string(step.capability), func(t *testing.T) {
			stack := newRigStack(t)
			stack.scenarioOn(step.endpoint, "files-expired")
			request, accepted := stack.startShipped(step.capability, step.offering, step.input)
			if !hasNativeConversions(t, request.Offering) {
				t.Fatalf("%s no longer exports files: this test covers the path that does", step.offering)
			}
			// The fake's files-expired task answers one normal finished read; the
			// adapter reads it after the retention period, as the kernel does
			// when a poll comes late.
			if finished := stack.finish(accepted.Job.RemoteID); finished["status"] != "success" || finished["files_expired"] != false {
				t.Fatalf("first finished read = %v", finished)
			}
			// The observe carries a dispatch permit, as the kernel's does, so a
			// conversion could be dispatched here: none may be.
			permitted := generation.WithDispatchCheckpointer(context.Background(), &nativeDeliveryPermit{})
			observed, err := stack.adapter.Observe(permitted, rigObserve(request, accepted))
			wantExpired(t, observed, err)
			if converts := stack.recorder.posts("models/convert"); len(converts) != 0 {
				t.Fatalf("%d conversions started for files that are gone: %v", len(converts), converts)
			}
		})
	}
}

func TestRigCheckReportsExpiredResult(t *testing.T) {
	stack := newRigStack(t)
	stack.scenarioOn("animations/rig-check", "files-gone")
	request, accepted := stack.startShipped(schema.RigCheck, "tripo/processing/rig-check", `{"source_task":"source"}`)
	observed, err := stack.observeSettled(request, accepted)
	wantExpired(t, observed, err)
}

// A task still reporting its output while files_expired is false stays a
// normal completion: the expiry branch must not swallow a real report.
func TestRigCheckWithOutputIgnoresFilesExpiredFalse(t *testing.T) {
	stack := newRigStack(t)
	stack.scenarioOn("animations/rig-check", "files-retention")
	request, accepted := stack.startShipped(schema.RigCheck, "tripo/processing/rig-check", `{"source_task":"source"}`)
	// The task object the adapter reads does carry files_expired false (the
	// files-retention scenario answers the same on every finished read).
	if finished := stack.finish(accepted.Job.RemoteID); finished["status"] != "success" || finished["files_expired"] != false || finished["output"] == nil {
		t.Fatalf("finished read = %v", finished)
	}
	observed, err := stack.observeSettled(request, accepted)
	if err != nil || observed.Phase != generation.UpstreamCompleted || observed.ResultExpired || len(observed.Artifacts) != 1 {
		t.Fatalf("observation = %#v, %v", observed, err)
	}
	if !strings.Contains(string(observed.Artifacts[0].Inline), `"riggable"`) {
		t.Fatalf("report = %s", observed.Artifacts[0].Inline)
	}
}

// A native processing job without private conversions reads the same task
// object: its expired result must reach the kernel as an expired result rather
// than as a completed job with no claims. The shipped Retarget exports no files
// of its own.
func TestNativeProcessingWithoutConversionsReportsExpiredResult(t *testing.T) {
	stack := newRigStack(t)
	rig := stack.rig(rigV3, rigInput("biped", "tripo"))
	stack.scenarioOn("animations/retarget", "files-expired")
	offering, normalized := stack.normalize(generation.Animation, "tripo/processing/animation", `{"source_task":"rig-task","animation_action":"preset:walk"}`)
	if hasNativeConversions(t, offering) {
		t.Fatal("the shipped Retarget exports files: this test covers the path that does not")
	}
	accepted, permits, _, err := stack.retarget(rig, "preset:walk")
	if err != nil || accepted.Job == nil || permits != 1 {
		t.Fatalf("retarget: err=%v permits=%d", err, permits)
	}
	if finished := stack.finish(accepted.Job.RemoteID); finished["status"] != "success" || finished["files_expired"] != false {
		t.Fatalf("first finished read = %v", finished)
	}
	request := generation.StartRequest{TaskID: "retarget-task", AttemptID: "retarget-attempt", Offering: offering, Input: normalized}
	observed, err := stack.adapter.Observe(context.Background(), rigObserve(request, accepted))
	wantExpired(t, observed, err)
}

// withTaskObject lays a change over the data object of every task the fake
// answers to a GET: the fake's own task object with one field set or removed
// (a nil value removes it).
func (s *rigStack) withTaskObject(changes map[string]any) {
	s.recorder.rewrite = func(path string, body []byte) []byte {
		if !strings.Contains(path, "/tasks/") {
			return body
		}
		var envelope map[string]any
		if json.Unmarshal(body, &envelope) != nil {
			return body
		}
		if data, _ := envelope["data"].(map[string]any); data != nil {
			for name, value := range changes {
				if value == nil {
					delete(data, name)
				} else {
					data[name] = value
				}
			}
		}
		out, _ := json.Marshal(envelope)
		return out
	}
}

// #847 (R1): the report decides, not the flag. A Rig Check whose task object
// carries files_expired true and still holds the report is delivered; only a
// missing report together with the flag is the expired result; a missing report
// without the flag stays a protocol error. The task object is the fake's own
// files-retention one (files_expired false, the report in output) with the flag
// or the output changed.
func TestRigCheckDeliversAReportThatIsThereEvenWhenFilesExpiredIsTrue(t *testing.T) {
	stack := newRigStack(t)
	stack.scenarioOn("animations/rig-check", "files-retention")
	stack.withTaskObject(map[string]any{"files_expired": true})
	request, accepted := stack.startShipped(schema.RigCheck, "tripo/processing/rig-check", `{"source_task":"source"}`)
	observed, err := stack.observeSettled(request, accepted)
	if err != nil || observed.Phase != generation.UpstreamCompleted || observed.ResultExpired || observed.Failure != nil || len(observed.Artifacts) != 1 {
		t.Fatalf("phase %s, expired %v, %d claims, failure %v, err %v: the report is there, so it is delivered", observed.Phase, observed.ResultExpired, len(observed.Artifacts), observed.Failure, err)
	}
	if !strings.Contains(string(observed.Artifacts[0].Inline), `"riggable"`) {
		t.Fatalf("report = %s", observed.Artifacts[0].Inline)
	}
}

func TestRigCheckWithoutAReportIsExpiredOnlyWhenTheFlagSaysSo(t *testing.T) {
	for name, test := range map[string]struct {
		changes map[string]any
		expired bool
	}{
		"flag true and output omitted":      {map[string]any{"files_expired": true, "output": nil}, true},
		"flag true and output null":         {map[string]any{"files_expired": true, "output": json.RawMessage("null")}, true},
		"flag true and output empty object": {map[string]any{"files_expired": true, "output": map[string]any{}}, true},
		"flag false and output empty":       {map[string]any{"files_expired": false, "output": map[string]any{}}, false},
		"flag true and report lacks fields": {map[string]any{"files_expired": true, "output": map[string]any{"riggable": true}}, false},
		"flag false and output omitted":     {map[string]any{"files_expired": false, "output": nil}, false},
		"no flag at all and output omitted": {map[string]any{"files_expired": nil, "output": nil}, false},
	} {
		t.Run(name, func(t *testing.T) {
			stack := newRigStack(t)
			stack.scenarioOn("animations/rig-check", "files-retention")
			stack.withTaskObject(test.changes)
			request, accepted := stack.startShipped(schema.RigCheck, "tripo/processing/rig-check", `{"source_task":"source"}`)
			observed, err := stack.observeSettled(request, accepted)
			if test.expired {
				wantExpired(t, observed, err)
				return
			}
			if err == nil {
				t.Fatalf("phase %s, expired %v: a missing report without the flag is a protocol error", observed.Phase, observed.ResultExpired)
			}
		})
	}
}
