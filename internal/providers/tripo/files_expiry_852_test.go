package tripo

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #852: the native processing and rig-check paths read the same task object as
// every other Tripo path, so a finished task whose files are gone (files_expired
// true, no output; #836) must come back as the completed-but-expired observation
// that the kernel ends with the Schema's text, not as a protocol error.

const expiredTaskBody = `{"code":0,"data":{"task_id":"task_processed","status":"success","progress":100,"files_expired":true,"files_expire_at":"2026-12-01T00:00:00Z"}}`

func TestNativeProcessingWithConversionsReportsExpiredResult(t *testing.T) {
	for _, capability := range []generation.Capability{generation.Rigging, generation.Retexture} {
		t.Run(string(capability), func(t *testing.T) {
			r := nativeDeliveryFixture(capability)
			var converts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				switch {
				case q.Method == "POST" && strings.HasSuffix(q.URL.Path, "models/convert"):
					converts.Add(1)
					io.WriteString(w, `{"code":0,"data":{"task_id":"child"}}`)
				case q.Method == "POST":
					io.WriteString(w, `{"code":0,"data":{"task_id":"task_processed"}}`)
				default:
					io.WriteString(w, expiredTaskBody)
				}
			}))
			defer server.Close()
			adapter := rigAdapter(t, server)
			ctx := generation.WithDispatchCheckpointer(context.Background(), &nativeDeliveryPermit{})
			accepted, err := adapter.Start(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			observed, err := adapter.Observe(ctx, rigObserve(r, accepted))
			if err != nil {
				t.Fatalf("an expired result is not a protocol error: %v", err)
			}
			if observed.Phase != generation.UpstreamCompleted || !observed.ResultExpired || len(observed.Artifacts) != 0 || observed.Failure != nil {
				t.Fatalf("observation = %#v", observed)
			}
			if n := converts.Load(); n != 0 {
				t.Fatalf("%d conversions started for files that are gone", n)
			}
		})
	}
}

func TestRigCheckReportsExpiredResult(t *testing.T) {
	request := rigCheckFixture()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			io.WriteString(w, `{"code":0,"data":{"task_id":"task_check"}}`)
			return
		}
		io.WriteString(w, strings.Replace(expiredTaskBody, "task_processed", "task_check", 1))
	}))
	defer server.Close()
	adapter := rigAdapter(t, server)
	accepted, err := adapter.Start(generation.WithDispatchCheckpointer(context.Background(), &rigCheckPermit{}), request)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := adapter.Observe(context.Background(), rigObserve(request, accepted))
	if err != nil {
		t.Fatalf("an expired rig check is not a protocol error: %v", err)
	}
	if observed.Phase != generation.UpstreamCompleted || !observed.ResultExpired || len(observed.Artifacts) != 0 || observed.Failure != nil {
		t.Fatalf("observation = %#v", observed)
	}
}

// A task still reporting its output while files_expired is false stays a
// normal completion: the expiry branch must not swallow a real report.
func TestRigCheckWithOutputIgnoresFilesExpiredFalse(t *testing.T) {
	request := rigCheckFixture()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			io.WriteString(w, `{"code":0,"data":{"task_id":"task_check"}}`)
			return
		}
		io.WriteString(w, `{"code":0,"data":{"task_id":"task_check","status":"success","progress":100,"files_expired":false,"output":{"riggable":true,"rig_type":"biped"}}}`)
	}))
	defer server.Close()
	adapter := rigAdapter(t, server)
	accepted, err := adapter.Start(generation.WithDispatchCheckpointer(context.Background(), &rigCheckPermit{}), request)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := adapter.Observe(context.Background(), rigObserve(request, accepted))
	if err != nil || observed.ResultExpired || len(observed.Artifacts) != 1 {
		t.Fatalf("observation = %#v, %v", observed, err)
	}
}

// A native processing job without private conversions reads the same task
// object: its expired result must reach the kernel as an expired result rather
// than as a completed job with no claims.
func TestNativeProcessingWithoutConversionsReportsExpiredResult(t *testing.T) {
	r := nativeProcessingFixture(generation.Retexture)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == "POST" {
			io.WriteString(w, `{"code":0,"data":{"task_id":"task_processed"}}`)
			return
		}
		io.WriteString(w, expiredTaskBody)
	}))
	defer server.Close()
	adapter := rigAdapter(t, server)
	accepted, err := adapter.Start(generation.WithDispatchCheckpointer(context.Background(), &rigCheckPermit{}), r)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := adapter.Observe(context.Background(), rigObserve(r, accepted))
	if err != nil || observed.Phase != generation.UpstreamCompleted || !observed.ResultExpired || len(observed.Artifacts) != 0 {
		t.Fatalf("observation = %#v, %v", observed, err)
	}
}
