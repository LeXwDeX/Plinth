package localmodel

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelimport"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1103: a converter that panics on a person's file ends the import as the
// file's own, non-retryable "corrupt" refusal. A panic that escaped would be
// recovered by the scheduler without a state change and the idempotent import
// Offering would run the same file again at every lease expiry.
func TestImportConverterPanicIsACorruptRefusalNotAnEscape(t *testing.T) {
	format := modelimport.Format{ID: "boom", Convert: func(context.Context, []byte, modelinput.Policy, modelimport.Budget) (modelimport.Result, error) {
		var short []byte
		_ = short[:len(short)+1] // slice bounds out of range, as in #1103
		return modelimport.Result{Body: []byte("not reached")}, nil
	}}
	result, err := convertGuarded(context.Background(), "task-1103", format, []byte("x"), modelinput.Policy{}, modelimport.Budget{})
	if len(result.Body) != 0 {
		t.Fatalf("a panicking conversion returned bytes: %q", result.Body)
	}
	var refusal *modelimport.Refusal
	if !errors.As(err, &refusal) || refusal.Reason != "corrupt" {
		t.Fatalf("err = %v, want a corrupt refusal", err)
	}
	var failed *generation.ProviderError
	if !errors.As(importFailure(err), &failed) || failed.Failure == nil || failed.Failure.Retryable ||
		failed.Failure.Class != generation.FailureInvalidInput || failed.Failure.Reason != refusal.ReasonKey() {
		t.Fatalf("failure = %#v, want a non-retryable invalid-input failure with the corrupt message", failed)
	}
}

// The guard is transparent for a converter that does not panic.
func TestImportConverterResultAndRefusalPassThroughTheGuard(t *testing.T) {
	want := &modelimport.Refusal{Reason: "no_geometry"}
	format := modelimport.Format{Convert: func(context.Context, []byte, modelinput.Policy, modelimport.Budget) (modelimport.Result, error) {
		return modelimport.Result{}, want
	}}
	if _, err := convertGuarded(context.Background(), "task-1103", format, nil, modelinput.Policy{}, modelimport.Budget{}); err != want {
		t.Fatalf("err = %v, want the converter's own refusal", err)
	}
}
