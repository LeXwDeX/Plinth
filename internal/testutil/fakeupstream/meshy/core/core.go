// Package core is the engine the Meshy route-version fakes (meshy/openapi-v1,
// meshy/openapi-v2) share. A version supplies its route table (Kind) and its
// committed real samples; the engine owns the task store, the task state
// machine, fault injection and the artifact files. Task bodies are derived from
// the samples: the engine only fills the dynamic fields (ids, status, progress
// and artifact URLs). Values are fixed; only the structure is promised.
package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/wirefixture"
)

// Task statuses of the official API.
const (
	StatusPending    = "PENDING"
	StatusInProgress = "IN_PROGRESS"
	StatusSucceeded  = "SUCCEEDED"
	StatusFailed     = "FAILED"
	StatusCanceled   = "CANCELED"
)

// TaskErrorHeader selects the task_error a failing task reports, without a
// shared scenario (the provider's four documented types are not fault
// scenarios). The values are the documented type words "invalid_input",
// "timeout", "service_unavailable" and "server_error"; any other value is
// ignored. Setting it makes the task end FAILED, like ScenarioTaskFailed.
// https://docs.meshy.ai/en/api/errors (checked 2026-11-08).
const TaskErrorHeader = "X-Fake-Task-Error"

// ScenarioTaskFailedCharged makes the created task end FAILED and keep its
// price in consumed_credits: a failure that reports it was charged (#1357). It
// is chosen like a shared scenario, by the scenario header or a "fake-" key;
// the task_error is server_error unless TaskErrorHeader names another.
// Constructed: the errors page says a FAILED task is refunded and the v2 tasks
// page that it reports 0 (read 2026-12-23); none that kept its price was seen.
const ScenarioTaskFailedCharged = "task-failed-charged"

// ScenarioTaskTimeoutUnreported makes the created task end FAILED with
// consumed_credits null: a failure that does not say whether it was charged
// (#1360). It is chosen like ScenarioTaskFailedCharged; the task_error is
// timeout unless TaskErrorHeader names another. Constructed: the v2 tasks page
// says the field is null when it could not be read (read 2026-12-23).
const ScenarioTaskTimeoutUnreported = "task-timeout-unreported"

// CreateAnswerHeader selects, on the create request of a v2 task-object route,
// a thinner answer than the full task object, for a client that must read the
// task id from whichever shape the provider answers: CreateAnswerIDOnly drops
// the result alias (the tasks page's {"id","status"} answer), CreateAnswerNoID
// drops the id too, a 202 that names no task. Any other value is the full
// object. Constructed from https://docs.meshy.ai/api/v2/tasks (checked
// 2026-12-07); no real create answered either shape.
const (
	CreateAnswerHeader = "X-Fake-Create-Answer"
	CreateAnswerIDOnly = "id-only"
	CreateAnswerNoID   = "no-id"
)

// PrecedingTasksHeader selects, on a poll of a PENDING v2 task object, what the
// queue field preceding_tasks reports, for a client that must tolerate the
// provider leaving the count out or answering something that is not a number:
// "null" is an uncounted queue, "many" a non-numeric answer, and a whole number
// is that many tasks ahead. Any other value keeps the fake's own count. The
// non-numeric and null answers are constructed (no real poll answered them).
const PrecedingTasksHeader = "X-Fake-Preceding-Tasks"

// sampleTimestamp is the fixed value the committed samples project every real
// timestamp to (see the alignment CaptureConfig).
const sampleTimestamp = json.Number("1700000000000")

// TaskShape is the field semantics a route version's task object documents.
type TaskShape string

const (
	// ShapeV1 is the v1 task object: started_at, finished_at and expires_at are
	// absent until the task starts or finishes.
	ShapeV1 TaskShape = ""
	// ShapeV2TextTo3D is the v2 text-to-3d object: started_at and finished_at
	// are 0 until the task starts or finishes and the object has no expires_at.
	ShapeV2TextTo3D TaskShape = "v2-text-to-3d"
)

// MaxRigFaces is the input triangle limit the official Rigging documentation
// names ("at most 380,000 triangles", a quad counts as 2;
// https://docs.meshy.ai/en/api/rigging-and-animation, checked 2026-11-22, and
// rechecked on the v1 page and the v2 OpenAPI RiggingRequest 2026-12-09, #1063).
const MaxRigFaces = 380000

// MaxUVUnwrapFaces is the input face limit the official UV Unwrap documentation
// names; a larger mesh answers 400 at create (https://docs.meshy.ai/en/api/uv-unwrap,
// 2026-11-04, #93).
const MaxUVUnwrapFaces = 40000

// Kind is one task-creating route of a version.
type Kind struct {
	// Path is relative to the version prefix, for example "/remesh".
	Path string
	// Type is the task type the poll body reports; TypeOf, when set, derives it
	// from the request (text-to-3d reports preview or refine).
	Type   string
	TypeOf func(request map[string]any) string
	// Need lists groups of alternative request fields; the request must carry
	// at least one field of every group.
	Need [][]string
	// Sources are request fields that name another task of the account.
	Sources []string
	// SourceTypes limits the task types a source field may name (a refine
	// takes a text-to-3d preview only); a task of another type answers 400.
	// A field without an entry takes any type.
	SourceTypes map[string][]string
	// SourceNotFoundStatus is the status a source field that names no task of
	// the account answers: 404 (the default) for the v1 pages, 400 for the
	// Text to 3D refine, whose page lists "invalid, not yours, or not ready"
	// preview_task_id under 400.
	SourceNotFoundStatus int
	// Fidelity is the structure the delivered model files carry ("skeleton" for
	// a rigged character, "animation" for keyframes, "" for plain geometry).
	Fidelity string
	// Real marks kinds with a captured sample of their own.
	Real bool
	// EchoResolution marks kinds that take geometry_resolution and whose task
	// object repeats it, with its deprecated alias ultra_mode, in every poll:
	// Image to 3D and the Text to 3D preview (2026-11-20, "4k") and Multi Image
	// to 3D (2026-11-23 and 2026-11-24, "2k"). The echo follows the request,
	// not the template: the newest sample of a kind may have been sent without
	// the option (the meshy-t2.5 Image to 3D and preview of 2026-11-24 carry
	// neither key), and a request that names it must still see it repeated.
	EchoResolution bool
	// Patch, when set, edits a poll body before it is sent (keys the sample
	// sanitizer cannot hold).
	Patch func(body map[string]any)
	// Textured reports whether the task produces a textured model: its success
	// body carries texture_urls and an OBJ export comes with an MTL. nil leaves
	// the sample's keys untouched.
	Textured func(request map[string]any) bool
	// Validate, when set, checks the documented values of a create request and
	// answers the text of the 400 refusal, or "" for a valid request. It runs
	// after the Need groups and before any source lookup.
	Validate func(request map[string]any) string
	// ValidateSource, when set, checks the request against the model a source
	// task delivers and answers the text of the 400 refusal, or "" for a valid
	// request. It receives the topology that model was made with ("quad",
	// "triangle", or "" when no request in the source's chain names one; see
	// Store.topologyOf) and runs for each source field that names a task, once
	// the task exists and has succeeded.
	ValidateSource func(request map[string]any, sourceTopology string) string
	// ValidateSourceRequest, when set, checks the request against the create
	// request of the source task named by field (the animation's rig_task_id
	// rig kind, for one) and answers the text of the 400 refusal, or "". It runs
	// where ValidateSource does.
	ValidateSourceRequest func(request map[string]any, field string, source map[string]any) string
	// ForbiddenMessage, when set, is the text of the forbidden scenario's 403 on
	// a create of this kind, in place of the generic one.
	ForbiddenMessage string
	// OutputKeys, when set, makes the kind readable on the v2 unified task route
	// (GET and DELETE /tasks/{id}, Config.TasksRoute): the task object's output
	// holds these keys of the poll body, and its create answers the unified task
	// object. A kind without it is not served there.
	OutputKeys []string
	// TemplateOf, when set, names the sample type whose poll bodies a task of the
	// request is derived from; the default is the task's own type (a one-call
	// text-to-3d task has no sample of its own and takes the textured refine's).
	TemplateOf func(request map[string]any) string
	// ValidateCoded, when set, runs before Validate and answers the code and
	// text of a v2 error body ({type, code, message, doc_url}); an empty code
	// leaves the request to Validate.
	ValidateCoded func(request map[string]any) (code, message string)
	// ValidateSourceCoded, when set, checks the request against the task a source
	// field names (once it exists and has succeeded) and answers the code and text
	// of a 400 v2 error body, or an empty code for a request the task allows.
	ValidateSourceCoded func(request map[string]any, field string, source SourceTask) (code, message string)
	// TasksRouteOnly marks a kind of the v2 task-object API that has no per-type
	// read or delete route: it serves its create only, and the task is read and
	// deleted on /tasks/{id} (the v2 Image to 3D pages list no other route). The
	// create answers the task object without the result alias and its Location
	// is the task URL; the kind needs no create sample, and its poll bodies are
	// templated from the Config's TemplateSamples. It needs OutputKeys.
	TasksRouteOnly bool
	// NeedsHigherPlan, when set, reports whether the page says a request needs a
	// plan the account of the plan-too-low scenario does not have: its create
	// answers 402 plan_upgrade_required (#1194).
	NeedsHigherPlan func(request map[string]any) bool
	// CodedErrors answers the validation and source-lookup refusals of the
	// create with the v2 error body {type, code, message, doc_url}. The 401 and
	// the injected 402, 429, 403 and 5xx keep the {message} envelope: their v2
	// form has no source (register meshy-openapi-v2/v2-error-body, gap).
	CodedErrors bool
	// SourceRefusals names, per source field, the HTTP status and v2 code of the
	// three ways the task a field names can fail (it does not exist, it has the
	// wrong type, it has not succeeded), where the page of the endpoint states
	// them (Rigging and Animation, #945). A field without an entry, and a way
	// without a code, keeps the generic refusal, except that a CodedErrors kind
	// answers an unknown task with input_task_not_found and an unfinished one
	// with input_task_not_ready (#1075); a wrong type stays generic.
	SourceRefusals map[string]SourceRefusals
	// ValidateSourceStatus is ValidateSourceCoded with the HTTP status of the
	// refusal, for a page that answers a source problem with something other
	// than 400 (the Rigging page: a source without a preview image is a 404).
	// It runs right after ValidateSourceCoded.
	ValidateSourceStatus func(request map[string]any, field string, source SourceTask) (status int, code, message string)
	// ResultOutput marks a kind whose v2 task output is the object the v1 poll
	// body keeps under result (Rigging, Animation, Text to Motion): the unified
	// object's output is that object with an empty string turned into null, and
	// the kind's OutputKeys only mark it as readable on the unified route (#945).
	ResultOutput bool
	// OutputExtra, when set, adds keys to the output of a succeeded task
	// object that depend on its request (the v2 Image to 3D target_polycount of a
	// Smart Topology task).
	OutputExtra func(request map[string]any) map[string]any
	// PatchTask, when set, edits the poll body of a succeeded task with the
	// request in hand, after Patch (the v2 print routes follow the printer type
	// and the print size the request names).
	PatchTask func(body, request map[string]any)
	// TaskFields, when set, adds top-level keys to the v2 task object in a
	// status, beside the thirteen of the envelope (the v2 Repair Printability
	// task carries intended_print from the create response on).
	TaskFields func(request map[string]any, status string) map[string]any
	// RecordImages, when set, names the request's picture list field whose
	// order and digests an accepted create adds to the fake's test-only
	// multi-image record (fakeupstream.MultiImageRequestsPath, #752), with the
	// ai_model it sent; a create naming input_task_id is not recorded. It
	// changes nothing on the wire.
	RecordImages string
	// InputTaskCodes answers a source field that cannot be used with the codes of
	// the v2 Image to Image page (read 2026-12-09): an unknown or deleted task
	// is a 404 input_task_not_found, and a task that is not a text-to-image or
	// image-to-image task, or has not succeeded, is a 400 (input_task_unsupported,
	// input_task_not_ready). The Image to 3D routes answer a wrong type with 404
	// instead; this flag is for a page that says 400.
	InputTaskCodes bool
}

// SourceRefusal is the HTTP status and the v2 error code of one source problem.
type SourceRefusal struct {
	Status int
	Code   string
}

// SourceRefusals are the three ways the task a source field names can fail.
type SourceRefusals struct {
	NotFound, WrongType, NotReady SourceRefusal
}

// SourceTask is the task a source field names, as ValidateSourceCoded sees it.
type SourceTask struct {
	// Type is the task type ("remesh", "text-to-3d", ...).
	Type string
	// Request is the create request that made the task.
	Request map[string]any
	// Quad is whether the model the task delivers is a quad mesh, as the v2
	// pages describe quad meshes (Store.quadMesh, #1017): a Remesh to quad, a
	// remeshed generation to quad (a Meshy T3 Preview mesh is quad by default),
	// or a Retexture, Resize or Convert of such a mesh. A model that came from a
	// model_url file is not (a GLB data URI stores triangles).
	Quad bool
	// T3Preview is whether the task was made with Meshy T3 Preview: an Image to
	// 3D, Multi-Image to 3D or Text to 3D task whose ai_model is meshy-t3-preview,
	// or the refine of such a preview. A Retexture, Remesh or other step made from
	// one is not (the pages name the generation tasks).
	T3Preview bool
	// Faces is the estimated triangle count of the model the task delivers.
	Faces int
}

// Config assembles one version's handler.
type Config struct {
	Env     *fakeupstream.Env
	Samples *fakeupstream.Samples
	// SamplePrefix is the route prefix the committed samples record
	// ("/openapi/v1").
	SamplePrefix string
	// Prefix is where the fake mounts this version ("/meshy/openapi/v1"); the
	// artifact URLs it writes live below it.
	Prefix  string
	Kinds   []Kind
	Balance bool
	// ListAndStream serves GET /<kind> and GET /<kind>/{id}/stream for every
	// kind (list.go; observed on v1 only, #608).
	ListAndStream bool
	// ContentTypes are the content types the official asset CDN served in the
	// version's alignment run, by file extension (".glb"). Each engine owns its
	// table; there is no process-wide state.
	ContentTypes map[string]string
	// Store is shared by every Meshy version of one fake.
	Store *Store
	// Shape is the task-object field semantics of this version's docs; the
	// zero value is the v1 shape.
	Shape TaskShape
	// TasksRoute serves GET and DELETE /tasks/{id}, the v2 unified task route,
	// for the kinds that declare OutputKeys (tasks.go).
	TasksRoute bool
	// TemplateSamples are the committed samples of another route version that
	// this version's kinds without samples of their own take their poll bodies
	// from (the v2 Image to 3D kinds template from the v1 captures: the object
	// the unified route answers is built from the same result fields). Only the
	// GET 200 bodies of the TemplateTypes are indexed, under TemplatePrefix, the
	// path prefix those samples recorded; a type this version captured itself
	// keeps its own newer sample.
	TemplateSamples *fakeupstream.Samples
	TemplatePrefix  string
	TemplateTypes   []string
}

// Store holds the tasks of one fake across the Meshy route versions.
type Store struct {
	mu      sync.Mutex
	tasks   map[string]*task
	counter atomic.Int64
	nonce   string
	// webhooks are the account's registered webhooks (webhook.go).
	hookMu   sync.Mutex
	webhooks []*WebhookHandle
}

var stores sync.Map // *fakeupstream.Env -> *Store

// SharedStore returns the task store of an Env, so v1 and v2 handlers of the
// same fake see each other's tasks (Meshy lets a v1 task take a v2 task as its
// input).
func SharedStore(env *fakeupstream.Env) *Store {
	if store, ok := stores.Load(env); ok {
		return store.(*Store)
	}
	store, _ := stores.LoadOrStore(env, &Store{
		tasks: map[string]*task{}, nonce: fmt.Sprintf("%08x", uint32(env.Now().UnixMilli())),
	})
	return store.(*Store)
}

type task struct {
	id       string
	kind     Kind
	typ      string
	request  map[string]any
	scenario fakeupstream.Scenario
	// expiredIssues is how many of the first artifact URL issues expire under
	// ScenarioArtifactExpired.
	expiredIssues int
	polls         int
	// faces is the triangle count of the model the task delivers (0: none).
	faces int
	// textured is whether the model carries textures: the kind's own answer, or
	// the source task's when this kind only processes another task's model.
	textured bool
	// failure is set when the task ends FAILED.
	failure *taskError
	// failCharged makes that FAILED task report its price as consumed.
	failCharged bool
	// failUnreported makes it report null instead.
	failUnreported bool
	// webhookMode is the delivery mode of its webhook updates and announced the
	// states already sent (webhook.go).
	webhookMode string
	announced   map[string]bool
}

type taskError struct {
	Type, Code, Message string
}

// taskErrorOf is the task_error the request's TaskErrorHeader selects, or nil.
// The messages and the presence of code/doc_url follow the official error
// types and codes (https://docs.meshy.ai/en/api/errors, checked 2026-11-08):
// service_unavailable and server_error have no documented code.
func taskErrorOf(r *http.Request) *taskError {
	switch strings.TrimSpace(r.Header.Get(TaskErrorHeader)) {
	case "invalid_input":
		return &taskError{Type: "invalid_input", Message: "The input was rejected. Fix the input and create a new task."}
	case "timeout":
		return &taskError{Type: "timeout", Code: "timeout", Message: "The task ran past a server-side time limit. Create the task again."}
	case "service_unavailable":
		return &taskError{Type: "service_unavailable", Message: "The service was temporarily unavailable. Wait a moment, then create the task again."}
	case "server_error":
		return &taskError{Type: "server_error", Message: "An internal error occurred. Please retry."}
	}
	return nil
}

// asksFor reports whether the request asks for one of this package's scenarios.
func asksFor(r *http.Request, scenario string) bool {
	if value := strings.TrimSpace(r.Header.Get(fakeupstream.ScenarioHeader)); value != "" {
		return value == scenario
	}
	name := fakeupstream.KeyPrefix + scenario
	key := fakeupstream.BearerKey(r)
	return key == name || strings.HasPrefix(key, name+"-") || strings.HasPrefix(key, name+"_")
}

type engine struct {
	cfg   Config
	mux   *http.ServeMux
	kinds map[string]Kind
	// polls[type][status] is a real poll body.
	polls map[string]map[string]pollSample
	// creates[path] is the real create response.
	creates   map[string]createSample
	balance   map[string]any
	deleteSam *wirefixture.Exchange
	// errors are the real error bodies by status.
	errors map[int]map[string]any
}

// createSample is one real create answer and when it was captured. Several
// committed samples may answer the same route (a re-capture); the newest wins,
// so the fake follows the API's current answer.
type createSample struct {
	status     int
	body       map[string]any
	capturedAt time.Time
}

// pollSample is one real poll body and when it was captured; see createSample.
type pollSample struct {
	body       map[string]any
	capturedAt time.Time
}

// New builds the version's handler.
func New(cfg Config) (http.Handler, error) {
	e := &engine{
		cfg: cfg, mux: http.NewServeMux(), kinds: map[string]Kind{},
		polls: map[string]map[string]pollSample{}, creates: map[string]createSample{},
		errors: map[int]map[string]any{},
	}
	for _, exchange := range cfg.Samples.Exchanges {
		if err := e.index(exchange); err != nil {
			return nil, err
		}
	}
	if cfg.TemplateSamples != nil {
		for _, exchange := range cfg.TemplateSamples.Exchanges {
			e.indexTemplate(exchange)
		}
	}
	if cfg.Balance && e.balance == nil {
		return nil, fmt.Errorf("meshy: samples lack the balance exchange")
	}
	for _, status := range []int{400, 401, 404} {
		if e.errors[status] == nil {
			return nil, fmt.Errorf("meshy: samples lack a %d error body", status)
		}
	}
	for _, kind := range cfg.Kinds {
		e.kinds[kind.Path] = kind
		if kind.TasksRouteOnly && (len(kind.OutputKeys) == 0 || !cfg.TasksRoute) {
			return nil, fmt.Errorf("meshy: %s serves only the unified task route and needs OutputKeys and TasksRoute", kind.Path)
		}
		if _, ok := e.creates[kind.Path]; !ok && !kind.TasksRouteOnly {
			return nil, fmt.Errorf("meshy: samples lack the create response of %s", kind.Path)
		}
		for _, status := range []string{StatusInProgress, StatusSucceeded} {
			if e.pollTemplate(kind.Type, status) == nil && kind.TypeOf == nil {
				return nil, fmt.Errorf("meshy: samples lack a %s poll of %s", status, kind.Type)
			}
		}
		e.mux.HandleFunc("POST "+kind.Path, e.create(kind))
		if kind.TasksRouteOnly {
			continue
		}
		e.mux.HandleFunc("GET "+kind.Path+"/{id}", e.get(kind))
		if cfg.ListAndStream {
			e.mux.HandleFunc("GET "+kind.Path, e.list(kind))
			e.mux.HandleFunc("GET "+kind.Path+"/{id}/stream", e.stream(kind))
		}
		e.mux.HandleFunc("DELETE "+kind.Path+"/{id}", e.delete(kind))
	}
	if cfg.Balance {
		e.mux.HandleFunc("GET /balance", e.getBalance)
	}
	if cfg.TasksRoute {
		e.mux.HandleFunc("GET /tasks/{id}", e.getTask)
		e.mux.HandleFunc("DELETE /tasks/{id}", e.deleteTask)
	}
	e.mux.HandleFunc("GET /assets/{task_id}/{name}", e.getAsset)
	return e.mux, nil
}

func (e *engine) index(exchange wirefixture.Exchange) error {
	apiPath := strings.TrimPrefix(exchange.Request.Path, e.cfg.SamplePrefix)
	if apiPath == exchange.Request.Path {
		return nil // another route version's exchange
	}
	if exchange.Request.Method == http.MethodGet && e.listOrStreamRoute(apiPath) {
		return nil // built from the poll bodies (list.go)
	}
	if exchange.Response.Body.Encoding != wirefixture.PayloadJSON {
		if exchange.Request.Method == http.MethodDelete && exchange.Response.Status == http.StatusOK {
			copy := exchange
			e.deleteSam = &copy
		}
		return nil
	}
	body, err := fakeupstream.JSONBody(exchange)
	if err != nil {
		return err
	}
	status := exchange.Response.Status
	capturedAt := exchange.Metadata.CapturedAt
	switch {
	case exchange.Request.Method == http.MethodGet && apiPath == "/balance" && status == 200:
		e.balance = body
	case status >= 400 && len(body) == 1 && body["message"] != nil:
		if e.errors[status] == nil {
			e.errors[status] = body
		}
	case exchange.Request.Method == http.MethodPost && status == http.StatusAccepted:
		if held, has := e.creates[apiPath]; !has || capturedAt.After(held.capturedAt) {
			e.creates[apiPath] = createSample{status: status, body: body, capturedAt: capturedAt}
		}
	case exchange.Request.Method == http.MethodGet && status == http.StatusOK:
		typ, _ := body["type"].(string)
		state, _ := body["status"].(string)
		if typ == "" || state == "" {
			return nil
		}
		if e.polls[typ] == nil {
			e.polls[typ] = map[string]pollSample{}
		}
		if held, has := e.polls[typ][state]; !has || capturedAt.After(held.capturedAt) {
			e.polls[typ][state] = pollSample{body: body, capturedAt: capturedAt}
		}
	}
	return nil
}

// indexTemplate indexes one exchange of the Config's TemplateSamples: only a
// 200 poll body of a listed type, which the version's own newer sample of the
// same type and status outranks.
func (e *engine) indexTemplate(exchange wirefixture.Exchange) {
	apiPath := strings.TrimPrefix(exchange.Request.Path, e.cfg.TemplatePrefix)
	if apiPath == exchange.Request.Path || exchange.Request.Method != http.MethodGet ||
		exchange.Response.Status != http.StatusOK || exchange.Response.Body.Encoding != wirefixture.PayloadJSON {
		return
	}
	body, err := fakeupstream.JSONBody(exchange)
	if err != nil {
		return
	}
	typ, _ := body["type"].(string)
	state, _ := body["status"].(string)
	if typ == "" || state == "" || !slices.Contains(e.cfg.TemplateTypes, typ) {
		return
	}
	if e.polls[typ] == nil {
		e.polls[typ] = map[string]pollSample{}
	}
	capturedAt := exchange.Metadata.CapturedAt
	if held, has := e.polls[typ][state]; !has || capturedAt.After(held.capturedAt) {
		e.polls[typ][state] = pollSample{body: body, capturedAt: capturedAt}
	}
}

// pollTemplate returns the real poll body of a type and status.
func (e *engine) pollTemplate(typ, status string) map[string]any {
	return e.polls[typ][status].body
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, status int, body any) {
	raw, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

// errorBody is the {message} envelope of an error. Statuses the alignment run
// never provoked (402, 429, 5xx) share the structure of the observed 4xx body.
func (e *engine) errorBody(status int, message string) map[string]any {
	template := e.errors[status]
	if template == nil {
		template = e.errors[http.StatusBadRequest]
	}
	body := fakeupstream.Clone(template)
	body["message"] = message
	return body
}

func (e *engine) fail(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, e.errorBody(status, message))
}

// refuse answers a refusal of a create in the error envelope of the kind: the
// v2 body {type, code, message, doc_url} for a CodedErrors kind (404 is a missing
// task, anything else an invalid value), the {message} envelope otherwise.
func (e *engine) refuse(w http.ResponseWriter, kind Kind, status int, message string) {
	if !kind.CodedErrors {
		e.fail(w, status, message)
		return
	}
	if status == http.StatusNotFound {
		e.failCoded(w, status, "not_found", "task_not_found", message)
		return
	}
	e.failCoded(w, status, "invalid_input", "parameter_invalid_value", message)
}

// render writes the Meshy-shaped error of an injected scenario.
func (e *engine) render(w http.ResponseWriter, _ *http.Request, scenario fakeupstream.Scenario) {
	switch scenario {
	case fakeupstream.ScenarioInsufficientBalance:
		e.fail(w, http.StatusPaymentRequired, "Insufficient funds")
	case fakeupstream.ScenarioKeyQuota:
		e.fail(w, http.StatusPaymentRequired, "API key credit limit reached")
	case fakeupstream.ScenarioRateLimit:
		// The requests-per-second 429 of https://docs.meshy.ai/en/api/rate-limits
		// (read 2026-11-24): message "Rate limit exceeded." with Retry-After.
		// The concurrency 429 (ScenarioConcurrencyLimit) is answered by create.
		w.Header().Set("Retry-After", e.cfg.Env.RetryAfterSeconds())
		e.fail(w, http.StatusTooManyRequests, "Rate limit exceeded.")
	case fakeupstream.ScenarioForbidden:
		// The official 403 (moderation, plan/IP restriction) answers the same
		// {message} Error schema as the 400 sample; constructed from
		// https://docs.meshy.ai/en/api/errors, checked 2026-11-08. The Meshy
		// connection declares no 403 rule, so the Adapter's generic HTTP
		// classification applies; changing that mapping is outside the fake.
		e.fail(w, http.StatusForbidden, "You aren't allowed to make this request")
	default:
		e.fail(w, http.StatusInternalServerError, "Internal server error")
	}
}

// auth answers 401 unless the request carries a bearer key.
func (e *engine) auth(w http.ResponseWriter, r *http.Request) bool {
	if fakeupstream.BearerKey(r) != "" {
		return true
	}
	if strings.TrimSpace(r.Header.Get("Authorization")) == "" {
		e.fail(w, http.StatusUnauthorized, "Missing API key")
	} else {
		e.fail(w, http.StatusUnauthorized, "Invalid API key")
	}
	return false
}

func validID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, c := range id {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'):
			return false
		}
	}
	return true
}

func (s *Store) newID() string {
	n := s.counter.Add(1)
	return fmt.Sprintf("%s-0000-7000-8000-%012d", s.nonce, n)
}

func (s *Store) lookup(id string) *task {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tasks[id]
}

// maxSourceChain bounds how far topologyOf follows a task back to the request
// that made its mesh.
const maxSourceChain = 8

// topologyOf is the topology the model of a task was made with: the topology of
// its own request, else that of the task it was made from (a refine follows its
// preview, a retexture or a remesh its input task). It is "" when no request in
// the chain names one; the fake does not apply an API default.
func (s *Store) topologyOf(t *task) string {
	for hops := 0; t != nil && hops < maxSourceChain; hops++ {
		if topology, _ := t.request["topology"].(string); topology != "" {
			return topology
		}
		next := ""
		for _, field := range []string{"preview_task_id", "input_task_id"} {
			if id, _ := t.request[field].(string); id != "" {
				next = id
				break
			}
		}
		if next == "" {
			return ""
		}
		t = s.lookup(next)
	}
	return ""
}

// quadMesh is whether the model a task delivers is a quad mesh, read from the
// requests the way the v2 pages describe it (OpenAPI v2 read 2026-12-09, #1017):
//
//   - a Remesh is quad when its topology is quad (the default is triangle);
//   - a Meshy T3 Preview generation is quad unless topology says triangle; any
//     other generation is quad only when it remeshed (should_remesh) with topology
//     quad ("A standard model ignores it without a remesh"); the Smart Topology
//     models t2 and t2.5 make triangles only; a refine has the preview's mesh;
//   - a Retexture, Resize or Convert keeps the mesh of its input_task_id ("a
//     Retexture task that kept its quads", "a Convert of the Resize task keeps the
//     quads"); one made from a model_url is not quad (a GLB or glTF data URI holds
//     triangles only). A public URL to an OBJ or FBX may hold quads, but the pages
//     do not say whether a Retexture of one keeps them and the fake does not read
//     the file, so it is not quad either (constructed). Plinth refuses a Remesh
//     of such a Retexture before anything is sent (source_input_rules with
//     `through`), so the product never reaches this case.
//
// Only the nearest request that decides the mesh counts: an older quad Remesh
// behind a triangle one does not make the model quad, which the topology walk
// of v1 (topologyOf) would have said.
func (s *Store) quadMesh(t *task) bool {
	for hops := 0; t != nil && hops < maxSourceChain; hops++ {
		switch t.typ {
		case "remesh":
			return stringOf(t.request, "topology") == "quad"
		case "retexture", "resize", "convert":
			t = s.lookup(stringOf(t.request, "input_task_id"))
		case "text-to-3d", "text-to-3d-preview", "text-to-3d-refine", "image-to-3d", "multi-image-to-3d":
			if preview := stringOf(t.request, "preview_task_id"); preview != "" {
				t = s.lookup(preview)
				continue
			}
			topology := stringOf(t.request, "topology")
			switch model := stringOf(t.request, "ai_model"); {
			case model == T3PreviewModel:
				return topology != "triangle"
			case smartTopologyCeilings[model] > 0:
				return false
			}
			remeshed, _ := t.request["should_remesh"].(bool)
			return remeshed && topology == "quad"
		default:
			return false
		}
	}
	return false
}

// t3Preview is whether the task is a generation made with Meshy T3 Preview, or
// the refine of such a preview (the OpenAPI v2 text for Remesh: "a task made with
// Meshy T3 Preview (Image to 3D, or a Text to 3D preview, refine or one-call
// task)"). A step that processes another task's model is not one, however it
// started.
func (s *Store) t3Preview(t *task) bool {
	for hops := 0; t != nil && hops < maxSourceChain; hops++ {
		switch t.typ {
		case "text-to-3d", "text-to-3d-preview", "text-to-3d-refine", "image-to-3d", "multi-image-to-3d":
			if stringOf(t.request, "ai_model") == T3PreviewModel {
				return true
			}
			t = s.lookup(stringOf(t.request, "preview_task_id"))
		default:
			return false
		}
	}
	return false
}

// T3PreviewModel is the ai_model of the Meshy T3 Preview Smart Topology model,
// whose meshes are quad by default and which the v2 processing steps refuse in
// some roles (#944, #1017).
const T3PreviewModel = "meshy-t3-preview"

// ---- endpoints ----

func (e *engine) getBalance(w http.ResponseWriter, r *http.Request) {
	if !e.auth(w, r) || e.cfg.Env.Intercept(w, r, fakeupstream.PhaseRead, e.render) {
		return
	}
	body := fakeupstream.Clone(e.balance)
	for _, key := range []string{"balance", "monthly_credits", "permanent_credits"} {
		if _, has := body[key]; has {
			body[key] = json.Number("1000")
		}
	}
	writeJSON(w, http.StatusOK, body)
}

func has(request map[string]any, field string) bool {
	switch typed := request[field].(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(typed) != ""
	case []any:
		return len(typed) > 0
	}
	return true
}

func (e *engine) create(kind Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scenario := fakeupstream.ScenarioOf(r)
		if !e.auth(w, r) || e.cfg.Env.Intercept(w, r, fakeupstream.PhaseCreate, e.render) {
			return
		}
		if scenario == fakeupstream.ScenarioConcurrencyLimit {
			// Only task creation counts against the concurrency limit, and its
			// 429 carries no Retry-After (Rate Limits page, read 2026-11-24).
			e.fail(w, http.StatusTooManyRequests, "NoMorePendingTasks: too many tasks are pending or in progress")
			return
		}
		var request map[string]any
		decoder := json.NewDecoder(io.LimitReader(r.Body, 128<<20))
		decoder.UseNumber()
		if err := decoder.Decode(&request); err != nil || request == nil {
			e.refuse(w, kind, http.StatusBadRequest, "Invalid request body")
			return
		}
		for _, group := range kind.Need {
			present := false
			for _, field := range group {
				present = present || has(request, field)
			}
			if !present {
				message := "Either " + strings.Join(group, " or ") + " must be provided"
				if kind.CodedErrors {
					e.failCoded(w, http.StatusBadRequest, "invalid_input", "parameter_missing", message)
					return
				}
				e.fail(w, http.StatusBadRequest, message)
				return
			}
		}
		if kind.ValidateCoded != nil {
			if code, message := kind.ValidateCoded(request); code != "" {
				e.failCoded(w, http.StatusBadRequest, "invalid_input", code, message)
				return
			}
		}
		if kind.Validate != nil {
			if message := kind.Validate(request); message != "" {
				e.fail(w, http.StatusBadRequest, message)
				return
			}
		}
		if scenario == fakeupstream.ScenarioPlanTooLow && kind.NeedsHigherPlan != nil && kind.NeedsHigherPlan(request) {
			// The type follows the code, not the status (Errors page, read 2026-12-22).
			e.failCoded(w, http.StatusPaymentRequired, "permission_denied", "plan_upgrade_required", "Your plan does not include this request. Upgrade your plan to continue.")
			return
		}
		if scenario == fakeupstream.ScenarioForbidden {
			if kind.ForbiddenMessage != "" {
				e.fail(w, http.StatusForbidden, kind.ForbiddenMessage)
				return
			}
			e.render(w, r, scenario)
			return
		}
		store := e.cfg.Store
		t := &task{id: store.newID(), kind: kind, typ: kind.Type, request: request, scenario: scenario, expiredIssues: fakeupstream.ExpiredIssues(r), webhookMode: webhookModeOf(r)}
		if kind.TypeOf != nil {
			t.typ = kind.TypeOf(request)
		}
		// A source task must exist and have succeeded.
		for _, field := range kind.Sources {
			source, _ := request[field].(string)
			if source == "" {
				continue
			}
			if !validID(source) {
				e.refuse(w, kind, http.StatusBadRequest, "Invalid ID")
				return
			}
			// refuseSource answers one way the source task can fail: with the
			// status and code the kind's page states (SourceRefusals), else
			// the generic refusal.
			//
			// A v2 (CodedErrors) kind answers an unknown task with
			// input_task_not_found and an unfinished one with input_task_not_ready,
			// the codes of the OpenAPI v2 document, at the status the caller gives
			// (#1075); defaultCode is "" for a wrong task type, whose code no page
			// states, and that keeps the generic refusal.
			refuseSource := func(pick func(SourceRefusals) SourceRefusal, status int, defaultCode, message string) {
				refusal := pick(kind.SourceRefusals[field])
				if refusal.Code == "" && kind.CodedErrors && defaultCode != "" {
					refusal = SourceRefusal{Status: status, Code: defaultCode}
				}
				if refusal.Code != "" {
					typ := "invalid_input"
					if refusal.Status == http.StatusNotFound {
						typ = "not_found"
					}
					e.failCoded(w, refusal.Status, typ, refusal.Code, message)
					return
				}
				e.refuse(w, kind, status, message)
			}
			found := store.lookup(source)
			if found == nil {
				status := kind.SourceNotFoundStatus
				if status == 0 {
					status = http.StatusNotFound
				}
				if kind.InputTaskCodes {
					e.failCoded(w, http.StatusNotFound, "invalid_input", "input_task_not_found", field+" does not match any of your tasks")
					return
				}
				refuseSource(func(r SourceRefusals) SourceRefusal { return r.NotFound }, status, "input_task_not_found", "Task not found")
				return
			}
			if allowed := kind.SourceTypes[field]; kind.InputTaskCodes && len(allowed) > 0 && !slices.Contains(allowed, found.typ) {
				e.failCoded(w, http.StatusBadRequest, "invalid_input", "input_task_unsupported", field+" must name a task of type "+strings.Join(allowed, " or "))
				return
			}
			if kind.InputTaskCodes && e.statusOf(found) != StatusSucceeded {
				e.failCoded(w, http.StatusBadRequest, "invalid_input", "input_task_not_ready", "The input task has not succeeded")
				return
			}
			if allowed := kind.SourceTypes[field]; len(allowed) > 0 && !slices.Contains(allowed, found.typ) {
				// The v2 Image to 3D pages answer 404 for a task that is not a
				// matching image task ("Unknown or non-matching ID").
				status := http.StatusBadRequest
				if kind.CodedErrors {
					status = http.StatusNotFound
				}
				refuseSource(func(r SourceRefusals) SourceRefusal { return r.WrongType }, status, "", field+" must name a task of type "+strings.Join(allowed, " or "))
				return
			}
			if e.statusOf(found) != StatusSucceeded {
				refuseSource(func(r SourceRefusals) SourceRefusal { return r.NotReady }, http.StatusBadRequest, "input_task_not_ready", "The input task has not succeeded")
				return
			}
			if kind.ValidateSourceCoded != nil {
				source := SourceTask{Type: found.typ, Request: found.request, Quad: store.quadMesh(found), T3Preview: store.t3Preview(found), Faces: found.faces}
				if code, message := kind.ValidateSourceCoded(request, field, source); code != "" {
					e.failCoded(w, http.StatusBadRequest, "invalid_input", code, message)
					return
				}
			}
			if kind.ValidateSourceStatus != nil {
				source := SourceTask{Type: found.typ, Request: found.request, Quad: store.quadMesh(found), T3Preview: store.t3Preview(found), Faces: found.faces}
				if status, code, message := kind.ValidateSourceStatus(request, field, source); code != "" {
					typ := "invalid_input"
					if status == http.StatusNotFound {
						typ = "not_found"
					}
					e.failCoded(w, status, typ, code, message)
					return
				}
			}
			if kind.ValidateSource != nil {
				if message := kind.ValidateSource(request, store.topologyOf(found)); message != "" {
					e.refuse(w, kind, http.StatusBadRequest, message)
					return
				}
			}
			if kind.ValidateSourceRequest != nil {
				if message := kind.ValidateSourceRequest(request, field, found.request); message != "" {
					e.refuse(w, kind, http.StatusBadRequest, message)
					return
				}
			}
			if kind.Path == "/uv-unwrap" && found.faces > MaxUVUnwrapFaces {
				if kind.CodedErrors {
					// The v2 page names the limit in the message and leaves the code open.
					e.failCoded(w, http.StatusBadRequest, "invalid_input", "input_task_unsupported",
						fmt.Sprintf("The input mesh has %d faces, exceeding the UV Unwrap maximum of 40,000. Run remesh first.", found.faces))
					return
				}
				e.fail(w, http.StatusBadRequest, "The input model exceeds the maximum of 40,000 faces. Run Remesh first to reduce the face count.")
				return
			}
			t.faces = found.faces
			if kind.Textured == nil {
				// A processing kind keeps the source model as it is; the
				// capture of 2026-11-20 shows a remesh of a textured model
				// answering the OBJ material library, so the MTL follows the
				// source.
				t.textured = t.textured || found.textured
			}
		}
		if kind.Textured != nil {
			t.textured = kind.Textured(request)
		}
		t.faces = facesOf(t)
		if kind.Path == "/rigging" && scenario == fakeupstream.ScenarioRigNonHumanoid {
			if kind.CodedErrors {
				// The v2 Rigging page checks the pose while the task runs: a model with no
				// humanoid fails the task with model_not_riggable and the credits are
				// refunded (OpenAPI v2 createRiggingTask, read 2026-12-09, #945).
				t.failure = &taskError{Type: "invalid_input", Code: "model_not_riggable", Message: "No humanoid character was found in the model, or Meshy could not rig it automatically."}
			} else {
				// The rigging page's 422: pose estimation found no humanoid body.
				// Constructed from https://docs.meshy.ai/en/api/rigging (checked
				// 2026-11-08); the alignment run never provoked it.
				e.fail(w, http.StatusUnprocessableEntity, "Pose estimation failed. The model might not be a valid humanoid character.")
				return
			}
		}
		if kind.Path == "/rigging" {
			// The official API accepts an oversized model and fails the task when
			// it runs (observed 2026-10-29; see the alignment report).
			// A failure already chosen (the v2 rig-non-humanoid scenario) stays.
			if t.faces > MaxRigFaces && t.failure == nil {
				t.failure = &taskError{Type: "invalid_input", Code: "invalid_input", Message: "This model could not be rigged. Please check that the mesh is a single, well-formed humanoid character."}
			}
		}
		t.failCharged = asksFor(r, ScenarioTaskFailedCharged)
		t.failUnreported = asksFor(r, ScenarioTaskTimeoutUnreported)
		if selected := taskErrorOf(r); selected != nil {
			t.failure = selected
		} else if t.failCharged && t.failure == nil {
			t.failure = &taskError{Type: "server_error", Message: "An internal error occurred. Please retry."}
		} else if t.failUnreported && t.failure == nil {
			t.failure = &taskError{Type: "timeout", Code: "timeout", Message: "The task ran past a server-side time limit. Create the task again."}
		} else if t.scenario == fakeupstream.ScenarioTaskFailed && t.failure == nil {
			t.failure = &taskError{Type: "invalid_input", Code: "moderation_blocked", Message: "Fake injected task failure"}
		}
		store.mu.Lock()
		store.tasks[t.id] = t
		store.mu.Unlock()
		// A create that names a source task reads the task, not the pictures
		// (the Multi Image to 3D page: input_task_id wins), so it is not
		// recorded.
		if list, ok := request[kind.RecordImages].([]any); ok && kind.RecordImages != "" && !has(request, "input_task_id") {
			model, _ := request["ai_model"].(string)
			e.cfg.Env.RecordMultiImageRequest(t.id, model, list)
		}
		if t.scenario == fakeupstream.ScenarioLostResponse {
			fakeupstream.AbortConnection(w)
			return
		}
		if len(kind.OutputKeys) > 0 {
			// The v2 create answers the task object itself, with result kept
			// for clients written before v2 (the text-to-3d page).
			response := e.unifiedBody(r, t, StatusPending)
			location := e.cfg.Prefix + kind.Path + "/" + t.id
			if kind.TasksRouteOnly {
				// The task object alone, read on the unified route.
				location = e.cfg.Prefix + "/tasks/" + t.id
			} else {
				response["result"] = t.id
				// A key the captured create carries and the page's object does not
				// (name, null) stays, as the real create of 2026-11-24 answered.
				for key, value := range e.creates[kind.Path].body {
					if _, has := response[key]; !has {
						response[key] = fakeupstream.Clone(map[string]any{"v": value})["v"]
					}
				}
			}
			switch r.Header.Get(CreateAnswerHeader) {
			case CreateAnswerIDOnly:
				delete(response, "result")
			case CreateAnswerNoID:
				delete(response, "result")
				delete(response, "id")
			}
			w.Header().Set("Location", location)
			w.Header().Set("Retry-After", e.cfg.Env.PollRetryAfterSeconds())
			if delay := fakeupstream.DelayOf(r); delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-r.Context().Done():
					return
				case <-timer.C:
				}
			}
			writeJSON(w, http.StatusAccepted, response)
			return
		}
		sample := e.creates[kind.Path]
		response := fakeupstream.Clone(sample.body)
		response["result"] = t.id
		// The v2 text-to-3d create answers the whole task object (captured
		// 2026-11-20): the task's own id, type and the request it accepted are
		// part of it, the rest of the template stays. The newest sample may be
		// either mode, so the type follows the request.
		if _, has := response["id"]; has {
			response["id"] = t.id
		}
		if _, has := response["input"]; has {
			response["input"] = fakeupstream.Clone(t.request)
		}
		if _, has := response["type"]; has {
			response["type"] = t.typ
		}
		if delay := fakeupstream.DelayOf(r); delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-r.Context().Done():
				return
			case <-timer.C:
			}
		}
		writeJSON(w, sample.status, response)
	}
}

// facesOf estimates the triangle count of the model a task delivers: the
// requested polycount (a quad mesh counts twice, as triangles; the one quad
// generation measured delivered about 2.25 per target face, 2026-11-12, #294,
// which only a target just below a source limit would notice), else the
// source's, else a high default for an untouched generation.
func facesOf(t *task) int {
	count := 0
	if number, ok := t.request["target_polycount"].(json.Number); ok {
		if parsed, err := number.Int64(); err == nil {
			count = int(parsed)
		}
	}
	if count == 0 {
		count = t.faces
	}
	if count == 0 {
		count = 30000
	}
	if topology, _ := t.request["topology"].(string); topology == "quad" {
		count *= 2
	}
	return count
}

// statusOf is the status of the task's latest poll answer (Pending before the
// first): a task is Succeeded or Failed only once a poll has said so.
func (e *engine) statusOf(t *task) string {
	e.cfg.Store.mu.Lock()
	n := t.polls
	e.cfg.Store.mu.Unlock()
	return e.statusAt(t, n)
}

func (e *engine) statusAt(t *task, n int) string {
	switch {
	case n <= e.cfg.Env.QueuedPolls:
		return StatusPending
	case n <= e.cfg.Env.QueuedPolls+e.cfg.Env.RunningPolls:
		return StatusInProgress
	case t.scenario == fakeupstream.ScenarioTaskCanceled:
		return StatusCanceled
	case t.failure != nil:
		return StatusFailed
	}
	return StatusSucceeded
}

func (e *engine) lookupFor(w http.ResponseWriter, r *http.Request, kind Kind) *task {
	id := r.PathValue("id")
	if !validID(id) {
		e.fail(w, http.StatusBadRequest, "Invalid ID")
		return nil
	}
	t := e.cfg.Store.lookup(id)
	if t == nil {
		e.fail(w, http.StatusNotFound, "Task not found")
		return nil
	}
	return t
}

func (e *engine) get(kind Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !e.auth(w, r) || e.cfg.Env.Intercept(w, r, fakeupstream.PhaseRead, e.render) {
			return
		}
		t := e.lookupFor(w, r, kind)
		if t == nil {
			return
		}
		store := e.cfg.Store
		store.mu.Lock()
		t.polls++
		n := t.polls
		store.mu.Unlock()
		status := e.statusAt(t, n)
		e.announce(r, t, status)
		if status == StatusPending || status == StatusInProgress {
			// Observed on every non-final poll (the final one carries no header).
			w.Header().Set("Retry-After", e.cfg.Env.PollRetryAfterSeconds())
		}
		writeJSON(w, http.StatusOK, e.pollBody(r, t, status))
	}
}

func (e *engine) delete(kind Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !e.auth(w, r) || e.cfg.Env.Intercept(w, r, fakeupstream.PhaseRead, e.render) {
			return
		}
		t := e.lookupFor(w, r, kind)
		if t == nil {
			return
		}
		// A task that is running cannot be deleted (documented; not provoked in the
		// alignment run, which deleted finished tasks only). The text is the 409
		// message of the Text to 3D page's DELETE (read 2026-11-25); no real 409
		// was captured.
		if e.statusOf(t) == StatusInProgress {
			e.fail(w, http.StatusConflict, "Task is IN_PROGRESS and cannot be deleted.")
			return
		}
		e.removeTask(w, t)
	}
}

// removeTask deletes a task and answers the empty 200 of every delete route.
func (e *engine) removeTask(w http.ResponseWriter, t *task) {
	e.cfg.Store.mu.Lock()
	delete(e.cfg.Store.tasks, t.id)
	e.cfg.Store.mu.Unlock()
	if e.deleteSam != nil {
		if contentType := e.deleteSam.Response.Headers["content-type"]; contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
	}
	w.WriteHeader(http.StatusOK)
}

// ---- task bodies ----

func (e *engine) pollBody(r *http.Request, t *task, status string) map[string]any {
	sampleType := t.typ
	if t.kind.TemplateOf != nil {
		sampleType = t.kind.TemplateOf(t.request)
	}
	template := e.pollTemplate(sampleType, status)
	if template == nil {
		// PENDING, FAILED and CANCELED bodies share the structure of the running
		// body; shape* adjusts the fields the documentation describes per state.
		template = e.pollTemplate(sampleType, StatusInProgress)
		if template == nil {
			template = e.anyTemplate(sampleType)
		}
	}
	body := fakeupstream.Clone(template)
	body["id"], body["status"] = t.id, status
	if _, has := body["type"]; has {
		body["type"] = t.typ
	}
	// The v2 text-to-3d task object repeats the request it accepted under
	// input (captured 2026-11-20); every other version's object has no such
	// key, so nothing is added there.
	if _, has := body["input"]; has {
		body["input"] = fakeupstream.Clone(t.request)
	}
	e.shapeResolution(t, body)
	e.shapeCredits(t, body, status)
	switch status {
	case StatusPending:
		body["progress"] = json.Number("0")
		e.shapePending(body)
	case StatusInProgress:
		body["progress"] = json.Number("50")
	case StatusFailed:
		body["progress"] = json.Number("100")
		e.shapeFinished(body)
		// statusAt answers FAILED only for a task with a failure.
		e.setTaskError(body, t.failure)
		if t.failUnreported {
			body["consumed_credits"] = nil
		} else if !t.failCharged {
			body["consumed_credits"] = json.Number("0")
		}
		return body
	case StatusCanceled:
		// The canceled task stops without output; the finding's shape (progress
		// 100, no artifacts) is constructed from the status enum and the
		// deletion rules on https://docs.meshy.ai/en/api/errors (2026-11-08).
		body["progress"] = json.Number("100")
		e.shapeFinished(body)
		return body
	}
	if status == StatusSucceeded {
		shapeImageViews(t, body)
		if t.kind.ResultOutput {
			e.shapeResultOutput(t, body)
		}
		e.shapeTextures(t, body)
		body = e.fillURLs(r, t, body)
		if t.kind.Patch != nil {
			t.kind.Patch(body)
		}
		if t.kind.PatchTask != nil {
			t.kind.PatchTask(body, t.request)
		}
	}
	return body
}

// shapePending applies the version's documented PENDING fields: the start and
// finish timestamps are absent (v1) or 0 (v2 text-to-3d) until the task starts
// or finishes, and a queued task reports how many tasks are ahead of it.
func (e *engine) shapePending(body map[string]any) {
	switch e.cfg.Shape {
	case ShapeV2TextTo3D:
		body["started_at"] = json.Number("0")
		body["finished_at"] = json.Number("0")
	default:
		delete(body, "started_at")
		delete(body, "finished_at")
		delete(body, "expires_at")
	}
	body["preceding_tasks"] = json.Number("3")
}

// shapeFinished applies the version's documented terminal fields: the v1 task
// objects carry the start/finish timestamps once a task has started and
// finished, so a body derived from an IN_PROGRESS sample gains the missing
// ones. The v2 text-to-3d object has no expires_at and its sample already
// carries started_at/finished_at.
func (e *engine) shapeFinished(body map[string]any) {
	if e.cfg.Shape != ShapeV1 {
		return
	}
	for _, key := range []string{"started_at", "finished_at", "expires_at"} {
		if _, ok := body[key]; !ok {
			body[key] = sampleTimestamp
		}
	}
}

func (e *engine) setTaskError(body map[string]any, failure *taskError) {
	errObject := map[string]any{"type": failure.Type, "message": failure.Message}
	if failure.Code != "" {
		errObject["code"] = failure.Code
		errObject["doc_url"] = "https://docs.meshy.ai/en/api/errors#" + strings.ReplaceAll(failure.Code, "_", "-")
	}
	body["task_error"] = errObject
}

// shapeCredits sets consumed_credits from the request's own options (Credits):
// the Pricing page's price in every state that reports one (PENDING,
// IN_PROGRESS, SUCCEEDED; the 2026-11-20 and 2026-11-23 captures show the price
// from the first poll), 0 for a FAILED task (refunded, set by the caller) unless
// the request asked for one that reports a charge (ScenarioTaskFailedCharged) or
// says nothing (ScenarioTaskTimeoutUnreported, null, set by the caller) and,
// constructed, 0 for a CANCELED one. A type the page has no price for keeps the
// sample's value.
func (e *engine) shapeCredits(t *task, body map[string]any, status string) {
	credits, priced := Credits(t.typ, t.request)
	if !priced {
		return
	}
	if status == StatusCanceled || status == StatusFailed && !t.failCharged {
		credits = 0
	}
	body["consumed_credits"] = creditsNumber(credits)
}

func (e *engine) anyTemplate(typ string) map[string]any {
	for _, byStatus := range e.polls {
		for _, sample := range byStatus {
			return sample.body
		}
	}
	return nil
}

// shapeResolution echoes the geometry and texture options the request asked
// for, with ultra_mode and hd_texture set: the two deprecated aliases the
// Catalog dated 2026-09-18/2026-11-20 names, where ultra_mode=true means 2k
// geometry or more and hd_texture=true means a 4k texture or more.
//
// Geometry: a "2k" or "4k" geometry_resolution is repeated by the kinds marked
// EchoResolution (2026-11-20 Image to 3D and preview at 4k, 2026-11-23 and
// 2026-11-24 Multi Image to 3D at 2k); "standard" removes it. A request that
// names none keeps the template's keys (#497).
//
// Texture: the object repeats texture_resolution, with hd_texture true, only for
// a 4k or 8k texture. Every real task sent "2k" carried neither key (retexture
// 2026-10-29 and 2026-11-24, refine 2026-11-20 and 2026-11-24, Image to 3D
// 2026-11-20, Multi Image to 3D 2026-11-23), every one sent "8k" carried both
// (retexture 2026-11-20, refine 2026-11-22, Multi Image to 3D 2026-11-24); 4k
// was never sent and follows the alias's documented meaning. So a textured
// kind's keys follow the request whatever its template holds: a 2k request on
// an 8k template does not echo, and an 8k request on a 2k template does.
// The Adapter reads none of them.
func (e *engine) shapeResolution(t *task, body map[string]any) {
	resolution, _ := t.request["geometry_resolution"].(string)
	_, templated := body["geometry_resolution"]
	if resolution != "" && (templated || t.kind.EchoResolution) {
		// The Text to 3D and Multi Image to 3D pages: geometry_resolution is
		// absent for a standard task and "2k" or "4k" for an Ultra one;
		// ultra_mode is the deprecated flag for 2k and above.
		if resolution == "standard" {
			delete(body, "geometry_resolution")
		} else {
			body["geometry_resolution"] = resolution
		}
		if _, has := body["ultra_mode"]; has || t.kind.EchoResolution {
			body["ultra_mode"] = resolution != "standard"
		}
	}
	if t.kind.Textured == nil {
		return
	}
	switch texture, _ := t.request["texture_resolution"].(string); texture {
	case "4k", "8k":
		body["texture_resolution"], body["hd_texture"] = texture, true
	default:
		delete(body, "texture_resolution")
		delete(body, "hd_texture")
	}
}

// shapeTextures applies the request's texture options to a success body. The
// 2026-10-29 samples were captured with enable_pbr=false (and, for
// multi-image-to-3d, should_texture=false), so the PBR maps and the texture
// objects a default Catalog request asks for are constructed from the official
// field docs (https://docs.meshy.ai/en/api/image-to-3d, /multi-image-to-3d,
// /retexture and /text-to-3d, checked 2026-11-08): metallic, normal and
// roughness are present when enable_pbr is true; the emission map needs a
// model/resolution the default Catalog offerings do not use, so it is not
// added. The 2026-11-20 capture shows a mesh-only text-to-3d preview answering
// texture_urls with a normal map when enable_pbr was asked for, so an
// untextured task keeps the sample's entry then.
func (e *engine) shapeTextures(t *task, body map[string]any) {
	if t.kind.Textured == nil {
		return
	}
	enablePBR, _ := t.request["enable_pbr"].(bool)
	if !t.textured {
		if enablePBR && meshOnlySample(body) {
			// The mesh-only sample (the text-to-3d preview) already carries the
			// only map such a task reports: a normal map. Others keep nothing.
			return
		}
		// An untextured task returns no texture maps.
		body["texture_urls"] = []any{}
		return
	}
	keys := []string{"base_color"}
	if enablePBR {
		keys = append(keys, "metallic", "normal", "roughness")
	}
	entries, _ := body["texture_urls"].([]any)
	if len(entries) == 0 {
		seed := textureSeed(body)
		entry := make(map[string]any, len(keys))
		for _, key := range keys {
			entry[key] = seed
		}
		body["texture_urls"] = []any{entry}
		return
	}
	for _, value := range entries {
		entry, ok := value.(map[string]any)
		if !ok {
			continue
		}
		seed, _ := entry["base_color"].(string)
		if !strings.HasPrefix(seed, "http") {
			seed = textureSeed(body)
		}
		if t.kind.CodedErrors && t.typ == "retexture" && !enablePBR {
			// A v2 retexture sample captured with PBR maps: the request without
			// enable_pbr asks for the base color alone.
			for _, key := range []string{"metallic", "normal", "roughness"} {
				delete(entry, key)
			}
		}
		for _, key := range keys {
			if _, has := entry[key]; !has {
				entry[key] = seed
			}
		}
	}
}

// meshOnlySample reports whether the sample's texture entry is the one a
// mesh-only task answers: a normal map and no base color.
func meshOnlySample(body map[string]any) bool {
	entries, _ := body["texture_urls"].([]any)
	if len(entries) == 0 {
		return false
	}
	entry, _ := entries[0].(map[string]any)
	if entry == nil {
		return false
	}
	baseColor, _ := entry["base_color"].(string)
	return !strings.HasPrefix(baseColor, "http")
}

// textureSeed is the URL value constructed texture maps start from; fillURLs
// replaces it with a URL of this fake. The sample's own thumbnail keeps the
// .png extension artifactName derives from the value.
func textureSeed(body map[string]any) string {
	if thumbnail, _ := body["thumbnail_url"].(string); strings.HasPrefix(thumbnail, "http") {
		return thumbnail
	}
	return "https://example.test/texture.png"
}

// fillURLs replaces every artifact URL of a success body with a URL of this
// fake. A model_urls object follows the formats the request asked for.
func (e *engine) fillURLs(r *http.Request, t *task, body map[string]any) map[string]any {
	origin := e.cfg.Env.ArtifactOriginFor(r) + e.cfg.Prefix + "/assets/" + t.id + "/"
	issue := e.cfg.Env.IssueArtifactURLs(t.id)
	var walk func(trail []string, value any) any
	walk = func(trail []string, value any) any {
		switch typed := value.(type) {
		case string:
			if strings.HasPrefix(typed, "http") {
				return e.cfg.Env.SignArtifactURL(origin+artifactName(trail, typed), t.scenario, issue)
			}
			return typed
		case map[string]any:
			if len(trail) == 1 && trail[0] == "model_urls" && len(typed) > 0 {
				typed = e.modelURLs(t, typed)
			}
			out := make(map[string]any, len(typed))
			for key, child := range typed {
				out[key] = walk(append(append([]string(nil), trail...), key), child)
			}
			return out
		case []any:
			out := make([]any, len(typed))
			for index, child := range typed {
				out[index] = walk(append(append([]string(nil), trail...), fmt.Sprint(index)), child)
			}
			return out
		}
		return value
	}
	return walk(nil, body).(map[string]any)
}

// modelURLs makes a model_urls object follow the request's target_formats: one
// key per requested format, plus the material library an OBJ comes with.
func (e *engine) modelURLs(t *task, template map[string]any) map[string]any {
	formats, _ := t.request["target_formats"].([]any)
	if len(formats) == 0 {
		return template
	}
	sample := ""
	for _, value := range template {
		if text, ok := value.(string); ok {
			sample = text
			break
		}
	}
	out := map[string]any{}
	for _, format := range formats {
		name, _ := format.(string)
		// partial-formats: the formats a Catalog retexture lists as optional are not offered.
		if name == "" || t.scenario == fakeupstream.ScenarioPartialFormats && t.typ == "retexture" && (name == "stl" || name == "3mf") {
			continue
		}
		out[name] = sample
		// The material library is generated with the OBJ of a textured model
		// (the v2 preview is mesh-only; finding #203/#11), and a processing kind
		// keeps its source's texture (captured 2026-11-20).
		if name == "obj" && t.textured {
			out["mtl"] = sample
		}
	}
	return out
}

// artifactName names the file of a URL field: the field path, with the
// extension the format key (or the real sample's URL) carries.
func artifactName(trail []string, sample string) string {
	last := trail[len(trail)-1]
	ext := path.Ext(strings.SplitN(sample, "?", 2)[0])
	if len(trail) >= 2 && trail[len(trail)-2] == "model_urls" {
		ext = "." + last
	}
	if ext == "" || len(sample) < 8 || strings.HasSuffix(sample, "/") {
		ext = extensionOf(last)
	}
	// Formats the fake serves under another extension keep a fixed name.
	return strings.Join(trail, "_") + ext
}

// extensionOf guesses an extension from a field name when no sample URL
// carries one.
func extensionOf(field string) string {
	for _, suffix := range []string{"glb", "fbx", "usdz", "obj", "stl", "3mf", "mtl", "png", "bvh"} {
		if strings.Contains(field, suffix) {
			return "." + suffix
		}
	}
	return ".png"
}

// ---- artifacts ----

func (e *engine) getAsset(w http.ResponseWriter, r *http.Request) {
	t := e.cfg.Store.lookup(r.PathValue("task_id"))
	if t == nil || t.scenario == fakeupstream.ScenarioArtifactNotFound {
		http.NotFound(w, r)
		return
	}
	if fakeupstream.ArtifactURLExpired(r, t.scenario, t.expiredIssues) {
		w.Header().Set("Content-Type", expiredContentType)
		w.WriteHeader(expiredStatus)
		_, _ = w.Write([]byte(expiredBody))
		return
	}
	name := r.PathValue("name")
	file, err := artifactFile(name, t, e.cfg.Store)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	data := file.Data
	if t.scenario == fakeupstream.ScenarioArtifactCorrupt {
		data = fakeupstream.Corrupt(data)
	}
	mediaType := e.cfg.ContentTypes[path.Ext(name)]
	if mediaType == "" {
		mediaType = file.MediaType
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	_, _ = w.Write(data)
}

// artifactFile returns the fixed bytes of an artifact name. A rigged
// character carries a skeleton and an animation clip carries keyframes.
func artifactFile(name string, t *task, store *Store) (fakeupstream.File, error) {
	fidelity := t.kind.Fidelity
	// Within a rigging result only the animation clips carry keyframes.
	if strings.Contains(name, "animations") || strings.Contains(name, "animation_") && fidelity == "skeleton" {
		fidelity = "animation"
	}
	if strings.Contains(name, "armature") {
		fidelity = "skeleton"
	}
	model := func(format string) (fakeupstream.File, error) {
		if fidelity != "" && (format == "glb" || format == "fbx") {
			return fakeupstream.ModelFile(format + ":" + fidelity)
		}
		return fakeupstream.ModelFile(format)
	}
	switch path.Ext(name) {
	case ".glb":
		if fidelity == "" && t.generatesUntextured() {
			// should_texture=false delivers a GLB without textures (untextured.go).
			return fakeupstream.ModelFile("glb:untextured")
		}
		return model("glb")
	case ".fbx":
		return model("fbx")
	case ".usdz":
		return fakeupstream.ModelFile("usdz")
	case ".stl":
		return fakeupstream.ModelFile("stl")
	case ".3mf":
		return fakeupstream.ModelFile("3mf")
	case ".obj":
		obj, _, err := fakeupstream.ObjFiles()
		return obj, err
	case ".mtl":
		_, mtl, err := fakeupstream.ObjFiles()
		return mtl, err
	case ".png":
		if isImageTask(t) {
			// A picture task delivers a picture, not the model fixture's texture (#970).
			return imagePicture(name, t, store, maxSourceChain)
		}
		return fakeupstream.ModelFile("png")
	case ".bvh":
		return fakeupstream.File{MediaType: "application/octet-stream", Data: []byte("HIERARCHY\nROOT Hips\n{\n OFFSET 0 0 0\n CHANNELS 3 Xposition Yposition Zposition\n End Site\n {\n  OFFSET 0 1 0\n }\n}\nMOTION\nFrames: 1\nFrame Time: 0.033333\n0 0 0\n")}, nil
	}
	return fakeupstream.File{}, fmt.Errorf("unknown artifact %q", name)
}

// Digest is a stable hash of a body, for tests.
func Digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// An expired signed asset URL is refused with 403 and the CDN's XML access-denied
// body: Meshy's asset host (assets.meshy.ai) is CloudFront too, with Expires,
// Signature and Key-Pair-Id query parameters. Observed 2026-10-29 by setting
// Expires into the past.
const (
	expiredStatus      = http.StatusForbidden
	expiredContentType = "text/xml"
	expiredBody        = `<?xml version="1.0" encoding="UTF-8"?><Error><Code>AccessDenied</Code><Message>Access denied</Message></Error>`
)
