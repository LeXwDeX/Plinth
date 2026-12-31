package pendingapproval_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
	"github.com/LeXwDeX/Plinth/internal/chat/agenttools"
	"github.com/LeXwDeX/Plinth/internal/chat/references"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/pendingapproval"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// #765: a three-view card is a pending grant on a SkillRun step, not an Agent
// operation. The sweep ends such a card when the turn that asked for it can no
// longer answer it (stopped, over, gone) or when it expired, so the session can
// be deleted and the next card of the session is the one that shows.

type threeViewRecipes struct{ recipe skillrun.Recipe }

func (r threeViewRecipes) ResolveRecipe(_ context.Context, id string, offering generation.OfferingID, _ string) (skillrun.Recipe, bool, error) {
	return r.recipe, r.recipe.ID == id && offering == "offering-i2i", nil
}

// threeViewGateway prepares the step's input into the real SQLite ledger and
// leaves everything else to the fixture gateway.
type threeViewGateway struct{ *fakeGateway }

func (g threeViewGateway) PrepareInput(ctx context.Context, cmd generation.PrepareInputCommand) (generation.PreparedInput, error) {
	digest := sha256.Sum256(cmd.Input)
	prepared := generation.PreparedInput{ID: generation.PreparedInputID(fmt.Sprintf("prepared-%d", preparedSequence.Add(1))),
		OwnerID: cmd.OwnerID, SessionID: cmd.SessionID, Capability: cmd.Capability, OfferingID: cmd.OfferingID,
		OfferingRevision: "r7", NormalizedInput: cmd.Input, InputHash: hex.EncodeToString(digest[:]),
		Assets: []generation.PreparedInputAsset{{ID: "source-a"}}, CreatedAt: time.Now().UTC()}
	return prepared, g.repo.CreatePreparedInput(ctx, prepared)
}

func (threeViewGateway) AttemptRefetch(context.Context, generation.OwnerID, generation.TaskID) (generation.RefetchEligibility, error) {
	return generation.RefetchEligibility{}, nil
}

func (threeViewGateway) VerifyPreparedTaskReplay(context.Context, generation.SubmitPreparedCommand) (generation.Task, error) {
	return generation.Task{}, errors.New("not used")
}

var preparedSequence atomic.Int64

type threeViewReferences struct{}

func (threeViewReferences) Resolve(context.Context, references.ReferenceScope, []string) ([]generation.AssetID, error) {
	return []generation.AssetID{"source-a"}, nil
}

type threeViewOfferings struct{}

func (threeViewOfferings) Offerings(generation.Capability) []generation.Offering {
	return []generation.Offering{{ID: "offering-i2i", ModelID: "original-model", Enabled: true}}
}
func (threeViewOfferings) OfferingAvailable(generation.OfferingID) bool { return true }

type unusedThreeViewGenerator struct{}

func (unusedThreeViewGenerator) Execute(context.Context, chat.ToolCommand, func(chat.ToolObservation) error) (chat.ToolResult, error) {
	return chat.ToolResult{}, errors.New("unexpected generation execution")
}

// threeViewKit asks for three views through the real Agent tool, the real
// SkillRun ledger and the real grant ledger, as a turn does.
type threeViewKit struct {
	w        *world
	executor *agenttools.Executor
	runtime  *skillrun.Runtime
	runs     *skillrun.Service
}

func newThreeViewKit(t *testing.T, w *world) *threeViewKit {
	t.Helper()
	ctx := context.Background()
	w.ensureSession()
	if err := w.repo.CreateInputAsset(ctx, generation.InputAsset{ID: "source-a", OwnerID: "owner-a",
		StorageKey: "blobs/source-a", MediaType: "image/png", Size: 4, SHA256: "abcd", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	recipe := skillrun.Recipe{ID: "image-three-view", Revision: "r1", Steps: []skillrun.StepSpec{{
		Key: "front", Label: "Front", Capability: generation.ImageToImage, OfferingID: "offering-i2i", OfferingRevision: "r7",
		PromptTemplate: "front view", PromptParameter: "prompt", SourceParameter: "reference_assets", OutputRole: "image"}}}
	runs, err := skillrun.NewService(w.repo, threeViewRecipes{recipe})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := skillrun.NewRuntime(runs, threeViewGateway{w.gateway}, w.grants)
	if err != nil {
		t.Fatal(err)
	}
	executor, err := agenttools.New(agenttools.Config{Params: agentparams.NewStore(), Generate: unusedThreeViewGenerator{},
		TaskObservationTimeout: time.Minute, ConsentReconcileContent: "unavailable"})
	if err != nil {
		t.Fatal(err)
	}
	if err := executor.SetSkillRuntime(runtime, threeViewReferences{}, threeViewOfferings{},
		[]catalog.ChatSkillRecipeSchema{{ID: recipe.ID, Revision: recipe.Revision}}, w.chat.TurnStopRequested); err != nil {
		t.Fatal(err)
	}
	executor.SetThreeView(catalog.ChatThreeViewSchema{Messages: catalog.ChatThreeViewMessages{
		DuplicateRun: "already running: {run}", ReferenceRequired: "one image", Denied: "three views denied"}})
	executor.SetThreeViewTurnEnded(func(ctx context.Context, owner, session, turn string) (bool, error) {
		current, err := w.chat.GetTurn(ctx, owner, session, turn)
		if err != nil {
			return false, err
		}
		return w.chat.TurnStateTerminal(current.State), nil
	})
	return &threeViewKit{w: w, executor: executor, runtime: runtime, runs: runs}
}

// startTurn opens a running turn that asked for the call.
func (k *threeViewKit) startTurn(callID string) string {
	k.w.t.Helper()
	now := time.Now().UTC()
	turnID := "turn-" + callID
	if _, _, err := k.w.repo.StartTurn(context.Background(), "owner-a",
		chat.Message{ID: "user-" + callID, SessionID: "session-a", Role: "user", Content: "three views", CreatedAt: now},
		chat.Message{ID: turnID, SessionID: "session-a", Role: "assistant", Content: "answer",
			ToolCalls: []chat.ToolCall{{ID: callID, Name: agenttools.ToolCreateThreeView, Arguments: []byte(`{}`)}}, CreatedAt: now},
		chat.Event{SessionID: "session-a", Data: map[string]any{"type": "message.created"}, CreatedAt: now},
		chat.Stream{SessionID: "session-a", Status: "active"},
		chat.Turn{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: turnID,
			State: "running", CreatedAt: now, UpdatedAt: now}); err != nil {
		k.w.t.Fatal(err)
	}
	return turnID
}

func (k *threeViewKit) command(turnID, callID string) chat.ToolCommand {
	return chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: turnID,
		Call:    agents.ToolCall{ID: callID, Name: agenttools.ToolCreateThreeView, Arguments: []byte(`{}`)},
		History: []chat.Message{{Role: "user", ImageURLs: []string{"/owned/source-a"}}},
		Options: chat.TurnOptions{AIModel: "original-model"}}
}

// ask runs create_three_view in a fresh turn and returns the card it raised.
func (k *threeViewKit) ask(callID string) (turnID string, run skillrun.Run, grant executiongrant.Grant) {
	k.w.t.Helper()
	ctx := context.Background()
	turnID = k.startTurn(callID)
	result, err := k.executor.Execute(ctx, k.command(turnID, callID), nil)
	if err != nil || !result.Suspend {
		k.w.t.Fatalf("create_three_view did not raise a card: %+v err=%v", result, err)
	}
	return turnID, k.run(callID), k.grantOf(callID)
}

func (k *threeViewKit) run(callID string) skillrun.Run {
	k.w.t.Helper()
	run, err := k.runs.GetByIdempotency(context.Background(), "owner-a", "chat-skill:session-a:"+callID)
	if err != nil {
		k.w.t.Fatal(err)
	}
	return run
}

func (k *threeViewKit) grantOf(callID string) executiongrant.Grant {
	k.w.t.Helper()
	run := k.run(callID)
	grant, err := k.w.repo.GetExecutionGrant(context.Background(), "owner-a", run.Steps[0].GrantRequestID)
	if err != nil {
		k.w.t.Fatal(err)
	}
	return grant
}

// endTurn finishes the turn the way the orchestrator ends it.
func (k *threeViewKit) endTurn(turnID, state string) {
	k.w.t.Helper()
	now := time.Now().UTC()
	if err := k.w.repo.UpdateTurnState(context.Background(), turnID, state, "", now); err != nil {
		k.w.t.Fatal(err)
	}
	if err := k.w.repo.FinishStream(context.Background(), "session-a", turnID, state, now.Add(time.Hour)); err != nil {
		k.w.t.Fatal(err)
	}
}

func (k *threeViewKit) stop(turnID string) {
	k.w.t.Helper()
	if _, active, err := k.w.chat.RequestTurnStop(context.Background(), "owner-a", "session-a"); err != nil || !active {
		k.w.t.Fatalf("stop: active=%v err=%v", active, err)
	}
	k.endTurn(turnID, "done")
}

func sweepTwice(t *testing.T, w *world) {
	t.Helper()
	for range 2 {
		if _, err := w.service.Sweep(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

// A card of a stopped turn is denied by the system, once, audited by the
// ledger; the step stays on its grant (a person restarts it), nothing is posted
// and no Task is made. A card of a turn that still runs is left alone.
func TestSweepDeniesAThreeViewCardWhoseTurnWasStopped(t *testing.T) {
	w := openWorld(t, filepath.Join(t.TempDir(), "a.db"), time.Hour)
	kit := newThreeViewKit(t, w)
	turnID, run, grant := kit.ask("call-a")
	sweepTwice(t, w)
	if got := kit.grantOf("call-a"); got.Status != executiongrant.Pending {
		t.Fatalf("a card of a running turn was touched: %+v", got)
	}

	kit.stop(turnID)
	sweepTwice(t, w)
	got := kit.grantOf("call-a")
	if got.Status != executiongrant.Denied || got.DecidedBy != executiongrant.StoppedActor || !got.CancelledByStop() {
		t.Fatalf("stopped card = %+v, want denied by the system as stopped", got)
	}
	stored, err := kit.runs.Get(context.Background(), "owner-a", run.ID)
	if err != nil || stored.Steps[0].Phase != skillrun.GrantPending || stored.Steps[0].GrantRequestID != grant.RequestID {
		t.Fatalf("the step must stay on its denied grant for the restart: %+v err=%v", stored.Steps, err)
	}
	if messages, err := w.chat.ListMessages(context.Background(), "owner-a", "session-a"); err != nil || len(messages) != 2 {
		t.Fatalf("the sweep posted a message for a three-view card: %d messages err=%v", len(messages), err)
	}
	// Whatever the person clicks later, nothing is approved.
	if _, err := w.grants.Decide(context.Background(), w.operator, grant.RequestID, executiongrant.Approve); err == nil {
		t.Fatal("a cancelled card was approved")
	}
	if w.gateway.submits != 0 {
		t.Fatal("a Task was submitted")
	}
}

// A card nobody decided within the Schema's expiry is denied as expired, even
// while its turn is still waiting for it.
func TestSweepDeniesAnExpiredThreeViewCard(t *testing.T) {
	w := openWorld(t, filepath.Join(t.TempDir(), "a.db"), time.Hour)
	kit := newThreeViewKit(t, w)
	kit.ask("call-expiring")
	sweepTwice(t, w)
	if got := kit.grantOf("call-expiring"); got.Status != executiongrant.Pending {
		t.Fatalf("an unexpired card was touched: %+v", got)
	}
	w.grants.Clock = func() time.Time { return time.Now().Add(2 * time.Hour) }
	sweepTwice(t, w)
	got := kit.grantOf("call-expiring")
	if got.Status != executiongrant.Denied || got.DecidedBy != executiongrant.ExpiredActor || !got.ExpiredUndecided() {
		t.Fatalf("expired card = %+v, want denied as expired", got)
	}
}

// The strict mode leaves a card behind when its turn is stopped; the session
// could never be deleted (409) until the sweep ends it (#384, #765).
func TestStoppedThreeViewCardNoLongerBlocksSessionDeletion(t *testing.T) {
	w := openWorld(t, filepath.Join(t.TempDir(), "a.db"), time.Hour)
	kit := newThreeViewKit(t, w)
	turnID, _, _ := kit.ask("call-delete")
	kit.stop(turnID)
	ctx := context.Background()
	if err := w.repo.PreflightSessionDeletion(ctx, "owner-a", "session-a"); !errors.Is(err, chat.ErrSessionDeletionBlocked) {
		t.Fatalf("a card waiting for a decision must block the deletion until it is ended: %v", err)
	}
	sweepTwice(t, w)
	if err := w.repo.PreflightSessionDeletion(ctx, "owner-a", "session-a"); err != nil {
		t.Fatalf("PreflightSessionDeletion after the sweep = %v, want nil", err)
	}
	deleted, err := w.repo.DeleteSession(ctx, "owner-a", "session-a")
	if err != nil || !deleted {
		t.Fatalf("DeleteSession = %v, %v, want the session deleted", deleted, err)
	}
}

// A card whose turn ended with an error (it will never be answered) is denied,
// so the same source picture can be asked for again instead of being refused as
// already running for good.
func TestThreeViewCardOfAnErroredTurnDoesNotRefuseTheSameSourceForever(t *testing.T) {
	w := openWorld(t, filepath.Join(t.TempDir(), "a.db"), time.Hour)
	kit := newThreeViewKit(t, w)
	ctx := context.Background()
	turnID, run, _ := kit.ask("call-first")
	kit.endTurn(turnID, "error")

	secondTurn := kit.startTurn("call-second")
	result, err := kit.executor.Execute(ctx, kit.command(secondTurn, "call-second"), nil)
	if err != nil || !strings.Contains(result.AgentContent, "already running: "+run.ID) {
		t.Fatalf("before the sweep the group still counts as running: %+v err=%v", result, err)
	}
	kit.endTurn(secondTurn, "done")

	sweepTwice(t, w)
	if got := kit.grantOf("call-first"); got.Status != executiongrant.Denied || got.DecidedBy != executiongrant.TurnEndedActor ||
		got.CancelledByStop() {
		t.Fatalf("card of an errored turn = %+v, want denied by the system as ended, not as stopped", got)
	}
	thirdTurn := kit.startTurn("call-third")
	result, err = kit.executor.Execute(ctx, kit.command(thirdTurn, "call-third"), nil)
	if err != nil || strings.Contains(result.AgentContent, "already running") || !result.Suspend {
		t.Fatalf("after the sweep the source can be asked for again: %+v err=%v", result, err)
	}
}

// rawCard raises a card without the Agent tool: a run of its own, prepared and
// asked for as an Agent step of the turn (budget eligible, as a continuing
// group's views are), or as a person's panel grant when turnID is empty.
func (k *threeViewKit) rawCard(key, turnID string, budgetEligible bool) (skillrun.Run, executiongrant.Grant) {
	k.w.t.Helper()
	ctx := context.Background()
	run, err := k.runs.Create(ctx, skillrun.CreateCommand{OwnerID: "owner-a", SessionID: "session-a",
		RecipeID: "image-three-view", ExpectedRevision: "r1", SelectedOfferingID: "offering-i2i",
		SourceAssetID: "source-a", IdempotencyKey: key})
	if err != nil {
		k.w.t.Fatal(err)
	}
	if _, _, err := k.runtime.PrepareStep(ctx, "owner-a", run.ID, "front"); err != nil {
		k.w.t.Fatal(err)
	}
	var grant executiongrant.Grant
	switch {
	case turnID == "":
		_, grant, err = k.runtime.RequestGrant(ctx, executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a",
			Source: executiongrant.HumanBrowser}, run.ID, "front")
	case budgetEligible:
		_, grant, err = k.runtime.RequestAgentGrantWithBudget(ctx, "owner-a", run.ID, "front", turnID)
	default:
		_, grant, err = k.runtime.RequestAgentGrant(ctx, "owner-a", run.ID, "front", turnID)
	}
	if err != nil || grant.Status != executiongrant.Pending {
		k.w.t.Fatalf("card = %+v err=%v", grant, err)
	}
	return run, grant
}

// The sweep ends only what nobody can finish: the approved grant of a turn that
// ended by itself is not its to touch (the person can continue it from the
// panel), and neither is a person's own panel grant. A stopped turn's approved
// grant can never be submitted, so the sweep closes it (#1478).
func TestSweepLeavesWhatCanStillBeContinued(t *testing.T) {
	ctx := context.Background()
	for name, stopped := range map[string]bool{"approved before the stop": true, "approved before the turn ended": false} {
		t.Run(name, func(t *testing.T) {
			w := openWorld(t, filepath.Join(t.TempDir(), "a.db"), time.Hour)
			kit := newThreeViewKit(t, w)
			turnID, _, grant := kit.ask("call-decided")
			if _, err := w.repo.DecideExecutionGrant(ctx, "owner-a", grant.RequestID, "owner-a", executiongrant.Approve); err != nil {
				t.Fatal(err)
			}
			status, by := executiongrant.Approved, "owner-a"
			if stopped {
				kit.stop(turnID)
				status, by = executiongrant.Denied, executiongrant.StoppedActor
			} else {
				kit.endTurn(turnID, "done")
			}
			w.grants.Clock = func() time.Time { return time.Now().Add(2 * time.Hour) }
			sweepTwice(t, w)
			if got := kit.grantOf("call-decided"); got.Status != status || got.DecidedBy != by {
				t.Fatalf("grant = %+v, want %s by %s", got, status, by)
			}
		})
	}

	t.Run("a person's own panel grant", func(t *testing.T) {
		w := openWorld(t, filepath.Join(t.TempDir(), "a.db"), time.Hour)
		kit := newThreeViewKit(t, w)
		_, panel := kit.rawCard("panel-run", "", false)
		w.grants.Clock = func() time.Time { return time.Now().Add(2 * time.Hour) }
		sweepTwice(t, w)
		got, err := w.repo.GetExecutionGrant(ctx, "owner-a", panel.RequestID)
		if err != nil || got.Status != executiongrant.Pending {
			t.Fatalf("a person's panel grant was ended by the sweep: %+v err=%v", got, err)
		}
	})
}

// A card of an active production plan holds no reservation: ending it spends
// and releases nothing, and the plan keeps its state and the credits already
// reserved for another view (#765). Releasing a reservation of a denied grant
// stays the ledger's own rule (settleReservationsOnConn).
func TestSweepOfAThreeViewCardLeavesTheProductionPlanAlone(t *testing.T) {
	w := openWorld(t, filepath.Join(t.TempDir(), "a.db"), time.Hour)
	kit := newThreeViewKit(t, w)
	ctx := context.Background()
	plan := w.productionPlan(t, "views", 20,
		budget.PlanStep{Capability: string(generation.ImageToImage), Purpose: "views", Estimate: budget.Legacy(5)})
	if _, err := w.service.DecideBudget(ctx, w.operator, "session-a", plan.ID, executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
	// One view the plan paid for: approved and reserved, its turn over.
	paidTurn := kit.startTurn("call-paid")
	_, paid := kit.rawCard("paid-run", paidTurn, true)
	if _, err := w.repo.ApproveExecutionGrantWithBudget(ctx, "owner-a", paid.RequestID,
		plan.ID, executiongrant.BudgetActorPrefix+plan.ID, budget.Legacy(5)); err != nil {
		t.Fatal(err)
	}
	kit.endTurn(paidTurn, "done")
	// The next view waits on a card and its turn is stopped.
	stoppedTurn := kit.startTurn("call-stopped")
	_, card := kit.rawCard("stopped-run", stoppedTurn, true)
	before, found, err := w.grants.BudgetSummary(ctx, "owner-a", "session-a")
	if err != nil || !found || legacyFigure(t, before).Reserved != credits(5) || before.State != budget.StateActive {
		t.Fatalf("plan before = %+v found=%v err=%v", before, found, err)
	}

	kit.stop(stoppedTurn)
	sweepTwice(t, w)
	if got, err := w.repo.GetExecutionGrant(ctx, "owner-a", card.RequestID); err != nil || got.Status != executiongrant.Denied || got.DecidedBy != executiongrant.StoppedActor {
		t.Fatalf("card = %+v err=%v, want denied by the sweep", got, err)
	}
	after, found, err := w.grants.BudgetSummary(ctx, "owner-a", "session-a")
	if err != nil || !found || legacyFigure(t, after).Reserved != legacyFigure(t, before).Reserved ||
		legacyFigure(t, after).Remaining != legacyFigure(t, before).Remaining || after.State != budget.StateActive {
		t.Fatalf("plan after = %+v found=%v err=%v, want it as before %+v", after, found, err, before)
	}
	if got, err := w.repo.GetExecutionGrant(ctx, "owner-a", paid.RequestID); err != nil || got.Status != executiongrant.Approved {
		t.Fatalf("the paid view's approval = %+v err=%v, want it untouched", got, err)
	}
}

// A card that expired while its turn still waits for it is denied as expired;
// when the turn replays the call it reads the denial: no second card is raised
// and nothing is submitted, so the replay ends instead of looping (#765).
func TestReplayOfAnExpiredThreeViewCardReadsTheDenial(t *testing.T) {
	w := openWorld(t, filepath.Join(t.TempDir(), "a.db"), time.Hour)
	kit := newThreeViewKit(t, w)
	ctx := context.Background()
	turnID, run, grant := kit.ask("call-replay")
	w.grants.Clock = func() time.Time { return time.Now().Add(2 * time.Hour) }
	sweepTwice(t, w)
	if got := kit.grantOf("call-replay"); !got.ExpiredUndecided() {
		t.Fatalf("expired card = %+v, want denied as expired", got)
	}
	for range 2 {
		result, err := kit.executor.Execute(ctx, kit.command(turnID, "call-replay"), nil)
		if err != nil || result.Suspend || !result.NoSubmission || result.AgentContent != "three views denied" {
			t.Fatalf("replay = %+v err=%v, want the denial text without a card", result, err)
		}
	}
	stored, err := kit.runs.Get(ctx, "owner-a", run.ID)
	if err != nil || stored.Steps[0].GrantRequestID != grant.RequestID || stored.Steps[0].Phase != skillrun.GrantPending {
		t.Fatalf("step after the replay = %+v err=%v, want it kept on the expired grant", stored.Steps, err)
	}
	if pending, err := kit.runs.PendingGrant(ctx, "owner-a", "session-a"); !errors.Is(err, skillrun.ErrMissing) {
		t.Fatalf("pending card after the replay = %+v err=%v, want none", pending, err)
	}
	if w.gateway.submits != 0 {
		t.Fatal("a Task was submitted")
	}
}

// With more cards than one batch the sweep pages through them over several
// rounds and starts over once it reached the end, so a card that became
// unanswerable behind the cursor is still reached (#765).
func TestSweepPagesThroughThreeViewCardsAndStartsOver(t *testing.T) {
	w := openWorldWithConfig(t, filepath.Join(t.TempDir(), "a.db"), time.Hour, nil, func(config *pendingapproval.Config) {
		config.Schema.PendingApprovals.MonitorBatchSize = 2
	})
	kit := newThreeViewKit(t, w)
	ctx := context.Background()
	type card struct{ turn, requestID string }
	cards := make([]card, 3)
	for index := range cards {
		key := fmt.Sprintf("page-%d", index)
		turn := kit.startTurn("call-" + key)
		_, grant := kit.rawCard(key, turn, false)
		cards[index] = card{turn: turn, requestID: grant.RequestID}
		// A session runs one turn at a time; the lowest card's turn is put
		// back to running below, once the order of the IDs is known.
		kit.endTurn(turn, "error")
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].requestID < cards[j].requestID })
	setState := func(c card, state string) {
		t.Helper()
		if err := w.repo.UpdateTurnState(ctx, c.turn, state, "", time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	setState(cards[0], "running")
	status := func(c card) executiongrant.Status {
		t.Helper()
		got, err := w.repo.GetExecutionGrant(ctx, "owner-a", c.requestID)
		if err != nil {
			t.Fatal(err)
		}
		return got.Status
	}
	sweep := func() {
		t.Helper()
		if _, err := w.service.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// The two highest IDs fill one batch; the cursor stops on the last one.
	sweep()
	if status(cards[1]) != executiongrant.Denied || status(cards[2]) != executiongrant.Denied || status(cards[0]) != executiongrant.Pending {
		t.Fatalf("after one round: %s %s %s", status(cards[0]), status(cards[1]), status(cards[2]))
	}
	// The lowest card's turn ends behind the cursor: the next round reaches
	// the end of the list and starts over, the one after finds it.
	setState(cards[0], "error")
	sweep()
	sweep()
	if status(cards[0]) != executiongrant.Denied {
		t.Fatalf("a card behind the cursor stayed %s", status(cards[0]))
	}
}

// A plan's approval that commits between the listing and the cancel wins: the
// cancel changes nothing and the reservation stays (#765).
func TestCancelOfAThreeViewCardLosesToABudgetApprovalThatCommittedFirst(t *testing.T) {
	w := openWorld(t, filepath.Join(t.TempDir(), "a.db"), time.Hour)
	kit := newThreeViewKit(t, w)
	ctx := context.Background()
	plan := w.productionPlan(t, "views", 20,
		budget.PlanStep{Capability: string(generation.ImageToImage), Purpose: "views", Estimate: budget.Legacy(5)})
	if _, err := w.service.DecideBudget(ctx, w.operator, "session-a", plan.ID, executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
	turn := kit.startTurn("call-budget-race")
	_, card := kit.rawCard("budget-race", turn, true)
	kit.endTurn(turn, "done")
	ended := w.chat.TurnTerminalStates()
	listed, err := w.repo.ListUnansweredSkillGrants(ctx, "", 10, ended, time.Time{})
	if err != nil || len(listed) != 1 || listed[0].RequestID != card.RequestID {
		t.Fatalf("listed = %+v err=%v, want the card of the ended turn", listed, err)
	}
	if _, err := w.repo.ApproveExecutionGrantWithBudget(ctx, "owner-a", card.RequestID,
		plan.ID, executiongrant.BudgetActorPrefix+plan.ID, budget.Legacy(5)); err != nil {
		t.Fatal(err)
	}
	if cancelled, err := w.repo.CancelUnansweredSkillGrant(ctx, listed[0], ended); err != nil || cancelled {
		t.Fatalf("a committed budget approval was cancelled: %v %v", cancelled, err)
	}
	got, err := w.repo.GetExecutionGrant(ctx, "owner-a", card.RequestID)
	if err != nil || got.Status != executiongrant.Approved || !got.ApprovedByBudget() {
		t.Fatalf("grant = %+v err=%v, want the budget approval kept", got, err)
	}
	summary, found, err := w.grants.BudgetSummary(ctx, "owner-a", "session-a")
	if err != nil || !found || legacyFigure(t, summary).Reserved != credits(5) {
		t.Fatalf("plan = %+v found=%v err=%v, want the view's reservation kept", summary, found, err)
	}
}
