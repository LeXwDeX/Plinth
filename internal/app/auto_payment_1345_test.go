package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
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
	"github.com/LeXwDeX/Plinth/internal/modeldelivery"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

const convert1345 = generation.OfferingID("meshy/processing/convert")

// autoPayStore ends one round of the plan worker once a plan's step moved or
// was queued again.
type autoPayStore struct {
	*sqlite.Repository
	cancel context.CancelFunc
}

func (s *autoPayStore) SaveProcessingPlan(ctx context.Context, plan processing.Plan) error {
	before, err := s.GetProcessingPlan(ctx, plan.OwnerID, plan.ID)
	if err != nil {
		return err
	}
	if err := s.Repository.SaveProcessingPlan(ctx, plan); err != nil {
		return err
	}
	step, old := plan.Steps[0], before.Steps[0]
	if s.cancel != nil && (step.State != old.State || step.TaskID != old.TaskID || !reflect.DeepEqual(step.QueuedUntil, old.QueuedUntil)) {
		s.cancel()
	}
	return nil
}

// autoPay runs the real kernel, plans and automatic completion over one SQLite
// file, wired as the App wires them, with the provider mocked.
type autoPay struct {
	t        *testing.T
	root     string
	clock    *fakeAcmeClock
	product  *catalog.Catalog
	provider *recoveryProvider
	repo     *autoPayStore
	module   *generation.Module
	plans    *processing.Service
	delivery *modeldelivery.Service
	source   generation.Task
}

func newAutoPay1345(t *testing.T) *autoPay {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	h := &autoPay{t: t, root: t.TempDir(), clock: &fakeAcmeClock{now: time.Now().UTC()}, product: product,
		provider: &recoveryProvider{Adapter: mock.New(), starts: map[generation.Capability]int{}}}
	h.open()
	t.Cleanup(func() { _ = h.module.Close() })
	ctx := context.Background()
	if _, err := h.repo.CreateSession(ctx, chat.Session{ID: "session-a", OwnerID: "owner-a", Title: "auto", CreatedAt: h.clock.Now(), UpdatedAt: h.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := h.repo.SetAutoCompletionWatermark(ctx, modeldelivery.AutoCompletionCursor{UpdatedAt: h.clock.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	h.source = h.finish(h.submit("source", generation.TextTo3D, "meshy/meshy-7.5/text-to-3d", `{"prompt":"stool","authorize_extra_credits":true}`))
	// Meshy delivers six formats; the model of this test lacks its 3MF file.
	result, err := openRawAppDatabase(t, filepath.Join(h.root, "auto.db")).Exec(`DELETE FROM generation_assets WHERE task_id = ? AND variant = '3mf'`, h.source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gone, _ := result.RowsAffected(); gone != 1 {
		t.Fatalf("removed %d files from %+v", gone, h.source.Assets)
	}
	return h
}

func (h *autoPay) open() {
	h.t.Helper()
	must := func(err error) {
		h.t.Helper()
		if err != nil {
			h.t.Fatal(err)
		}
	}
	registry := providers.NewRegistry()
	must(registry.Register("meshy.v2", h.provider))
	repo, err := sqlitetest.Open(filepath.Join(h.root, "auto.db"))
	must(err)
	repo.SetClock(h.clock.Now)
	assets, err := local.New(filepath.Join(h.root, "assets"))
	must(err)
	app := h.product.Application()
	inputs, err := inputassets.NewWithConfig(repo, assets, inputassets.Config{ProviderAssetRoute: app.Runtime.HTTP.Routes.ProviderAsset})
	must(err)
	h.module, err = generation.New(generation.Dependencies{Conversions: modeldelivery.NewSchemaConversionRule(app.ModelDelivery),
		Repository: repo, Catalog: h.product, Providers: registry, Assets: assets, Inputs: inputs, Clock: h.clock})
	must(err)
	h.repo = &autoPayStore{Repository: repo}
	h.plans, err = processing.New(h.repo, processingCatalog{Catalog: h.product, module: h.module}, h.module, nil)
	must(err)
	h.plans.WithGrants(&executiongrant.Service{Grants: repo, Prepared: repo, Modes: recoveryManualMode{},
		Policy: approvalpolicy.New("budget", app.Chat.ApprovalPolicy.Modes, nil, []string{string(generation.FormatConversion)})})
	h.delivery, err = modeldelivery.New(app.ModelDelivery, h.module, h.plans, nil)
	must(err)
	h.delivery.WithAutoCompletions(repo).WithClock(h.clock.Now)
	h.plans.WithDeliveryCheck(h.delivery.CheckAutomaticStep)
}

// submit runs one Task a person approved.
func (h *autoPay) submit(key string, capability generation.Capability, offering generation.OfferingID, input string) generation.TaskID {
	h.t.Helper()
	ctx := context.Background()
	prepared, err := h.module.PrepareInput(ctx, generation.PrepareInputCommand{OwnerID: "owner-a", SessionID: "session-a", Capability: capability, OfferingID: offering, Input: json.RawMessage(input)})
	if err != nil {
		h.t.Fatal(err)
	}
	grants := executiongrant.Service{Grants: h.repo, Prepared: h.repo}
	human := executiongrant.Principal{OwnerID: "owner-a", ActorID: "test-human", Source: executiongrant.HumanBrowser}
	grant, err := grants.Prepare(ctx, executiongrant.PrepareCommand{Principal: human, SessionID: "session-a", OfferingID: string(offering), OfferingRevision: prepared.OfferingRevision,
		PreparedInputID: string(prepared.ID), PreparedInputHash: prepared.InputHash, IdempotencyKey: "auto-pay-" + key, OperationID: "auto-pay-" + key})
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := grants.Decide(ctx, human, grant.RequestID, executiongrant.Approve); err != nil {
		h.t.Fatal(err)
	}
	accepted, err := h.module.SubmitPrepared(ctx, generation.SubmitPreparedCommand{OwnerID: "owner-a", SessionID: "session-a", PreparedInputID: prepared.ID,
		AuthorizationRef: grant.RequestID, OperationID: "auto-pay-" + key, IdempotencyKey: "auto-pay-" + key})
	if err != nil {
		h.t.Fatal(err)
	}
	return accepted.TaskID
}

// direct is a conversion the Agent or a person started without a plan.
func (h *autoPay) direct() generation.TaskID {
	return h.submit("direct", generation.FormatConversion, convert1345, `{"source_task":"`+string(h.source.ID)+`"}`)
}

func (h *autoPay) work() {
	h.t.Helper()
	if _, err := h.module.ReconcileOnce(context.Background(), generation.CoordinatorConfig{WorkerID: "auto-worker", LeaseFor: time.Minute, BatchSize: 10}); err != nil {
		h.t.Fatal(err)
	}
	h.clock.Advance(time.Minute)
}

func (h *autoPay) finish(id generation.TaskID) generation.Task {
	h.t.Helper()
	for range 30 {
		h.work()
		task, err := h.module.Get(context.Background(), "owner-a", id)
		if err != nil {
			h.t.Fatal(err)
		}
		if task.State == generation.TaskSucceeded {
			return task
		}
	}
	h.t.Fatalf("task %s did not finish", id)
	return generation.Task{}
}

func (h *autoPay) cancel(id generation.TaskID) {
	h.t.Helper()
	if _, err := h.module.Cancel(context.Background(), "owner-a", id); err != nil {
		h.t.Fatal(err)
	}
}

// scan runs one automatic completion round and returns the plan it made.
func (h *autoPay) scan() (processing.Plan, bool) {
	h.t.Helper()
	if _, err := h.delivery.ReconcileAutoCompletions(context.Background(), 100); err != nil {
		h.t.Fatal(err)
	}
	plans, err := h.repo.ListProcessingPlansBySource(context.Background(), "owner-a", "session-a", h.source.ID)
	if err != nil || len(plans) > 1 {
		h.t.Fatalf("plans = %+v, %v", plans, err)
	}
	if len(plans) == 0 {
		return processing.Plan{}, false
	}
	if plans[0].Origin != processing.OriginDelivery || plans[0].Steps[0].OfferingID != convert1345 {
		h.t.Fatalf("plan = %+v", plans[0])
	}
	return plans[0], true
}

// advance runs the plan worker until the plan was looked at once.
func (h *autoPay) advance(id string) processing.Plan {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h.repo.cancel = cancel
	if err := h.plans.Run(ctx); err != nil {
		h.t.Fatal(err)
	}
	h.repo.cancel = nil
	if ctx.Err() != context.Canceled {
		h.t.Fatal("the plan did not move")
	}
	plan, err := h.repo.GetProcessingPlan(context.Background(), "owner-a", id)
	if err != nil {
		h.t.Fatal(err)
	}
	return plan
}

// Item 24: the automatic plan is made, then a direct conversion of the same
// format is submitted, and the plan waits in the queue over a restart.
func TestQueuedAutomaticPlanAfterADirectConversion1345(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for name, tc := range map[string]struct {
		end  func(*autoPay, generation.TaskID)
		pays bool
	}{
		"canceled at the provider": {func(h *autoPay, id generation.TaskID) { h.work(); h.cancel(id) }, false},
		"canceled and deleted":     {func(h *autoPay, id generation.TaskID) { h.work(); h.cancel(id); h.delete(id) }, false},
		"delivered": {func(h *autoPay, id generation.TaskID) {
			h.finish(id)
			for range 10 { // its files are saved after it succeeded
				h.work()
			}
		}, false},
		"canceled before it ran": {func(h *autoPay, id generation.TaskID) { h.cancel(id) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newAutoPay1345(t)
			plan, made := h.scan()
			if !made {
				t.Fatalf("no automatic plan for %+v", h.source.Assets)
			}
			direct := h.direct()
			if plan = h.advance(plan.ID); plan.State != processing.Pending || plan.Steps[0].QueuedUntil == nil || plan.Steps[0].TaskID != "" {
				t.Fatalf("plan beside the direct run = %+v", plan)
			}
			tc.end(h, direct)
			if err := h.module.Close(); err != nil {
				t.Fatal(err)
			}
			h.open()
			past := time.Now().UTC().Add(-time.Second)
			plan.Steps[0].QueuedUntil = &past
			if err := h.repo.SaveProcessingPlan(context.Background(), plan); err != nil {
				t.Fatal(err)
			}
			plan = h.advance(plan.ID)
			if tc.pays {
				if plan.State != processing.Running || plan.Steps[0].TaskID == "" {
					t.Fatalf("plan = %+v, want submitted", plan)
				}
				return
			}
			if plan.State != processing.Failed || plan.Steps[0].TaskID != "" {
				t.Fatalf("plan = %+v, want ended without a submission", plan)
			}
			if _, err := h.delivery.Complete(context.Background(), "owner-a", h.source.ID, "3mf"); err != nil && name != "delivered" {
				t.Fatalf("the person cannot convert: %v", err)
			}
		})
	}
}

func (h *autoPay) delete(id generation.TaskID) {
	h.t.Helper()
	h.deleteAs(id, generation.FormatConversion)
}

func (h *autoPay) deleteAs(id generation.TaskID, capability generation.Capability) {
	h.t.Helper()
	if err := h.module.Delete(context.Background(), generation.DeleteCommand{Scope: generation.OwnTasks("owner-a"), ActorID: "owner-a", TaskID: id,
		ExpectedCapability: capability, Policy: generation.TaskDeletionPolicy{LocalRecordPolicy: "tombstone", UpstreamPolicy: "when-supported",
			UpstreamFailurePolicy: "abort", GeneratedAssetPolicy: "retain", AuditEventType: "task.deleted"}}); err != nil {
		h.t.Fatal(err)
	}
}

// A queued automatic plan whose model the person deleted ends: it would
// otherwise take one of the platform's few slots for good.
func TestQueuedAutomaticPlanOfADeletedModelEnds1345(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAutoPay1345(t)
	plan, made := h.scan()
	if !made {
		t.Fatalf("no automatic plan for %+v", h.source.Assets)
	}
	h.direct()
	plan = h.advance(plan.ID)
	h.deleteAs(h.source.ID, generation.TextTo3D)
	past := time.Now().UTC().Add(-time.Second)
	plan.Steps[0].QueuedUntil = &past
	if err := h.repo.SaveProcessingPlan(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if plan = h.advance(plan.ID); plan.State != processing.Failed || plan.Steps[0].TaskID != "" || plan.Steps[0].AuthorizationRef != "" {
		t.Fatalf("plan = %+v, want ended without a submission", plan)
	}
	if active, err := h.plans.CountActiveByOrigin(context.Background(), processing.OriginDelivery); err != nil || active != 0 {
		t.Fatalf("active = %d, %v", active, err)
	}
}

// Item 25: the deleted Task is gone from every list, and still tells the
// automatic completion that its conversion may have been charged.
func TestAutomaticPlanAfterADeletedConversion1345(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		end  func(*autoPay, generation.TaskID)
		pays bool
	}{
		"canceled at the provider": {func(h *autoPay, id generation.TaskID) { h.work(); h.cancel(id) }, false},
		"finished":                 {func(h *autoPay, id generation.TaskID) { h.finish(id) }, false},
		"canceled before it ran":   {func(h *autoPay, id generation.TaskID) { h.cancel(id) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newAutoPay1345(t)
			direct := h.direct()
			tc.end(h, direct)
			h.delete(direct)
			if _, err := h.module.Get(context.Background(), "owner-a", direct); !generation.IsCode(err, generation.ErrNotFound) {
				t.Fatalf("deleted task: %v", err)
			}
			if _, made := h.scan(); made != tc.pays {
				t.Fatalf("the platform plans a paid run = %v, want %v", made, tc.pays)
			}
			charged, err := h.module.DeletedChargedTasks(context.Background(), "owner-b", "session-a", []generation.OfferingID{convert1345})
			if err != nil || len(charged) != 0 {
				t.Fatalf("another owner reads %+v, %v", charged, err)
			}
			coverage, err := h.delivery.Coverage(context.Background(), generation.OwnTasks("owner-a"), h.source.ID)
			if err != nil {
				t.Fatal(err)
			}
			if raw, _ := json.Marshal(coverage); strings.Contains(string(raw), string(direct)) {
				t.Fatalf("the deleted task is listed: %s", raw)
			}
		})
	}
}

// The App wires the check into the plan worker.
func TestAppJudgesAutomaticDeliverySteps1345(t *testing.T) {
	t.Parallel()
	stack := newExtraCreditStack(t)
	if reflect.ValueOf(stack.application.processing).Elem().FieldByName("deliveryCheck").IsNil() {
		t.Fatal("automatic delivery steps are submitted without a check")
	}
}
