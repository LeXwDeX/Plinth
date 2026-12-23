package catalog_test

import (
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// timeoutIsThePersons are the Meshy steps that do not resend a timed-out job
// (#1357): the refund of such a job was never checked against the account.
var timeoutIsThePersons = []schema.OfferingID{
	"meshy/nano-banana-2/text-to-image", "meshy/nano-banana-2/image-to-image",
	"meshy/nano-banana-pro/text-to-image", "meshy/nano-banana-pro/image-to-image",
	"meshy/processing/remesh", "meshy/processing/retexture", "meshy/processing/rigging", "meshy/processing/animation",
}

// #1212, #1213: which failure classes the system resends by itself. A class is
// listed only when every retryable failure of that class at that provider is
// known not to have been accepted or not to be charged:
//   - transport: the create never got a connection (httpjson), or only a free
//     step before it failed;
//   - timed_out at Meshy: a task that ended with task_error.type timeout is
//     refunded (errors page), except on the 8 steps of timeoutIsThePersons; at
//     Tripo: only the free file upload can end so;
//   - the synchronous picture providers list neither upstream_unavailable nor
//     timed_out: whether such an answer was billed is not documented.
func TestRetryClassesListOnlyProvenUnbilledFailures(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]schema.FailureClass{
		"openai-images.v1":               {schema.FailureRateLimited, schema.FailureTransport},
		"gemini-generate-content.v1beta": {schema.FailureRateLimited, schema.FailureTransport},
		"jimeng-images.v1":               {schema.FailureRateLimited, schema.FailureTransport},
		"meshy.v2":                       {schema.FailureRateLimited, schema.FailureUpstreamUnavailable, schema.FailureTimedOut, schema.FailureTransport},
		"tripo.v3":                       {schema.FailureRateLimited, schema.FailureUpstreamUnavailable, schema.FailureTimedOut, schema.FailureTransport},
		"hyper3d.rodin.v1":               {schema.FailureRateLimited, schema.FailureUpstreamUnavailable, schema.FailureTransport},
		"matting.v1":                     {schema.FailureTransport},
	}
	seen, found := map[string]bool{}, 0
	for _, offering := range product.List("") {
		classes, upstream := want[offering.AdapterKey]
		if !upstream || offering.Retry.MaxAttempts == 1 && len(offering.Retry.Retryable) == 0 && offering.AdapterKey == "meshy.v2" {
			continue // local tools; the Creative Lab steps never resend
		}
		seen[offering.AdapterKey] = true
		if slices.Contains(timeoutIsThePersons, offering.ID) {
			found++
			classes = slices.DeleteFunc(slices.Clone(classes), func(class schema.FailureClass) bool { return class == schema.FailureTimedOut })
		}
		got := slices.Sorted(slices.Values(offering.Retry.Retryable))
		if sorted := slices.Sorted(slices.Values(classes)); !slices.Equal(got, sorted) {
			t.Errorf("%s retryable = %v, want %v", offering.ID, got, sorted)
		}
		if !offering.Retry.Allows(schema.FailureTransport, 2) {
			t.Errorf("%s does not resend a create that was never sent", offering.ID)
		}
	}
	if len(seen) != len(want) || found != len(timeoutIsThePersons) {
		t.Fatalf("adapters covered = %v, want %d; steps without timed_out = %d", seen, len(want), found)
	}
}

// #1212: an answer whose charge is not documented must not say the system may
// resend it, or the retry card leaves out that it may be charged again.
func TestUnprovenChargeCodesAreNotDeclaredRetryable(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string][]string{
		"gemini-native": {"no_image", "malformed_response"},
		"jimeng-images": {"ContentSecurityDetectionError"},
	}
	checked := 0
	for _, connection := range product.Application().Runtime.ProviderConnections {
		for _, code := range codes[connection.ID] {
			checked++
			rule, ok := connection.ErrorMapping.UpstreamCodeMap[code]
			if !ok || rule.Class != string(schema.FailureUpstreamUnavailable) || rule.Retryable {
				t.Errorf("%s %s = %+v (declared %v), want upstream_unavailable, not retryable", connection.ID, code, rule, ok)
			}
		}
	}
	if checked != 3 {
		t.Fatalf("checked %d codes, want 3", checked)
	}
}
