package app

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	inputassets "github.com/LeXwDeX/Plinth/internal/assets/input"
	"github.com/LeXwDeX/Plinth/internal/assets/local"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
	"github.com/LeXwDeX/Plinth/internal/taskreroll"
	"github.com/LeXwDeX/Plinth/internal/transport/httpapi"
)

type upgradeMode string

func (m upgradeMode) SessionApprovalMode(context.Context, string, string) (string, error) {
	return string(m), nil
}

// upgradeStack is the real kernel, grant store and plan service on one
// database that is opened again under a new Catalog version, as a release does.
type upgradeStack struct {
	t        *testing.T
	root     string
	product  *catalog.Catalog
	clock    *fakeAcmeClock
	provider *recoveryProvider
	repo     *sqlite.Repository
	module   *generation.Module
	grants   *executiongrant.Service
	plans    *processing.Service
	store    *recoveryPlanStore
	mode     upgradeMode
}

var upgradeHuman = executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}

func (s *upgradeStack) open(version string) {
	s.t.Helper()
	if s.module != nil {
		if err := s.module.Close(); err != nil {
			s.t.Fatal(err)
		}
	}
	must := func(err error) {
		s.t.Helper()
		if err != nil {
			s.t.Fatal(err)
		}
	}
	var err error
	s.repo, err = sqlitetest.Open(filepath.Join(s.root, "upgrade.db"))
	must(err)
	s.repo.SetClock(s.clock.Now)
	assets, err := local.New(filepath.Join(s.root, "assets"))
	must(err)
	inputs, err := inputassets.NewWithConfig(s.repo, assets, inputassets.Config{ProviderAssetRoute: s.product.Application().Runtime.HTTP.Routes.ProviderAsset})
	must(err)
	registry := providers.NewRegistry()
	must(registry.Register("meshy.v2", s.provider))
	s.module, err = generation.New(generation.Dependencies{Conversions: generation.NoConversions, Repository: s.repo, Catalog: s.product,
		Providers: registry, Assets: assets, Inputs: inputs, Clock: s.clock, SchemaVersion: version})
	must(err)
	app := s.product.Application()
	var known, manual []string
	for _, capability := range app.Capabilities {
		known = append(known, string(capability.ID))
	}
	for _, capability := range app.Chat.ApprovalPolicy.ManualApprovalCapabilities {
		manual = append(manual, string(capability))
	}
	s.grants = &executiongrant.Service{Grants: s.repo, Prepared: s.repo,
		Policy: approvalpolicy.New(app.Chat.ApprovalPolicy.DefaultMode, app.Chat.ApprovalPolicy.Modes, manual, known), Modes: s.mode}
	s.store = &recoveryPlanStore{Repository: s.repo}
	s.plans, err = processing.New(s.store, recoveryCatalog{s.product}, s.module, nil)
	must(err)
	s.plans.WithGrants(s.grants)
}

func newUpgradeStack(t *testing.T) *upgradeStack {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	s := &upgradeStack{t: t, mode: "manual", root: t.TempDir(), product: product, clock: &fakeAcmeClock{now: time.Now().UTC()},
		provider: &recoveryProvider{Adapter: mock.New(), starts: map[generation.Capability]int{}}}
	s.open("before")
	t.Cleanup(func() { _ = s.module.Close() })
	if _, err := s.repo.CreateSession(context.Background(), chat.Session{ID: "session-a", OwnerID: "owner-a", Title: "upgrade",
		CreatedAt: s.clock.Now(), UpdatedAt: s.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *upgradeStack) approve(requestID string) {
	s.t.Helper()
	if _, err := s.grants.Decide(context.Background(), upgradeHuman, requestID, executiongrant.Approve); err != nil {
		s.t.Fatal(err)
	}
}

// source runs one text-to-3d Task to its end through the kernel.
func (s *upgradeStack) source() generation.Task {
	s.t.Helper()
	ctx := context.Background()
	prepared, err := s.module.PrepareInput(ctx, generation.PrepareInputCommand{OwnerID: "owner-a", SessionID: "session-a", Capability: generation.TextTo3D,
		OfferingID: "meshy/meshy-7.5/text-to-3d", Input: json.RawMessage(`{"prompt":"a chair","authorize_extra_credits":true}`)})
	if err != nil {
		s.t.Fatal(err)
	}
	grant, err := s.grants.Prepare(ctx, executiongrant.PrepareCommand{Principal: upgradeHuman, SessionID: "session-a", OfferingID: string(prepared.OfferingID),
		OfferingRevision: prepared.OfferingRevision, PreparedInputID: string(prepared.ID), PreparedInputHash: prepared.InputHash,
		IdempotencyKey: "upgrade-source", OperationID: "upgrade-source"})
	if err != nil {
		s.t.Fatal(err)
	}
	s.approve(grant.RequestID)
	accepted, err := s.module.SubmitPrepared(ctx, generation.SubmitPreparedCommand{OwnerID: "owner-a", SessionID: "session-a", PreparedInputID: prepared.ID,
		AuthorizationRef: grant.RequestID, OperationID: "upgrade-source", IdempotencyKey: "upgrade-source"})
	if err != nil {
		s.t.Fatal(err)
	}
	for range 30 {
		if _, err := s.module.ReconcileOnce(ctx, generation.CoordinatorConfig{WorkerID: "upgrade", LeaseFor: time.Minute, BatchSize: 10}); err != nil {
			s.t.Fatal(err)
		}
		s.clock.Advance(time.Minute)
		task, err := s.module.Get(ctx, "owner-a", accepted.TaskID)
		if err != nil {
			s.t.Fatal(err)
		}
		if task.State == generation.TaskSucceeded {
			return task
		}
	}
	s.t.Fatal("the source did not finish")
	return generation.Task{}
}

func (s *upgradeStack) tick() {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.store.cancel = cancel
	if err := s.plans.Run(ctx); err != nil || ctx.Err() != context.Canceled {
		s.t.Fatalf("no saved plan change: %v, %v", err, ctx.Err())
	}
	s.store.cancel = nil
}

func (s *upgradeStack) taskCount() int {
	s.t.Helper()
	tasks, err := s.module.List(context.Background(), generation.OwnTasks("owner-a"), generation.ListQuery{Limit: 50})
	if err != nil {
		s.t.Fatal(err)
	}
	return len(tasks.Tasks)
}

// #1358: a plan that waited for the person across a release is frozen again
// under the new Catalog and starts exactly one Task, also when the person had
// approved it just before the release.
func TestAWaitingPlanContinuesAfterAnUpgrade1358(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for _, approvedBefore := range []bool{false, true} {
		t.Run(map[bool]string{false: "waiting", true: "approved before the release"}[approvedBefore], func(t *testing.T) {
			ctx := context.Background()
			s := newUpgradeStack(t)
			source := s.source()
			offering, _ := s.product.Get("meshy/processing/retexture")
			plan, err := s.plans.Create(ctx, processing.CreateCommand{OwnerID: "owner-a", SessionID: "session-a", SourceTaskID: source.ID,
				SourceAssetID: modelAsset(source), IdempotencyKey: "upgrade-plan-000001", Steps: []processing.StepRequest{{OfferingID: offering.ID,
					ExpectedOfferingRevision: offering.Revision, Input: json.RawMessage(`{"prompt":"bronze","target_formats":["glb"],"authorize_extra_credits":true}`)}}})
			if err != nil {
				t.Fatal(err)
			}
			s.tick()
			get := func() processing.Plan {
				t.Helper()
				got, err := s.plans.Get(ctx, "owner-a", plan.ID)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			// approve the step that waits and continue, as the panel does.
			confirm := func() {
				t.Helper()
				waiting := get()
				step := waiting.Steps[0]
				if waiting.Failure != processing.ReasonConsentRequired {
					t.Fatalf("not waiting: %+v", waiting)
				}
				grant, found, err := s.repo.GrantByKey(ctx, "owner-a", step.IdempotencyKey)
				if err != nil || !found {
					t.Fatalf("grant = %v, %v", found, err)
				}
				s.approve(grant.RequestID)
				if _, err := s.plans.Resume(ctx, processing.ResumeCommand{OwnerID: "owner-a", PlanID: plan.ID, ExpectedPlanVersion: waiting.Version,
					ExpectedOfferingRevision: step.Revision, AuthorizationRef: grant.RequestID}); err != nil {
					t.Fatal(err)
				}
			}
			old := get().Steps[0]
			if approvedBefore {
				confirm()
			}
			s.open("after")
			if approvedBefore {
				s.tick() // refused before anything was written, frozen again, waiting again
			} else {
				shown := get()
				if shown.Failure != processing.ReasonOfferingChanged || !shown.Steps[0].Resumable {
					t.Fatalf("shown = %+v", shown)
				}
				resume := processing.ResumeCommand{OwnerID: "owner-a", PlanID: plan.ID, ExpectedPlanVersion: shown.Version, ExpectedOfferingRevision: offering.Revision}
				var accepted atomic.Int32
				var clicks sync.WaitGroup
				for range 8 {
					clicks.Go(func() {
						if _, err := s.plans.Resume(ctx, resume); err == nil {
							accepted.Add(1)
						}
					})
				}
				clicks.Wait()
				if accepted.Load() != 1 {
					t.Fatalf("%d of the clicks on one view were accepted", accepted.Load())
				}
				s.tick()
			}
			retired, found, err := s.repo.GrantByKey(ctx, "owner-a", old.IdempotencyKey)
			if err != nil || !found || retired.Status != executiongrant.Denied || retired.DecidedBy != executiongrant.AbandonedActor {
				t.Fatalf("old grant = %+v, %v", retired, err)
			}
			confirm()
			if got := get().Steps[0]; got.IdempotencyKey == old.IdempotencyKey || got.PreparedInputID == old.PreparedInputID {
				t.Fatalf("old identity kept: %+v", got)
			}
			s.tick()
			if got := get(); got.State != processing.Running || got.Steps[0].TaskID == "" || s.taskCount() != 2 {
				t.Fatalf("plan = %+v, tasks = %d", got, s.taskCount())
			}
		})
	}
}

func modelAsset(task generation.Task) generation.AssetID {
	for _, asset := range task.Assets {
		if asset.Role == "model" && asset.Variant == "glb" {
			return asset.ID
		}
	}
	return ""
}

// The same for 「再次生成」: the request that waited is answered with a new
// frozen input and key, and the old one can no longer run.
func TestAWaitingRerollIsFrozenAgainAfterAnUpgrade1358(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newUpgradeStack(t)
	source := s.source()
	reroll := func() taskreroll.Result { return s.reroll(source.ID) }
	submit := s.submitReroll
	before := reroll().Waiting
	s.approve(before.RequestID)
	s.open("after")
	if err := submit(*before); !generation.IsCode(err, generation.ErrConflict) {
		t.Fatalf("old input = %v", err)
	}
	after := reroll().Waiting
	if after == nil || *after == *before {
		t.Fatalf("after = %+v, before = %+v", after, before)
	}
	s.approve(after.RequestID)
	if err := submit(*after); err != nil {
		t.Fatal(err)
	}
	if status, err := s.grants.RetireKey(ctx, "owner-a", after.IdempotencyKey); err != nil || status != executiongrant.Bound {
		t.Fatalf("a used approval was retired: %q, %v", status, err)
	}
	s.open("before") // a rollback makes the old input valid again; its grant is gone
	if err := submit(*before); !generation.IsCode(err, generation.ErrForbidden) && !generation.IsCode(err, generation.ErrConflict) {
		t.Fatalf("the replaced request ran: %v", err)
	}
	if got := reroll(); got.TaskID == "" || !got.Replayed || s.taskCount() != 2 {
		t.Fatalf("again = %+v, tasks = %d", got, s.taskCount())
	}
}

func (s *upgradeStack) reroll(source generation.TaskID) taskreroll.Result {
	s.t.Helper()
	service, err := taskreroll.New(taskreroll.Config{Kernel: s.module, Grants: s.grants, Origins: taskRerollOrigins{repository: s.repo},
		OperationID: httpapi.StandaloneOperationID, Schema: s.product.Application().Chat.Reroll})
	if err != nil {
		s.t.Fatal(err)
	}
	result, err := service.Reroll(context.Background(), upgradeHuman, string(source), "one-click")
	if err != nil {
		s.t.Fatal(err)
	}
	return result
}

func (s *upgradeStack) submitReroll(w taskreroll.Waiting) error {
	_, err := s.module.SubmitPrepared(context.Background(), generation.SubmitPreparedCommand{OwnerID: "owner-a", SessionID: "session-a",
		PreparedInputID: generation.PreparedInputID(w.PreparedInputID), IdempotencyKey: w.IdempotencyKey,
		OperationID: httpapi.StandaloneOperationID(generation.PreparedInputID(w.PreparedInputID)), AuthorizationRef: w.RequestID})
	return err
}

// raisePrices makes the next open run a Catalog whose Meshy steps cost 100 more.
func (s *upgradeStack) raisePrices() {
	s.t.Helper()
	raised := regexp.MustCompile(`"base_amount": "(\d+)"`).ReplaceAll(catalog.DefaultDocument(), []byte(`"base_amount": "1$1"`))
	product, err := catalog.Load(bytes.NewReader(raised))
	if err != nil {
		s.t.Fatal(err)
	}
	s.product = product
}

// #1358, in auto mode with the provider's own unit: a release that raises the
// price makes a reroll and a plan wait once at the new price; many clicks at it
// start one Task each.
func TestANewPriceAfterAnUpgradeIsNotPaidUnseen1358(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	ctx := context.Background()
	s := newUpgradeStack(t)
	source := s.source()
	offering, _ := s.product.Get("meshy/processing/retexture")
	plan, err := s.plans.Create(ctx, processing.CreateCommand{OwnerID: "owner-a", SessionID: "session-a", SourceTaskID: source.ID,
		SourceAssetID: modelAsset(source), IdempotencyKey: "upgrade-plan-000002", Steps: []processing.StepRequest{{OfferingID: offering.ID,
			ExpectedOfferingRevision: offering.Revision, Input: json.RawMessage(`{"prompt":"bronze","target_formats":["glb"],"authorize_extra_credits":true}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	s.tick() // waits for the person
	s.raisePrices()
	s.mode = "auto"
	s.open("after")

	waiting := s.reroll(source.ID).Waiting
	if waiting == nil || !waiting.PriceChanged || waiting.Price.Quote == nil || waiting.Price.Quote.TotalAmount == source.NativeQuote.TotalAmount || s.taskCount() != 1 {
		t.Fatalf("reroll = %+v, tasks = %d", waiting, s.taskCount())
	}
	if again := s.reroll(source.ID).Waiting; again == nil || again.RequestID != waiting.RequestID {
		t.Fatalf("asked again = %+v", again)
	}
	s.approve(waiting.RequestID)
	if err := s.submitReroll(*waiting); err != nil {
		t.Fatal(err)
	}
	if got := s.reroll(source.ID); got.TaskID == "" || s.taskCount() != 2 {
		t.Fatalf("reroll = %+v, tasks = %d", got, s.taskCount())
	}

	// clicks continues one view of the plan from many places at once.
	clicks := func(price *processing.Price) processing.Plan {
		t.Helper()
		shown, err := s.plans.Get(ctx, "owner-a", plan.ID)
		if err != nil || shown.Failure != processing.ReasonOfferingChanged {
			t.Fatalf("shown = %+v, %v", shown, err)
		}
		if price != nil {
			price.NativeQuote = shown.Steps[0].NativeQuote
		}
		var accepted atomic.Int32
		var all sync.WaitGroup
		for range 8 {
			all.Go(func() {
				if _, err := s.plans.Resume(ctx, processing.ResumeCommand{OwnerID: "owner-a", PlanID: plan.ID, ExpectedPlanVersion: shown.Version,
					ExpectedOfferingRevision: offering.Revision, ExpectedPrice: price}); err == nil {
					accepted.Add(1)
				}
			})
		}
		all.Wait()
		if accepted.Load() != 1 {
			t.Fatalf("%d clicks were accepted", accepted.Load())
		}
		return shown
	}
	clicks(nil) // a page that does not say which price it shows
	if s.taskCount() != 2 {
		t.Fatal("paid a price nobody named")
	}
	if shown := clicks(&processing.Price{}); shown.Steps[0].NativeQuote.TotalAmount != "110" && shown.Steps[0].NativeQuote.TotalAmount != "115" {
		t.Fatalf("shown price = %+v", shown.Steps[0].NativeQuote)
	}
	s.tick()
	if got, err := s.plans.Get(ctx, "owner-a", plan.ID); err != nil || got.Steps[0].TaskID == "" || s.taskCount() != 3 {
		t.Fatalf("plan = %+v, %v, tasks = %d", got, err, s.taskCount())
	}
}
