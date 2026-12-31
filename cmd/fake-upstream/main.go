// Command fake-upstream serves the fake upstream APIs of
// internal/testutil/fakeupstream on loopback, so a Plinth stack in live mode
// can run against Tripo, Meshy, Hyper3D, an OpenAI-compatible LLM gateway, the
// image providers (OpenAI images, Gemini images, Jimeng, Bailian) and the matting
// service at zero cost
// (issue #96). Test tooling only: no shipping binary or runtime image contains it.
//
//	fake-upstream -addr 127.0.0.1:19000
//
// Point the stack at <origin>/tripo/v3 (TRIPO_BASE_URL), <origin>/meshy
// (MESHY_BASE_URL; the Meshy adapter appends openapi/v1 and openapi/v2),
// <origin>/hyper3d/api/v2 (HYPER3D_BASE_URL), <origin>/openai/v1 (LLM_BASE_URL),
// <origin>/openai/images/v1 (OPENAI_BASE_URL), <origin>/gemini/images
// (GEMINI_NATIVE_BASE_URL; the adapter appends v1beta/models/<model>:generateContent;
// <origin>/gemini/images/v1, the chat/completions image format, is a contract
// fixture no Catalog Offering uses since #1124), <origin>/jimeng (JIMENG_BASE_URL; the adapter appends
// api/v3), <origin>/bailian/compatible-mode/v1 (DASHSCOPE_BASE_URL) and
// <origin>/matting (MATTING_BASE_URL; it appends api/v1). Any API key is accepted; a key or an X-Fake-Scenario header
// selects a fault (see -help). A stack that cannot add a header or choose its
// key (the dev-test fake shape, whose Adapters send neither) reaches the matting
// service's per-file faults through the uploaded picture instead: a
// "fake-file-faults:<fault>[,<fault>...];" marker in the file's own bytes (#301,
// see -help). GET /healthz answers 200 for container health checks.
//
// Dockerfile.fake-upstream packages it as its own image for the dev-test fake
// upstream shape (#219, docker-compose.go-fake-upstream.yml); the runtime image
// never contains it.
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	mattingapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/matting/api-v1"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/registry"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "fake-upstream:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("fake-upstream", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintf(flags.Output(), "Usage of fake-upstream:\n")
		flags.PrintDefaults()
		fmt.Fprintf(flags.Output(), "\nFault scenarios (X-Fake-Scenario header, or an API key starting with %q+name):\n  %s\n",
			fakeupstream.KeyPrefix, strings.Join(fakeupstream.SortedScenarioNames(), "\n  "))
		fmt.Fprintf(flags.Output(), "\nMatting per-file faults (header %s: <position>:<fault>,..., or, with no header, a marker in the\n"+
			"uploaded picture's own bytes, which a deployed stack can use: %s<fault>[,<fault>...];):\n  %s\n",
			mattingapiv1.FileFaultsHeader, mattingapiv1.FileFaultMarker, strings.Join(mattingapiv1.FileFaultWords(), "\n  "))
	}
	addr := flags.String("addr", "127.0.0.1:0", "listen address; non-loopback addresses are refused unless -allow-non-loopback")
	allow := flags.Bool("allow-non-loopback", false, "allow listening on a non-loopback address")
	queued := flags.Int("queued-polls", 1, "task polls that answer queued (Pending, Waiting)")
	running := flags.Int("running-polls", 1, "task polls that answer running")
	failTimes := flags.Int("fail-times", 0, "how many requests a request-phase scenario fails before answering normally (0 = always)")
	artifactOrigin := flags.String("artifact-origin", "", "origin written into artifact URLs (default: the origin the client used)")
	verbose := flags.Bool("log", true, "log one line per request (method, path, scenario, status; never the key or bodies)")
	hold := flags.Duration("timeout-hold", 2*time.Minute, "how long the timeout scenario holds a request")
	convertDelay := flags.Duration("convert-url-delay", 10*time.Millisecond, "how long the Tripo fake takes to answer the creation of a model conversion from a URL (the real API took 47-48 s; negative answers at once)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	if tcp, ok := listener.Addr().(*net.TCPAddr); ok && !tcp.IP.IsLoopback() && !*allow {
		return fmt.Errorf("refusing to listen on non-loopback %s", tcp)
	}
	server, err := registry.New(fakeupstream.Config{QueuedPolls: *queued, RunningPolls: *running, FailTimes: *failTimes, TimeoutHold: *hold, ConvertURLDelay: *convertDelay, ArtifactOrigin: *artifactOrigin})
	if err != nil {
		return err
	}
	origin := "http://" + listener.Addr().String()
	for _, version := range server.Versions() {
		fmt.Printf("%s/%s  %s%s\n", version.Provider, version.API, origin, version.Prefix)
	}
	fmt.Printf("listening %s\n", origin)
	var handler http.Handler = withHealth(server)
	if *verbose {
		handler = logRequests(handler)
	}
	// The smoke script asserts what the stack sent to the fake LLM (tool
	// descriptions and prompt layers). Test tooling only: bodies stay in
	// memory and are never logged.
	archive := newRequestArchive()
	handler = archive.record(handler)
	handler = withRequestArchive(archive, handler)
	httpServer := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()
	if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
		return err
	}
	return nil
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Hijack keeps the lost-response and timeout scenarios working under logging.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.ResponseWriter.(http.Hijacker).Hijack()
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wrapped := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			recovered := recover()
			scenario := fakeupstream.ScenarioOf(r)
			log.Printf("%s %s scenario=%q status=%d", r.Method, r.URL.Path, scenario, wrapped.status)
			if recovered != nil {
				panic(recovered)
			}
		}()
		next.ServeHTTP(wrapped, r)
	})
}

// withHealth answers GET /healthz itself; every other path is the fake's.
func withHealth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("ok" + "\n"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requestArchivePaths are the requests the smoke script asserts on: the
// OpenAI-compatible chat completions call, whose tools carry the Offering
// guidance, and the Seedream image generation call (#812), whose reference
// picture bytes show whether the stack sent a stored picture unchanged. Other
// provider bodies (pictures, models) are not archived.
var requestArchivePaths = map[string]bool{
	"/openai/v1/chat/completions":       true,
	"/jimeng/api/v3/images/generations": true,
}

// requestArchiveLimit bounds how many bodies that path keeps. The smoke script
// scans the recent ones because a title summary or a second Agent step may
// follow the request it needs.
const requestArchiveLimit = 8

// requestArchiveBodyLimit is the largest body the archive keeps. A larger one
// is passed through whole and not archived.
const requestArchiveBodyLimit = 8 << 20

// requestArchive keeps the recent POST bodies the fake served, keyed by path.
// It lets the smoke script assert what the stack sent to the fake LLM: which
// tool descriptions carried the Offering knowledge, and which prompt layers
// the server applied. It exists for test tooling only and never logs a body.
type requestArchive struct {
	mu     sync.Mutex
	bodies map[string][][]byte
}

func newRequestArchive() *requestArchive {
	return &requestArchive{bodies: map[string][][]byte{}}
}

// record copies each POST body before the fake reads it, so the handler still
// sees the original bytes.
func (archive *requestArchive) record(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && requestArchivePaths[r.URL.Path] {
			body, err := io.ReadAll(io.LimitReader(r.Body, requestArchiveBodyLimit+1))
			if err != nil || len(body) > requestArchiveBodyLimit {
				// Too large (a Seedream reference may be 30 MB) or unreadable:
				// not archived, and the handler still reads every byte rather
				// than a truncated body.
				r.Body = struct {
					io.Reader
					io.Closer
				}{io.MultiReader(bytes.NewReader(body), r.Body), r.Body}
			} else {
				r.Body = io.NopCloser(bytes.NewReader(body))
				archive.mu.Lock()
				bodies := append(archive.bodies[r.URL.Path], body)
				if len(bodies) > requestArchiveLimit {
					bodies = bodies[len(bodies)-requestArchiveLimit:]
				}
				archive.bodies[r.URL.Path] = bodies
				archive.mu.Unlock()
			}
		}
		next.ServeHTTP(w, r)
	})
}

// withRequestArchive serves GET /fake/control/requests?path=PATH with the
// recent bodies of PATH as a JSON array, oldest first.
func withRequestArchive(archive *requestArchive, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/fake/control/requests" || r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		archive.mu.Lock()
		bodies := append([][]byte(nil), archive.bodies[r.URL.Query().Get("path")]...)
		archive.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "[")
		for index, body := range bodies {
			if index > 0 {
				_, _ = io.WriteString(w, ",")
			}
			_, _ = w.Write(body)
		}
		_, _ = io.WriteString(w, "]")
	})
}
