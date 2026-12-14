// Package fbx runs the pinned ufbx-based static-mesh extractor (extract.wasm)
// inside wazero (#956). The module only parses an FBX scene and returns welded
// triangle primitives baked at the pose stored in the file; bones, skin weights,
// animation and blend shapes are reported but never exported. Packing the result
// into a GLB is the caller's job (internal/assets/modelimport). This is not the
// structure checker isolation_fbx.go of the parent package, which inspects a
// delivered binary FBX and extracts nothing.
package fbx

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

//go:embed extract.wasm
var extractModule []byte

const (
	requestMagic  uint32 = 0x58424650 // "PFBX"
	responseMagic uint32 = 0x52424650 // "PFBR"
	protoVersion  uint32 = 1
	requestSize          = 56
	responseSize         = 200
	maxGuestSize  uint64 = math.MaxUint32 // largest size_t inside the wasm32 guest
	// maxWasmPages is the memory maximum extract.wasm declares (build.sh links it
	// with --max-memory=2147483648). wazero silently lowers a larger runtime limit
	// to the module's own maximum, so a bigger MemoryPages would not raise the
	// guest ceiling; reject it instead of measuring under a ceiling that never applied.
	maxWasmPages uint32 = 32768
	// MaxMemoryPages is that maximum, for callers that declare a ceiling: a
	// Product Schema value above it can never apply.
	MaxMemoryPages = maxWasmPages
	// maxTriangles keeps the guest's per-part vertex scratch (3 corners x 32-byte
	// vertex per triangle) below the wasm32 size_t range, so the allocation size
	// cannot wrap into a small buffer.
	maxTriangles uint64 = maxGuestSize / 96
)

// checkPages rejects a memory ceiling above the module's own maximum (wazero
// would ignore it, and panics above 65536) or one that cannot hold any module (zero).
func checkPages(pages uint32) error {
	if pages == 0 || pages > maxWasmPages {
		return fmt.Errorf("fbx: MemoryPages must be in 1..%d, got %d", maxWasmPages, pages)
	}
	return nil
}

// Status values mirror the C module.
const (
	StatusOK          uint32 = 0
	StatusBadRequest  uint32 = 1
	StatusInvalid     uint32 = 2
	StatusUnsupported uint32 = 3
	StatusBudget      uint32 = 4
	StatusInternal    uint32 = 5
)

// Flag bits reported by the module.
const (
	FlagHasSkin        uint32 = 1 << 0
	FlagHasAnimation   uint32 = 1 << 1
	FlagHasBlendShapes uint32 = 1 << 2
	FlagDroppedTexture uint32 = 1 << 3
	FlagNoGeometry     uint32 = 1 << 4
)

// Limits are the per-call budgets. The product fills them from the Product
// Schema and the static model profile (modelimport.convertFBX); DefaultLimits
// only parameterises the tests and measurements.
type Limits struct {
	MaxInputBytes  uint64        // declared FBX length
	MaxOutputBytes uint64        // response size, enforced both in wasm and by the host writer
	MaxUfbxBytes   uint64        // ufbx memory_limit, applied to temp and to result allocators
	MaxTriangles   uint64        // triangles over all mesh instances
	MemoryPages    uint32        // wazero linear-memory ceiling, 64 KiB pages
	Timeout        time.Duration // wall clock for one conversion
}

// DefaultLimits is a starting point measured in the feasibility run, not a decision.
func DefaultLimits() Limits {
	return Limits{
		MaxInputBytes:  100 << 20,
		MaxOutputBytes: 256 << 20,
		MaxUfbxBytes:   768 << 20,
		MaxTriangles:   4_000_000,
		MemoryPages:    32768, // 2 GiB
		Timeout:        60 * time.Second,
	}
}

type Material struct {
	BaseColor [4]float32
	Texture   int32 // index into Result.Textures, -1 when none
}

type Primitive struct {
	Material  uint32
	Positions []float32 // xyz, glTF space: right-handed, +Y up, metres
	Normals   []float32
	UVs       []float32 // empty when the mesh has none; v already flipped for glTF
	Indices   []uint32
}

type Texture struct {
	MIME string // image/png or image/jpeg
	Data []byte
}

type Result struct {
	Status        uint32
	Message       string
	Flags         uint32
	FileVersion   uint32
	Warnings      uint32
	Bones         uint32
	AnimStacks    uint32
	OriginalUnitM float64
	OriginalUp    uint32
	MemoryPages   uint32 // linear memory size at exit; wasm memory never shrinks, so this is the peak
	Materials     []Material
	Primitives    []Primitive
	Textures      []Texture
}

// ErrFault marks a failure of the sandbox itself rather than a verdict of the
// module on the file: a trap, a response that does not follow the protocol or a
// run that ended without one. Callers report it as an unreadable file; it is
// never a statement about the host.
var ErrFault = errors.New("fbx: module fault")

// Error carries the module's status so callers can map it to Schema text.
type Error struct {
	Status  uint32
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("fbx: status %d: %s", e.Status, e.Message) }

type engine struct {
	pages    uint32
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
}

// One conversion runs at a time in the process, and one engine is kept: the
// runtime for the memory ceiling of the latest call (#1069). Engines used to be
// cached per page count and never released, so a Catalog change of
// `max_fbx_memory_pages` left the old sandbox in memory beside the new one while
// old and new Tasks overlapped. The slot is held for the whole call, so a ceiling
// that differs from the kept engine's replaces it only while nothing runs on it.
// Calls were already serial (a slot per engine, and one engine in practice), so
// this changes no throughput; the cost is a recompile when the ceiling changes.
// Only a Catalog edit changes the ceiling, but while calls under the old and the
// new value overlap (Tasks still running or retried from before the edit, beside
// new ones), they alternate between the two values and each alternation
// recompiles the module, during which every other conversion waits on the slot
// (#1166). The overlap ends when the calls under the old value finish; a stable
// ceiling compiles once. Keeping two engines would bring back the memory this
// single slot exists to release, so the cost is accepted.
var (
	slot    = make(chan struct{}, 1)
	current *engine // guarded by slot
)

// CompileTime reports how long a cold runtime plus wazero compilation takes.
func CompileTime(ctx context.Context, pages uint32) (time.Duration, error) {
	if err := checkPages(pages); err != nil {
		return 0, err
	}
	start := time.Now()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(pages).WithCloseOnContextDone(true))
	defer rt.Close(ctx)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return 0, err
	}
	if _, err := rt.CompileModule(ctx, extractModule); err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

// ImportedFunctions lists the host imports the module needs (module.name), for auditing.
func ImportedFunctions(ctx context.Context) ([]string, error) {
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
	c, err := rt.CompileModule(ctx, extractModule)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range c.ImportedFunctions() {
		m, n, _ := f.Import()
		names = append(names, m+"."+n)
	}
	return names, nil
}

// engineFor returns the engine for the given ceiling, replacing the kept one
// when the ceiling differs. The caller holds the slot, so the replaced engine has
// no run in flight.
func engineFor(pages uint32) (*engine, error) {
	if current != nil && current.pages == pages {
		return current, nil
	}
	if current != nil {
		_ = current.runtime.Close(context.Background())
		current = nil
	}
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(pages).WithCloseOnContextDone(true))
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		_ = rt.Close(ctx)
		return nil, err
	}
	compiled, err := rt.CompileModule(ctx, extractModule)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, err
	}
	current = &engine{pages: pages, runtime: rt, compiled: compiled}
	return current, nil
}

type boundedWriter struct {
	buf   bytes.Buffer
	limit int
}

var errOutputLimit = errors.New("fbx: output exceeds limit")

func (w *boundedWriter) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.buf.Len() {
		return 0, errOutputLimit
	}
	return w.buf.Write(p)
}

// Extract converts one FBX file. It never opens files, sockets or clocks: the
// module is instantiated with only stdin/stdout and no preopens.
func Extract(ctx context.Context, fbx []byte, lim Limits) (*Result, error) {
	if lim.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, lim.Timeout)
		defer cancel()
	}
	if err := checkPages(lim.MemoryPages); err != nil {
		return nil, err
	}
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	e, err := engineFor(lim.MemoryPages)
	if err != nil {
		return nil, err
	}
	// The guest is wasm32: it casts these to a 32-bit size_t, so a value of
	// 4 GiB or more would wrap (and a ufbx memory_limit of 0 means unlimited).
	// Clamp instead of letting a large limit turn into a tiny or disabled one.
	lim.MaxOutputBytes = min(lim.MaxOutputBytes, maxGuestSize)
	lim.MaxUfbxBytes = min(lim.MaxUfbxBytes, maxGuestSize)
	lim.MaxTriangles = min(lim.MaxTriangles, maxTriangles)
	if lim.MaxUfbxBytes == 0 {
		return nil, errors.New("fbx: MaxUfbxBytes must be positive")
	}
	header := make([]byte, requestSize)
	binary.LittleEndian.PutUint32(header[0:], requestMagic)
	binary.LittleEndian.PutUint32(header[4:], protoVersion)
	binary.LittleEndian.PutUint64(header[16:], lim.MaxOutputBytes)
	binary.LittleEndian.PutUint64(header[24:], lim.MaxUfbxBytes)
	binary.LittleEndian.PutUint64(header[32:], lim.MaxTriangles)
	binary.LittleEndian.PutUint64(header[40:], lim.MaxInputBytes)
	binary.LittleEndian.PutUint64(header[48:], uint64(len(fbx)))
	out := &boundedWriter{limit: int(min(lim.MaxOutputBytes, uint64(math.MaxInt-responseSize))) + responseSize}
	cfg := wazero.NewModuleConfig().WithName("").
		WithStdin(io.MultiReader(bytes.NewReader(header), bytes.NewReader(fbx))).
		WithStdout(out)
	mod, runErr := e.runtime.InstantiateModule(experimental.WithMemoryAllocator(ctx, memoryAllocator()), e.compiled, cfg)
	if mod != nil {
		_ = mod.Close(context.Background())
	}
	// A deadline that fires after the guest already finished cleanly must not
	// discard a complete response; only a run the context interrupted fails.
	if runErr != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if out.buf.Len() < responseSize {
		if runErr != nil {
			return nil, fmt.Errorf("%w: module failed: %w", ErrFault, runErr)
		}
		return nil, fmt.Errorf("%w: short response", ErrFault)
	}
	res, err := decode(out.buf.Bytes())
	if err != nil {
		if runErr != nil {
			// e.g. the host writer hit its bound mid-response: report the cause, not just the truncation.
			return nil, fmt.Errorf("%w: %w (module: %w)", ErrFault, err, runErr)
		}
		return nil, fmt.Errorf("%w: %w", ErrFault, err)
	}
	if res.Status != StatusOK {
		return res, &Error{Status: res.Status, Message: res.Message}
	}
	return res, nil
}

func decode(b []byte) (*Result, error) {
	le := binary.LittleEndian
	if le.Uint32(b[0:]) != responseMagic || le.Uint32(b[4:]) != protoVersion {
		return nil, errors.New("fbx: bad response header")
	}
	r := &Result{
		Status:        le.Uint32(b[8:]),
		Flags:         le.Uint32(b[12:]),
		Warnings:      le.Uint32(b[28:]),
		FileVersion:   le.Uint32(b[32:]),
		MemoryPages:   le.Uint32(b[36:]),
		Bones:         le.Uint32(b[40:]),
		AnimStacks:    le.Uint32(b[44:]),
		OriginalUnitM: math.Float64frombits(le.Uint64(b[48:])),
		OriginalUp:    le.Uint32(b[56:]),
	}
	msg := b[72:200]
	if i := bytes.IndexByte(msg, 0); i >= 0 {
		msg = msg[:i]
	}
	r.Message = string(msg)
	if r.Status != StatusOK {
		return r, nil
	}
	nMat, nPrim, nTex := le.Uint32(b[16:]), le.Uint32(b[20:]), le.Uint32(b[24:])
	p := responseSize
	need := func(n uint64) error {
		if uint64(len(b)-p) < n {
			return errors.New("fbx: truncated response")
		}
		return nil
	}
	if err := need(uint64(nMat) * 20); err != nil {
		return nil, err
	}
	for i := uint32(0); i < nMat; i++ {
		var m Material
		for k := 0; k < 4; k++ {
			m.BaseColor[k] = math.Float32frombits(le.Uint32(b[p+4*k:]))
		}
		m.Texture = int32(le.Uint32(b[p+16:]))
		p += 20
		r.Materials = append(r.Materials, m)
	}
	for i := uint32(0); i < nPrim; i++ {
		if err := need(16); err != nil {
			return nil, err
		}
		mat, nv, ni, flags := le.Uint32(b[p:]), le.Uint32(b[p+4:]), le.Uint32(b[p+8:]), le.Uint32(b[p+12:])
		p += 16
		if ni%3 != 0 {
			return nil, errors.New("fbx: index count is not a whole number of triangles")
		}
		size := uint64(nv)*12*2 + uint64(ni)*4
		if flags&1 != 0 {
			size += uint64(nv) * 8
		}
		if err := need(size); err != nil {
			return nil, err
		}
		if mat >= nMat {
			return nil, errors.New("fbx: primitive material out of range")
		}
		pr := Primitive{Material: mat}
		pr.Positions = floats(b[p:], int(nv)*3)
		p += int(nv) * 12
		pr.Normals = floats(b[p:], int(nv)*3)
		p += int(nv) * 12
		if flags&1 != 0 {
			pr.UVs = floats(b[p:], int(nv)*2)
			p += int(nv) * 8
		}
		pr.Indices = make([]uint32, ni)
		for k := range pr.Indices {
			pr.Indices[k] = le.Uint32(b[p+4*k:])
			if pr.Indices[k] >= nv {
				return nil, errors.New("fbx: vertex index out of range")
			}
		}
		p += int(ni) * 4
		r.Primitives = append(r.Primitives, pr)
	}
	for i := uint32(0); i < nTex; i++ {
		if err := need(8); err != nil {
			return nil, err
		}
		kind, n := le.Uint32(b[p:]), le.Uint32(b[p+4:])
		p += 8
		if kind > 1 {
			return nil, errors.New("fbx: unknown texture kind")
		}
		padded := (uint64(n) + 3) &^ 3
		if err := need(padded); err != nil {
			return nil, err
		}
		t := Texture{MIME: "image/png", Data: append([]byte(nil), b[p:p+int(n)]...)}
		if kind == 1 {
			t.MIME = "image/jpeg"
		}
		p += int(padded)
		r.Textures = append(r.Textures, t)
	}
	for _, m := range r.Materials {
		if m.Texture < -1 || int64(m.Texture) >= int64(nTex) {
			return nil, errors.New("fbx: material texture out of range")
		}
	}
	if p != len(b) {
		return nil, errors.New("fbx: trailing bytes after response body")
	}
	return r, nil
}

func floats(b []byte, n int) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}
