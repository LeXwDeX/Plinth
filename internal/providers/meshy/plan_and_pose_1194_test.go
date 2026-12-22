package meshy_test

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #1194: against the fake of an account below Pro, a posed Nano Banana Pro
// picture fails as a plan problem, and an account out of credits still fails as
// insufficient balance.
func TestPosedPictureOnALowPlanIsNotInsufficientBalance1194(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	for scenario, want := range map[fakeupstream.Scenario]generation.FailureClass{
		fakeupstream.ScenarioPlanTooLow:          generation.FailurePlanUpgradeRequired,
		fakeupstream.ScenarioInsufficientBalance: generation.FailureInsufficientBalance,
		fakeupstream.ScenarioKeyQuota:            generation.FailureCredentialQuota,
	} {
		taskCatalog, offering := upgradeOffering(t, "meshy/nano-banana-pro/text-to-image", upstream.server)
		adapter := newMeshyAdapter(t, meshy.Config{
			BaseURL: upstream.server.URL + "/meshy", APIKey: fakeupstream.KeyPrefix + string(scenario),
			HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
		})
		_, err := adapter.Start(context.Background(), generation.StartRequest{
			TaskID: "task", AttemptID: "attempt", SubmissionKey: "submission", OwnerID: "owner", Offering: offering,
			Input: normalizedOfferingInput(t, taskCatalog, offering, `{"prompt":"a knight","pose_mode":"a-pose"}`),
		})
		var provider *generation.ProviderError
		if !errors.As(err, &provider) || provider.Failure.Class != want || provider.Failure.Retryable || provider.Failure.Ambiguous {
			t.Errorf("%s: %v, want a definite %s", scenario, err, want)
		}
	}
}

// #1194: Meshy ignores aspect_ratio on a posed Nano Banana picture, so it is not
// sent; without a pose the choice is sent as before.
func TestPosedPictureSendsNoAspectRatio1194(t *testing.T) {
	for _, tc := range picture947Cases()[:2] {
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
