package generationtool_test

import (
	"context"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1345 item 26: a canceled format conversion that may have been charged is held
// for a person like a failed one, whatever the approval mode; one that proves
// it was not charged, and a canceled generation, are not.
func TestCanceledConversionThatMayBeChargedWaitsForAPerson1398(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	canceled := func(capability generation.Capability, metered bool) generation.Task {
		task := unstoredTask("task_old", string(capability), past)
		task.State, task.Failure = generation.TaskCanceled, nil
		task.Offering.CreditsMetered, task.Offering.Domain = metered, generation.DomainProcessing
		return task
	}
	later := canceled(schema.FormatConversion, true)
	later.ID, later.State, later.CreatedAt = "task_later", generation.TaskSucceeded, past.Add(time.Minute)
	convert := []generation.Capability{schema.FormatConversion}
	for name, tc := range map[string]struct {
		charge generation.CanceledCharge
		tasks  []generation.Task
		kinds  []generation.Capability
		held   bool
	}{
		"may be charged":       {generation.CanceledMayBeCharged, []generation.Task{canceled(schema.FormatConversion, true)}, convert, true},
		"charged":              {generation.CanceledCharged, []generation.Task{canceled(schema.FormatConversion, true)}, convert, true},
		"not charged":          {generation.CanceledUncharged, []generation.Task{canceled(schema.FormatConversion, true)}, convert, false},
		"free route":           {generation.CanceledMayBeCharged, []generation.Task{canceled(schema.FormatConversion, false)}, convert, false},
		"answered since":       {generation.CanceledMayBeCharged, []generation.Task{canceled(schema.FormatConversion, true), later}, convert, false},
		"a canceled 3D result": {generation.CanceledMayBeCharged, []generation.Task{canceled("text-to-3d", true)}, []generation.Capability{"text-to-3d"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			tasks := &sessionTasks{tasks: tc.tasks, canceled: map[generation.TaskID]generation.CanceledCharge{"task_old": tc.charge}}
			got, err := generationtool.UnstoredChargedTasks(context.Background(), tasks, product.Application().Chat, "owner-a", "session-a", tc.kinds)
			if err != nil || (len(got) == 1 && got[0] == "task_old") != tc.held || len(got) > 1 {
				t.Fatalf("held = %v, %v; want %v", got, err, tc.held)
			}
			if tc.held && !generationtool.ChargeUnconfirmed(context.Background(), tasks, "owner-a", got[0]) {
				t.Fatal("the card says that the provider finished it")
			}
		})
	}
}

// A paid conversion that succeeded without saving a file it was asked for was
// charged: the Agent does not pay for the format again without a person.
func TestFinishedConversionWithoutItsFileWaitsForAPerson1398(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	run := func(state generation.ResourceStateCode, metered bool) generation.Task {
		task := unstoredTask("task_old", string(schema.FormatConversion), past)
		task.State, task.Failure = generation.TaskSucceeded, nil
		task.Offering.CreditsMetered, task.Offering.Domain = metered, generation.DomainProcessing
		task.Resources = map[string]generation.ResourceState{"model|fbx|": {State: generation.ResourceReady}, "model|usdz|": {State: state}}
		// The file was given up ten minutes after the Task had succeeded.
		task.UpdatedAt = past.Add(10 * time.Minute)
		return task
	}
	// #1358: another format of the same Task was saved later, which moved UpdatedAt.
	moved := run(generation.ResourceFailed, true)
	moved.Resources["model|usdz|"] = generation.ResourceState{State: generation.ResourceFailed, SettledAt: past.Add(2 * time.Minute)}
	moved.Resources["model|fbx|"] = generation.ResourceState{State: generation.ResourceReady, SettledAt: past.Add(10 * time.Minute)}
	later := func(after time.Duration) generation.Task {
		task := run(generation.ResourceReady, true)
		task.ID, task.CreatedAt = "task_later", past.Add(after)
		return task
	}
	for name, tc := range map[string]struct {
		tasks []generation.Task
		held  bool
	}{
		"failed":                                 {[]generation.Task{run(generation.ResourceFailed, true)}, true},
		"out of time":                            {[]generation.Task{run(generation.ResourceIncomplete, true)}, true},
		"still saving":                           {[]generation.Task{run(generation.ResourcePending, true)}, false},
		"saved":                                  {[]generation.Task{run(generation.ResourceReady, true)}, false},
		"free route":                             {[]generation.Task{run(generation.ResourceFailed, false)}, false},
		"answered since":                         {[]generation.Task{run(generation.ResourceFailed, true), later(20 * time.Minute)}, false},
		"answered before another file was saved": {[]generation.Task{moved, later(5 * time.Minute)}, false},
		"other run before the file was given up": {[]generation.Task{moved, later(time.Minute)}, true},
		"other run before that":                  {[]generation.Task{run(generation.ResourceFailed, true), later(5 * time.Minute)}, true},
	} {
		t.Run(name, func(t *testing.T) {
			tasks := &sessionTasks{tasks: tc.tasks}
			got, err := generationtool.UnstoredChargedTasks(context.Background(), tasks, product.Application().Chat, "owner-a", "session-a", []generation.Capability{schema.FormatConversion})
			if err != nil || (len(got) == 1 && got[0] == "task_old") != tc.held || len(got) > 1 {
				t.Fatalf("held = %v, %v; want %v", got, err, tc.held)
			}
			if tc.held && generationtool.ChargeUnconfirmed(context.Background(), tasks, "owner-a", got[0]) {
				t.Fatal("the card says that the charge is not confirmed")
			}
		})
	}
}
