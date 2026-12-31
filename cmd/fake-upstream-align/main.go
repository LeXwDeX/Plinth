// Command fake-upstream-align sends one scripted request sequence to the
// official upstream API and to the fake, and reports every structural
// difference (issue #96). Test tooling only: never built into an image.
//
//	fake-upstream-align official -version tripo/v3 -key-env TRIPO_API_KEY -base-url URL -confirm-paid -private DIR [-artifacts DIR]
//	                             [-live-issue N -live-register ENTRY_ID ...]   (3D Providers only)
//	fake-upstream-align export   -version tripo/v3 -private DIR -out DIR
//	fake-upstream-align fake     -version tripo/v3 -private DIR
//	fake-upstream-align compare  -version tripo/v3 -private DIR -report-dir DIR
//
// The official run spends credits (paid steps are counted and listed) and
// refuses to start without -confirm-paid. A run against a 3D Provider (tripo,
// meshy, hyper3d) also needs the Issue declaration of a real 3D call (#1020,
// AGENTS.md "上游接口与 Fake"): -live-issue and -live-register, or
// ART_AI_LIVE_ISSUE and ART_AI_LIVE_REGISTER, checked by scripts/smoke/live_guard.py
// before any request, bound to the selected paid steps (each step's endpoint and the Profile's API version must be listed by a
// declared, not yet real entry); 2D and chat profiles are not asked. Its raw output stays under -private
// (outside the worktree, mode 0700); only the sanitized sample and the
// comparison report are committed. With -artifacts the bytes of every artifact
// the run fetches (a model the paid API delivered) are kept as files in another
// such directory, never in the worktree.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/align"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/registry"
	"github.com/LeXwDeX/Plinth/internal/testutil/wirefixture"
	"github.com/LeXwDeX/Plinth/internal/wirecapture"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "fake-upstream-align:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: official|export|fake|compare -version provider/api ... | draft -records dir -out dir -name stem")
	}
	command := args[0]
	if command == "draft" {
		return runDraft(args[1:])
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	version := flags.String("version", "", "provider/api, for example tripo/v3")
	private := flags.String("private", "", "private working directory outside the worktree (mode 0700)")
	keyEnv := flags.String("key-env", "", "environment variable holding the official API key")
	baseURL := flags.String("base-url", "", "official base URL (default: the profile's)")
	fakeURL := flags.String("fake-url", "", "fake base URL including the version prefix (default: an in-process fake)")
	fakeKey := flags.String("fake-key", "fake-test-key", "API key sent to the fake")
	confirm := flags.Bool("confirm-paid", false, "acknowledge that the official run spends credits")
	out := flags.String("out", "", "export: 0700 directory for the sanitized sample")
	name := flags.String("name", "", "export: sample file name stem")
	offering := flags.String("offering", "", "export: Catalog Offering id the sample is filed under (coverage matrix)")
	reportDir := flags.String("report-dir", "", "compare: directory for the report")
	worktree := flags.String("worktree", ".", "repository checkout")
	seed := flags.String("vars", "", "official: seed variables, name=value,name=value (task ids of an earlier partial run)")
	only := flags.String("steps", "", "official/export: comma-separated step names to run (default all)")
	resume := flags.String("resume-from", "", "official: seed variables from an earlier run's bundle (its -tags value, or - for the untagged run)")
	tags := flags.String("tags", "", "official/export: a single tag naming this partial run; compare: comma-separated tags to merge")
	var liveRegister stringList
	liveIssue := flags.String("live-issue", "", "official, 3D Providers: the Issue (bare number) whose 「真实调用」 section declares this real call (or ART_AI_LIVE_ISSUE)")
	flags.Var(&liveRegister, "live-register", "official, 3D Providers: register.json entry the real call fills (repeatable; or ART_AI_LIVE_REGISTER=ID,ID)")
	artifacts := flags.String("artifacts", "", "official: existing absolute directory (mode 0700, outside the worktree) that keeps the bytes of every fetched artifact")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	for _, path := range []*string{worktree, private, out, reportDir} {
		if *path != "" {
			absolute, err := filepath.Abs(*path)
			if err != nil {
				return err
			}
			*path = absolute
		}
	}
	profile, ok := registry.Profiles()[*version]
	if !ok {
		return fmt.Errorf("unknown version %q", *version)
	}
	if *private == "" {
		return errors.New("-private is required")
	}
	if info, err := os.Stat(*private); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return errors.New("-private must be an existing directory with mode 0700")
	}
	if *artifacts != "" {
		if command != "official" {
			return errors.New("-artifacts applies to the official command only")
		}
		dir, err := artifactsDir(*artifacts, *worktree)
		if err != nil {
			return err
		}
		*artifacts = dir
	}
	stem := strings.ReplaceAll(*version, "/", "-")
	allSteps := profile.Steps
	profile.Steps = selectSteps(command, profile.Steps, *only)
	switch command {
	case "official":
		if err := confirmPaid(profile, *confirm); err != nil {
			return err
		}
		if err := requireDeclaredLive3D(profile, *worktree, *liveIssue, liveRegister); err != nil {
			return err
		}
		vars := seedVars(*seed)
		if *resume != "" {
			earlier := strings.TrimPrefix(*resume, "-")
			previous, err := align.LoadBundle(filepath.Join(*private, stem+tagSuffix(earlier)+".official.bundle.json"))
			if err != nil {
				return err
			}
			seeded := align.SeedFromBundle(allSteps, previous)
			for name, value := range vars {
				seeded[name] = value
			}
			vars = seeded
		}
		return runOfficial(profile, *private, stem+tagSuffix(*tags), *keyEnv, *baseURL, *worktree, *confirm, vars, *artifacts)
	case "export":
		return runExport(profile, allSteps, *private, stem+tagSuffix(*tags), *out, *name, *worktree, *seed, *offering, *resume)
	case "fake":
		return runFake(profile, *private, stem, *fakeURL, *fakeKey)
	case "compare":
		return runCompare(profile, *private, stem, strings.Split(*tags, ","), *reportDir)
	}
	return fmt.Errorf("unknown command %q", command)
}

func seedVars(text string) map[string]string {
	vars := map[string]string{}
	for _, pair := range strings.Split(text, ",") {
		if name, value, ok := strings.Cut(pair, "="); ok && name != "" {
			vars[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	return vars
}

func tagSuffix(tag string) string {
	if tag == "" {
		return ""
	}
	return "." + tag
}

// selectSteps is the script an official or export run executes. -steps picks
// steps by name, opt-in steps included; without it the opt-in steps (the
// costlier acceptance-round requests, and paid requests whose API already has a
// real sample, such as Jimeng's generations-b64, #932) are left out, so a routine refresh keeps
// its usual cost and its -confirm-paid list. The fake and compare commands keep
// every step: the fake is free and compare reads the official bundle.
func selectSteps(command string, steps []align.Step, only string) []align.Step {
	if command == "fake" || command == "compare" {
		return steps
	}
	if only != "" {
		return filterSteps(steps, strings.Split(only, ","))
	}
	var out []align.Step
	for _, step := range steps {
		if !step.OptIn {
			out = append(out, step)
		}
	}
	return out
}

func filterSteps(steps []align.Step, names []string) []align.Step {
	keep := map[string]bool{}
	for _, name := range names {
		keep[strings.TrimSpace(name)] = true
	}
	var out []align.Step
	for _, step := range steps {
		if keep[step.Name] {
			out = append(out, step)
		}
	}
	return out
}

func captureConfig(profile align.Profile, worktree, baseURL string) (align.CaptureConfig, error) {
	config := profile.Capture
	if config.AliasBaseHost {
		parsed, err := url.Parse(baseURL)
		if err != nil || parsed.Host == "" {
			return config, errors.New("base URL has no host to alias")
		}
		config.HostAlias = map[string]string{
			strings.ToLower(parsed.Host): "example.test", strings.ToLower(parsed.Hostname()): "example.test",
		}
	}
	revision, err := exec.Command("git", "-C", worktree, "rev-parse", "HEAD").Output()
	if err != nil {
		return config, err
	}
	catalog, err := os.ReadFile(filepath.Join(worktree, "internal/catalog/default_catalog.json"))
	if err != nil {
		return config, err
	}
	sum := sha256.Sum256(catalog)
	config.AppRevision = strings.TrimSpace(string(revision))
	config.CatalogRevision = hex.EncodeToString(sum[:])
	config.Environment = "isolated-wire-capture"
	config.CapturedAt = time.Now().UTC()
	return config, nil
}

// artifactsDir checks the directory that keeps the bytes of the artifacts an
// official run fetches, which are real models the paid API delivered: an
// absolute path to an existing directory (not a link) with mode 0700 that is
// neither the worktree nor inside it, so none of it can be committed by
// accident. It returns the resolved path. The checks are those of the upstream
// record directory (wirecapture) and run before any request is sent.
func artifactsDir(dir, worktree string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", errors.New("-artifacts must be an absolute path")
	}
	dir = filepath.Clean(dir)
	info, err := os.Lstat(dir)
	switch {
	case err != nil:
		return "", errors.New("-artifacts must be an existing directory")
	case info.Mode()&os.ModeSymlink != 0:
		return "", errors.New("-artifacts must not be a symbolic link")
	case !info.IsDir():
		return "", errors.New("-artifacts must be an existing directory")
	case info.Mode().Perm() != 0o700:
		return "", errors.New("-artifacts must have mode 0700")
	}
	root, err := filepath.EvalSymlinks(worktree)
	if err != nil {
		return "", errors.New("-worktree is unavailable")
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || wirecapture.PathInside(root, resolved) {
		return "", errors.New("-artifacts must be outside the worktree")
	}
	if same, err := wirecapture.SameFileAncestor(root, resolved); err != nil || same {
		return "", errors.New("-artifacts must be outside the worktree")
	}
	return resolved, nil
}

// reportArtifacts lists what an official run kept (out) and what it fetched but
// could not keep (errOut), and returns how many it could not keep.
func reportArtifacts(out, errOut io.Writer, bundle *align.Bundle) int {
	unsaved := 0
	for _, obs := range bundle.Obs {
		for _, artifact := range obs.Artifacts {
			if artifact.File != "" {
				fmt.Fprintf(out, "artifact %s  %s  %d bytes  sha256:%s  (%s %s)\n",
					artifact.File, artifact.Format, artifact.Size, artifact.SHA256, obs.Step, artifact.Field)
				continue
			}
			unsaved++
			fmt.Fprintf(errOut, "artifact not saved: %s %s: %s\n", obs.Step, artifact.Field, artifact.Error)
		}
	}
	return unsaved
}

// confirmPaid refuses an official run that has not acknowledged its paid requests.
func confirmPaid(profile align.Profile, confirm bool) error {
	if confirm {
		return nil
	}
	var paid []string
	for _, step := range profile.Steps {
		if step.Paid {
			paid = append(paid, step.Name)
		}
	}
	return fmt.Errorf("the official run sends %d paid request(s) (%s); pass -confirm-paid", len(paid), strings.Join(paid, ", "))
}

// stringList is a repeatable string flag.
type stringList []string

func (list *stringList) String() string { return strings.Join(*list, ",") }

func (list *stringList) Set(value string) error {
	*list = append(*list, value)
	return nil
}

// notThreeDProviders are the Profiles' Providers known not to generate 3D (2D pictures, matting, chat): they keep the
// dev-test 2D and chat exception of AGENTS.md "上游接口与 Fake". Every other Provider (meshy, tripo, hyper3d, the
// THREE_D_PROVIDERS of live_guard.py, and any Provider a later Profile adds) is treated as 3D, so a new Profile fails
// closed: a real call to it is only allowed on the Issue-declared path.
var notThreeDProviders = map[string]bool{"openai": true, "gemini": true, "jimeng": true, "bailian": true, "matting": true}

// stepBinding is one paid step an official run will send: its name, the Profile's API version and the "METHOD /path" it
// uses. The guard checks that a declared register entry lists that endpoint for that API version.
type stepBinding struct{ Step, API, Endpoint string }

// twoDEndpoints are the paid requests of a 3D Provider's Profile that are 2D pictures (Meshy text-to-image and
// image-to-image): the 2D exception of AGENTS.md "上游接口与 Fake" applies, so they bind nothing, as in the
// endpoint-chain scripts.
var twoDEndpoints = map[string]map[string]bool{"meshy": {"POST /text-to-image": true, "POST /image-to-image": true}}

// liveBindings lists the paid steps the Profile will send (the caller has already applied -steps and the OptIn rule),
// each with the Profile's API version and endpoint. Free probes are not bound: the run as a whole is still declared.
func liveBindings(profile align.Profile) []stepBinding {
	var bindings []stepBinding
	for _, step := range profile.Steps {
		endpoint := step.Method + " " + step.Path
		if !step.Paid || twoDEndpoints[profile.Provider][endpoint] {
			continue
		}
		bindings = append(bindings, stepBinding{Step: step.Name, API: profile.API, Endpoint: endpoint})
	}
	return bindings
}

// requireDeclaredLive3D asks the shared guard (scripts/smoke/live_guard.py, #1004) whether the real 3D call of this
// official run is declared and bound to what it sends: the Issue, register entries that are not real yet whose
// endpoints (and API version) cover every selected paid step, and the Issue's 「真实调用」 section. The checks are the
// guard's, not repeated here; this only calls it and passes its message on. The guard also reads ART_AI_LIVE_ISSUE and
// ART_AI_LIVE_REGISTER from the environment, so the call is made even without the flags.
// A selection that only touches the 2D picture endpoints (Meshy -steps text-to-image,text-to-image-poll,...: their
// creates, polls and deletes) is the 2D exception, as in the endpoint-chain scripts (needs_3d_declaration): it sends
// nothing to a 3D endpoint and is not asked. A free probe of a 3D endpoint in the selection still asks.
func requireDeclaredLive3D(profile align.Profile, worktree, issue string, entries []string) error {
	if notThreeDProviders[profile.Provider] || onlyTwoDSteps(profile) {
		return nil
	}
	return runLiveGuard(worktree, profile.Provider, issue, entries, liveBindings(profile))
}

// onlyTwoDSteps reports whether every selected step is a request to one of the Provider's 2D picture endpoints (the
// endpoint's path itself or a path under it) and at least one of them is paid.
func onlyTwoDSteps(profile align.Profile) bool {
	paid := false
	for _, step := range profile.Steps {
		path := step.Path
		if cut := strings.IndexByte(path, '?'); cut >= 0 {
			path = path[:cut]
		}
		twoD := false
		for endpoint := range twoDEndpoints[profile.Provider] {
			base := endpoint[strings.IndexByte(endpoint, ' ')+1:]
			if path == base || strings.HasPrefix(path, base+"/") {
				twoD = true
				break
			}
		}
		if !twoD {
			return false
		}
		paid = paid || step.Paid
	}
	return paid
}

// liveGuardRegister is a register.json the guard reads instead of the repository's (--register of live_guard.py, #1032).
// Only the tests set it, with a synthetic register, so that the cases that call the real guard do not depend on the
// statuses of the real entries (an entry turns real once its call is backfilled); no flag or environment sets it.
var liveGuardRegister string

// runLiveGuard is a variable so a test can stand in for the guard (the real one reads the Issue with gh).
var runLiveGuard = func(worktree, provider, issue string, entries []string, bindings []stepBinding) error {
	script := filepath.Join(worktree, "scripts", "smoke", "live_guard.py")
	if _, err := os.Stat(script); err != nil {
		return fmt.Errorf("refusing to run: the real 3D declaration guard is not in -worktree (%s)", script)
	}
	command := []string{script, "require", "--provider=" + provider}
	if issue != "" {
		command = append(command, "--live-issue="+issue)
	}
	for _, entry := range entries {
		command = append(command, "--live-register="+entry)
	}
	if liveGuardRegister != "" {
		command = append(command, "--register="+liveGuardRegister)
	}
	for _, binding := range bindings {
		command = append(command, "--step-endpoint="+binding.Step+":"+binding.API+":"+binding.Endpoint)
	}
	var stderr bytes.Buffer
	cmd := exec.Command("python3", command...)
	cmd.Stdout = os.Stderr // the guard's "declared in Issue #N: entries" line is the operator's record of the declaration
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return errors.New(message)
		}
		return fmt.Errorf("refusing to run: the real 3D declaration guard failed: %w", err)
	}
	if message := strings.TrimSpace(stderr.String()); message != "" {
		fmt.Fprintln(os.Stderr, message)
	}
	return nil
}

func runOfficial(profile align.Profile, private, stem, keyEnv, baseURL, worktree string, confirm bool, vars map[string]string, artifacts string) error {
	if err := confirmPaid(profile, confirm); err != nil {
		return err
	}
	key := os.Getenv(keyEnv)
	if keyEnv == "" || key == "" {
		return errors.New("-key-env must name a set environment variable")
	}
	if baseURL == "" {
		baseURL = profile.Official
	}
	tee := align.NewTee(nil)
	defer func() { _ = tee.Save(filepath.Join(private, stem+".official.raw.json")) }()
	// Opt-in (#220): with ART_AI_UPSTREAM_RECORD_DIR and _ACK=1 set, every
	// official exchange is also written, already sanitized, as a record that
	// `draft` turns into a candidate. Off by default; half-set switches fail.
	recorder, connection, err := officialRecorder(profile, worktree, baseURL)
	if err != nil {
		return err
	}
	var transport http.RoundTripper = tee
	if recorder != nil {
		transport = recorder.Wrap(connection, tee)
		defer func() {
			fmt.Printf("upstream records: %d written, %d skipped\n", recorder.Written(), recorder.Skipped())
			if writeErr := recorder.WriteError(); writeErr != nil {
				fmt.Fprintln(os.Stderr, "fake-upstream-align: upstream record:", writeErr)
			}
		}()
	}
	bundle, runErr := align.Run(context.Background(), profile.Provider, profile.API, align.Target{
		Name: "official", BaseURL: baseURL, Key: key,
		Client:   &http.Client{Transport: transport, Timeout: 5 * time.Minute},
		Download: &http.Client{Timeout: 5 * time.Minute}, ArtifactDir: artifacts,
	}, profile.Steps, nil, vars)
	if bundle != nil {
		unsaved := 0
		if artifacts != "" {
			unsaved = reportArtifacts(os.Stdout, os.Stderr, bundle)
		}
		if err := align.SaveBundle(filepath.Join(private, stem+".official.bundle.json"), bundle); err != nil {
			return err
		}
		fmt.Printf("official: %d request(s), %d paid, bundle saved\n", bundle.Requests, bundle.PaidRequests)
		if runErr == nil && unsaved > 0 {
			runErr = fmt.Errorf("%d fetched artifact(s) were not saved", unsaved)
		}
	}
	return runErr
}

func runExport(profile align.Profile, allSteps []align.Step, private, stem, out, name, worktree, seed, offering, resumeTag string) error {
	if out == "" || name == "" {
		return errors.New("-out and -name are required")
	}
	bundle, err := align.LoadBundle(filepath.Join(private, stem+".official.bundle.json"))
	if err != nil {
		return err
	}
	replay, err := align.LoadReplay(filepath.Join(private, stem+".official.raw.json"))
	if err != nil {
		return err
	}
	config, err := captureConfig(profile, worktree, bundle.BaseURL)
	if err != nil {
		return err
	}
	if captured, parseErr := time.Parse(time.RFC3339, bundle.RanAt); parseErr == nil {
		config.CapturedAt = captured
	}
	evidence := filepath.Join(private, "evidence")
	if err := os.MkdirAll(evidence, 0o700); err != nil {
		return err
	}
	capture, err := align.NewCapture(config, worktree, evidence)
	if err != nil {
		return err
	}
	defer capture.Close()
	// The ids earlier steps of the official run produced seed the selected
	// steps; -vars wins over them.
	vars := align.SeedFromBundle(allSteps, bundle)
	if resumeTag != "" {
		previous, err := align.LoadBundle(filepath.Join(private, strings.Split(stem, ".")[0]+tagSuffix(strings.TrimPrefix(resumeTag, "-"))+".official.bundle.json"))
		if err != nil {
			return err
		}
		for name, value := range align.SeedFromBundle(allSteps, previous) {
			if _, set := vars[name]; !set {
				vars[name] = value
			}
		}
	}
	for name, value := range seedVars(seed) {
		vars[name] = value
	}
	// Re-run the script offline against the saved official exchanges so the
	// recorder sees exactly what the official run exchanged.
	again, err := align.Run(context.Background(), profile.Provider, profile.API, align.Target{
		Name: "official-replay", BaseURL: bundle.BaseURL, Key: "replay",
		Client:    &http.Client{Transport: capture.Transport(replay)},
		SkipFetch: true, NoPollDelay: true,
		Download: &http.Client{Transport: offlineTransport{}},
		// The export runs offline: files that came from an earlier artifact are the
		// bytes the official request carried.
		FileHook: replay.MultipartFile,
		FormHook: func(name, value string) string {
			if align.DynamicString(value) {
				return "id-form-" + name
			}
			return value
		},
	}, profile.Steps, nil, vars)
	if err != nil {
		return err
	}
	again.Obs = mergeFetch(again.Obs, bundle.Obs)
	candidate, err := capture.Export(worktree, out, name, offering, again)
	if err != nil {
		return err
	}
	fmt.Println("exported", filepath.Base(candidate))
	return nil
}

// officialRecorder builds the opt-in upstream recorder from the environment,
// or nil when it is off.
func officialRecorder(profile align.Profile, worktree, baseURL string) (*wirefixture.UpstreamRecorder, string, error) {
	if os.Getenv(wirefixture.EnvUpstreamRecordDir) == "" && os.Getenv(wirefixture.EnvUpstreamRecordAck) == "" {
		return nil, "", nil
	}
	config, err := captureConfig(profile, worktree, baseURL)
	if err != nil {
		return nil, "", err
	}
	connection := config.Connection
	if connection == "" {
		connection = strings.ReplaceAll(profile.Provider+"-"+profile.API, "/", "-")
	}
	defaults := wirefixture.Metadata{
		Scenario: "upstream-record", APIVersion: config.APIVersion, AppRevision: config.AppRevision,
		CatalogRevision: config.CatalogRevision, Environment: config.Environment, CapturedAt: config.CapturedAt,
	}
	recorder, err := wirefixture.UpstreamRecorderFromEnv(os.Getenv, worktree, defaults)
	return recorder, connection, err
}

// runDraft converts sanitized upstream records into a candidate draft
// (<name>.candidate.json, .policy.json, .meta.json) in a 0700 directory
// outside the worktree. It reads only local files and sends no request.
func runDraft(args []string) error {
	flags := flag.NewFlagSet("draft", flag.ContinueOnError)
	records := flags.String("records", "", "0700 directory written by the upstream recorder")
	out := flags.String("out", "", "existing 0700 directory outside the worktree for the draft")
	name := flags.String("name", "", "draft file name stem")
	connection := flags.String("connection", "", "only keep records of this connection")
	offering := flags.String("offering", "", "Catalog Offering id recorded in the meta")
	worktree := flags.String("worktree", ".", "repository checkout")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *records == "" || *out == "" || *name == "" {
		return errors.New("-records, -out and -name are required")
	}
	for _, path := range []*string{records, out, worktree} {
		absolute, err := filepath.Abs(*path)
		if err != nil {
			return err
		}
		*path = absolute
	}
	if info, err := os.Stat(*records); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return errors.New("-records must be an existing directory with mode 0700")
	}
	exchanges, skipped, err := wirefixture.LoadUpstreamRecords(*records)
	if err != nil {
		return err
	}
	if *connection != "" {
		kept := exchanges[:0]
		for _, exchange := range exchanges {
			if exchange.Metadata.Connection == *connection {
				kept = append(kept, exchange)
			}
		}
		exchanges = kept
	}
	draft, err := wirefixture.WriteDraftCandidate(*worktree, *out, *name, *offering, exchanges)
	if err != nil {
		return err
	}
	fmt.Printf("draft: %d exchange(s), %d skipped record(s) -> %s\n", draft.Exchanges, skipped, filepath.Base(draft.Candidate))
	return nil
}

// mergeFetch keeps the artifacts the live run fetched (the replay skips them).
func mergeFetch(replayed, live []align.Obs) []align.Obs {
	byStep := map[string][]align.ArtifactObs{}
	for _, obs := range live {
		byStep[obs.Step] = obs.Artifacts
	}
	for i := range replayed {
		replayed[i].Artifacts = byStep[replayed[i].Step]
	}
	return replayed
}

func runFake(profile align.Profile, private, stem, fakeURL, fakeKey string) error {
	target := align.Target{Name: "fake", Key: fakeKey, NoPollDelay: true, BodyHook: profile.FakeBodyHook}
	if fakeURL == "" {
		handler, prefix, err := registry.Handler(profile.Provider + "/" + profile.API)
		if err != nil {
			return err
		}
		server := httptest.NewServer(handler)
		defer server.Close()
		fakeURL = server.URL + prefix
	}
	target.BaseURL = fakeURL
	bundle, err := align.Run(context.Background(), profile.Provider, profile.API, target, profile.Steps, nil, nil)
	if bundle != nil {
		if saveErr := align.SaveBundle(filepath.Join(private, stem+".fake.bundle.json"), bundle); saveErr != nil {
			return saveErr
		}
		fmt.Printf("fake: %d request(s)\n", bundle.Requests)
	}
	return err
}

func runCompare(profile align.Profile, private, stem string, tags []string, reportDir string) error {
	if reportDir == "" {
		return errors.New("-report-dir is required")
	}
	var official *align.Bundle
	for _, tag := range tags {
		part, err := align.LoadBundle(filepath.Join(private, stem+tagSuffix(strings.TrimSpace(tag))+".official.bundle.json"))
		if err != nil {
			return err
		}
		if official == nil {
			official = part
			continue
		}
		official.Obs = append(official.Obs, part.Obs...)
		official.Requests += part.Requests
		official.PaidRequests += part.PaidRequests
	}
	if official == nil {
		return errors.New("-tags is required")
	}
	fake, err := align.LoadBundle(filepath.Join(private, stem+".fake.bundle.json"))
	if err != nil {
		return err
	}
	report := align.Compare(official, fake, profile.Official, official.RanAt[:10], profile.Notes, profile.RequestNotes...)
	for _, version := range registry.Versions() {
		if version.Provider+"/"+version.API != profile.Provider+"/"+profile.API {
			continue
		}
		for _, endpoint := range version.Endpoints {
			report.Endpoints = append(report.Endpoints, align.EndpointRow{
				Endpoint: endpoint.Key(), Evidence: string(endpoint.Evidence), Sample: endpoint.Sample,
				DocURL: endpoint.DocURL, CheckedAt: endpoint.CheckedAt, Note: endpoint.Note,
			})
		}
	}
	markdown := report.Markdown()
	if err := os.WriteFile(filepath.Join(reportDir, "alignment-report.md"), []byte(markdown), 0o644); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(reportDir, "alignment-report.json"), append(raw, '\n'), 0o644); err != nil {
		return err
	}
	unexplained := report.Unexplained()
	fmt.Printf("diffs: %d (unexplained %d)\n", len(report.Diffs), len(unexplained))
	for _, diff := range unexplained {
		fmt.Println("  UNEXPLAINED", diff.Key())
	}
	if len(unexplained) > 0 {
		return errors.New("unexplained differences")
	}
	return nil
}

// offlineTransport fails every request: an export never touches the network.
type offlineTransport struct{}

func (offlineTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("offline export: no network access")
}
