package meshy

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// Text to 3D tasks frozen before #835 declared provider_options.
// refine_after_preview (an object, or the historical boolean true): their job
// names the untextured preview, and the delivered textured model is the refine
// task recorded in the attempt's private checkpoint. The two-stage flow is no
// longer run, but such a snapshot must never pass the preview off as its
// result: Start refuses it before any paid create, Observe and the refetch read
// the recorded refine task or fail closed, webhooks do not apply, and a
// dependency resolves to the refine task.

// legacyRefineDeclared reports a frozen snapshot with the two-stage declaration.
func legacyRefineDeclared(offering generation.Offering) bool {
	var raw map[string]json.RawMessage
	if json.Unmarshal(offering.ProviderOptions, &raw) != nil {
		return false
	}
	value, declared := raw["refine_after_preview"]
	if !declared {
		return false
	}
	switch strings.TrimSpace(string(value)) {
	case "", "false", "null":
		return false
	}
	return true
}

// legacyRefineDispatchStage is the private dispatch intent a two-stage task
// recorded before its paid refine POST.
const legacyRefineDispatchStage = "text-to-3d.refine"

// legacyRefineTaskID reads the refine task the checkpoint recorded; a missing
// ID, an unreadable checkpoint or a pending refine dispatch intent has none.
func legacyRefineTaskID(opaque json.RawMessage) (string, bool) {
	var checkpoint struct {
		RefineTaskID string `json:"refine_task_id"`
		Stage        string `json:"stage"`
	}
	if len(opaque) == 0 || json.Unmarshal(opaque, &checkpoint) != nil || checkpoint.Stage != "" {
		return "", false
	}
	id := strings.TrimSpace(checkpoint.RefineTaskID)
	return id, id != ""
}

// legacyRefineUnavailable fails a two-stage task that never recorded its
// refine: the textured result cannot be produced any more, and the preview is
// not delivered in its place. Not retryable, so no new paid preview is sent.
func legacyRefineUnavailable(request generation.ObserveRequest) generation.Observation {
	var intent struct {
		Stage string `json:"stage"`
	}
	if json.Unmarshal(request.Opaque, &intent) == nil && intent.Stage == legacyRefineDispatchStage {
		// The paid refine POST may have reached Meshy: an ambiguous submission,
		// counted as possibly charged and never retried (#563).
		return generation.Observation{
			Job:       &request.Job,
			Phase:     generation.UpstreamFailed,
			Opaque:    request.Opaque,
			DedupeKey: "refine-dispatch-unknown",
			Failure: &generation.Failure{
				Class:      generation.FailureSubmissionUnknown,
				Ambiguous:  true,
				SafeDetail: "Meshy 精细化提交结果不明，已停止再次付费",
			},
		}
	}
	return generation.Observation{
		Job:       &request.Job,
		Phase:     generation.UpstreamFailed,
		Opaque:    request.Opaque,
		DedupeKey: "legacy-refine-unavailable",
		Failure: &generation.Failure{
			Class:      generation.FailureProtocol,
			SafeDetail: "该任务是已停用的两步文生 3D，缺少精细化结果，不交付预览白模",
		},
	}
}

// ResolveDependencyJob projects the delivered result of a frozen source. Only a
// two-stage snapshot differs from its job: it resolves to the recorded refine.
func (a *Adapter) ResolveDependencyJob(request generation.DependencyJobRequest) (generation.UpstreamJob, error) {
	if !legacyRefineDeclared(request.Offering) {
		return request.Job, nil
	}
	refineID, ok := legacyRefineTaskID(request.Opaque)
	if !ok {
		return generation.UpstreamJob{}, errors.New("source refine result unavailable")
	}
	job := request.Job
	job.RemoteID = refineID
	return job, nil
}

var _ generation.DependencyJobResolver = (*Adapter)(nil)
