package generation_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1395: a Meshy 7.5 result whose 3MF, USDZ, FBX, OBJ or STL was over its limit
// failed the whole paid task and deleted the GLB already downloaded. Those slots
// are now skipped for their size alone; nothing else is relaxed.

// limitedCatalog narrows max_bytes per variant and, with legacy set, drops the
// on_oversize declaration, as an Offering frozen before #1395 has it.
type limitedCatalog struct {
	generation.Catalog
	limits map[string]int64
	legacy bool
}

func (c limitedCatalog) Get(id generation.OfferingID) (generation.Offering, bool) {
	offering, ok := c.Catalog.Get(id)
	return c.limit(offering), ok
}

func (c limitedCatalog) Normalize(capability generation.Capability, id generation.OfferingID, input json.RawMessage) (generation.Offering, json.RawMessage, error) {
	offering, normalized, err := c.Catalog.Normalize(capability, id, input)
	return c.limit(offering), normalized, err
}

func (c limitedCatalog) limit(offering generation.Offering) generation.Offering {
	offering.Outputs = slices.Clone(offering.Outputs)
	for index := range offering.Outputs {
		output := &offering.Outputs[index]
		if limit, ok := c.limits[output.Variant]; ok && output.Role == "model" {
			output.MaxBytes = limit
		}
		if c.legacy {
			output.OnOversize = ""
		}
	}
	return offering
}

// ResultRefetchPolicy forwards the Catalog capability an embedded interface hides.
func (c limitedCatalog) ResultRefetchPolicy(adapterKey string) (schema.ResultRefetchPolicy, bool) {
	source, ok := c.Catalog.(generation.ResultRefetchPolicySource)
	if !ok {
		return schema.ResultRefetchPolicy{}, false
	}
	return source.ResultRefetchPolicy(adapterKey)
}

// formatAdapter serves completeWithBrokenOptional's files, counts how often each
// model format is opened and fails a format's first downloads.
type formatAdapter struct {
	generation.ProviderPort
	mu    sync.Mutex
	opens map[string]int
	fails map[string]int
}

func newFormatAdapter(fails map[string]int) *formatAdapter {
	return &formatAdapter{ProviderPort: completeWithBrokenOptional{}, opens: map[string]int{}, fails: fails}
}

func (a *formatAdapter) OpenAsset(ctx context.Context, request generation.OpenAssetRequest) (io.ReadCloser, generation.AssetMetadata, error) {
	a.mu.Lock()
	a.opens[request.Claim.Variant]++
	fail := a.opens[request.Claim.Variant] <= a.fails[request.Claim.Variant]
	a.mu.Unlock()
	if fail {
		return nil, generation.AssetMetadata{}, errors.New("connection reset")
	}
	return a.ProviderPort.OpenAsset(ctx, request)
}

func runOversizeTask(t *testing.T, adapter generation.ProviderPort, store generation.AssetStore, limits map[string]int64, legacy bool) (generation.Task, *harness) {
	t.Helper()
	h := newConfiguredHarness(t, adapter, store, func(deps *generation.Dependencies) {
		deps.Catalog = limitedCatalog{Catalog: deps.Catalog, limits: limits, legacy: legacy}
	})
	accepted := submitMaterializationEvidenceTask(t, h)
	return h.runUntilTerminal(t, "owner-a", accepted.TaskID), h
}

func modelVariants(task generation.Task) []string {
	var variants []string
	for _, asset := range task.Assets {
		if asset.Role == "model" {
			variants = append(variants, asset.Variant)
		}
	}
	slices.Sort(variants)
	return variants
}

func defaultTexts(t *testing.T) *catalog.TextLocalizer {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(product.Application())
	if err != nil {
		t.Fatal(err)
	}
	return texts
}

func noticeSentence(t *testing.T, task generation.Task, locale string) string {
	t.Helper()
	if len(task.Notices) != 1 {
		t.Fatalf("notices = %+v, want one", task.Notices)
	}
	notice := task.Notices[0]
	return defaultTexts(t).TaskNoticeText(locale, notice.Code, notice.Inputs, notice.LimitBytes, notice.Formats...)
}

func TestOversizedFormatIsSkippedAndNamed1395(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"3mf", "usdz", "obj", "fbx", "stl"} {
		t.Run(format, func(t *testing.T) {
			adapter := newFormatAdapter(nil)
			task, h := runOversizeTask(t, adapter, nil, map[string]int64{format: 4}, false)
			if task.State != generation.TaskSucceeded || task.Failure != nil {
				t.Fatalf("state=%s failure=%+v", task.State, task.Failure)
			}
			want := slices.DeleteFunc([]string{"3mf", "fbx", "glb", "obj", "stl", "usdz"}, func(name string) bool { return name == format })
			if got := modelVariants(task); !slices.Equal(got, want) {
				t.Fatalf("delivered %v, want %v", got, want)
			}
			if got := generation.OversizeFormats(task); !slices.Equal(got, []string{format}) {
				t.Fatalf("notice formats = %v", got)
			}
			if text := noticeSentence(t, task, "zh-CN"); !strings.HasPrefix(text, strings.ToUpper(format)+" 文件过大") {
				t.Fatalf("notice = %q", text)
			}
			if text := noticeSentence(t, task, "en"); !strings.Contains(text, strings.ToUpper(format)) || strings.Contains(text, "{") {
				t.Fatalf("English notice = %q", text)
			}
			if adapter.opens[format] != 1 {
				t.Fatalf("%s opened %d times", format, adapter.opens[format])
			}
			// The notice is stored with the Attempt and survives a restart.
			stored, err := reopenMaterializationEvidenceRepository(t, h).Get(context.Background(), "owner-a", task.ID)
			if err != nil || !slices.Equal(generation.OversizeFormats(stored), []string{format}) {
				t.Fatalf("reopened notices = %+v, %v", stored.Notices, err)
			}
		})
	}
}

func TestSeveralOversizedFormatsShareOneNotice1395(t *testing.T) {
	t.Parallel()
	task, _ := runOversizeTask(t, newFormatAdapter(nil), nil, map[string]int64{"usdz": 4, "3mf": 4}, false)
	if task.State != generation.TaskSucceeded {
		t.Fatalf("state=%s failure=%+v", task.State, task.Failure)
	}
	text := noticeSentence(t, task, "zh-CN")
	if !strings.Contains(text, "USDZ") || !strings.Contains(text, "3MF") || !strings.Contains(text, "、") || !strings.Contains(text, "另计费") {
		t.Fatalf("notice = %q", text)
	}
}

// Another file's retry does not download the oversized one again.
func TestOversizedFileIsDownloadedOnceAcrossRetries1395(t *testing.T) {
	t.Parallel()
	adapter := newFormatAdapter(map[string]int{"usdz": 2})
	task, _ := runOversizeTask(t, adapter, nil, map[string]int64{"3mf": 4}, false)
	if task.State != generation.TaskSucceeded || !slices.Equal(generation.OversizeFormats(task), []string{"3mf"}) {
		t.Fatalf("state=%s notices=%+v failure=%+v", task.State, task.Notices, task.Failure)
	}
	if adapter.opens["3mf"] != 1 || adapter.opens["usdz"] != 3 {
		t.Fatalf("opens = %v, want the 3MF once and the USDZ three times", adapter.opens)
	}
}

func TestOtherRefusalsOfASkippableFormatStillFail1395(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		fails map[string]int
		store func(*testing.T) generation.AssetStore
	}{
		{"network", map[string]int{"usdz": 100}, nil},
		{"damaged", nil, func(t *testing.T) generation.AssetStore {
			return refusingStore(t, "usdz", "inspect", "zip_member_corrupt")
		}},
		{"external address", nil, func(t *testing.T) generation.AssetStore {
			return refusingStore(t, "usdz", "inspect", "external_address")
		}},
		{"expansion ratio", nil, func(t *testing.T) generation.AssetStore {
			return refusingStore(t, "usdz", "inspect", "archive_expansion_limit")
		}},
		{"work budget", nil, func(t *testing.T) generation.AssetStore {
			return refusingStore(t, "usdz", "inspect", "inspection_work_limit")
		}},
		{"disk full", nil, func(t *testing.T) generation.AssetStore { return refusingStore(t, "usdz", "write", "io_failure") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			var store generation.AssetStore
			if test.store != nil {
				store = test.store(t)
			}
			task, _ := runOversizeTask(t, newFormatAdapter(test.fails), store, nil, false)
			if task.State != generation.TaskFailed || len(task.Assets) != 0 || len(task.Notices) != 0 || task.Failure.Reason != "" {
				t.Fatalf("state=%s assets=%d notices=%+v failure=%+v", task.State, len(task.Assets), task.Notices, task.Failure)
			}
		})
	}
}

// Every inspection verdict in the size class skips the slot, as size_limit does.
func TestInspectionSizeVerdictsSkipTheFormat1395(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"zip_size_limit", "xml_size_limit", "usdc_size_limit"} {
		task, _ := runOversizeTask(t, newFormatAdapter(nil), refusingStore(t, "usdz", "inspect", reason), nil, false)
		if task.State != generation.TaskSucceeded || !slices.Equal(generation.OversizeFormats(task), []string{"usdz"}) {
			t.Fatalf("%s: state=%s notices=%+v failure=%+v", reason, task.State, task.Notices, task.Failure)
		}
	}
}

// refusingStore refuses one model format with a named storage diagnosis.
func refusingStore(t *testing.T, variant, stage, reason string) generation.AssetStore {
	t.Helper()
	return variantRefusingStore{AssetStore: newRejectingMaterializationStore(t, 0), variant: variant, err: diagnosedMaterializationError{stage: stage, reason: reason}}
}

type variantRefusingStore struct {
	generation.AssetStore
	variant string
	err     error
}

func (s variantRefusingStore) Put(ctx context.Context, write generation.AssetWrite) (generation.Asset, error) {
	if write.Role == "model" && write.Variant == s.variant {
		return generation.Asset{}, s.err
	}
	return s.AssetStore.Put(ctx, write)
}

func TestOversizedGLBFailsOnceAndSaysWhy1395(t *testing.T) {
	t.Parallel()
	adapter := newFormatAdapter(nil)
	task, h := runOversizeTask(t, adapter, nil, map[string]int64{"glb": 4}, false)
	if task.State != generation.TaskFailed || task.Failure == nil || task.Failure.Retryable || task.MaterializeFailures != 1 ||
		task.Failure.Class != generation.FailureIntegrity || task.Failure.Reason != generation.FailureReasonModelTooLarge {
		t.Fatalf("state=%s passes=%d failure=%+v", task.State, task.MaterializeFailures, task.Failure)
	}
	if adapter.opens["glb"] != 1 {
		t.Fatalf("the GLB was opened %d times", adapter.opens["glb"])
	}
	// A free fetch meets the same limit, so none is offered or started; the
	// person's own paid run stays possible.
	view, err := h.module.RefetchEligibility(context.Background(), "owner-a", task.ID)
	if err != nil || view.Eligible || view.Reason != generation.RefetchTooLarge {
		t.Fatalf("refetch = %+v, %v", view, err)
	}
	if _, err := h.module.RefetchUpstreamResult(context.Background(), "owner-a", task.ID, generation.RefetchByAgent); !generation.IsCode(err, generation.ErrConflict) {
		t.Fatalf("refetch started: %v", err)
	}
	if !generation.UserRetryable(task.Failure) {
		t.Fatalf("the person cannot run the step again: %+v", task.Failure)
	}
	texts := defaultTexts(t)
	for _, part := range []string{"文件过大", "已完成生成并扣费", "结果相同", "同样设置重试很可能仍然过大", "2K", "再次计费"} {
		if text := texts.Message("zh-CN", task.Failure.Reason); !strings.Contains(text, part) {
			t.Errorf("failure text %q lacks %q", text, part)
		}
	}
	if text := texts.Message("en", task.Failure.Reason); !strings.Contains(text, "too large") || !strings.Contains(text, "charged") {
		t.Errorf("English failure text = %q", text)
	}
}

// jobAdapter gives the finished result an upstream job, which a refetch reads.
type jobAdapter struct{ generation.ProviderPort }

func (a jobAdapter) Start(ctx context.Context, request generation.StartRequest) (generation.Observation, error) {
	observation, err := a.ProviderPort.Start(ctx, request)
	observation.Job = &generation.UpstreamJob{ProviderID: request.Offering.ProviderID, RemoteID: "job-1395"}
	return observation, err
}

func (a jobAdapter) Observe(ctx context.Context, request generation.ObserveRequest) (generation.Observation, error) {
	return a.Start(ctx, generation.StartRequest{TaskID: request.TaskID, AttemptID: request.AttemptID, Offering: request.Offering, Input: request.Input})
}

// A source that failed on the network learns from its refetch that the file is too
// large: no further fetch of the same file is offered.
func TestRefetchThatFindsTheFileTooLargeEndsTheOffer1395(t *testing.T) {
	t.Parallel()
	adapter := newFormatAdapter(map[string]int{"glb": 1 << 20})
	source, h := runOversizeTask(t, jobAdapter{adapter}, nil, map[string]int64{"glb": 4}, false)
	if source.State != generation.TaskFailed || source.Failure.Reason != "" {
		t.Fatalf("source state=%s failure=%+v", source.State, source.Failure)
	}
	adapter.mu.Lock()
	adapter.fails = nil
	adapter.mu.Unlock()
	result, err := h.module.RefetchUpstreamResult(context.Background(), "owner-a", source.ID, generation.RefetchByOwner)
	if err != nil {
		t.Fatal(err)
	}
	refetch := h.runUntilTerminal(t, "owner-a", result.TaskID)
	if refetch.State != generation.TaskFailed || refetch.Failure.Reason != generation.FailureReasonModelTooLarge {
		t.Fatalf("refetch state=%s failure=%+v", refetch.State, refetch.Failure)
	}
	view, err := h.module.RefetchEligibility(context.Background(), "owner-a", source.ID)
	if err != nil || view.Eligible || view.Reason != generation.RefetchTooLarge {
		t.Fatalf("refetch again = %+v, %v", view, err)
	}
}

// The prompt is cut out of the stored evidence; a prompt that is a word of it
// must not take the person's own retry away.
func TestOversizedResultStaysRetryableWhateverThePrompt1395(t *testing.T) {
	t.Parallel()
	for _, prompt := range []string{"stage", "write", "reason"} {
		for _, legacy := range []bool{false, true} {
			h := newConfiguredHarness(t, newFormatAdapter(nil), nil, func(deps *generation.Dependencies) {
				deps.Catalog = limitedCatalog{Catalog: deps.Catalog, limits: map[string]int64{"glb": 4}, legacy: legacy}
			})
			accepted, err := h.submitApproved(t, context.Background(), generation.SubmitCommand{
				OwnerID: "owner-a", Capability: generation.TextTo3D, OfferingID: "meshy/meshy-7.5/text-to-3d",
				IdempotencyKey: "prompt-" + prompt, Input: json.RawMessage(`{"prompt":"` + prompt + `"}`),
			})
			if err != nil {
				t.Fatal(err)
			}
			task := h.runUntilTerminal(t, "owner-a", accepted.TaskID)
			if task.State != generation.TaskFailed || !generation.UserRetryable(task.Failure) {
				t.Fatalf("prompt %q legacy=%v: state=%s failure=%+v", prompt, legacy, task.State, task.Failure)
			}
		}
	}
}

// An Offering without the declaration, a frozen one among them, still needs
// every file; its failure names no new reason.
func TestUndeclaredSlotStillFailsForItsSize1395(t *testing.T) {
	t.Parallel()
	adapter := newFormatAdapter(nil)
	task, _ := runOversizeTask(t, adapter, nil, map[string]int64{"3mf": 4}, true)
	if task.State != generation.TaskFailed || len(task.Assets) != 0 || task.Failure.Reason != "" || len(task.Notices) != 0 {
		t.Fatalf("state=%s assets=%d failure=%+v notices=%+v", task.State, len(task.Assets), task.Failure, task.Notices)
	}
	if adapter.opens["3mf"] != 1 {
		t.Fatalf("the 3MF was opened %d times", adapter.opens["3mf"])
	}
}

// lateFormatAdapter completes with the model alone and offers the converted file
// on every later observation, as Meshy Convert's five-second rounds do.
type lateFormatAdapter struct {
	*declaredClaimsAdapter
	late generation.ArtifactClaim
}

func (a lateFormatAdapter) Observe(_ context.Context, request generation.ObserveRequest) (generation.Observation, error) {
	return generation.Observation{Phase: generation.UpstreamCompleted, Job: &request.Job, Progress: 100, Artifacts: []generation.ArtifactClaim{a.late}}, nil
}

func TestOversizedConversionIsDownloadedOnce1395(t *testing.T) {
	t.Parallel()
	body := validGLB("converted")
	converted := generation.ArtifactClaim{ID: "converted", Role: "converted_model", Variant: "converted.gltf", Locator: "https://assets.example.test/converted.glb", MediaType: "model/gltf-binary"}
	for _, late := range []bool{false, true} {
		adapter := lateFormatAdapter{late: converted, declaredClaimsAdapter: newDeclaredClaimsAdapter(body, func(attempt generation.AttemptID) []generation.ArtifactClaim {
			claims := []generation.ArtifactClaim{{ID: string(attempt) + ":model", Role: "model", Locator: gltfLocator(attempt), MediaType: "model/gltf-binary"}}
			if !late {
				claims = append(claims, converted)
			}
			return claims
		})}
		offering := narrowSlotOffering(int64(len(body)) - 1)
		none := 0
		offering.Outputs[1].Delivery, offering.Outputs[1].Minimum = "background", &none
		offering.PostSuccess = &generation.PostSuccessPolicy{Observe: true, IntervalSeconds: 5, DeadlineSeconds: 7200}
		task, _ := runDeclaredTask(t, adapter, offering, 6)
		slot := task.Resources["converted_model|converted.gltf|"]
		if task.State != generation.TaskSucceeded || slot.State != generation.ResourceFailed || !task.NextActionAt.IsZero() {
			t.Fatalf("late=%v state=%s slot=%+v next=%v", late, task.State, slot, task.NextActionAt)
		}
		if got := adapter.downloads(converted.Locator); got != 1 {
			t.Fatalf("late=%v: the oversized conversion was downloaded %d times", late, got)
		}
	}
}

// A declared slot of an observed Offering ends as failed, not ready.
func TestSkippedSlotOfAnObservedOfferingIsFailed1395(t *testing.T) {
	t.Parallel()
	body := validGLB("observed")
	adapter := newDeclaredClaimsAdapter(body, gltfSlots("a-model", "z-convert", "converted"))
	offering := narrowSlotOffering(int64(len(body)) - 1)
	offering.Outputs[1].OnOversize = "skip"
	offering.PostSuccess = &generation.PostSuccessPolicy{Observe: true, IntervalSeconds: 5, DeadlineSeconds: 7200}
	task, _ := runDeclaredTask(t, adapter, offering, 0)
	if slot := task.Resources["converted_model|converted.gltf|"]; task.State != generation.TaskSucceeded || slot.State != generation.ResourceFailed {
		t.Fatalf("state=%s slot=%+v", task.State, slot)
	}
}
