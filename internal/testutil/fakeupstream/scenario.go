package fakeupstream

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Scenario is a fault the fake injects. It is chosen per request by the
// X-Fake-Scenario header or, for stacks that cannot add headers, by the test
// API key prefix "fake-<scenario>" (for example "fake-rate-limit-key1"). The
// header wins over the key.
type Scenario string

const (
	ScenarioNone Scenario = ""
	// ScenarioInsufficientBalance answers the provider's "not enough credits"
	// (HTTP 402-equivalent) error on task creation.
	ScenarioInsufficientBalance Scenario = "insufficient-balance"
	// ScenarioKeyQuota answers the provider's per-key credit limit error on
	// task creation.
	ScenarioKeyQuota Scenario = "key-quota"
	// ScenarioRateLimit answers HTTP 429 with Retry-After.
	ScenarioRateLimit Scenario = "rate-limit"
	// ScenarioServerError answers HTTP 500.
	ScenarioServerError Scenario = "server-error"
	// ScenarioTimeout holds the request open (Config.TimeoutHold) and then
	// drops the connection without a response.
	ScenarioTimeout Scenario = "timeout"
	// ScenarioLostResponse accepts the task creation (the work exists
	// upstream) and drops the connection before the response.
	ScenarioLostResponse Scenario = "lost-response"
	// ScenarioAcceptedServerError accepts the task creation (the work exists
	// upstream and is billed) and then answers HTTP 502, as a gateway that
	// failed after the upstream took the request (#563): a client must not
	// read the 5xx as a refusal and resend.
	ScenarioAcceptedServerError Scenario = "accepted-502"
	// ScenarioTaskFailed makes the created task end in the provider's failed
	// state.
	ScenarioTaskFailed Scenario = "task-failed"
	// ScenarioArtifactNotFound makes the finished task's artifact URLs
	// answer 404.
	ScenarioArtifactNotFound Scenario = "artifact-404"
	// ScenarioArtifactCorrupt makes the finished task's artifact URLs serve
	// bytes that no longer match the declared format.
	ScenarioArtifactCorrupt Scenario = "artifact-corrupt"
	// ScenarioArtifactMislabeled makes the finished task's GLB artifact answer
	// with the host mime table's application/x-tgif, as some CDNs do for .obj
	// and other model files (#418). The bytes are still a valid GLB, so a slot
	// without a MIME contract stores the wrong label; a slot that declares
	// model/gltf-binary refuses the response instead.
	ScenarioArtifactMislabeled Scenario = "artifact-mislabeled"
	// ScenarioArtifactExpired makes the signed artifact URLs of the first
	// task reads that offer them answer "expired" (403 with the host's expiry
	// body): by default the first read's URLs, or the first n when the
	// creating request names n (X-Fake-Fail-Times, or the key
	// "fake-artifact-expired-<n>"). Reading the task again hands out URLs that
	// work, which is what Plinth's materialization retry and its free result
	// refetch (#295) do.
	ScenarioArtifactExpired Scenario = "artifact-expired"
	// ScenarioPartialFormats makes a finished Meshy retexture task offer no STL
	// and no 3MF although they were requested: the Catalog marks those two
	// formats optional for a retexture, so the Task still succeeds, and the
	// "complete the missing formats" recovery (D class) starts from it. Other
	// task kinds ignore it. Constructed: the official API has not been seen to
	// omit a requested format.
	ScenarioPartialFormats Scenario = "partial-formats"
	// ScenarioInvalidKey answers HTTP 401 for an incorrect API key. The
	// default fake accepts any non-empty key, so this is opt-in.
	ScenarioInvalidKey Scenario = "invalid-key"
	// ScenarioForbidden answers the provider's documented HTTP 403 refusal
	// (moderation, plan/permission or region block).
	ScenarioForbidden Scenario = "forbidden"
	// ScenarioModelNotFound answers HTTP 404 for an unknown model.
	ScenarioModelNotFound Scenario = "model-not-found"
	// ScenarioServiceUnavailable answers the provider's overloaded/unavailable
	// answer (HTTP 503).
	ScenarioServiceUnavailable Scenario = "service-unavailable"
	// ScenarioQuotaExceeded answers the gateway's quota_exceeded answer
	// (HTTP 429 with an error.quota object), distinct from a plain rate limit.
	ScenarioQuotaExceeded Scenario = "quota-exceeded"
	// ScenarioTaskCanceled makes the created task end in the provider's
	// canceled state.
	ScenarioTaskCanceled Scenario = "task-canceled"
	// ScenarioTaskUnknown makes the created task report the provider's
	// "unknown" status: not a success or failure signal, keep polling within a
	// timeout.
	ScenarioTaskUnknown Scenario = "task-unknown"
	// ScenarioContentFiltered answers a successful completion whose output was
	// filtered: HTTP 200 without an image (Gemini gateway).
	ScenarioContentFiltered Scenario = "content-filtered"
	// ScenarioPartialImages answers HTTP 200 with a mix of successful and
	// failed items in a sequence or batch (Jimeng image sequences, matting
	// batches).
	ScenarioPartialImages Scenario = "partial-images"
	// ScenarioConcurrencyLimit answers HTTP 429 for a full provider concurrency
	// pool (Tripo code 2000, Meshy "NoMorePendingTasks" on task creation),
	// distinct from request rate limiting.
	ScenarioConcurrencyLimit Scenario = "concurrency-limit"
	// ScenarioRigNonHumanoid answers the documented 422 pose-estimation refusal
	// for rigging on Meshy v1; on Meshy v2 the pose is checked while the task
	// runs, so the task ends FAILED with the task_error code model_not_riggable.
	ScenarioRigNonHumanoid Scenario = "rig-non-humanoid"
	// ScenarioPermissionDenied answers the provider's 403 permission_denied
	// gateway envelope (Gemini).
	ScenarioPermissionDenied Scenario = "permission-denied"
	// ScenarioNoActiveSubscription answers the provider's submission error for
	// an account without an active subscription (Hyper3D).
	ScenarioNoActiveSubscription Scenario = "no-active-subscription"
	// ScenarioPlanTooLow answers the provider's submission error for a
	// subscription plan that does not include the operation (Hyper3D; the Meshy
	// v2 picture creates that need a Pro plan).
	ScenarioPlanTooLow Scenario = "plan-too-low"
	// ScenarioObjectNotFoundOnImage answers the provider's submission error
	// for a referenced object missing on the uploaded image (Hyper3D).
	ScenarioObjectNotFoundOnImage Scenario = "object-not-found-on-image"
	// ScenarioContentViolation answers the provider's submission error for
	// content that violates the image policy (Hyper3D).
	ScenarioContentViolation Scenario = "content-violation"
	// ScenarioAPIUnknown answers the provider's catch-all API_UNKNOWN
	// submission error (Hyper3D).
	ScenarioAPIUnknown Scenario = "api-unknown"
	// ScenarioNoPicture answers a 2xx without a picture (OpenAI-compatible
	// image fake, #811); the shape is chosen by that fake's own header or key
	// suffix.
	ScenarioNoPicture Scenario = "no-picture"
)

// Scenarios lists every injectable scenario.
var Scenarios = []Scenario{
	ScenarioInsufficientBalance, ScenarioKeyQuota, ScenarioRateLimit, ScenarioServerError,
	ScenarioTimeout, ScenarioLostResponse, ScenarioAcceptedServerError, ScenarioTaskFailed, ScenarioArtifactNotFound, ScenarioArtifactCorrupt,
	ScenarioArtifactMislabeled, ScenarioArtifactExpired, ScenarioPartialFormats,
	ScenarioInvalidKey, ScenarioForbidden, ScenarioModelNotFound, ScenarioServiceUnavailable,
	ScenarioQuotaExceeded, ScenarioTaskCanceled, ScenarioTaskUnknown, ScenarioContentFiltered, ScenarioPartialImages,
	ScenarioConcurrencyLimit, ScenarioRigNonHumanoid, ScenarioPermissionDenied,
	ScenarioNoActiveSubscription, ScenarioPlanTooLow, ScenarioObjectNotFoundOnImage, ScenarioContentViolation, ScenarioAPIUnknown,
	ScenarioNoPicture,
}

const (
	// ScenarioHeader selects a Scenario for one request.
	ScenarioHeader = "X-Fake-Scenario"
	// FailTimesHeader overrides Config.FailTimes for one request.
	FailTimesHeader = "X-Fake-Fail-Times"
	// DelayHeader holds a create response for the given milliseconds before
	// answering, so a test can prove a client's creation timeout is long
	// enough (or short enough).
	DelayHeader = "X-Fake-Delay-Millis"
	// KeyPrefix starts a test API key that selects a scenario.
	KeyPrefix = "fake-"
)

// DelayOf is how long a request asks the fake to hold its answer. A missing,
// negative or malformed value means no delay.
func DelayOf(r *http.Request) time.Duration {
	value := strings.TrimSpace(r.Header.Get(DelayHeader))
	if value == "" {
		return 0
	}
	millis, err := strconv.Atoi(value)
	if err != nil || millis <= 0 {
		return 0
	}
	return time.Duration(millis) * time.Millisecond
}

// ScenarioOf resolves the scenario a request asks for.
func ScenarioOf(r *http.Request) Scenario {
	if value := strings.TrimSpace(r.Header.Get(ScenarioHeader)); value != "" {
		return parseScenario(value)
	}
	return ScenarioFromKey(BearerKey(r))
}

// ScenarioFromKey reads the scenario out of a "fake-<scenario>[-suffix]" key.
func ScenarioFromKey(key string) Scenario {
	rest, ok := strings.CutPrefix(key, KeyPrefix)
	if !ok {
		return ScenarioNone
	}
	best := ScenarioNone
	for _, scenario := range Scenarios {
		name := string(scenario)
		if rest == name || (strings.HasPrefix(rest, name) && (rest[len(name)] == '-' || rest[len(name)] == '_')) {
			if len(name) > len(best) {
				best = scenario
			}
		}
	}
	return best
}

func parseScenario(value string) Scenario {
	for _, scenario := range Scenarios {
		if string(scenario) == value {
			return scenario
		}
	}
	return ScenarioNone
}

// BearerKey returns the API key of an "Authorization: Bearer <key>" header, or
// "".
func BearerKey(r *http.Request) string {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(value) > 7 && strings.EqualFold(value[:7], "bearer ") {
		return strings.TrimSpace(value[7:])
	}
	return ""
}

// Phase says what a request does, which decides which scenarios apply.
type Phase int

const (
	// PhaseCreate submits work (POST that creates a task or a completion).
	PhaseCreate Phase = iota
	// PhaseRead polls, lists or reads the balance.
	PhaseRead
)

// ErrorRenderer writes a provider-shaped error body for a scenario. The
// version handlers supply it; the status code and Retry-After header are
// part of what it writes.
type ErrorRenderer func(w http.ResponseWriter, r *http.Request, scenario Scenario)

// Env is the state shared by every version of one fake.
type Env struct {
	Config

	mu       sync.Mutex
	failures map[string]int
	issued   map[string]int
	epoch    int
	// chatRequests keeps the bounded chat request record (#247). It is test
	// fixture data, never an upstream contract.
	chatRequests []ChatRequestRecord
	// multiImageRequests keeps the bounded Meshy multi-image picture order
	// record (#752, multi_image_requests.go); test fixture data as well.
	multiImageRequests []MultiImageRequestRecord
	multiImageSequence int
	// pictureWeight is the stack-wide picture weight (#629, see weight.go);
	// zero keeps every picture at its natural fake size.
	pictureWeight PictureWeight
}

// NewEnv applies the defaults to a Config.
func NewEnv(config Config) *Env {
	return &Env{Config: config.withDefaults(), failures: make(map[string]int), issued: make(map[string]int)}
}

// Intercept applies a request-phase scenario. It reports true when it already
// answered (or dropped) the request. ScenarioLostResponse is not handled here:
// the handler must create the task first and then call LoseResponse.
func (e *Env) Intercept(w http.ResponseWriter, r *http.Request, phase Phase, render ErrorRenderer) bool {
	scenario := ScenarioOf(r)
	switch scenario {
	case ScenarioInsufficientBalance, ScenarioKeyQuota:
		if phase != PhaseCreate {
			return false
		}
	case ScenarioRateLimit, ScenarioServerError, ScenarioTimeout:
	default:
		return false
	}
	if !e.consume(r, scenario) {
		return false
	}
	switch scenario {
	case ScenarioTimeout:
		e.Hold(r)
		AbortConnection(w)
	default:
		render(w, r, scenario)
	}
	return true
}

// StillFails reports whether this request still fails under scenario, counting
// per scenario and API key against Config.FailTimes or the X-Fake-Fail-Times
// header (0 means always). It is for a version that renders a scenario's error
// itself because Intercept does not route it (Hyper3D's HTTP 201 submission
// refusals): after the configured number of refusals the request is answered
// normally, which is how a test replays "retry once a running task finishes".
func (e *Env) StillFails(r *http.Request, scenario Scenario) bool {
	return e.consume(r, scenario)
}

// consume reports whether this request still fails, counting per scenario and
// API key against the configured FailTimes.
func (e *Env) consume(r *http.Request, scenario Scenario) bool {
	limit := e.FailTimes
	if value := strings.TrimSpace(r.Header.Get(FailTimesHeader)); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed >= 0 {
			limit = parsed
		}
	}
	if limit == 0 {
		return true
	}
	key := string(scenario) + "\x00" + BearerKey(r) + "\x00" + r.Header.Get(FailTimesHeader)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failures[key] >= limit {
		return false
	}
	e.failures[key]++
	return true
}

// Hold blocks until the client gives up or Config.TimeoutHold elapses.
func (e *Env) Hold(r *http.Request) {
	timer := time.NewTimer(e.TimeoutHold)
	defer timer.Stop()
	select {
	case <-r.Context().Done():
	case <-timer.C:
	}
}

// AbortConnection drops the connection without writing a response.
func AbortConnection(w http.ResponseWriter) {
	if hijacker, ok := w.(http.Hijacker); ok {
		if connection, _, err := hijacker.Hijack(); err == nil {
			_ = connection.Close()
			return
		}
	}
	panic(http.ErrAbortHandler)
}

// RetryAfterSeconds is the Retry-After header value of the rate-limit
// scenario.
func (e *Env) RetryAfterSeconds() string {
	seconds := int(e.RetryAfter / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return strconv.Itoa(seconds)
}

// PollRetryAfterSeconds is the Retry-After header value of a non-terminal
// status poll.
func (e *Env) PollRetryAfterSeconds() string {
	seconds := int(e.PollRetryAfter / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return strconv.Itoa(seconds)
}

// SortedScenarioNames is used by help text and tests.
func SortedScenarioNames() []string {
	names := make([]string, 0, len(Scenarios))
	for _, scenario := range Scenarios {
		names = append(names, string(scenario))
	}
	sort.Strings(names)
	return names
}

// IssueArtifactURLs counts how many times the artifact URLs of one task (key)
// have been handed out and returns the new count: 1 for the first task read
// that offers them. Reading the task again issues the next number.
func (e *Env) IssueArtifactURLs(key string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.issued[key]++
	return e.issued[key]
}

const (
	// IssueParam carries the issue number of a signed artifact URL and EpochParam
	// the renewal epoch it was issued in. Only tasks created under
	// ScenarioArtifactExpired get them.
	IssueParam = "fake-issue"
	EpochParam = "fake-epoch"
)

// RenewArtifactURLs starts a new renewal epoch: URLs issued from now on are
// valid even for tasks that expire a great many issues (X-Fake-Fail-Times or a
// "fake-artifact-expired-<n>" key with a large n), while the URLs issued before
// stay expired. It is the fake's stand-in for the time that makes an upstream
// hand out fresh URLs, and it is what a test calls between a Task that failed on
// expired URLs and its free result refetch (POST /fake/control/renew-artifacts).
func (e *Env) RenewArtifactURLs() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.epoch++
	return e.epoch
}

// SignArtifactURL appends the issue number and the renewal epoch to an artifact
// URL when the task's scenario is ScenarioArtifactExpired; every other URL
// stays untouched.
func (e *Env) SignArtifactURL(rawURL string, scenario Scenario, issue int) string {
	if scenario != ScenarioArtifactExpired {
		return rawURL
	}
	e.mu.Lock()
	epoch := e.epoch
	e.mu.Unlock()
	separator := "?"
	if strings.Contains(rawURL, "?") {
		separator = "&"
	}
	return rawURL + separator + IssueParam + "=" + strconv.Itoa(issue) + "&" + EpochParam + "=" + strconv.Itoa(epoch)
}

// ExpiredIssues is how many of a task's first artifact URL issues expire when
// the creating request r asked for ScenarioArtifactExpired: n from the
// X-Fake-Fail-Times header or from a "fake-artifact-expired-<n>" key, else 1.
func ExpiredIssues(r *http.Request) int {
	if value := strings.TrimSpace(r.Header.Get(FailTimesHeader)); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 {
			return parsed
		}
	}
	if rest, ok := strings.CutPrefix(BearerKey(r), KeyPrefix+string(ScenarioArtifactExpired)); ok {
		if digits, ok := strings.CutPrefix(rest, "-"); ok {
			end := 0
			for end < len(digits) && digits[end] >= '0' && digits[end] <= '9' {
				end++
			}
			if parsed, err := strconv.Atoi(digits[:end]); err == nil && parsed > 0 {
				return parsed
			}
		}
	}
	return 1
}

// ArtifactURLExpired reports whether a download of an artifact whose task was
// created under scenario is for URLs that have expired: an issue up to the
// task's expired count (see ExpiredIssues) of a ScenarioArtifactExpired task,
// issued before any renewal (see Env.RenewArtifactURLs).
func ArtifactURLExpired(r *http.Request, scenario Scenario, expiredIssues int) bool {
	if scenario != ScenarioArtifactExpired {
		return false
	}
	issue, err := strconv.Atoi(r.URL.Query().Get(IssueParam))
	epoch, _ := strconv.Atoi(r.URL.Query().Get(EpochParam))
	return err == nil && issue >= 1 && issue <= expiredIssues && epoch == 0
}
