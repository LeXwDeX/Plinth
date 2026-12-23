package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
)

// #1363: the format list of another person's task says how far every format
// is, without the owner's plan behind it. The owner reads it all.
func TestModelFormatsKeepThePlanToTheOwner1363(t *testing.T) {
	t.Parallel()
	module, handler, _, _ := newHTTPHarnessWithCatalogOverride(t, []string{"admin"}, nil, nil, nil, nil, catalogtest.LoadDefaultWithTripoConversion(t))
	task := createSucceededTripoModelTask(t, module, "owner-a")
	base := "/api/v1/tasks/" + string(task.ID) + "/formats"
	if started := modelDeliveryRequest(handler, http.MethodPost, base+"/complete", "owner-a"); started.Code != http.StatusAccepted {
		t.Fatalf("complete = %d %s", started.Code, started.Body)
	}
	read := func(reader string) string {
		response := modelDeliveryRequest(handler, http.MethodGet, base, reader)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"state":`) {
			t.Fatalf("%s: %d %s", reader, response.Code, response.Body)
		}
		return response.Body.String()
	}
	if owner := read("owner-a"); !strings.Contains(owner, `"plan_id"`) || strings.Contains(owner, "OwnerID") {
		t.Fatalf("owner: %s", owner)
	}
	other := read("administrator")
	for _, field := range []string{"plan_id", "plan_version", "result_task_id", "charged_credits", "charged_amount"} {
		if strings.Contains(other, `"`+field+`"`) {
			t.Errorf("another reader sees %s: %s", field, other)
		}
	}
}
