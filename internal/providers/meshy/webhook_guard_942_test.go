package meshy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	meshycore "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	meshyopenapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
)

// #942: the payload version belongs to the webhook, not to the route that made
// the task (https://docs.meshy.ai/api/v2/webhooks, read 2026-12-09). An Offering
// reads one payload form: the v2 task object when it declares task_endpoint, the
// v1 body otherwise. A delivery of the other form must never complete the task
// (a v2 object read as v1 finds no results and would succeed with no
// artifacts); it is dropped with a reason and polling carries the task.
// The deliveries below come from the Meshy fake's own webhook sender.

type webhookReceiver struct {
	mu   sync.Mutex
	body []map[string]json.RawMessage
	raw  [][]byte
}

func newWebhookReceiver(t *testing.T) (*webhookReceiver, string) {
	t.Helper()
	receiver := &webhookReceiver{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]json.RawMessage
		_ = json.Unmarshal(raw, &body)
		receiver.mu.Lock()
		receiver.body = append(receiver.body, body)
		receiver.raw = append(receiver.raw, raw)
		receiver.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	return receiver, server.URL
}

// finalDelivery is the SUCCEEDED delivery of the task, as the fake sent it.
func (r *webhookReceiver) finalDelivery(t *testing.T, taskID string) []byte {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	for index, body := range r.body {
		var id, status string
		_ = json.Unmarshal(body["id"], &id)
		_ = json.Unmarshal(body["status"], &status)
		if id == taskID && status == meshycore.StatusSucceeded {
			return r.raw[index]
		}
	}
	t.Fatalf("the fake never delivered a SUCCEEDED update of %s", taskID)
	return nil
}

// deliveredTask creates the Offering's task on the Meshy fake, with a webhook of
// the given payload version registered on its account, drives it to success by
// polling, and returns the final delivery the webhook received.
func deliveredTask(t *testing.T, offeringID generation.OfferingID, rawInput, webhookVersion string) (*meshy.Adapter, generation.Offering, generation.UpstreamJob, []byte) {
	t.Helper()
	return deliveredTaskAs(t, offeringID, rawInput, webhookVersion, false)
}

// frozenAsV1 is the Offering as a snapshot frozen before its move to v2 holds
// it: the v1 route, no task route or type, results at the top of the body. The
// Catalog has no Offering left on those routes that the tests could name (the
// moves of #943, #944 and #947 took them), so the v1 form is rebuilt from a
// current one.
func frozenAsV1(t *testing.T, offering generation.Offering) generation.Offering {
	t.Helper()
	var options map[string]any
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	options["api_version"] = "v1"
	delete(options, "task_endpoint")
	delete(options, "task_type")
	for _, entry := range options["result_assets"].([]any) {
		asset := entry.(map[string]any)
		asset["path"] = strings.TrimPrefix(asset["path"].(string), "output.")
	}
	frozen := offering
	frozen.ProviderOptions, _ = json.Marshal(options)
	return frozen
}

// deliveredTaskAs runs a task to its finished webhook delivery; v1 makes the
// Offering the v1 snapshot of a task created before its move to v2.
func deliveredTaskAs(t *testing.T, offeringID generation.OfferingID, rawInput, webhookVersion string, v1 bool) (*meshy.Adapter, generation.Offering, generation.UpstreamJob, []byte) {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, meshyopenapiv1.Version(), meshyopenapiv2.Version())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	store := meshycore.SharedStore(fake.Env())
	receiver, receiverURL := newWebhookReceiver(t)
	if _, err := store.RegisterWebhook(meshycore.Webhook{URL: receiverURL, Secret: "whsec", UserID: "user-1", Version: webhookVersion}); err != nil {
		t.Fatal(err)
	}
	upstream := &recordingUpstream{server: server}
	taskCatalog, offering := upgradeOffering(t, offeringID, server)
	input := normalizedOfferingInput(t, taskCatalog, offering, rawInput)
	if v1 {
		offering = frozenAsV1(t, offering)
	}
	adapter := upstream.adapter(t)
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-942", AttemptID: "attempt-942", SubmissionKey: "submission-942", Offering: offering, Input: input,
	})
	if err != nil || started.Job == nil {
		t.Fatalf("start = %+v, %v", started, err)
	}
	observeUntilDone(t, adapter, generation.ObserveRequest{
		TaskID: "task-942", AttemptID: "attempt-942", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque,
	})
	return adapter, offering, *started.Job, receiver.finalDelivery(t, started.Job.RemoteID)
}

func decodeDelivery(adapter *meshy.Adapter, offering generation.Offering, job generation.UpstreamJob, payload []byte) (generation.Observation, error) {
	return adapter.DecodeWebhook(context.Background(), generation.WebhookDecodeRequest{
		TaskID: "task-942", AttemptID: "attempt-942", Offering: offering, Job: job, Payload: payload,
	})
}

func droppedFor(t *testing.T, err error) string {
	t.Helper()
	if !errors.Is(err, generation.ErrWebhookNotApplicable) {
		t.Fatalf("decode error = %v, want ErrWebhookNotApplicable", err)
	}
	var dropped *generation.WebhookNotApplicableError
	if !errors.As(err, &dropped) || strings.TrimSpace(dropped.Reason) == "" {
		t.Fatalf("decode error = %v, want a drop reason a log can carry", err)
	}
	return dropped.Reason
}

// v1 webhook, v2 Offering (a one-call text-to-3d task): the v1 body has no
// output; it is dropped with a reason, never read as a success.
func TestV1WebhookPayloadToAV2OfferingIsDroppedWithAReason942(t *testing.T) {
	adapter, offering, job, payload := deliveredTask(t, "meshy/meshy-7.5/text-to-3d", `{"prompt":"a small robot"}`, "v1")
	if bytes.Contains(payload, []byte(`"output"`)) {
		t.Fatalf("the fake's v1 webhook delivered a v2 object: %s", payload)
	}
	observed, err := decodeDelivery(adapter, offering, job, payload)
	reason := droppedFor(t, err)
	if !strings.Contains(reason, "载荷版本 v1") || len(observed.Artifacts) != 0 || observed.Phase != "" {
		t.Fatalf("reason %q, observation %+v: a dropped delivery must carry no state and no artifacts", reason, observed)
	}
}

// v2 webhook, v1 Offering (a text-to-image task on the v1 route): the v2 object
// keeps its results under output, where the v1 Offering reads none; without the
// guard it completes with no artifacts.
func TestV2WebhookPayloadToAV1OfferingIsDroppedWithAReason942(t *testing.T) {
	adapter, offering, job, payload := deliveredTaskAs(t, "meshy/nano-banana-pro/text-to-image", `{"prompt":"a small robot"}`, "v2", true)
	if !bytes.Contains(payload, []byte(`"output"`)) {
		t.Fatalf("the fake's v2 webhook delivered a v1 body: %s", payload)
	}
	observed, err := decodeDelivery(adapter, offering, job, payload)
	reason := droppedFor(t, err)
	if !strings.Contains(reason, "载荷版本 v2") || len(observed.Artifacts) != 0 || observed.Phase != "" {
		t.Fatalf("reason %q, observation %+v: a dropped delivery must carry no state and no artifacts", reason, observed)
	}
}

// The per-endpoint body of /openapi/v2/text-to-3d carries "output" next to its
// top-level results (real capture 2026-11-20). A text-to-3d Offering frozen
// before #835 without task_endpoint reads those top-level results, so the body
// is not taken for the v2 task object and still completes the task.
func TestPerEndpointV2TextTo3DBodyStillCompletesAFrozenOffering942(t *testing.T) {
	adapter, offering, job, payload := deliveredTask(t, "meshy/meshy-7.5/text-to-3d", `{"prompt":"a small robot"}`, "v1")
	var body map[string]any
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	if _, has := body["model_urls"]; !has {
		t.Fatalf("the fake's v1 body has no top-level model_urls: %s", payload)
	}
	body["output"] = map[string]any{"model_urls": body["model_urls"]}
	payload, _ = json.Marshal(body)
	var options map[string]any
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	delete(options, "task_endpoint")
	delete(options, "task_type")
	if assets, ok := options["result_assets"].([]any); ok {
		for _, entry := range assets {
			if asset, ok := entry.(map[string]any); ok {
				if path, ok := asset["path"].(string); ok {
					asset["path"] = strings.TrimPrefix(path, "output.")
				}
			}
		}
	}
	frozen := offering
	frozen.ProviderOptions, _ = json.Marshal(options)
	observed, err := decodeDelivery(adapter, frozen, job, payload)
	if err != nil || observed.Phase != generation.UpstreamCompleted || len(observed.Artifacts) == 0 {
		t.Fatalf("decode = %+v, %v; want a completed observation with artifacts", observed, err)
	}
}

// The fake's v1 body of a v2-route task drops input and output (constructed),
// but the real per-endpoint GET body of /openapi/v2/text-to-3d (2026-11-20)
// carries output next to its top-level results; no v1 webhook body of a v2-route
// task has been captured. If the real delivery is that shape, the guard lets it
// through to a v2 Offering, which must then read output.* and complete.
func TestPerEndpointShapedV1BodyStillCompletesAV2Offering942(t *testing.T) {
	adapter, offering, job, payload := deliveredTask(t, "meshy/meshy-7.5/text-to-3d", `{"prompt":"a small robot"}`, "v1")
	var body map[string]any
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	output := map[string]any{}
	for _, key := range []string{"model_urls", "thumbnail_url", "alpha_thumbnail_url", "texture_urls", "seed"} {
		if value, has := body[key]; has {
			output[key] = value
		}
	}
	if _, has := output["model_urls"]; !has {
		t.Fatalf("the fake's v1 body has no top-level model_urls: %s", payload)
	}
	body["output"] = output
	payload, _ = json.Marshal(body)
	observed, err := decodeDelivery(adapter, offering, job, payload)
	if err != nil || observed.Phase != generation.UpstreamCompleted || len(observed.Artifacts) == 0 {
		t.Fatalf("decode = %+v, %v; want a completed observation with artifacts", observed, err)
	}
}

// A delivery of the form the Offering reads still decodes: the guard drops only
// the wrong version.
func TestMatchingWebhookVersionStillCompletesTheTask942(t *testing.T) {
	for _, tc := range []struct {
		name, offering, input, version string
		v1                             bool
	}{
		{"v2 webhook, v2 Offering", "meshy/meshy-7.5/text-to-3d", `{"prompt":"a small robot"}`, "v2", false},
		{"v1 webhook, v1 Offering", "meshy/nano-banana-pro/text-to-image", `{"prompt":"a small robot"}`, "v1", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter, offering, job, payload := deliveredTaskAs(t, generation.OfferingID(tc.offering), tc.input, tc.version, tc.v1)
			observed, err := decodeDelivery(adapter, offering, job, payload)
			if err != nil || observed.Phase != generation.UpstreamCompleted || len(observed.Artifacts) == 0 {
				t.Fatalf("decode = %+v, %v; want a completed observation with artifacts", observed, err)
			}
		})
	}
}
