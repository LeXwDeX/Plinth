package httpjson_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/httpjson"
)

func closedAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return "http://" + address
}

func createFailure(t *testing.T, baseURL string) *generation.Failure {
	t.Helper()
	client, err := httpjson.NewWithConfig(httpjson.Config{BaseURL: baseURL, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	err = client.DoJSON(context.Background(), http.MethodPost, "create", map[string]string{"a": "b"}, "request", nil, true)
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil {
		t.Fatalf("error = %v, want a classified failure", err)
	}
	return provider.Failure
}

// #1212: a create that never got a connection was not sent, so it may be
// resent. A failed dial after the create was already delivered (the upstream
// answered it with a redirect to a host that is down) proves nothing of the
// kind: the upstream may have accepted and billed it.
func TestOnlyACreateThatNeverGotAConnectionIsCertainlyUnsent(t *testing.T) {
	unsent := createFailure(t, closedAddress(t))
	if unsent.Class != generation.FailureTransport || !unsent.Retryable || unsent.Ambiguous {
		t.Fatalf("refused connection = %+v, want a definite retryable transport failure", unsent)
	}

	var creates atomic.Int32
	target := closedAddress(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		creates.Add(1)
		http.Redirect(w, r, target+"/result", http.StatusSeeOther)
	}))
	t.Cleanup(server.Close)
	delivered := createFailure(t, server.URL)
	if creates.Load() != 1 {
		t.Fatalf("creates = %d, want 1", creates.Load())
	}
	if delivered.Retryable || !delivered.Ambiguous {
		t.Fatalf("delivered create = %+v, want an ambiguous failure that is never resent", delivered)
	}
}
