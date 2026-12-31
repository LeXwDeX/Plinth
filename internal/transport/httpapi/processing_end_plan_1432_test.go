package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/access"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// endPlanGateway looks Tasks up in the real store. Ending a plan may neither
// prepare nor submit anything.
type endPlanGateway struct {
	unusedPlanGateway
	t          *testing.T
	repository *sqlite.Repository
}

func (g endPlanGateway) LookupByIdempotency(ctx context.Context, owner generation.OwnerID, key string) (generation.Task, error) {
	task, err := g.repository.GetByIdempotency(ctx, owner, key)
	if errors.Is(err, generation.RepositoryNotFound) {
		return generation.Task{}, &generation.Error{Code: generation.ErrNotFound}
	}
	return task, err
}

func (g endPlanGateway) PrepareInput(context.Context, generation.PrepareInputCommand) (generation.PreparedInput, error) {
	g.t.Error("ending a plan prepared an input")
	return generation.PreparedInput{}, processing.ErrInvalid
}

func (g endPlanGateway) SubmitPrepared(context.Context, generation.SubmitPreparedCommand) (generation.Accepted, error) {
	g.t.Error("ending a plan submitted a Task")
	return generation.Accepted{}, processing.ErrInvalid
}

// noOfferings is a Catalog whose services were all taken away.
type noOfferings struct{ planCatalog }

func (noOfferings) Get(generation.OfferingID) (generation.Offering, bool) {
	return generation.Offering{}, false
}
func (noOfferings) OfferingAvailable(generation.OfferingID) bool { return false }

// endPlanFixture is one paused plan whose step has an approved grant, on the
// real route, plan store and grant table.
type endPlanFixture struct {
	t          *testing.T
	repository *sqlite.Repository
	handler    http.Handler
	messages   map[string]string
	grant      executiongrant.Grant
	task       generation.Task // what the kernel would write for the step
}

func newEndPlanFixture(t *testing.T, failure string) *endPlanFixture {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	repository, err := OpenMigratedTestRepository(t.TempDir() + "/end.db")
	must(err)
	t.Cleanup(func() { _ = repository.Close() })
	product, err := catalog.LoadDefault()
	must(err)
	offering, ok := product.Get("meshy/processing/remesh")
	if !ok {
		t.Fatal("offering missing")
	}
	now := time.Now().UTC()
	_, err = repository.CreateSession(ctx, chat.Session{ID: "session-a", OwnerID: "owner-a", OwnerName: "Owner A", Title: "End", CreatedAt: now, UpdatedAt: now})
	must(err)
	input := json.RawMessage(`{"source_task":"source"}`)
	quote, err := offering.DefaultNativeQuote(json.RawMessage(`{}`))
	must(err)
	prepared := generation.PreparedInput{ID: "frozen", OwnerID: "owner-a", SessionID: "session-a", OfferingID: offering.ID,
		OfferingRevision: offering.Revision, Capability: offering.Capability, NormalizedInput: input, NativeQuote: quote, CreatedAt: now}
	prepared.InputHash, err = generation.PreparedInputHash(prepared)
	must(err)
	must(repository.CreatePreparedInput(ctx, prepared))
	identity := executiongrant.Identity{OwnerID: "owner-a", SessionID: "session-a", OfferingID: string(offering.ID), OfferingRevision: offering.Revision,
		PreparedInputID: string(prepared.ID), PreparedInputHash: prepared.InputHash, OperationID: "plan", PlanStepID: "0:0", IdempotencyKey: "step-key"}
	grant, err := repository.PreparePending(ctx, identity, executiongrant.HumanBrowser, "")
	must(err)
	_, err = repository.DecideExecutionGrant(ctx, "owner-a", grant.RequestID, "owner-a", executiongrant.Approve)
	must(err)
	must(repository.CreateProcessingPlan(ctx, processing.Plan{ID: "plan", OwnerID: "owner-a", SessionID: "session-a", SourceTaskID: "source", SourceAssetID: "asset",
		State: processing.Paused, Failure: failure, Version: 1, CreatedAt: now, UpdatedAt: now, RequestHash: "request", Origin: processing.OriginBrowser,
		Steps: []processing.Step{{State: processing.Paused, Failure: failure, Resumable: true, SubmissionUncertain: failure == processing.ReasonSubmitUnknown,
			Capability: offering.Capability, OfferingID: offering.ID, Revision: offering.Revision, Input: json.RawMessage(`{}`), NativeQuote: quote,
			PreparedInputID: prepared.ID, PreparedInputHash: prepared.InputHash, OperationID: "plan", PlanStepID: "0:0", IdempotencyKey: "step-key",
			AuthorizationRef: grant.RequestID}}}))
	service, err := processing.New(repository, noOfferings{planCatalog{product}}, endPlanGateway{t: t, repository: repository}, nil)
	must(err)
	service.WithGrants(&executiongrant.Service{Grants: repository, Prepared: repository})
	policy, err := access.NewPolicy(access.PolicyConfig{DefaultRole: "user", AdminRole: "admin", Roles: []access.RoleDefinition{{Key: "user"}, {Key: "admin"}}})
	must(err)
	application := product.Application()
	application.Runtime.HTTP.CSRFOriginEnforced = true
	server := &Server{identity: DevelopmentIdentity{DefaultClaims: access.Claims{Roles: []string{"user"}}, Policy: policy}, application: application, processing: service, mux: http.NewServeMux()}
	server.mux.HandleFunc("POST "+application.Runtime.HTTP.Routes.ProcessingPlanResume, server.withIdentity(server.resumeProcessingPlan))
	return &endPlanFixture{t: t, repository: repository, handler: server.sameOriginCSRFMiddleware(server.mux), messages: application.Content.Messages, grant: grant,
		task: generation.Task{ID: "paid", OwnerID: "owner-a", SessionID: "session-a", Offering: offering, Capability: offering.Capability, NativeQuote: quote,
			Input: input, IdempotencyKey: "step-key", RequestHash: generation.ExpectedRequestHash(offering.ID, input), State: generation.TaskQueued, Version: 1,
			CreatedAt: now, UpdatedAt: now, NextActionAt: now, Admission: &generation.ExecutionAdmission{RequestID: grant.RequestID,
				PreparedInputID: prepared.ID, PreparedInputHash: prepared.InputHash, OperationID: "plan", PlanStepID: "0:0"}}}
}

func (f *endPlanFixture) end(owner, origin, version string) *httptest.ResponseRecorder {
	return serveAgentScopeRequestWithOrigin(f.handler, http.MethodPost, "/api/v1/processing-plans/plan/resume",
		`{"expected_plan_version":`+version+`,"expected_offering_revision":"seen","end_plan":true}`, owner, origin)
}

// admit is the kernel's admission: it claims and binds the grant and writes the
// Task in one transaction.
func (f *endPlanFixture) admit() error {
	_, _, err := f.repository.Create(context.Background(), f.task, generation.Event{TaskID: f.task.ID, Type: "task.submitted", Data: json.RawMessage(`{}`), CreatedAt: f.task.CreatedAt}, 0)
	return err
}

func (f *endPlanFixture) stored() (processing.Plan, executiongrant.Status) {
	f.t.Helper()
	plan, err := f.repository.GetProcessingPlan(context.Background(), "owner-a", "plan")
	if err != nil {
		f.t.Fatal(err)
	}
	grant, err := f.repository.GetExecutionGrant(context.Background(), "owner-a", f.grant.RequestID)
	if err != nil {
		f.t.Fatal(err)
	}
	return plan, grant.Status
}

// #1432: ending is refused to everyone but the owner and to a stale click, and
// changes nothing then; the owner's takes the approval back for good.
func TestEndPlanRouteEndsAStepThatWasNeverSubmitted1432(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{processing.ReasonOfferingUnavailable, processing.ReasonSubmitUnknown, processing.ReasonReconciledAbsent} {
		t.Run(failure, func(t *testing.T) {
			f := newEndPlanFixture(t, failure)
			for _, refused := range []struct {
				name, owner, origin, version string
				status                       int
			}{
				{"anonymous", "", "", "1", http.StatusUnauthorized},
				{"cross owner", "owner-b", "", "1", http.StatusNotFound},
				{"cross origin", "owner-a", "https://attacker.invalid", "1", http.StatusForbidden},
				{"stale version", "owner-a", "", "2", http.StatusConflict},
				{"no version", "owner-a", "", "0", http.StatusBadRequest},
			} {
				if response := f.end(refused.owner, refused.origin, refused.version); response.Code != refused.status {
					t.Fatalf("%s: status=%d body=%s", refused.name, response.Code, response.Body)
				}
				if plan, grant := f.stored(); plan.State != processing.Paused || plan.Version != 1 || grant != executiongrant.Approved {
					t.Fatalf("%s: plan=%+v grant=%s", refused.name, plan, grant)
				}
			}
			response := f.end("owner-a", "", "1")
			var ended processing.Plan
			if err := json.Unmarshal(response.Body.Bytes(), &ended); err != nil || response.Code != http.StatusAccepted ||
				ended.State != processing.Failed || ended.Failure != processing.ReasonEnded || ended.Version != 2 || ended.Origin != processing.OriginBrowser {
				t.Fatalf("status=%d body=%s", response.Code, response.Body)
			}
			if plan, grant := f.stored(); plan.State != processing.Failed || plan.Steps[0].Retryable || plan.Steps[0].Resumable || grant != executiongrant.Denied {
				t.Fatalf("plan=%+v grant=%s", plan, grant)
			}
			// A submission that was still under way has nothing left to claim.
			if err := f.admit(); err == nil {
				t.Fatal("a Task was admitted for the ended plan")
			}
			if response := f.end("owner-a", "", "1"); response.Code != http.StatusConflict {
				t.Fatalf("second click: status=%d body=%s", response.Code, response.Body)
			}
		})
	}
}

// A step whose Task was written is not ended, and the refusal is worded.
func TestEndPlanRouteKeepsAPlanWhoseTaskExists1432(t *testing.T) {
	t.Parallel()
	f := newEndPlanFixture(t, processing.ReasonOfferingUnavailable)
	if err := f.admit(); err != nil {
		t.Fatal(err)
	}
	response := f.end("owner-a", "", "1")
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"processing_reconcile_undetermined"`) ||
		!strings.Contains(response.Body.String(), f.messages["ui.workspace.processing.plan_reconcile_undetermined"]) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body)
	}
	if plan, grant := f.stored(); plan.State != processing.Paused || plan.Version != 1 || grant != executiongrant.Bound {
		t.Fatalf("plan=%+v grant=%s", plan, grant)
	}
}

// Ending and a submission of the same step exclude each other: whichever takes
// the grant first wins, so an ended plan never has a paid Task behind it.
func TestEndPlanAndASubmissionExcludeEachOther1432(t *testing.T) {
	t.Parallel()
	for round := 0; round < 8; round++ {
		f := newEndPlanFixture(t, processing.ReasonSubmitUnknown)
		var wait sync.WaitGroup
		var admitted error
		var status int
		start := make(chan struct{})
		wait.Add(2)
		go func() { defer wait.Done(); <-start; admitted = f.admit() }()
		go func() { defer wait.Done(); <-start; status = f.end("owner-a", "", "1").Code }()
		close(start)
		wait.Wait()
		plan, grant := f.stored()
		if ended := plan.State == processing.Failed; ended == (admitted == nil) || ended != (status == http.StatusAccepted) || ended != (grant == executiongrant.Denied) {
			t.Fatalf("round %d: ended=%v status=%d admitted=%v grant=%s", round, ended, status, admitted, grant)
		}
	}
}
