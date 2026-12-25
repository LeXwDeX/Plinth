package tripov3

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// steppedClock is a fake clock the test moves by hand.
type steppedClock struct{ offset atomic.Int64 }

func (c *steppedClock) Now() time.Time {
	return time.Date(2030, time.March, 3, 10, 0, 0, 0, time.UTC).Add(time.Duration(c.offset.Load()))
}

func (c *steppedClock) Advance(d time.Duration) { c.offset.Add(int64(d)) }

func (f *fixture) wantPoolFull(when string) {
	f.t.Helper()
	status, header, body := f.do(http.MethodPost, "/generation/text-to-model", key, textBody())
	if status != http.StatusTooManyRequests || header.Get("Retry-After") == "" || field(f.t, body, "code").(float64) != 2000 {
		f.t.Fatalf("creation %s = %d %v, want 429 code 2000 with Retry-After", when, status, body)
	}
}

// #1436: the platform stops polling a task the user cancelled. Ten accepted v3.1
// jobs nobody polls hold the H pool while they would still be running, and leave
// it, and the frozen credits, once their time is over.
func TestAbandonedJobsLeaveThePool1436(t *testing.T) {
	clock := &steppedClock{}
	f := newFixture(t, fakeupstream.Config{Now: clock.Now})
	frozen := func() float64 {
		_, _, body := f.do(http.MethodGet, "/account/balance", key, nil)
		return field(t, body, "data", "frozen").(float64)
	}
	ids := make([]string, 0, 10)
	for range 10 {
		ids = append(ids, f.create("/generation/text-to-model", textBody(), key))
	}
	// One of them was polled before it was cancelled: its time runs from that poll.
	clock.Advance(time.Minute)
	f.do(http.MethodGet, "/tasks/"+ids[0], key, nil)
	clock.Advance(abandonedAfter - time.Minute - time.Second)
	f.wantPoolFull("before the jobs' time is over")
	if frozen() == 0 {
		t.Fatal("no credits are frozen while the jobs run")
	}

	clock.Advance(time.Second)
	for range 9 {
		f.create("/generation/text-to-model", textBody(), key)
	}
	f.wantPoolFull("while the job polled last still runs")
	clock.Advance(time.Minute)
	f.create("/generation/text-to-model", textBody(), key)
	clock.Advance(abandonedAfter)
	if got := frozen(); got != 0 {
		t.Fatalf("frozen after every abandoned job ended = %v, want 0", got)
	}
}

// #1436: a job that is polled keeps its place for as long as its running polls
// last, and answers the same sequence however much time passes between polls.
func TestPolledJobsKeepTheirPlaceAndSequence1436(t *testing.T) {
	clock := &steppedClock{}
	f := newFixture(t, fakeupstream.Config{Now: clock.Now, RunningPolls: 4, AccountConcurrencyLimit: 1})
	id := f.create("/generation/text-to-model", textBody(), key)
	for _, want := range []string{"queued", "running", "running", "running", "running"} {
		clock.Advance(abandonedAfter - time.Second)
		_, _, body := f.do(http.MethodGet, "/tasks/"+id, key, nil)
		if got := field(t, body, "data", "status"); got != want {
			t.Fatalf("status = %v, want %s", got, want)
		}
		f.wantPoolFull("beside a polled job")
	}
	// Left alone past its time and then asked again: the sequence goes on.
	clock.Advance(10 * abandonedAfter)
	_, _, body := f.do(http.MethodGet, "/tasks/"+id, key, nil)
	if got := field(t, body, "data", "status"); got != "success" {
		t.Fatalf("late poll = %v, want success", got)
	}
}

// Drift: the register states the pools and the release time the fake runs with.
func TestRegisterStatesTheConcurrencyPools1436(t *testing.T) {
	raw, err := os.ReadFile("../../register/register.json")
	if err != nil {
		t.Fatal(err)
	}
	var register struct {
		Entries []struct{ ID, Status, Behavior string } `json:"entries"`
	}
	if err := json.Unmarshal(raw, &register); err != nil {
		t.Fatal(err)
	}
	for _, entry := range register.Entries {
		if entry.ID != "tripo-v3/rate-limit-concurrency" {
			continue
		}
		if entry.Status != "constructed" {
			t.Errorf("status = %s, want constructed: no real sample shows the pools", entry.Status)
		}
		for _, want := range []string{
			fmt.Sprintf("H %d / P %d、图像 %d、动画 %d、模型处理 %d、网格 %d",
				categoryConcurrency[categoryGenerationH], categoryConcurrency[categoryGenerationP], categoryConcurrency[categoryImage],
				categoryConcurrency[categoryAnimation], categoryConcurrency[categoryModelProcessing], categoryConcurrency[categoryMeshOperations]),
			fmt.Sprintf("连续 %d 秒没有被轮询", int(abandonedAfter/time.Second)),
		} {
			if !strings.Contains(entry.Behavior, want) {
				t.Errorf("the register's behavior does not say %q: %s", want, entry.Behavior)
			}
		}
		return
	}
	t.Fatal("the register has no tripo-v3/rate-limit-concurrency entry")
}
