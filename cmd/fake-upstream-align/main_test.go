package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/align"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/registry"
	"github.com/LeXwDeX/Plinth/internal/testutil/wirefixture"
	"github.com/LeXwDeX/Plinth/internal/wirecapture"
	"github.com/LeXwDeX/Plinth/internal/wirecapture/privacyscan"
)

func worktreeRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// The official run's upstream recorder (#220) is off without switches and
// refuses half-set ones before any request is sent.
func TestOfficialRecorderIsOffByDefaultAndRefusesHalfSetSwitches(t *testing.T) {
	profile := registry.Profiles()["tripo/v3"]
	t.Setenv(wirefixture.EnvUpstreamRecordDir, "")
	t.Setenv(wirefixture.EnvUpstreamRecordAck, "")
	recorder, _, err := officialRecorder(profile, worktreeRoot(t), profile.Official)
	if err != nil || recorder != nil {
		t.Fatalf("recorder must be off by default: %v", err)
	}
	t.Setenv(wirefixture.EnvUpstreamRecordAck, "1")
	if _, _, err := officialRecorder(profile, worktreeRoot(t), profile.Official); !errors.Is(err, wirefixture.ErrUpstreamRecordRefused) {
		t.Fatalf("ACK without a directory must be refused, got %v", err)
	}
}

// The labeled Rodin request (#376) is one paid submission with a status and a
// download step behind it. Without -confirm-paid the official run refuses before
// it reads a key or sends anything, and says how many paid requests it would
// send: the one submission.
func TestOfficialRefusesTheLabeledRodinRequestWithoutConfirmation(t *testing.T) {
	private := t.TempDir()
	if err := os.Chmod(private, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HYPER3D_API_KEY", "dummy-not-a-key")
	err := run([]string{"official", "-version", "hyper3d/api-v2", "-key-env", "HYPER3D_API_KEY", "-private", private,
		"-steps", "rodin-labeled,rodin-labeled-status,rodin-labeled-download"})
	if err == nil || !strings.Contains(err.Error(), "sends 1 paid request(s)") || !strings.Contains(err.Error(), "-confirm-paid") {
		t.Fatalf("an unconfirmed official run must refuse and count its paid request, got %v", err)
	}
	if entries, readErr := os.ReadDir(private); readErr != nil || len(entries) != 0 {
		t.Fatalf("a refused run leaves nothing behind: %v %v", entries, readErr)
	}
}

// The steps of the 1.9.0 real round (#539) are paid submissions with a free status
// and download behind them. Without -confirm-paid each refuses before it reads a key
// or sends anything, counting the one paid request, and leaves nothing behind.
func TestOfficialRefusesTheRealRoundRodinStepsWithoutConfirmation(t *testing.T) {
	for _, name := range []string{"reject-seed-probe", "rodin-text-quadpose", "rodin-image-label-short", "bang-upload", "texture-images"} {
		t.Run(name, func(t *testing.T) {
			private := t.TempDir()
			if err := os.Chmod(private, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HYPER3D_API_KEY", "dummy-not-a-key")
			err := run([]string{"official", "-version", "hyper3d/api-v2", "-key-env", "HYPER3D_API_KEY", "-private", private,
				"-steps", name + "," + name + "-status," + name + "-download"})
			if err == nil || !strings.Contains(err.Error(), "sends 1 paid request(s)") || !strings.Contains(err.Error(), "-confirm-paid") {
				t.Fatalf("an unconfirmed official run must refuse and count its paid request, got %v", err)
			}
			if entries, readErr := os.ReadDir(private); readErr != nil || len(entries) != 0 {
				t.Fatalf("a refused run leaves nothing behind: %v %v", entries, readErr)
			}
		})
	}
}

// #540: the acceptance-round steps the image profiles gained are costlier
// than the routine refresh, so an official run skips them unless -steps names
// them (so does Jimeng's generations-b64, which already has a real sample and
// is not sent again, #932). The default paid list (what -confirm-paid has to acknowledge) leaves
// them out, naming one brings it in, and the fake and compare commands keep
// the whole script.
func TestOfficialRunSkipsOptInStepsUnlessNamed(t *testing.T) {
	optIn := map[string][]string{
		"openai/images-v1": {"generations-n2-1536x1152", "generations-quality-max", "generations-invalid-size", "edits-two-images-mask"},
		"gemini/images-v1": {"generate-16x9-4k", "edit-3x4-two-references", "generate-invalid-ratio"},
		"jimeng/api-v3":    {"generations-b64", "generations-invalid-size"},
	}
	for version, names := range optIn {
		profile := registry.Profiles()[version]
		for _, name := range names {
			found := false
			for _, step := range profile.Steps {
				if step.Name == name {
					found = step.OptIn
				}
			}
			if !found {
				t.Errorf("%s step %q must be marked OptIn", version, name)
			}
		}
		private := t.TempDir()
		if err := os.Chmod(private, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ALIGN_DUMMY_KEY", "dummy-not-a-key")
		base := []string{"official", "-version", version, "-key-env", "ALIGN_DUMMY_KEY", "-private", private}
		err := run(base)
		if err == nil || !strings.Contains(err.Error(), "-confirm-paid") {
			t.Fatalf("%s: an unconfirmed default run must refuse, got %v", version, err)
		}
		for _, name := range names {
			if strings.Contains(err.Error(), name) {
				t.Errorf("%s: the default paid list must not contain the opt-in step %q: %v", version, name, err)
			}
		}
		err = run(append(base, "-steps", strings.Join(names, ",")))
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("sends %d paid request(s)", len(names))) {
			t.Fatalf("%s: naming the opt-in steps must select exactly them, got %v", version, err)
		}
		for _, name := range names {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("%s: -steps naming %q must bring it in: %v", version, name, err)
			}
		}
		if all := selectSteps("fake", profile.Steps, ""); len(all) != len(profile.Steps) {
			t.Errorf("%s: the fake command must keep every step, got %d of %d", version, len(all), len(profile.Steps))
		}
		if all := selectSteps("compare", profile.Steps, ""); len(all) != len(profile.Steps) {
			t.Errorf("%s: the compare command must keep every step", version)
		}
	}
}

func TestDraftCommandRequiresPrivateDirectories(t *testing.T) {
	if err := run([]string{"draft"}); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("draft without flags must fail, got %v", err)
	}
	open := t.TempDir()
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"draft", "-records", open, "-out", open, "-name", "x", "-worktree", worktreeRoot(t)})
	if err == nil || !strings.Contains(err.Error(), "0700") {
		t.Fatalf("a non-0700 records directory must be refused, got %v", err)
	}
	empty := t.TempDir()
	if err := os.Chmod(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"draft", "-records", empty, "-out", empty, "-name", "x", "-worktree", worktreeRoot(t)}); !errors.Is(err, wirefixture.ErrInvalidExchange) {
		t.Fatalf("no records must not produce a draft, got %v", err)
	}
}

type captureUpstream struct{}

func (captureUpstream) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.Body != nil {
		_, _ = io.Copy(io.Discard, request.Body)
		_ = request.Body.Close()
	}
	body := `{"code":0,"data":{"task_id":"0193a5c2-7c1e-7f00-b2d2-8f1e3a4b5c6d","status":"queued"}}`
	if request.Method == http.MethodGet {
		body = `{"code":0,"data":{"task_id":"0193a5c2-7c1e-7f00-b2d2-8f1e3a4b5c6d","status":"success","progress":100}}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: request}, nil
}

// #233: the application's own recorder (UPSTREAM_CAPTURE_DIR) writes the
// records `draft` reads. A directory it produced converts, unchanged, into the
// candidate/policy/meta files of a committed sample, and the draft passes the
// same loader, Validate and privacy scan the committed corpus does.
func TestDraftCommandReadsTheApplicationsRecords(t *testing.T) {
	records := filepath.Join(t.TempDir(), "capture")
	recorder, err := wirecapture.NewRuntimeRecorder(wirecapture.RuntimeConfig{
		Dir: records, MaxRecords: 100, MaxBytes: 8 << 20,
		Defaults: wirecapture.Metadata{Environment: "production", AppRevision: "0123456789abcdef0123456789abcdef01234567", CatalogRevision: "2026-11-13.299.2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: recorder.Wrap("tripo", captureUpstream{})}
	for _, call := range []struct{ method, path, body string }{
		{http.MethodPost, "/v2/openapi/task", `{"type":"text_to_model","prompt":"a secret castle for alice@example.org","model_version":"v3.1"}`},
		{http.MethodGet, "/v2/openapi/task/0193a5c2-7c1e-7f00-b2d2-8f1e3a4b5c6d", ""},
	} {
		request, _ := http.NewRequest(call.method, "http://tripo.internal.example:8080"+call.path, strings.NewReader(call.body))
		request.Header.Set("Authorization", "Bearer sk-live-0123456789abcdefABCDEF")
		if call.body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
	}
	if recorder.Written() != 2 {
		t.Fatalf("recorded %d exchanges, want 2 (%v)", recorder.Written(), recorder.WriteError())
	}
	out := t.TempDir()
	if err := os.Chmod(out, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"draft", "-records", records, "-out", out, "-name", "captured-tripo", "-connection", "tripo",
		"-offering", "tripo-text-to-3d", "-worktree", worktreeRoot(t)}); err != nil {
		t.Fatalf("draft over the application's records: %v", err)
	}
	var candidate []wirecapture.Exchange
	var policy wirecapture.Policy
	for name, target := range map[string]any{"captured-tripo.candidate.json": &candidate, "captured-tripo.policy.json": &policy} {
		raw, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Stat(filepath.Join(out, name)); info.Mode().Perm() != 0o600 {
			t.Fatalf("%s must be 0600", name)
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(target); err != nil {
			t.Fatalf("%s is not in the committed sample format: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "captured-tripo.meta.json")); err != nil {
		t.Fatal(err)
	}
	for i := range candidate {
		for _, body := range []*json.RawMessage{&candidate[i].Request.Body.JSON, &candidate[i].Response.Body.JSON} {
			var compact bytes.Buffer
			if len(*body) > 0 && json.Compact(&compact, *body) == nil {
				*body = compact.Bytes()
			}
		}
	}
	if err := wirecapture.Validate(candidate, policy); err != nil || len(candidate) != 2 {
		t.Fatalf("the draft is not a valid sample: %d exchanges, %v", len(candidate), err)
	}
	if findings := privacyscan.ScanExchanges("captured-tripo.candidate.json", candidate, policy); len(findings) != 0 {
		t.Fatalf("privacy scan of the draft: %v", findings)
	}
	// The draft replays: the first recorded request is the first replayed one.
	replay, err := wirefixture.NewReplay(candidate, policy)
	if err != nil {
		t.Fatalf("the draft must load as a replay: %v", err)
	}
	first := candidate[0]
	request, _ := http.NewRequest(first.Request.Method, "https://"+first.Request.Host+first.Request.Path, bytes.NewReader(first.Request.Body.JSON))
	request.Header.Set("Content-Type", first.Request.ContentType)
	for name, value := range first.Request.Headers {
		request.Header.Set(name, value)
	}
	if _, err := replay.RoundTrip(request); err != nil {
		t.Fatalf("replay of the first draft exchange: %v", err)
	}
	for _, name := range []string{"captured-tripo.candidate.json", "captured-tripo.policy.json", "captured-tripo.meta.json"} {
		raw, _ := os.ReadFile(filepath.Join(out, name))
		// The source port is checked with its colon: the candidate's sha256 and the capture timestamps are different on
		// every run and a bare "8080" turns up in them now and then (seen in meta.json's candidate_sha256).
		for _, secret := range []string{"alice", "example.org", "sk-live", "tripo.internal", "castle", "Bearer", ":8080"} {
			if bytes.Contains(raw, []byte(secret)) {
				t.Errorf("%s holds %q", name, secret)
			}
		}
	}
}

func privateTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// An "official" upstream that counts its requests, so a refused flag can be shown
// never to have reached it.
func countingUpstream(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = fmt.Fprint(w, `{}`)
	}))
	t.Cleanup(server.Close)
	return server, &hits
}

// -artifacts holds real models the paid API delivered: it must be an absolute path
// to an existing 0700 directory, not a link, outside the worktree (#386).
func TestArtifactsDirMustBePrivateAndOutsideTheWorktree(t *testing.T) {
	worktree := privateTempDir(t)
	good := privateTempDir(t)
	inside := filepath.Join(worktree, "arts")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	open := t.TempDir()
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	// A linked ancestor hides a directory that is inside the worktree.
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(worktree, alias); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ dir, want string }{
		"relative":                   {"arts", "absolute"},
		"missing":                    {filepath.Join(t.TempDir(), "nope"), "existing directory"},
		"a file":                     {file, "existing directory"},
		"a symbolic link":            {link, "symbolic link"},
		"a directory open to others": {open, "0700"},
		"inside the worktree":        {inside, "outside the worktree"},
		"the worktree itself":        {worktree, "outside the worktree"},
		"inside it through a link":   {filepath.Join(alias, "arts"), "outside the worktree"},
	} {
		if _, err := artifactsDir(tc.dir, worktree); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	resolved, err := artifactsDir(good, worktree)
	if want, _ := filepath.EvalSymlinks(good); err != nil || resolved != want {
		t.Fatalf("a good directory: %q, %v", resolved, err)
	}
}

// The flag is checked before a single request is sent, and only the official
// command takes it.
func TestArtifactsFlagIsCheckedBeforeAnyRequest(t *testing.T) {
	t.Setenv("FAKE_ALIGN_KEY", "k")
	upstream, hits := countingUpstream(t)
	private, worktree := privateTempDir(t), privateTempDir(t)
	good := privateTempDir(t)
	inside := filepath.Join(worktree, "arts")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	args := func(command, dir string, more ...string) []string {
		return append([]string{command, "-version", "tripo/v3", "-key-env", "FAKE_ALIGN_KEY", "-base-url", upstream.URL,
			"-private", private, "-worktree", worktree, "-artifacts", dir, "-steps", "multiview-to-model,convert-3mf"}, more...)
	}
	// Confirmed and refused: the directory is checked first.
	if err := run(args("official", inside, "-confirm-paid")); err == nil || !strings.Contains(err.Error(), "outside the worktree") {
		t.Errorf("a directory inside the worktree: err = %v", err)
	}
	if err := run(args("fake", good, "-confirm-paid")); err == nil || !strings.Contains(err.Error(), "official command only") {
		t.Errorf("another command: err = %v", err)
	}
	// A good directory is accepted: the run then stops at the paid-request check.
	if err := run(args("official", good)); err == nil || !strings.Contains(err.Error(), "2 paid request(s) (multiview-to-model, convert-3mf)") {
		t.Errorf("a good directory: err = %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("%d request(s) were sent", hits.Load())
	}
}

// An official run with -artifacts leaves the bytes of what it fetched in the
// directory and their digests in the private bundle; what it fetched but could not
// keep ends the run with an error after the bundle is saved.
func TestOfficialRunKeepsArtifactsAndRefusesToCallItDoneWithoutThem(t *testing.T) {
	t.Setenv("FAKE_ALIGN_KEY", "k")
	t.Setenv(wirefixture.EnvUpstreamRecordDir, "")
	t.Setenv(wirefixture.EnvUpstreamRecordAck, "")
	model := append([]byte("glTF\x02\x00\x00\x00"), bytes.Repeat([]byte{5}, 1500)...)
	refused := false
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/task":
			if refused {
				_, _ = fmt.Fprintf(w, `{"data":{"model":%q,"gone":%q}}`, server.URL+"/m.glb", server.URL+"/gone.png")
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":{"model":%q}}`, server.URL+"/m.glb")
		case "/m.glb":
			_, _ = w.Write(model)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer server.Close()
	profile := align.Profile{Provider: "t", API: "v1", Official: "https://official.example",
		Steps: []align.Step{{Name: "task", Method: "GET", Path: "/task", Fetch: []string{"data.*"}}}}
	private, arts := privateTempDir(t), privateTempDir(t)

	if err := runOfficial(profile, private, "kept", "FAKE_ALIGN_KEY", server.URL, worktreeRoot(t), true, nil, arts); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(arts, "task-1.glb"))
	if err != nil || !bytes.Equal(got, model) {
		t.Fatalf("the model was not kept: %v", err)
	}
	if info, _ := os.Stat(filepath.Join(arts, "task-1.glb")); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
	bundle, err := align.LoadBundle(filepath.Join(private, "kept.official.bundle.json"))
	if err != nil || len(bundle.Obs[0].Artifacts) != 1 || bundle.Obs[0].Artifacts[0].File != "task-1.glb" || len(bundle.Obs[0].Artifacts[0].SHA256) != 64 {
		t.Fatalf("bundle: %+v, %v", bundle, err)
	}

	refused = true
	err = runOfficial(profile, private, "unsaved", "FAKE_ALIGN_KEY", server.URL, worktreeRoot(t), true, nil, arts)
	if err == nil || !strings.Contains(err.Error(), "1 fetched artifact(s) were not saved") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(private, "unsaved.official.bundle.json")); statErr != nil {
		t.Errorf("the bundle must be saved before the run reports the unsaved artifact: %v", statErr)
	}

	// Without -artifacts the same run keeps nothing and does not complain about it.
	if err := runOfficial(profile, private, "observed", "FAKE_ALIGN_KEY", server.URL, worktreeRoot(t), true, nil, ""); err != nil {
		t.Fatal(err)
	}
	if names, _ := os.ReadDir(arts); len(names) != 2 { // the first run's model, and the second run's after its refused picture
		t.Errorf("directory holds %d files, want 2", len(names))
	}
}

func TestReportArtifactsListsWhatWasKeptAndCountsTheRest(t *testing.T) {
	bundle := &align.Bundle{Obs: []align.Obs{
		{Step: "poll", Artifacts: []align.ArtifactObs{
			{Field: "data.model", Format: "glb", Size: 12, File: "poll-1.glb", SHA256: "ab"},
			{Field: "data.mask", Error: "status 403: not saved"},
		}},
		{Step: "none"},
	}}
	var out, errOut bytes.Buffer
	if unsaved := reportArtifacts(&out, &errOut, bundle); unsaved != 1 {
		t.Fatalf("unsaved = %d", unsaved)
	}
	if !strings.Contains(out.String(), "artifact poll-1.glb  glb  12 bytes  sha256:ab  (poll data.model)") ||
		!strings.Contains(errOut.String(), "artifact not saved: poll data.mask: status 403: not saved") {
		t.Fatalf("out %q, err %q", out.String(), errOut.String())
	}
}

// #1020: an official run against a 3D Provider can start a real, paid 3D generation. Like the smoke scripts (#1004),
// it needs the Issue declaration of scripts/smoke/live_guard.py (-live-issue, -live-register, or the
// ART_AI_LIVE_ISSUE / ART_AI_LIVE_REGISTER environment) before its first request; 2D and chat profiles are not 3D and
// are never asked. -confirm-paid keeps its meaning and is checked first.
func officialArgs(t *testing.T, version, baseURL string, more ...string) []string {
	t.Helper()
	private := privateTempDir(t)
	return append([]string{"official", "-version", version, "-key-env", "ALIGN_GUARD_KEY", "-base-url", baseURL,
		"-private", private, "-worktree", worktreeRoot(t)}, more...)
}

func TestOfficialOn3DProvidersRefusesWithoutADeclaration(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "dummy-not-a-key")
	t.Setenv("ART_AI_LIVE_ISSUE", "")
	t.Setenv("ART_AI_LIVE_REGISTER", "")
	useSyntheticRegister(t) // #1032: not the statuses of the real register.json
	upstream, hits := countingUpstream(t)
	for _, version := range []string{"tripo/v3", "meshy/openapi-v1", "meshy/openapi-v2", "hyper3d/api-v2"} {
		t.Run(version, func(t *testing.T) {
			err := run(officialArgs(t, version, upstream.URL, "-confirm-paid"))
			if err == nil || !strings.Contains(err.Error(), "real 3D call needs a declaration") || !strings.Contains(err.Error(), "next step") {
				t.Fatalf("an undeclared 3D official run must be refused with the next step, got %v", err)
			}
		})
	}
	// An entry that is already real is refused even with an Issue number: one API is walked once.
	err := run(officialArgs(t, "tripo/v3", upstream.URL, "-confirm-paid", "-live-issue", "1020", "-live-register", synTripoReal))
	if err == nil || !strings.Contains(err.Error(), "already real") {
		t.Fatalf("a real register entry must be refused, got %v", err)
	}
	// An entry of another Provider does not declare this one.
	err = run(officialArgs(t, "tripo/v3", upstream.URL, "-confirm-paid", "-live-issue", "1020", "-live-register", synMeshyV2Built))
	if err == nil || !strings.Contains(err.Error(), "belongs to") {
		t.Fatalf("an entry of another Provider must be refused, got %v", err)
	}
	// A URL is not an Issue reference.
	err = run(officialArgs(t, "tripo/v3", upstream.URL, "-confirm-paid", "-live-issue", "https://example.test/1", "-live-register", synTripoGap))
	if err == nil || !strings.Contains(err.Error(), "bare number") {
		t.Fatalf("a URL Issue reference must be refused, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("%d request(s) were sent", hits.Load())
	}
}

// 2D and chat profiles are not covered: they get past the declaration check and stop at the next one (the missing key).
func TestOfficialOn2DAndChatProfilesIsNotAskedForADeclaration(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "")
	t.Setenv("ART_AI_LIVE_ISSUE", "")
	t.Setenv("ART_AI_LIVE_REGISTER", "")
	upstream, hits := countingUpstream(t)
	for _, version := range []string{"openai/v1", "openai/images-v1", "gemini/images-v1", "jimeng/api-v3", "bailian/compatible-mode-v1", "matting/api-v1"} {
		t.Run(version, func(t *testing.T) {
			err := run(officialArgs(t, version, upstream.URL, "-confirm-paid"))
			if err == nil || !strings.Contains(err.Error(), "-key-env must name a set environment variable") {
				t.Fatalf("a non-3D official run must not be asked for a declaration, got %v", err)
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("%d request(s) were sent", hits.Load())
	}
}

// -confirm-paid is checked first and keeps its meaning: an unconfirmed 3D run is refused for that, not for the declaration.
func TestOfficialOn3DProviderStillNeedsConfirmPaidFirst(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "dummy-not-a-key")
	err := run(officialArgs(t, "tripo/v3", "http://127.0.0.1:1"))
	if err == nil || !strings.Contains(err.Error(), "-confirm-paid") || strings.Contains(err.Error(), "declaration") {
		t.Fatalf("got %v", err)
	}
}

// A declared 3D run goes on to the next check, and the guard is given the Provider, the Issue and every entry the flags
// carried (the real guard reads the Issue with gh, so a stand-in answers here); a refusal's message reaches the caller
// unchanged and 2D and chat Providers never reach the guard.
func TestOfficialPassesTheDeclarationToTheGuard(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "")
	type call struct {
		provider, issue string
		entries         []string
		bindings        []stepBinding
	}
	var calls []call
	original := runLiveGuard
	t.Cleanup(func() { runLiveGuard = original })
	runLiveGuard = func(worktree, provider, issue string, entries []string, bindings []stepBinding) error {
		calls = append(calls, call{provider, issue, entries, bindings})
		if issue == "7" {
			return errors.New("refusing to run: stand-in refusal")
		}
		return nil
	}
	upstream, hits := countingUpstream(t)
	err := run(officialArgs(t, "tripo/v3", upstream.URL, "-confirm-paid", "-live-issue", "1020",
		"-live-register", "tripo-v3/p-series-face-limit", "-live-register", "tripo-v3/fault-scenarios"))
	if err == nil || !strings.Contains(err.Error(), "-key-env must name a set environment variable") {
		t.Fatalf("a declared run must go on to the key check, got %v", err)
	}
	if len(calls) != 1 || calls[0].provider != "tripo" || calls[0].issue != "1020" || len(calls[0].entries) != 2 ||
		calls[0].entries[0] != "tripo-v3/p-series-face-limit" || calls[0].entries[1] != "tripo-v3/fault-scenarios" {
		t.Fatalf("guard calls = %+v", calls)
	}
	err = run(officialArgs(t, "hyper3d/api-v2", upstream.URL, "-confirm-paid", "-live-issue", "7"))
	if err == nil || err.Error() != "refusing to run: stand-in refusal" {
		t.Fatalf("a refusal must pass through unchanged, got %v", err)
	}
	calls = nil
	for _, version := range []string{"openai/v1", "openai/images-v1", "gemini/images-v1", "jimeng/api-v3", "bailian/compatible-mode-v1", "matting/api-v1"} {
		err := run(officialArgs(t, version, upstream.URL, "-confirm-paid", "-live-issue", "7"))
		if err == nil || !strings.Contains(err.Error(), "-key-env must name a set environment variable") {
			t.Fatalf("%s: got %v", version, err)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("2D and chat profiles reached the guard: %+v", calls)
	}
	if hits.Load() != 0 {
		t.Fatalf("%d request(s) were sent", hits.Load())
	}
	// A Provider that is not known to be 2D or chat (a Profile added later) is treated as 3D: it fails closed.
	if err := requireDeclaredLive3D(align.Profile{Provider: "a-later-provider", API: "v9", Steps: []align.Step{{Name: "make", Method: "POST", Path: "/make", Paid: true}}}, worktreeRoot(t), "7", nil); err == nil ||
		len(calls) != 1 || calls[0].provider != "a-later-provider" {
		t.Fatalf("an unknown Provider must reach the guard, got %v, calls %+v", err, calls)
	}
}

// #1020: the declaration is bound to the calls the run will send, like the endpoint-chain scripts (#1004): the guard
// is given each selected paid step's endpoint and the Profile's API version, so a declared entry of another endpoint or
// of another Meshy API version (v1 and v2 list the same paths) does not stand in for it.
func selectedBindings(t *testing.T, version, only string) []stepBinding {
	t.Helper()
	profile, ok := registry.Profiles()[version]
	if !ok {
		t.Fatalf("no profile %s", version)
	}
	profile.Steps = selectSteps("official", profile.Steps, only)
	return liveBindings(profile)
}

func bindingMap(bindings []stepBinding) map[string]stepBinding {
	out := map[string]stepBinding{}
	for _, binding := range bindings {
		out[binding.Step] = binding
	}
	return out
}

func TestLiveBindingsAreTheSelectedPaidSteps(t *testing.T) {
	tripo := bindingMap(selectedBindings(t, "tripo/v3", ""))
	if got := tripo["text-to-model"]; got != (stepBinding{"text-to-model", "v3", "POST /generation/text-to-model"}) {
		t.Fatalf("text-to-model binding = %+v", got)
	}
	if _, ok := tripo["progress-model"]; ok {
		t.Fatalf("an OptIn step is not sent without -steps, so it is not bound: %+v", tripo["progress-model"])
	}
	named := bindingMap(selectedBindings(t, "tripo/v3", "progress-model"))
	if len(named) != 1 || named["progress-model"].Endpoint != "POST /generation/text-to-model" {
		t.Fatalf("-steps progress-model binds exactly that step, got %+v", named)
	}
	profile := registry.Profiles()["tripo/v3"]
	profile.Steps = selectSteps("official", profile.Steps, "")
	paid := 0
	for _, step := range profile.Steps {
		if step.Paid {
			paid++
		}
	}
	if len(tripo) == 0 || paid < len(tripo) {
		t.Fatalf("%d bindings for %d paid steps", len(tripo), paid)
	}
	hyper := selectedBindings(t, "hyper3d/api-v2", "texture")
	if len(hyper) != 1 || hyper[0] != (stepBinding{"texture", "api-v2", "POST /rodin_texture_only"}) {
		t.Fatalf("hyper3d binding = %+v", hyper)
	}
}

func TestLiveBindingsKeepTheMeshyVersionsApartAndLeaveThe2DStepsOut(t *testing.T) {
	v1 := bindingMap(selectedBindings(t, "meshy/openapi-v1", ""))
	if v1["image-to-3d"] != (stepBinding{"image-to-3d", "openapi-v1", "POST /image-to-3d"}) {
		t.Fatalf("v1 image-to-3d = %+v", v1["image-to-3d"])
	}
	for _, name := range []string{"text-to-image", "image-to-image"} {
		if _, ok := v1[name]; ok {
			t.Fatalf("%s is the 2D exception and binds nothing", name)
		}
	}
	v2 := selectedBindings(t, "meshy/openapi-v2", "")
	if len(v2) == 0 {
		t.Fatal("meshy v2 binds its text-to-3d steps")
	}
	for _, binding := range v2 {
		if binding.API != "openapi-v2" || binding.Endpoint != "POST /text-to-3d" {
			t.Fatalf("v2 binding = %+v", binding)
		}
	}
}

func TestOfficialPassesTheStepBindingsToTheGuard(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "")
	var got []stepBinding
	original := runLiveGuard
	t.Cleanup(func() { runLiveGuard = original })
	runLiveGuard = func(worktree, provider, issue string, entries []string, bindings []stepBinding) error {
		got = bindings
		return nil
	}
	upstream, _ := countingUpstream(t)
	err := run(officialArgs(t, "hyper3d/api-v2", upstream.URL, "-confirm-paid", "-live-issue", "1020", "-live-register", "x",
		"-steps", "rodin-text,texture"))
	if err == nil || !strings.Contains(err.Error(), "-key-env must name a set environment variable") {
		t.Fatalf("got %v", err)
	}
	bound := bindingMap(got)
	if len(got) != 2 || bound["rodin-text"].Endpoint != "POST /rodin" || bound["texture"].Endpoint != "POST /rodin_texture_only" ||
		bound["texture"].API != "api-v2" {
		t.Fatalf("bindings = %+v", got)
	}
}

// A Meshy selection that only touches the 2D picture endpoints is the 2D exception (as needs_3d_declaration in the
// endpoint-chain scripts): it is not asked for a declaration and stops at the next check (the missing key). A 3D step,
// a free probe of a 3D endpoint, or a selection of free steps only, still reaches the guard.
func TestOfficialMeshy2DOnlySelectionIsNotAskedForADeclaration(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "")
	called := false
	original := runLiveGuard
	t.Cleanup(func() { runLiveGuard = original })
	runLiveGuard = func(worktree, provider, issue string, entries []string, bindings []stepBinding) error {
		called = true
		return errors.New("refusing to run: stand-in refusal")
	}
	upstream, hits := countingUpstream(t)
	err := run(officialArgs(t, "meshy/openapi-v1", upstream.URL, "-confirm-paid", "-steps", "text-to-image,text-to-image-poll"))
	if err == nil || !strings.Contains(err.Error(), "-key-env must name a set environment variable") || called {
		t.Fatalf("a 2D-only Meshy selection must not reach the guard, got %v (guard called: %v)", err, called)
	}
	for _, steps := range []string{"text-to-image,image-to-3d", "text-to-image,create-invalid", "balance"} {
		err = run(officialArgs(t, "meshy/openapi-v1", upstream.URL, "-confirm-paid", "-steps", steps))
		if err == nil || err.Error() != "refusing to run: stand-in refusal" {
			t.Fatalf("-steps %s touches a 3D endpoint (paid or a free probe) and still reaches the guard, got %v", steps, err)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("%d request(s) were sent", hits.Load())
	}
}

// The real guard refuses a declared entry that does not list a step's endpoint, or lists it for the other Meshy API
// version, before it reads the Issue (so no gh is needed) and before any request. The entries are the synthetic
// register's (#1032), so the cases do not follow the statuses of the real register.json.
func TestOfficialRefusesAnEntryThatDoesNotCoverTheSelectedSteps(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "dummy-not-a-key")
	t.Setenv("ART_AI_LIVE_ISSUE", "")
	t.Setenv("ART_AI_LIVE_REGISTER", "")
	useSyntheticRegister(t)
	upstream, hits := countingUpstream(t)
	err := run(officialArgs(t, "tripo/v3", upstream.URL, "-confirm-paid", "-steps", "rig", "-live-issue", "1020",
		"-live-register", synTripoGap))
	if err == nil || !strings.Contains(err.Error(), "step 'rig' sends POST /animations/rig (v3)") {
		t.Fatalf("an entry of other endpoints must be refused by step, got %v", err)
	}
	err = run(officialArgs(t, "meshy/openapi-v1", upstream.URL, "-confirm-paid", "-steps", "image-to-3d", "-live-issue", "1020",
		"-live-register", synMeshyV2Built))
	if err == nil || !strings.Contains(err.Error(), "step 'image-to-3d' sends POST /image-to-3d (openapi-v1)") {
		t.Fatalf("a v2 entry must not declare a v1 call, got %v", err)
	}
	err = run(officialArgs(t, "meshy/openapi-v2", upstream.URL, "-confirm-paid", "-live-issue", "1020",
		"-live-register", synMeshyV1Gap))
	if err == nil || !strings.Contains(err.Error(), "sends POST /text-to-3d (openapi-v2)") {
		t.Fatalf("a v1 entry must not declare a v2 call, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("%d request(s) were sent", hits.Load())
	}
}
