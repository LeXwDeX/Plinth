package meshy_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #1194: against the fake of an account below Pro, a posed Nano Banana Pro
// picture fails as a plan problem, and an account out of credits still fails as
// insufficient balance. Since #1471 only a step frozen before the upgrade still
// runs that model; the Nano Banana 3 that replaced it needs no Pro plan.
func TestPosedPictureOnALowPlanIsNotInsufficientBalance1194(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	for scenario, want := range map[fakeupstream.Scenario]generation.FailureClass{
		fakeupstream.ScenarioPlanTooLow:          generation.FailurePlanUpgradeRequired,
		fakeupstream.ScenarioInsufficientBalance: generation.FailureInsufficientBalance,
		fakeupstream.ScenarioKeyQuota:            generation.FailureCredentialQuota,
	} {
		taskCatalog, offering := upgradeOffering(t, "meshy/nano-banana-3/text-to-image", upstream.server)
		if scenario == fakeupstream.ScenarioPlanTooLow {
			key := fakeupstream.KeyPrefix + string(scenario)
			if _, err := startPosed1194(t, upstream.server, taskCatalog, offering, key); err != nil {
				t.Errorf("nano-banana-3 below Pro: %v", err)
			}
		}
		offering.ModelID = "nano-banana-pro"
		_, err := startPosed1194(t, upstream.server, taskCatalog, offering, fakeupstream.KeyPrefix+string(scenario))
		var provider *generation.ProviderError
		if !errors.As(err, &provider) || provider.Failure.Class != want || provider.Failure.Retryable || provider.Failure.Ambiguous {
			t.Errorf("%s: %v, want a definite %s", scenario, err, want)
		}
	}
}

func startPosed1194(t *testing.T, server *httptest.Server, taskCatalog *catalog.Catalog, offering generation.Offering, key string) (generation.Observation, error) {
	t.Helper()
	adapter := newMeshyAdapter(t, meshy.Config{BaseURL: server.URL + "/meshy", APIKey: key, HTTPClient: server.Client(), AllowHTTPAssets: true})
	return adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", SubmissionKey: "submission", OwnerID: "owner", Offering: offering,
		Input: normalizedOfferingInput(t, taskCatalog, offering, `{"prompt":"a knight","pose_mode":"a-pose"}`),
	})
}

// #1194: Meshy ignores aspect_ratio on a posed Nano Banana picture, so it is not
// sent; without a pose the choice is sent as before.
func TestPosedPictureSendsNoAspectRatio1194(t *testing.T) {
	for _, tc := range picture947Cases()[:1] {
		for input, wantSent := range map[string]bool{
			`{"prompt":"a knight","aspect_ratio":"16:9","pose_mode":"a-pose"}`: false,
			`{"prompt":"a knight","aspect_ratio":"16:9","pose_mode":"t-pose"}`: false,
			`{"prompt":"a knight","aspect_ratio":"16:9"}`:                      true,
		} {
			recorder := newPostRecorder(t)
			if _, _, err := start947(t, recorder.server, tc, input); err != nil {
				t.Fatalf("%s %s: %v", tc.offering, input, err)
			}
			body := recorder.bodies("/meshy/openapi/v2/" + tc.endpoint)[0]
			if _, sent := body["aspect_ratio"]; sent != wantSent {
				t.Errorf("%s %s: aspect_ratio sent = %v, body %v", tc.offering, input, sent, body)
			}
		}
	}
}
