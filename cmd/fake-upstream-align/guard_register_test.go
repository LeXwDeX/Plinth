package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// #1032: the cases that call the real guard (scripts/smoke/live_guard.py) read a synthetic register.json, handed to the
// guard subprocess with --register, and not the repository's register.json: an entry turns `real` once its call is
// backfilled, and a case written against it ("tripo-v3/p-series-face-limit is a gap") would then stop at "already
// real" before it reaches the binding it was written to test. The entries here carry every status the cases need, under
// IDs of their own.
type syntheticEntry struct {
	ID        string   `json:"id"`
	Provider  string   `json:"provider"`
	API       string   `json:"api"`
	Status    string   `json:"status"`
	Endpoints []string `json:"endpoints"`
}

const (
	synTripoGap         = "syn-tripo/gap"
	synTripoConstructed = "syn-tripo/constructed"
	synTripoReal        = "syn-tripo/real"
	synMeshyV1Gap       = "syn-meshy-v1/gap"
	synMeshyV2Built     = "syn-meshy-v2/constructed"
	synMeshyV2Real      = "syn-meshy-v2/real"
)

func syntheticEntries() []syntheticEntry {
	return []syntheticEntry{
		{synTripoGap, "tripo", "v3", "gap", []string{"POST /generation/text-to-model", "POST /generation/image-to-model"}},
		{synTripoConstructed, "tripo", "v3", "constructed", []string{"POST /animations/rig"}},
		{synTripoReal, "tripo", "v3", "real", []string{"GET /account/balance", "POST /generation/text-to-model"}},
		{synMeshyV1Gap, "meshy", "openapi-v1", "gap", []string{"POST /image-to-3d", "POST /text-to-3d"}},
		{synMeshyV2Built, "meshy", "openapi-v2", "constructed", []string{"POST /image-to-3d", "POST /text-to-3d"}},
		{synMeshyV2Real, "meshy", "openapi-v2", "real", []string{"POST /text-to-3d"}},
	}
}

// useRegister writes entries as a register.json in a temp directory and makes the guard subprocess read it.
func useRegister(t *testing.T, entries []syntheticEntry) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"version": 1, "entries": entries})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "register.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	original := liveGuardRegister
	liveGuardRegister = path
	t.Cleanup(func() { liveGuardRegister = original })
	t.Setenv("ART_AI_LIVE_ACK", "") // the guard refuses --register while the live switch is on
	return path
}

func useSyntheticRegister(t *testing.T) string {
	t.Helper()
	return useRegister(t, syntheticEntries())
}

// useIssueBody puts a gh on PATH that answers `gh issue view` with this body, so the guard reads the Issue without the
// network (the stand-in is a shell script).
func useIssueBody(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the gh stand-in is a shell script")
	}
	dir := t.TempDir()
	bodyFile := filepath.Join(dir, "body.md")
	if err := os.WriteFile(bodyFile, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncat '" + bodyFile + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func declaringIssueBody(entries ...string) string {
	return "## 真实调用\n\n是否允许走真实：允许\n\n" + strings.Join(entries, "\n") + "\n"
}

// captureStderr returns what f writes to os.Stderr (the guard's NOTICE lines are passed on there).
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	original := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = original }()
	f()
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const keyCheck = "-key-env must name a set environment variable"

// A declared run passes the guard against the synthetic register and goes on to the next check (the missing key); the
// api version of the entry decides which Meshy call it declares.
func TestOfficialDeclaredStepsPassTheGuardAgainstASyntheticRegister(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "")
	t.Setenv("ART_AI_LIVE_ISSUE", "")
	t.Setenv("ART_AI_LIVE_REGISTER", "")
	useSyntheticRegister(t)
	useIssueBody(t, declaringIssueBody(synTripoGap, synTripoConstructed, synMeshyV1Gap, synMeshyV2Built))
	upstream, hits := countingUpstream(t)
	for name, c := range map[string]struct {
		version, steps, entry string
	}{
		"a constructed entry declares the step it lists": {"tripo/v3", "rig", synTripoConstructed},
		"a gap entry declares the step it lists":         {"tripo/v3", "text-to-model", synTripoGap},
		"a v1 entry declares a v1 call":                  {"meshy/openapi-v1", "image-to-3d", synMeshyV1Gap},
		"a v2 entry declares the v2 text-to-3d steps":    {"meshy/openapi-v2", "", synMeshyV2Built},
	} {
		t.Run(name, func(t *testing.T) {
			args := []string{"-confirm-paid", "-live-issue", "1032", "-live-register", c.entry}
			if c.steps != "" {
				args = append(args, "-steps", c.steps)
			}
			err := run(officialArgs(t, c.version, upstream.URL, args...))
			if err == nil || !strings.Contains(err.Error(), keyCheck) {
				t.Fatalf("a declared step must pass the guard and stop at the key check, got %v", err)
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("%d request(s) were sent", hits.Load())
	}
}

// A bound endpoint that register entries already real also list is a NOTICE, not a refusal.
func TestOfficialNoticesAnEndpointThatRealEntriesAlsoList(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "")
	t.Setenv("ART_AI_LIVE_ISSUE", "")
	t.Setenv("ART_AI_LIVE_REGISTER", "")
	useSyntheticRegister(t)
	useIssueBody(t, declaringIssueBody(synTripoGap))
	upstream, _ := countingUpstream(t)
	var err error
	stderr := captureStderr(t, func() {
		err = run(officialArgs(t, "tripo/v3", upstream.URL, "-confirm-paid", "-steps", "text-to-model", "-live-issue", "1032", "-live-register", synTripoGap))
	})
	if err == nil || !strings.Contains(err.Error(), keyCheck) {
		t.Fatalf("got %v", err)
	}
	for _, want := range []string{"NOTICE: step 'text-to-model' sends POST /generation/text-to-model (v3)", synTripoReal} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	if !strings.Contains(stderr, "register entries read from") {
		t.Fatalf("a run that read a synthetic register must say so:\n%s", stderr)
	}
}

// The injected path is the one the guard reads: an unreadable one refuses (it does not fall back to the repository's
// register.json), and flipping the status of the entry a case uses changes only that case's answer, so a case that
// depended on a real entry's status would lose its assertion when the entry is backfilled while the cases here, which
// own their entries, do not.
func TestOfficialGuardCasesFollowTheInjectedRegisterNotTheRealOne(t *testing.T) {
	t.Setenv("ALIGN_GUARD_KEY", "dummy-not-a-key")
	t.Setenv("ART_AI_LIVE_ISSUE", "")
	t.Setenv("ART_AI_LIVE_REGISTER", "")
	t.Setenv("ART_AI_LIVE_ACK", "")
	// every case refuses before the Issue is read; should one get that far, it reads this stand-in, not the network
	useIssueBody(t, "## 背景\n\nx\n")
	upstream, hits := countingUpstream(t)
	declare := func() error {
		return run(officialArgs(t, "tripo/v3", upstream.URL, "-confirm-paid", "-steps", "rig", "-live-issue", "1032", "-live-register", synTripoGap))
	}

	original := liveGuardRegister
	liveGuardRegister = filepath.Join(t.TempDir(), "missing", "register.json")
	t.Cleanup(func() { liveGuardRegister = original })
	if err := declare(); err == nil || !strings.Contains(err.Error(), "cannot read the fake register") {
		t.Fatalf("an unreadable injected register must refuse, got %v", err)
	}

	// before the backfill: the entry is a gap that does not list the rig step, so the binding is what refuses
	useSyntheticRegister(t)
	if err := declare(); err == nil || !strings.Contains(err.Error(), "step 'rig' sends POST /animations/rig (v3)") {
		t.Fatalf("an entry that does not list the step must be refused by step, got %v", err)
	}
	// after the backfill: every entry a case could have used is real; the guard now stops at "already real" first,
	// which is what a case written against the real register would have met
	backfilled := syntheticEntries()
	for i := range backfilled {
		backfilled[i].Status = "real"
	}
	useRegister(t, backfilled)
	if err := declare(); err == nil || !strings.Contains(err.Error(), "already real") {
		t.Fatalf("got %v", err)
	}
	// back on the case's own register the answer is the binding again: it follows the injected file only, so the
	// repository's register.json (never read here) cannot change it
	useSyntheticRegister(t)
	if err := declare(); err == nil || !strings.Contains(err.Error(), "step 'rig' sends POST /animations/rig (v3)") {
		t.Fatalf("got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("%d request(s) were sent", hits.Load())
	}
}
