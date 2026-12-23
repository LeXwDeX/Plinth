package tripo_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/tripo"
)

// #1215: the Adapter states that a failed job may be sent again only for the
// failed status word, a code declared retryable, and a task that does not say
// it was charged. Retryable stays false in every case.
func TestFailedTaskStatesWhetherItsJobMayBeSentAgain(t *testing.T) {
	for name, test := range map[string]struct {
		status string
		extra  map[string]any
		want   bool
	}{
		"1000":               {"failed", map[string]any{"error_code": 1000}, true},
		"1001":               {"failed", map[string]any{"error_code": 1001}, true},
		"1001, null credits": {"failed", map[string]any{"error_code": 1001, "credits_consumed": nil}, true},
		"1001, zero credits": {"failed", map[string]any{"error_code": 1001, "credits_consumed": 0}, true},
		"1001, charged":      {"failed", map[string]any{"error_code": 1001, "credits_consumed": 20}, false},
		"1001, odd credits":  {"failed", map[string]any{"error_code": 1001, "credits_consumed": "x"}, false},
		"parameter code":     {"failed", map[string]any{"error_code": 1004}, false},
		"content code":       {"failed", map[string]any{"error_code": 2008}, false},
		"no code":            {"failed", nil, false},
		"banned":             {"banned", map[string]any{"error_code": 1001}, false},
		"expired":            {"expired", map[string]any{"error_code": 1001}, false},
	} {
		t.Run(name, func(t *testing.T) {
			body := map[string]any{"task_id": "uuid-1", "status": test.status, "progress": 100, "output": map[string]any{}}
			for key, value := range test.extra {
				body[key] = value
			}
			failure := observeFailedTask(t, body, `{"prompt":"ship"}`).Failure
			if failure == nil || failure.JobResendable != test.want || failure.Retryable {
				t.Fatalf("failure = %#v, want resendable %v", failure, test.want)
			}
		})
	}
}

// #1215: conversion children read the same declaration: its private budget is
// how often a failed child is sent again, zero never.
func TestConvertChildFollowsTheDeclaredPrivateBudget(t *testing.T) {
	for _, budget := range []int{0, 2} {
		upstream := newExportFixture(t)
		upstream.set(func(f *exportFixture) {
			f.failFormats["GLTF"] = true
			f.runningPolls = 0
		})
		errorMapping, statusMapping := declaredTripoMappings(t)
		mapping, policy := *errorMapping, *errorMapping.FailedTaskRetry
		policy.PrivateMaxRetries = budget
		mapping.FailedTaskRetry = &policy
		adapter, err := tripo.New(tripo.Config{BaseURL: upstream.server.URL, APIKey: "tripo-key", HTTPClient: upstream.server.Client(),
			AllowHTTPAssets: true, ErrorMapping: &mapping, StatusMapping: statusMapping})
		if err != nil {
			t.Fatal(err)
		}
		permit := &conversionPermit{}
		request := fullFormatRequest(t)
		ctx := generation.WithDispatchCheckpointer(context.Background(), permit)
		for range 60 {
			observation, err := adapter.Observe(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			permit.settle(t, observation)
			request.Opaque = observation.Opaque
			if status, _ := conversionStatus(t, observation.Opaque, "GLTF"); status == "failed" {
				break
			}
		}
		posts, _, _ := upstream.snapshot()
		sent := 0
		for _, format := range posts {
			if format == "GLTF" {
				sent++
			}
		}
		if status, _ := conversionStatus(t, request.Opaque, "GLTF"); status != "failed" || sent != budget+1 {
			t.Fatalf("budget %d: GLTF = %s after %d children, want failed after %d", budget, status, sent, budget+1)
		}
	}
}

// #1215: once a format conversion was sent from a base, a base that then reads
// failed with a transient code is not sent again: its paid children would be
// bought twice. Before any conversion it is.
func TestBaseWithDispatchedConversionsIsNotSentAgain(t *testing.T) {
	for _, converted := range []bool{false, true} {
		var failed atomic.Bool
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data := map[string]any{"task_id": "base", "status": "success", "progress": 100,
				"output": map[string]any{"model_url": "http://" + r.Host + "/base.glb"}}
			switch {
			case r.Method == http.MethodPost:
				data = map[string]any{"task_id": "child"}
			case failed.Load():
				data = map[string]any{"task_id": "base", "status": "failed", "progress": 100, "output": map[string]any{}, "error_code": 1001}
			}
			writeJSON(w, map[string]any{"code": 0, "data": data})
		}))
		t.Cleanup(upstream.Close)
		adapter, permit, request := newAdapter(t, upstream), &conversionPermit{}, fullFormatRequest(t)
		ctx := generation.WithDispatchCheckpointer(context.Background(), permit)
		if converted {
			observation, err := adapter.Observe(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			permit.settle(t, observation)
			request.Opaque = observation.Opaque
			if status, _ := conversionStatus(t, request.Opaque, "GLTF"); status != "submitted" {
				t.Fatalf("GLTF = %q, want it sent", status)
			}
		}
		failed.Store(true)
		observation, err := adapter.Observe(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		if observation.Failure == nil || observation.Failure.UpstreamCode != "1001" || observation.Failure.JobResendable == converted {
			t.Fatalf("converted %v: failure = %#v", converted, observation.Failure)
		}
	}
}

// #1215: a custom Catalog from before failed_task_retry keeps what it had: the
// public job is never sent again, a failed convert child still 5 times.
func TestCatalogWithoutTheRetryDeclarationKeepsTheOldBehavior(t *testing.T) {
	upstream := newExportFixture(t)
	upstream.set(func(f *exportFixture) {
		f.failFormats["GLTF"] = true
		f.runningPolls = 0
	})
	errorMapping, statusMapping := declaredTripoMappings(t)
	mapping := *errorMapping
	mapping.FailedTaskRetry = nil
	adapter, err := tripo.New(tripo.Config{BaseURL: upstream.server.URL, APIKey: "tripo-key", HTTPClient: upstream.server.Client(),
		AllowHTTPAssets: true, ErrorMapping: &mapping, StatusMapping: statusMapping})
	if err != nil {
		t.Fatal(err)
	}
	permit, request := &conversionPermit{}, fullFormatRequest(t)
	ctx := generation.WithDispatchCheckpointer(context.Background(), permit)
	var waits []time.Duration
	var observation generation.Observation
	for range 60 {
		if observation, err = adapter.Observe(ctx, request); err != nil {
			t.Fatal(err)
		}
		permit.settle(t, observation)
		request.Opaque = observation.Opaque
		if observation.Phase != generation.UpstreamRunning {
			break
		}
		if status, _ := conversionStatus(t, request.Opaque, "GLTF"); status == "retry_pending" {
			waits = append(waits, observation.PollAfter)
		}
	}
	posts, _, _ := upstream.snapshot()
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	if observation.Phase != generation.UpstreamFailed || observation.Failure.JobResendable || len(posts) != 6 || !slices.Equal(waits, want) {
		t.Fatalf("phase = %s failure = %+v children = %v waits = %v", observation.Phase, observation.Failure, posts, waits)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"task_id": "base", "status": "failed", "error_code": 1001}})
	}))
	t.Cleanup(failing.Close)
	adapter, err = tripo.New(tripo.Config{BaseURL: failing.URL, APIKey: "tripo-key", HTTPClient: failing.Client(),
		AllowHTTPAssets: true, ErrorMapping: &mapping, StatusMapping: statusMapping})
	if err != nil {
		t.Fatal(err)
	}
	if observation, err = adapter.Observe(ctx, fullFormatRequest(t)); err != nil || observation.Failure == nil || observation.Failure.JobResendable {
		t.Fatalf("observation = %+v err = %v, want a failure that is not sent again", observation, err)
	}
}
