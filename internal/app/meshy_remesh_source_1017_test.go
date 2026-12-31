package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1017: the official v2 Remesh page refuses "a Retexture task that kept its
// quads" (400 input_task_unsupported). The Schema's source rules refuse it in
// Prepare, from the lineage of Tasks the platform holds, before a grant, a Task
// or an upstream request exists; the combinations the page allows go through to
// the fake, which judges them by the same text.
func TestMeshyRemeshRefusesARetextureThatKeptItsQuadsBeforePayment(t *testing.T) {
	t.Parallel()
	harness, product, log := fakeStackHarness(t, func(origin string) map[string]string {
		return map[string]string{"meshy_base_url": origin + "/meshy", "meshy_api_key": fakeUpstreamKeyPrefix + "test-key"}
	}, "/remesh", "/retexture")
	run := func(capability generation.Capability, offering generation.OfferingID, input, key string) generation.Task {
		t.Helper()
		accepted := submitStep(t, harness, capability, offering, input, key, nil)
		task := harness.runUntilTerminal(t, "owner-acme", accepted.TaskID)
		if task.State != generation.TaskSucceeded {
			t.Fatalf("%s state = %s, failure = %#v", offering, task.State, task.Failure)
		}
		return task
	}
	prepareRemesh := func(source generation.Task) error {
		_, err := harness.module.PrepareInput(context.Background(), generation.PrepareInputCommand{
			OwnerID: "owner-acme", SessionID: "acme-session", Capability: generation.Remesh,
			OfferingID: "meshy/processing/remesh", Input: json.RawMessage(`{"source_task":"` + string(source.ID) + `"}`),
		})
		return err
	}
	base := run(generation.TextTo3D, "meshy/meshy-7.5/text-to-3d", `{"prompt":"a stone statue","authorize_extra_credits":true}`, "remesh-1017-base")
	retextureOf := func(source generation.Task, key string) generation.Task {
		return run(generation.Retexture, "meshy/processing/retexture", `{"source_task":"`+string(source.ID)+`","prompt":"mossy","texture_resolution":"2k"}`, key)
	}
	quad := run(generation.Remesh, "meshy/processing/remesh", `{"source_task":"`+string(base.ID)+`","topology":"quad","target_polycount":10000}`, "remesh-1017-quad")
	triangle := run(generation.Remesh, "meshy/processing/remesh", `{"source_task":"`+string(base.ID)+`","topology":"triangle","target_polycount":10000}`, "remesh-1017-triangle")

	quadRetexture := retextureOf(quad, "remesh-1017-quad-retexture")
	remeshesBefore := len(log.bodies("/remesh"))
	err := prepareRemesh(quadRetexture)
	refusal := generation.UserFacingError(err)
	if refusal == nil || refusal.Code != generation.ErrInvalidInput {
		t.Fatalf("a remesh of a retexture of a quad remesh was not refused as invalid input: %v", err)
	}
	for _, want := range []string{"保留了四边面的换贴图任务", "这一步没有提交，也没有扣积分", "三角面拓扑"} {
		if !strings.Contains(refusal.Detail, want) {
			t.Errorf("the refusal %q does not say %q", refusal.Detail, want)
		}
	}
	texts, textErr := catalog.NewTextLocalizer(product.Application())
	if textErr != nil {
		t.Fatal(textErr)
	}
	if english := refusal.LocalizedDetail(func(text string) string { return texts.Text("en", text) }); !strings.Contains(english, "kept its quads") || strings.Contains(english, "换") {
		t.Errorf("the English refusal is not English text: %q", english)
	}
	if got := len(log.bodies("/remesh")); got != remeshesBefore {
		t.Fatalf("a refused combination reached the upstream: %d remesh requests, want %d", got, remeshesBefore)
	}

	// The combinations the page allows are not stopped, and the fake agrees.
	for name, source := range map[string]generation.Task{
		"a quad remesh itself":                  quad,
		"a retexture of a triangle remesh":      retextureOf(triangle, "remesh-1017-triangle-retexture"),
		"a retexture of an unremeshed standard": retextureOf(base, "remesh-1017-standard-retexture"),
	} {
		accepted := submitStep(t, harness, generation.Remesh, "meshy/processing/remesh",
			`{"source_task":"`+string(source.ID)+`","topology":"triangle","target_polycount":10000}`, "remesh-1017-allowed-"+strings.ReplaceAll(name, " ", "-"), nil)
		if task := harness.runUntilTerminal(t, "owner-acme", accepted.TaskID); task.State != generation.TaskSucceeded {
			t.Fatalf("%s: state = %s, failure = %#v", name, task.State, task.Failure)
		}
	}
}
