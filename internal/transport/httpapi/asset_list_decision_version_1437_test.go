package httpapi_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// decisionVersionHarness turns automatic production on, so confirming a list
// starts its run, and proposes one list that another page then edits: the
// stored list is at version 1, a page that did not re-read shows version 0.
func decisionVersionHarness(t *testing.T) (*assetListHTTPHarness, string) {
	t.Helper()
	harness := newAssetListHTTPHarnessWith(t, func(application *catalog.ApplicationSchema) {
		application.AssetList.Execution.Enabled = true
	})
	list := harness.propose(t, "owner-a", harness.projectID, harness.sessionID, "Set", defaultListItem())
	edited := grantTestRequest(t, harness.handler, harness.cookie, http.MethodPut,
		assetListRoute(assetListItemRoute, harness.projectID, list.ID),
		`{"title":"Edited","expected_version":0,"items":[{"kind":"character","name":"Villain"}]}`, "")
	if edited.Code != http.StatusOK || decodeAssetListTestWire(t, edited).Version != 1 {
		t.Fatalf("edit = %d %s", edited.Code, edited.Body.String())
	}
	return harness, list.ID
}

func (harness *assetListHTTPHarness) decide(t *testing.T, listID, body string) *httptest.ResponseRecorder {
	t.Helper()
	return grantTestRequest(t, harness.handler, harness.cookie, http.MethodPut,
		assetListRoute(assetListDecisionRoute, harness.projectID, listID), body, "")
}

func (harness *assetListHTTPHarness) hasRun(t *testing.T, listID string) bool {
	t.Helper()
	run, err := harness.repository.AssetListRunRepository().GetRunByListID(context.Background(), "owner-a", listID)
	if err != nil && !errors.Is(err, assetlist.ErrNotFound) {
		t.Fatal(err)
	}
	if err == nil && run.Status != assetlist.RunRunning {
		t.Fatalf("run = %+v; want running", run)
	}
	return err == nil
}

func TestAssetListDecisionRefusesAStaleVersion1437(t *testing.T) {
	t.Parallel()
	for _, decision := range []string{"confirm", "reject", "replace"} {
		t.Run(decision, func(t *testing.T) {
			t.Parallel()
			harness, listID := decisionVersionHarness(t)
			stale := harness.decide(t, listID, `{"decision":"`+decision+`","expected_version":0}`)
			if stale.Code != http.StatusConflict || decodeAssetListTestProblem(t, stale).Code != "conflict" {
				t.Fatalf("stale = %d %s", stale.Code, stale.Body.String())
			}
			if list := harness.readAssetList(t, listID); list.Status != assetlist.StatusDraft || list.Version != 1 {
				t.Fatalf("list after a refused decision = %+v", list)
			}
			if harness.hasRun(t, listID) {
				t.Fatal("a refused decision started the list")
			}

			seen := harness.decide(t, listID, `{"decision":"`+decision+`","expected_version":1}`)
			if seen.Code != http.StatusOK {
				t.Fatalf("current version = %d %s", seen.Code, seen.Body.String())
			}
			if started := harness.hasRun(t, listID); started != (decision != "reject") {
				t.Fatalf("run started = %v", started)
			}
		})
	}
}

// A refused replace leaves the project's confirmed list alone.
func TestAssetListStaleReplaceKeepsTheConfirmedList1437(t *testing.T) {
	t.Parallel()
	harness := newAssetListHTTPHarness(t)
	first := harness.propose(t, "owner-a", harness.projectID, harness.sessionID, "First", defaultListItem())
	harness.confirmAssetList(t, first.ID)
	second := harness.propose(t, "owner-a", harness.projectID, harness.sessionID, "Second", defaultListItem())
	if response := harness.decide(t, second.ID, `{"decision":"replace","expected_version":4}`); response.Code != http.StatusConflict {
		t.Fatalf("stale replace = %d %s", response.Code, response.Body.String())
	}
	if status := harness.readAssetList(t, first.ID).Status; status != assetlist.StatusConfirmed {
		t.Fatalf("confirmed list = %s", status)
	}
}

func TestAssetListDecisionWithoutAVersionIsUnchanged1437(t *testing.T) {
	t.Parallel()
	harness, listID := decisionVersionHarness(t)
	for range 2 {
		if response := harness.decide(t, listID, `{"decision":"confirm"}`); response.Code != http.StatusOK {
			t.Fatalf("confirm = %d %s", response.Code, response.Body.String())
		}
	}
	if !harness.hasRun(t, listID) {
		t.Fatal("the confirmed list has no run")
	}
}

// The repetition of a decision carries the version from before it; a page that
// showed an older version is refused also when the list was confirmed since.
func TestAssetListRepeatedDecisionVersion1437(t *testing.T) {
	t.Parallel()
	harness, listID := decisionVersionHarness(t)
	for version, want := range map[int]int{-1: http.StatusBadRequest, 2: http.StatusConflict} {
		if response := harness.decide(t, listID,
			fmt.Sprintf(`{"decision":"confirm","expected_version":%d}`, version)); response.Code != want {
			t.Fatalf("version %d = %d %s; want %d", version, response.Code, response.Body.String(), want)
		}
	}
	for _, step := range []struct{ version, want int }{
		{1, http.StatusOK}, {1, http.StatusOK}, {2, http.StatusOK}, {0, http.StatusConflict},
	} {
		if response := harness.decide(t, listID,
			fmt.Sprintf(`{"decision":"confirm","expected_version":%d}`, step.version)); response.Code != step.want {
			t.Fatalf("version %d = %d %s; want %d", step.version, response.Code, response.Body.String(), step.want)
		}
	}
	if response := harness.decide(t, listID, `{"decision":"reject","expected_version":1}`); response.Code != http.StatusConflict {
		t.Fatalf("reject after confirm = %d %s", response.Code, response.Body.String())
	}
}

func TestAssetListConcurrentConfirmsStartOneRun1437(t *testing.T) {
	t.Parallel()
	harness, listID := decisionVersionHarness(t)
	const clicks = 2
	codes := make([]int, clicks)
	var group sync.WaitGroup
	for index := range clicks {
		group.Add(1)
		go func() {
			defer group.Done()
			codes[index] = harness.decide(t, listID, `{"decision":"confirm","expected_version":1}`).Code
		}()
	}
	group.Wait()
	for _, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("concurrent confirms = %v", codes)
		}
	}
	if list := harness.readAssetList(t, listID); list.Status != assetlist.StatusConfirmed || list.Version != 2 {
		t.Fatalf("list = %+v", list)
	}
	runs, err := harness.repository.AssetListRunRepository().RunsByStatus(context.Background(), assetlist.RunRunning)
	if err != nil || len(runs) != 1 || runs[0].ListID != listID {
		t.Fatalf("runs = %+v, %v; want one", runs, err)
	}
}
