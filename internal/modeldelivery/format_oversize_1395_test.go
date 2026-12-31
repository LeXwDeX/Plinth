package modeldelivery

import (
	"context"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// oversized1395 is a finished Meshy task without its 3MF and USDZ: skipped for
// their size when code names a notice, simply missing otherwise.
func oversized1395(f *fixture, code string) generation.Task {
	var specs []assetSpec
	for _, variant := range []string{"glb", "obj", "fbx", "stl"} {
		specs = append(specs, assetSpec{role: modelRole, variant: variant, mediaType: storedMediaType1395(variant)})
	}
	task := f.addTask("meshy-task", "owner", "meshy", generation.TextTo3D, specs...)
	if code != "" {
		task.Notices = []generation.TaskNotice{{Code: code, LimitBytes: 150000000, Formats: []string{"3mf", "usdz"}}}
		f.tasks[task.ID] = task
	}
	return task
}

func storedMediaType1395(variant string) string {
	if variant == "glb" {
		return "model/gltf-binary"
	}
	return "application/octet-stream"
}

// #1395: the platform never pays to convert a format it skipped for its size.
func TestAutoCompletionDoesNotConvertASkippedFormat1395(t *testing.T) {
	for _, code := range []string{"", "formats_oversize", "formats_source_oversize"} {
		noticed := code != ""
		f := newAutoFixture(t)
		task := oversized1395(f.fixture, code)
		f.candidate(task)
		for range 4 {
			f.reconcile(t)
			for id, plan := range f.store.plans {
				plan.State = processing.Succeeded
				f.store.plans[id] = plan
			}
			f.pass()
		}
		record := f.recordOf(t, task.ID)
		if paid := f.convertPlans(t, task.ID); (paid == 0) != noticed || (record.PaidRuns == 0) != noticed {
			t.Fatalf("noticed=%v: %d paid plans, record %+v", noticed, paid, record)
		}
		if noticed && len(record.PaidNative) != 0 {
			t.Fatalf("spent %+v", record.PaidNative)
		}
	}
}

func TestCoverageShowsASkippedFormatAsTooLarge1395(t *testing.T) {
	for _, code := range []string{"formats_oversize", "formats_source_oversize"} {
		t.Run(code, func(t *testing.T) { coverageShowsASkippedFormat1395(t, code) })
	}
}

func coverageShowsASkippedFormat1395(t *testing.T, code string) {
	f := newFixture(t)
	oversized1395(f, code)
	coverage, err := f.service.Coverage(context.Background(), generation.OwnTasks("owner"), "meshy-task")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, format := range coverage.Formats {
		if format.ID != "3mf" && format.ID != "usdz" {
			continue
		}
		seen++
		if format.Status != StatusUnavailable || format.Reason != "format_oversize" || !strings.Contains(format.ReasonText, "文件过大") || format.Conversion != nil {
			t.Fatalf("%s = %+v", format.ID, format)
		}
	}
	if seen != 2 {
		t.Fatalf("formats = %+v", coverage.Formats)
	}
	for _, step := range coverage.Steps {
		if step.OfferingID == meshyConvert {
			t.Fatalf("a conversion is offered: %+v", step)
		}
	}
	// A person's own request for the format plans nothing either.
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "3mf"); err == nil && len(f.store.plans) != 0 {
		t.Fatalf("plans = %+v", f.store.plans)
	}
	for _, plan := range f.store.plans {
		if plan.Steps[0].OfferingID == meshyConvert {
			t.Fatalf("plan = %+v", plan)
		}
	}
}
