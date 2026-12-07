package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/adapters/catalogrecipes"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// startChatTurn starts a turn through the API and returns its assistant message.
func (w pendingApprovalWorld) startChatTurn(t *testing.T, text string) string {
	t.Helper()
	response := grantTestRequest(t, w.handler, w.cookie, http.MethodPost,
		"/api/chat/sessions/"+w.sessionID+"/messages", `{"content":"`+text+`"}`, "")
	if response.Code != http.StatusAccepted {
		t.Fatalf("start turn status=%d body=%s", response.Code, response.Body.String())
	}
	var turn struct {
		AssistantID string `json:"messageId"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &turn); err != nil || turn.AssistantID == "" {
		t.Fatalf("turn=%s err=%v", response.Body.String(), err)
	}
	return turn.AssistantID
}

// threeViewCard creates a run through the API, prepares its front view, and
// raises the card as the Agent does for the turn: a pending Agent grant on the
// step. It returns the grant's request ID.
func (w pendingApprovalWorld) threeViewCard(t *testing.T, runtime *skillrun.Runtime, asset, key, turnID string) (string, string) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	revision := ""
	for _, recipe := range product.Application().Chat.Skills.Recipes {
		if recipe.ID == "image-three-view" {
			revision = recipe.Revision
		}
	}
	create := grantTestRequest(t, w.handler, w.cookie, http.MethodPost, "/api/v1/skill-runs",
		`{"session_id":"`+w.sessionID+`","recipe_id":"image-three-view","recipe_revision":"`+revision+`",`+
			`"offering_id":"openai/gpt-image-2/image-to-image","source_asset_id":"`+asset+`"}`, key)
	var run struct {
		ID string `json:"id"`
	}
	if create.Code != http.StatusCreated || json.Unmarshal(create.Body.Bytes(), &run) != nil || run.ID == "" {
		t.Fatalf("create run: %d %s", create.Code, create.Body.String())
	}
	prepare := grantTestRequest(t, w.handler, w.cookie, http.MethodPost,
		"/api/v1/skill-runs/"+run.ID+"/steps/front", `{"action":"prepare"}`, "")
	if prepare.Code != http.StatusOK {
		t.Fatalf("prepare: %d %s", prepare.Code, prepare.Body.String())
	}
	_, grant, err := runtime.RequestAgentGrant(context.Background(), "owner-a", run.ID, "front", turnID)
	if err != nil || grant.Status != executiongrant.Pending {
		t.Fatalf("card = %+v err=%v", grant, err)
	}
	return run.ID, grant.RequestID
}

// skillRuntime is the runtime the Agent tool raises its cards through, over the
// harness's own ledgers.
func (w pendingApprovalWorld) skillRuntime(t *testing.T) *skillrun.Runtime {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	recipes, err := skillrun.NewService(w.state.repository, catalogrecipes.New(product))
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := skillrun.NewRuntime(recipes, w.module, &executiongrant.Service{Grants: w.state.repository, Prepared: w.state.repository})
	if err != nil {
		t.Fatal(err)
	}
	return runtime
}

func (w pendingApprovalWorld) consentBody(t *testing.T) map[string]any {
	t.Helper()
	response := grantTestRequest(t, w.handler, w.cookie, http.MethodGet, "/api/v1/agent/consent?scope="+w.sessionID, "", "")
	var body struct {
		Consent map[string]any `json:"consent"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &body) != nil {
		t.Fatalf("consent status=%d body=%s", response.Code, response.Body.String())
	}
	return body.Consent
}

// #765: a three-view card whose turn was stopped used to stay the session's
// oldest pending grant, so the card of the next ask never showed and approving
// it answered 409 consent_not_pending. Once the sweep denies the stopped card,
// the next card projects and can be approved.
func TestStoppedThreeViewCardDoesNotHideTheNextOne(t *testing.T) {
	t.Parallel()
	w := pendingApprovalBrowsers(t, nil)
	runtime := w.skillRuntime(t)
	asset := uploadSkillSource(t, w.handler, w.cookie)
	ctx := context.Background()

	firstTurn := w.startChatTurn(t, "three views of a knight")
	_, first := w.threeViewCard(t, runtime, asset, "card-first", firstTurn)
	if _, active, err := w.state.chat.RequestTurnStop(ctx, "owner-a", w.sessionID); err != nil || !active {
		t.Fatalf("stop: active=%v err=%v", active, err)
	}
	if err := w.state.chat.FinishTurn(ctx, firstTurn, false); err != nil {
		t.Fatal(err)
	}
	secondTurn := w.startChatTurn(t, "three views again")
	secondRun, second := w.threeViewCard(t, runtime, asset, "card-second", secondTurn)
	for range 2 {
		if _, err := w.state.pending.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}

	consent := w.consentBody(t)
	if consent["consent_request_id"] != second {
		t.Fatalf("the consent read shows %v, want the new card %s: %v", consent["consent_request_id"], second, consent)
	}
	if pending, _ := consent["consent_pending"].(map[string]any); pending["run_id"] != secondRun {
		t.Fatalf("consent projection = %v, want run %s", pending, secondRun)
	}
	// The stopped card cannot be approved any more; the new one can.
	if response := w.consent(t, first, true); response.Code != http.StatusConflict {
		t.Fatalf("approving the stopped card: %d %s, want 409", response.Code, response.Body.String())
	}
	approved := w.consent(t, second, true)
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"approved":true`) {
		t.Fatalf("approving the new card: %d %s", approved.Code, approved.Body.String())
	}
	stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", second)
	if err != nil || stored.Status != executiongrant.Approved {
		t.Fatalf("new card = %+v err=%v", stored, err)
	}
	if denied, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", first); err != nil ||
		denied.Status != executiongrant.Denied || denied.DecidedBy != executiongrant.StoppedActor {
		t.Fatalf("stopped card = %+v err=%v, want denied by the system", denied, err)
	}
}

// #765: a card the system denied (its turn was stopped) reads on the panel as a
// refused view that can be retried, like a card the person refused: the retry
// asks for a new approval and the view does not stay stuck on the dead one.
func TestSystemDeniedThreeViewCardCanBeRetriedFromThePanel(t *testing.T) {
	t.Parallel()
	world := newThreeViewWorld(t)
	ctx := context.Background()
	prepare := grantTestRequest(t, world.handler, world.cookie, http.MethodPost,
		"/api/v1/skill-runs/"+world.runID+"/steps/front", `{"action":"prepare"}`, "")
	if prepare.Code != http.StatusOK {
		t.Fatalf("prepare: %d %s", prepare.Code, prepare.Body.String())
	}
	turn := world.startChatTurn(t, "three views of a knight")
	_, grant, err := world.skillRuntime(t).RequestAgentGrant(ctx, "owner-a", world.runID, "front", turn)
	if err != nil || grant.Status != executiongrant.Pending {
		t.Fatalf("card = %+v err=%v", grant, err)
	}
	if front := world.groups(t, world.sessionID)[0].slot(t, "front"); front.Status != "awaiting_approval" || front.Retryable {
		t.Fatalf("a waiting card = %+v", front)
	}
	if _, active, err := world.state.chat.RequestTurnStop(ctx, "owner-a", world.sessionID); err != nil || !active {
		t.Fatalf("stop: active=%v err=%v", active, err)
	}
	if err := world.state.chat.FinishTurn(ctx, turn, false); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := world.state.pending.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}

	front := world.groups(t, world.sessionID)[0].slot(t, "front")
	if front.Status != "denied" || !front.Retryable || front.Startable || front.RequestID != grant.RequestID {
		t.Fatalf("the system-denied view = %+v, want denied and retryable", front)
	}
	status, group := world.advance(t, "front", "retry", 0)
	retried := group.slot(t, "front")
	if status != http.StatusOK || retried.Attempt != 1 || retried.Status == "denied" || retried.RequestID == grant.RequestID {
		t.Fatalf("retry = %d %+v, want a new attempt with a new approval", status, retried)
	}
}
