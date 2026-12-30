package local

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// declaredMemberZIP is a 3MF package whose model member stores packed bytes and
// declares expanded ones; each further size is one more member that stores a
// single byte. The refusals under test read headers only.
func declaredMemberZIP(t *testing.T, packed int64, expanded uint64, further ...uint64) *os.File {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "declared.3mf"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	archive := zip.NewWriter(file)
	for name, body := range map[string]string{
		"[Content_Types].xml": `<Types xmlns="` + packageTypesNamespace + `"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="model" ContentType="` + packageModelContentType + `"/></Types>`,
		"_rels/.rels":         `<Relationships xmlns="` + packageRelationshipsNamespace + `"><Relationship Target="/3D/3dmodel.model" Id="r" Type="` + packageStartPartType + `"/></Relationships>`,
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, body); err != nil {
			t.Fatal(err)
		}
	}
	entry, err := archive.CreateRaw(&zip.FileHeader{Name: "3D/3dmodel.model", Method: zip.Deflate, CompressedSize64: uint64(packed), UncompressedSize64: expanded})
	if err != nil {
		t.Fatal(err)
	}
	block := make([]byte, 1<<20)
	for left := packed; left > 0; left -= int64(len(block)) {
		if _, err := entry.Write(block[:min(left, int64(len(block)))]); err != nil {
			t.Fatal(err)
		}
	}
	for index, size := range further {
		entry, err := archive.CreateRaw(&zip.FileHeader{Name: fmt.Sprintf("Metadata/extra%d.bin", index), Method: zip.Deflate, CompressedSize64: 1, UncompressedSize64: size})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte{0}); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return file
}

// A model whose own size explains the expansion is "too large"; a small file, or
// a large one with a header no compression explains, is not (#1395). Only the
// first may be skipped and called too large.
func TestOnlyARealLargeArchiveIsASizeVerdict1395(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 150 MiB files")
	}
	for _, test := range []struct {
		name            string
		packed          int64
		expanded        uint64
		further         []uint64
		plain, profiled string
	}{
		{"large file", 150 << 20, 1<<30 + 1<<20, nil, "zip_size_limit", "xml_size_limit"},
		{"large file, impossible header", 150 << 20, 1 << 40, nil, "archive_expansion_limit", "archive_expansion_limit"},
		{"small file", 1 << 20, 1<<30 + 1<<20, nil, "archive_expansion_limit", "archive_expansion_limit"},
		{"large file, members that add up", 150 << 20, 600 << 20, []uint64{500 << 20}, "zip_size_limit", "zip_size_limit"},
		// No member alone is out of proportion; together they are.
		{"large file, impossible total", 150 << 20, 1000 << 20, []uint64{1000 << 20}, "archive_expansion_limit", "archive_expansion_limit"},
		// The 1 GiB bound is passed before the members add up to an impossible total.
		{"large file, impossible total after the bound", 150 << 20, 600 << 20, []uint64{500 << 20, 500 << 20}, "archive_expansion_limit", "archive_expansion_limit"},
		// The model alone is over the bound and plausible; the package is not.
		{"large file, impossible total around a large model", 150 << 20, 1<<30 + 1<<20, []uint64{500 << 20}, "archive_expansion_limit", "archive_expansion_limit"},
		{"large file, total past 64 bits", 150 << 20, 1000 << 20, []uint64{1<<64 - 2}, "archive_expansion_limit", "archive_expansion_limit"},
	} {
		file := declaredMemberZIP(t, test.packed, test.expanded, test.further...)
		if got := inspectionReasonOf(inspectDeliveredAsset(file, "model", "3mf", "model/3mf")); got != test.plain {
			t.Errorf("%s: reason = %q, want %q", test.name, got, test.plain)
		}
		// Meshy 7.5 multiview declares this profile for its 3MF.
		if got := inspectionReasonOf(inspectProfiledAsset(context.Background(), file, schema.DeliveryProfile3MFPackageV1, "model", "3mf", "model/3mf")); got != test.profiled {
			t.Errorf("%s: profiled reason = %q, want %q", test.name, got, test.profiled)
		}
	}
}

// gatedReader reports its first read and then waits for the gate.
type gatedReader struct {
	started chan struct{}
	gate    chan struct{}
	body    io.Reader
	begun   bool
}

func (r *gatedReader) Read(p []byte) (int, error) {
	if !r.begun {
		r.begun = true
		close(r.started)
		<-r.gate
	}
	return r.body.Read(p)
}

func TestLargeUSDCInspectionsRunOneAtATime1395(t *testing.T) {
	size := maxUSDCBytes + 1
	inspect := func(reader *gatedReader, done chan<- error) {
		go func() { done <- inspectUSDC(reader, size, nil, "", newInspectionWorkBudgetForSize(size)) }()
	}
	first := &gatedReader{started: make(chan struct{}), gate: make(chan struct{}), body: bytes.NewReader(nil)}
	second := &gatedReader{started: make(chan struct{}), gate: make(chan struct{}), body: bytes.NewReader(nil)}
	close(second.gate)
	firstDone, secondDone := make(chan error, 1), make(chan error, 1)
	inspect(first, firstDone)
	<-first.started
	inspect(second, secondDone)
	select {
	case <-second.started:
		t.Fatal("two large USDC layers were read at the same time")
	case <-time.After(200 * time.Millisecond):
	}
	// A layer within the floor does not queue behind the large one.
	small := make(chan error, 1)
	go func() { small <- inspectUSDC(bytes.NewReader(make([]byte, 88)), 88, nil, "", nil) }()
	select {
	case <-small:
	case <-time.After(5 * time.Second):
		t.Fatal("a small USDC waited for the large slot")
	}
	close(first.gate)
	for _, done := range []chan error{firstDone, secondDone} {
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("an empty layer passed")
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the large slot was not released")
		}
	}
}

// canceledOnWait ends as soon as someone waits for it: storing and scanning only
// poll Err, and the large slot is the first to ask for Done. A deadline would have
// to guess how long the 128 MiB before that take (over 2 s under -race on a busy runner).
type canceledOnWait struct {
	context.Context
	cancel context.CancelFunc
	waited atomic.Bool
}

func (c *canceledOnWait) Done() <-chan struct{} {
	c.waited.Store(true)
	c.cancel()
	return c.Context.Done()
}

// A wait that is canceled is no verdict on the file: the same bytes are stored on
// the next pass.
func TestWaitForTheLargeUSDCSlotEndsWithItsContext1395(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a USDC over 128 MiB")
	}
	crate, _ := usdcLargeVec2fFixture(t, 1<<20)
	usdz := usdcTestZIP(t, crate, true, false)
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(ctx context.Context) error {
		_, err := store.Put(ctx, generation.AssetWrite{AssetID: "large", OwnerID: "owner", TaskID: "task", AttemptID: "attempt",
			Role: "model", Variant: "usdz", Ordinal: 1, MediaType: "model/vnd.usdz+zip", MaxBytes: maxArchiveBytes, Body: bytes.NewReader(usdz)})
		return err
	}
	largeUSDCSlot <- struct{}{}
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &canceledOnWait{Context: parent, cancel: cancel}
	err = put(ctx)
	<-largeUSDCSlot
	if !ctx.waited.Load() {
		t.Fatalf("the file never waited for the large slot: %v", err)
	}
	var diagnosed generation.DiagnosedAssetStorageError
	if !errors.As(err, &diagnosed) || diagnosed.StorageDiagnostic().Stage != "inspect_unavailable" || !strings.Contains(err.Error(), "等待大型 USDC 检查时被取消") {
		t.Fatalf("canceled wait = %v", err)
	}
	if failure, ok := generation.AssetStoreRejection(err, "model", "usdz"); !ok || !failure.Retryable {
		t.Fatalf("canceled wait is not retryable: %+v", failure)
	}
	if err := put(context.Background()); err != nil {
		t.Fatalf("the same file after the wait: %v", err)
	}
}

// Exactly inspectionWorkPerByte times the delivered file is still a real size.
func TestDeclaredSizeReasonBoundary1395(t *testing.T) {
	const delivered = 150 << 20
	for declared, want := range map[uint64]string{8 * delivered: "zip_size_limit", 8*delivered + 1: "archive_expansion_limit"} {
		if got := declaredSizeReason("zip_size_limit", delivered, declared); got != want {
			t.Errorf("declared %d: reason = %q, want %q", declared, got, want)
		}
	}
}
