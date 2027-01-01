package generationtool_test

import (
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// timedOutStep is a paid step of the capability that ran out of time an hour
// ago; laterStep is another step of the session made after it.
func timedOutStep(capability generation.Capability) generation.Task {
	task := uncertainTask("task_old", string(capability), generation.FailureTimedOut, time.Now().Add(-time.Hour))
	task.Offering.Domain = generation.DomainProcessing
	return task
}

// canceledStep is a conversion the person canceled after its submission.
func canceledStep() generation.Task {
	task := timedOutStep(generation.FormatConversion)
	task.State, task.Failure = generation.TaskCanceled, nil
	return task
}

func laterStep(capability generation.Capability, metered bool) generation.Task {
	return generation.Task{ID: "task_later", OwnerID: "owner-a", SessionID: "session-a", Capability: capability,
		State: generation.TaskSucceeded, CreatedAt: time.Now().Add(-time.Minute),
		Offering: generation.Offering{ID: "fake/later", Domain: generation.DomainProcessing, CreditsMetered: metered}}
}

const (
	remeshCall  = `{"step":"remesh","source_task_id":"model-1","target_polycount":20000}`
	rigCall     = `{"step":"rigging","source_task_id":"model-1"}`
	splitCall   = `{"step":"model-split","source_task_id":"model-1","mode":"primitive"}`
	fbxCall     = `{"source_task_id":"model-1","format":"fbx"}`
	printCall   = `{"step":"analyze-printability","source_task_id":"model-1"}`
	gltfCall    = `{"source_task_id":"model-1","format":"gltf"}`
	conversion  = generation.FormatConversion
	doubleSpend = "可能已经执行并扣费"
)

// #1321: the processing tools hold many unrelated steps, so a processing step
// repeats only a step of its own capability: another one is neither held nor
// takes the hold away, and a step that bills nothing never waits on it.
func TestRechargeGuardCountsAProcessingStepByItsOwnCapability(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, tool, call string
		tasks            []generation.Task
		held             bool
	}{
		{"remesh again", "process_model", remeshCall, []generation.Task{timedOutStep(generation.Remesh)}, true},
		{"rigging", "process_model", rigCall, []generation.Task{timedOutStep(generation.Remesh)}, false},
		{"free split", "process_model", splitCall, []generation.Task{timedOutStep(generation.Remesh)}, false},
		{"remesh again after rigging", "process_model", remeshCall,
			[]generation.Task{timedOutStep(generation.Remesh), laterStep(generation.Rigging, true)}, true},
		{"remesh again after a free split", "process_model", remeshCall,
			[]generation.Task{timedOutStep(generation.Remesh), laterStep(generation.ModelSplit, false)}, true},
		{"remesh a person approved since", "process_model", remeshCall,
			[]generation.Task{timedOutStep(generation.Remesh), laterStep(generation.Remesh, true)}, false},
		{"zero-priced check of a metered provider again", "analyze_model", printCall,
			[]generation.Task{timedOutStep("analyze-printability")}, false},
		{"paid conversion again", "convert_model_format", fbxCall, []generation.Task{timedOutStep(conversion)}, true},
		{"free conversion", "convert_model_format", gltfCall, []generation.Task{timedOutStep(conversion)}, false},
		{"paid conversion again after a free one", "convert_model_format", fbxCall,
			[]generation.Task{timedOutStep(conversion), laterStep(conversion, false)}, true},
		{"paid conversion again after a canceled one", "convert_model_format", fbxCall, []generation.Task{canceledStep()}, true},
		{"free conversion after a canceled one", "convert_model_format", gltfCall, []generation.Task{canceledStep()}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, gateway := convertHarness(t, product)
			h.config.Gateway = gateway
			tasks := &sessionTasks{tasks: test.tasks, canceled: map[generation.TaskID]generation.CanceledCharge{"task_old": generation.CanceledMayBeCharged}}
			h.config.Tasks = tasks
			// The grant service decides again with its own guard, as the app wires it.
			h.config.Grants.Recharge =
				generationtool.RechargeGuard(tasks, h.app.Chat, h.gateway.product.Get)
			var err error
			if h.executor, err = generationtool.New(h.config); err != nil {
				t.Fatal(err)
			}
			result, _ := h.run(test.tool, test.call)
			if len(h.gateway.frozen) != 1 {
				t.Fatalf("the step was not prepared: %+v", result)
			}
			told := strings.Contains(result.AgentContent, doubleSpend) && strings.Contains(result.AgentContent, "task_old")
			if test.held != (h.gateway.submitCount == 0) || test.held != told {
				t.Fatalf("held = %v, submits = %d, answer = %s", test.held, h.gateway.submitCount, result.AgentContent)
			}
		})
	}
}

// A step of an Agent processing plan is judged the same way when its turn comes.
func TestRechargeGuardCountsAPlanStepByItsOwnCapability(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for _, test := range []struct {
		name  string
		steps string
		tasks []generation.Task
		held  bool
	}{
		{"remesh again", `{"capability":"remesh","parameters":{"target_polycount":20000}}`,
			[]generation.Task{timedOutStep(generation.Remesh), laterStep(generation.Rigging, true)}, true},
		{"rigging", `{"capability":"rigging","parameters":{}}`, []generation.Task{timedOutStep(generation.Remesh)}, false},
		{"free conversion", `{"capability":"format-conversion","offering_id":"local/generated-glb/to-gltf","parameters":{}}`,
			[]generation.Task{timedOutStep(conversion)}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newAgentPlanHarness(t, "auto", false)
			h.grants.Recharge = generationtool.RechargeGuard(&sessionTasks{tasks: test.tasks}, h.app.Chat,
				h.processingHarness.gateway.product.Get)
			_, plan := h.propose(`{"source_task_id":"model-1","steps":[` + test.steps + `]}`)
			for range 4 {
				h.tick()
			}
			if submitted := len(h.gateway.commands) == 1; submitted == test.held {
				t.Fatalf("held = %v, plan = %+v", test.held, h.get(plan.ID))
			}
		})
	}
}

// The generation tools keep counting all of a tool's capabilities: text to 3D
// after a failed image to 3D is still the same try again.
func TestRechargeGuardKeepsTheWholeGroupForGenerationTools(t *testing.T) {
	t.Parallel()
	tasks := &sessionTasks{tasks: []generation.Task{
		uncertainTask("task_old", "image-to-3d", generation.FailureTimedOut, time.Now().Add(-time.Hour))}}
	if _, _, recharge := runRechargeCase(t, "auto", "create_model_3d_from_image", "text-to-3d", tasks); recharge != "task_old" {
		t.Fatalf("recharge task = %q", recharge)
	}
}
