package meshyopenapiv1

import (
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
)

// #942: the payload version belongs to the webhook, not to the API version that
// created the task (https://docs.meshy.ai/api/v2/webhooks, read 2026-12-09). The
// page is the only evidence; the bodies below are constructed from it.

func registerVersion(t *testing.T, f *fixture, r *receiver, version string) {
	t.Helper()
	if _, err := core.SharedStore(f.Fake.Env()).RegisterWebhook(core.Webhook{URL: r.URL, Secret: "whsec", UserID: "user-1", Version: version}); err != nil {
		t.Fatal(err)
	}
}

// A v2 webhook delivers a task made on a v1 route as the v2 task object, and the
// header names that form.
func TestV2WebhookDeliversAV1RouteTaskAsTheV2Object(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	source := f.source()
	r := newReceiver(t)
	registerVersion(t, f, r, core.WebhookVersionV2)
	id := f.create("/remesh", map[string]any{"input_task_id": source})
	f.finish("/remesh", id, key)
	var mine []receipt
	for _, got := range r.receipts() {
		if got.body["id"] == id {
			mine = append(mine, got)
		}
	}
	if statusesOf(mine) != "IN_PROGRESS:50,SUCCEEDED:100" {
		t.Fatalf("updates = %s", statusesOf(mine))
	}
	for _, got := range mine {
		if got.header.Get(core.WebhookVersionHeader) != "v2" {
			t.Errorf("version header = %q, want v2", got.header.Get(core.WebhookVersionHeader))
		}
		if _, has := got.body["output"]; !has {
			t.Errorf("a v2 delivery lacks output: %v", got.body)
		}
	}
	if output, _ := mine[len(mine)-1].body["output"].(map[string]any); output["model_urls"] == nil {
		t.Errorf("the final v2 object has no model_urls in output: %v", mine[len(mine)-1].body)
	}
}

// A v1 webhook delivers a task made on the v2 route as the v1 body: results at
// the top level and no output key.
func TestV1WebhookDeliversAV2RouteTaskAsTheV1Body(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	r := newReceiver(t)
	registerVersion(t, f, r, "")
	status, _, created := f.Do("POST", meshyopenapiv2.Prefix+"/text-to-3d", key, map[string]any{"prompt": "a robot", "should_texture": true, "texture_model": "meshy-7"})
	if status != http.StatusAccepted {
		t.Fatalf("create = %d %v", status, created)
	}
	id := created["result"].(string)
	for range 8 {
		_, _, body := f.Do("GET", meshyopenapiv2.Prefix+"/tasks/"+id, key, nil)
		if body["status"] == core.StatusSucceeded {
			break
		}
	}
	var final *receipt
	for _, got := range r.receipts() {
		if got.body["id"] == id && got.body["status"] == core.StatusSucceeded {
			final = &got
		}
	}
	if final == nil {
		t.Fatalf("no final delivery of %s: %v", id, r.receipts())
	}
	if final.header.Get(core.WebhookVersionHeader) != "v1" {
		t.Errorf("version header = %q, want v1", final.header.Get(core.WebhookVersionHeader))
	}
	if _, has := final.body["output"]; has || final.body["model_urls"] == nil {
		t.Errorf("a v1 delivery of a v2-route task is not the v1 body: %v", final.body)
	}
}
