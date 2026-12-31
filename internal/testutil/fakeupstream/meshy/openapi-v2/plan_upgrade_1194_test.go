package meshyopenapiv2

import (
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #1194: on an account below Pro the v2 picture creates answer 402
// plan_upgrade_required for what the page says needs Pro: nano-banana-pro, and
// pose_mode with nano-banana or nano-banana-pro. Constructed from the Errors and
// Text to Image pages (read 2026-12-22); the page names no plan for a posed
// nano-banana-2, so that request is accepted.
func TestPlanTooLowAnswersPlanUpgradeRequired(t *testing.T) {
	f := imageFixture(t)
	for name, tc := range map[string]struct {
		path    string
		body    map[string]any
		refused bool
	}{
		"nano-banana-pro":            {"/text-to-image", catalogTextImage(map[string]any{"ai_model": "nano-banana-pro"}), true},
		"nano-banana-pro posed":      {"/text-to-image", catalogTextImage(map[string]any{"ai_model": "nano-banana-pro", "pose_mode": "a-pose"}), true},
		"nano-banana posed":          {"/text-to-image", catalogTextImage(map[string]any{"ai_model": "nano-banana", "pose_mode": "a-pose"}), true},
		"nano-banana without a pose": {"/text-to-image", catalogTextImage(map[string]any{"ai_model": "nano-banana"}), false},
		"nano-banana-2 posed":        {"/text-to-image", catalogTextImage(map[string]any{"ai_model": "nano-banana-2", "pose_mode": "a-pose"}), false},
		"nano-banana-pro edit":       {"/image-to-image", catalogEditImage(t, map[string]any{"ai_model": "nano-banana-pro"}), true},
		"nano-banana-2 edit":         {"/image-to-image", catalogEditImage(t, map[string]any{"ai_model": "nano-banana-2"}), false},
		"nano-banana-3 posed":        {"/text-to-image", catalogTextImage(map[string]any{"pose_mode": "a-pose"}), false},
		"nano-banana-3 edit":         {"/image-to-image", catalogEditImage(t, nil), false},
	} {
		status, _, body := f.Do("POST", Prefix+tc.path, key, tc.body, fakeupstream.ScenarioHeader, string(fakeupstream.ScenarioPlanTooLow))
		if !tc.refused {
			if status != http.StatusAccepted {
				t.Errorf("%s = %d %v, want accepted", name, status, body)
			}
			continue
		}
		if status != http.StatusPaymentRequired || body["code"] != "plan_upgrade_required" || body["type"] != "permission_denied" {
			t.Errorf("%s = %d %v, want 402 plan_upgrade_required", name, status, body)
		}
	}
	// Without the scenario the same requests are accepted: the fake's account is Pro.
	if status, _, body := f.Do("POST", Prefix+"/text-to-image", key, catalogTextImage(map[string]any{"ai_model": "nano-banana-pro", "pose_mode": "a-pose"})); status != http.StatusAccepted {
		t.Errorf("default account = %d %v", status, body)
	}
}
