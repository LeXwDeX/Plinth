package tripo_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #626: the uploaded-GLB conversion is priced natively (a flat tripo.credit 5)
// and carries no legacy cost declaration. A task frozen before that still carries
// the cost declaration (uploadedConversionOffering) and runs the same wire.
func TestUploadedConversionRunsOnANativePriceWithoutALegacyCost626(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("tripo/format-conversion/uploaded-glb-to-stl")
	if !ok || offering.NativePricing == nil || offering.Cost != nil {
		t.Fatalf("default offering = %+v", offering)
	}
	f := uploadedConversionFixtureFor(t, offering, "")
	prepared, err := f.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), &recordingCheckpointer{}), f.request)
	if err != nil || f.uploads.Load() != 1 {
		t.Fatalf("upload failed: %v", err)
	}
	accepted, err := uploadedResume(t, f, prepared.Opaque, &recordingCheckpointer{})
	if err != nil || accepted.Job == nil || f.converts.Load() != 1 {
		t.Fatalf("conversion not accepted: %#v %v", accepted, err)
	}
	if f.body["format"] != "STL" || len(f.body) != 2 {
		t.Fatalf("conversion body = %#v", f.body)
	}
}

// An Offering that declares neither a native price nor a legacy cost is
// refused before any byte is read or sent (fail closed: the amount is unknown).
func TestUploadedConversionWithoutAnyPriceDeclarationSendsNothing626(t *testing.T) {
	offering := uploadedConversionOffering()
	offering.Cost = nil
	f := uploadedConversionFixtureFor(t, offering, "")
	cp := &recordingCheckpointer{}
	if _, err := f.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), cp), f.request); err == nil {
		t.Fatal("an unpriced conversion was accepted")
	}
	if f.inputs.opens.Load() != 0 || f.uploads.Load() != 0 || f.converts.Load() != 0 || cp.count() != 0 {
		t.Fatal("an unpriced conversion read or sent the source")
	}
}

// A different format on a natively priced Offering is still rejected: the fixed
// select, not the legacy cost declaration, pins STL.
func TestUploadedConversionNativePriceStillPinsTheFixedFormat626(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("tripo/format-conversion/uploaded-glb-to-stl")
	if !ok || offering.NativePricing == nil {
		t.Fatalf("default offering = %+v", offering)
	}
	f := uploadedConversionFixtureFor(t, offering, "")
	f.request.Input = json.RawMessage(`{"source_asset":"owned-upload","format":"obj"}`)
	cp := &recordingCheckpointer{}
	if _, err := f.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), cp), f.request); err == nil ||
		f.inputs.opens.Load() != 0 || f.uploads.Load() != 0 || f.converts.Load() != 0 || cp.count() != 0 {
		t.Fatalf("a non-STL request was dispatched (%v)", err)
	}
}

// The fixed format must also be among the select's declared options, as the
// legacy planner required (conversionFormatDeclared); otherwise nothing is sent.
func TestUploadedConversionNativePriceRequiresADeclaredOption626(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("tripo/format-conversion/uploaded-glb-to-stl")
	if !ok || offering.NativePricing == nil {
		t.Fatalf("default offering = %+v", offering)
	}
	parameters := append([]generation.Parameter(nil), offering.Parameters...)
	for i := range parameters {
		if parameters[i].Name == "format" {
			parameters[i].Options = nil
		}
	}
	offering.Parameters = parameters
	f := uploadedConversionFixtureFor(t, offering, "")
	cp := &recordingCheckpointer{}
	if _, err := f.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), cp), f.request); err == nil ||
		f.inputs.opens.Load() != 0 || f.uploads.Load() != 0 || f.converts.Load() != 0 || cp.count() != 0 {
		t.Fatalf("a format outside the declared options was dispatched (%v)", err)
	}
	var provider *generation.ProviderError
	if _, err := f.adapter.Start(context.Background(), f.request); !errors.As(err, &provider) || provider.Failure == nil ||
		provider.Failure.Class != generation.FailureRejected || provider.Failure.Retryable {
		t.Fatalf("err = %v, want the legacy planner's non-retryable rejection", err)
	}
}
