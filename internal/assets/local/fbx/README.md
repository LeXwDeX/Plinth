# FBX static-mesh extractor (ufbx on WASI)

`extract.wasm` is an offline, stateless WASI Preview 1 command that parses one FBX file (binary or ASCII) and returns the static triangle geometry of the scene. It is the feasibility prototype for #956. The Go side (`fbx.go`) runs it in wazero with no preopened paths, environment, sockets or randomness; the only host imports are `wasi_snapshot_preview1.{fd_read,fd_write,fd_close,fd_seek,fd_fdstat_get,clock_time_get,proc_exit}` (asserted by `TestModuleImportsOnlyWASI`). It does not write a GLB: packing the result into `static-glb-v1` is the caller's job.

## What is exported and what is ignored

- Exported: every mesh node instance, triangulated and welded (position, normal, UV) into one primitive per material, with the base colour (`DiffuseColor` times `DiffuseFactor`) and embedded PNG/JPEG textures. A node with a mirroring transform (negative determinant, e.g. scale -1) has its triangle winding swapped so it stays consistent with the normals; embedded images without any file name are kept per texture, not shared between materials.
- Baked at the stored pose: node transforms and, for skinned meshes, ufbx skinning evaluation at the pose saved in the file. Animation keys are never read (`ignore_animation`) and never sampled, so a model saved in a pose is imported in that pose.
- Ignored and only reported (`flags`, `bone_count`, `anim_stack_count`): skin deformers and bones, animation stacks, blend shapes. External texture references are not followed (`load_external_files` off, no file system); an embedded image that is not PNG/JPEG is dropped and flagged.
- Units and axes: ufbx converts to glTF space, right-handed, +Y up, metres (`target_axes`, `target_unit_meters = 1`). FBX stores `UnitScaleFactor` in centimetres per unit and the default is 1, so a default file is scaled by 0.01. The original unit and up axis are returned for the user-facing text.
- Non-finite vertex positions fail the file; zero or non-finite normals fall back to the face normal; UVs are flipped to glTF's top-left origin.
- ufbx is compiled without OBJ parsing, geometry caches, subdivision, NURBS tessellation, animation baking and stdio (see `build.sh`), and is told to read FBX only.

## Wire protocol

All integers little-endian. The request is a 56-byte header followed by the FBX bytes on stdin: `u32 magic "PFBX"`, `u32 version = 1`, `u32 flags = 0`, `u32 reserved`, `u64 max_output_bytes`, `u64 max_ufbx_bytes` (ufbx `memory_limit` for its temp and result allocators), `u64 max_triangles` (all mesh instances, checked before any output is allocated), `u64 max_input_bytes`, `u64 fbx_length`.

The response is written once, after every limit is checked. A fixed 200-byte header: `u32 magic "PFBR"`, `u32 version`, `u32 status` (0 ok, 1 bad request, 2 invalid FBX, 3 unsupported, 4 budget incl. allocation failure, 5 internal: a converter invariant broke, e.g. index generation failed; `Error.Status` carries it unchanged and the message is the fixed text "internal conversion error"), `u32 flags` (1 skin, 2 animation, 4 blend shapes, 8 dropped texture, 16 no geometry), `u32 material_count, primitive_count, texture_count, warning_count, file_version, memory_pages, bone_count, anim_stack_count`, `f64 original_unit_meters`, `u32 original_up_axis`, three reserved `u32`, then a 128-byte NUL-padded ASCII message (a ufbx error description, never a path). Only a success body follows: materials (`f32[4]` base colour, `i32` texture index or -1), primitives (`u32 material, vertices, indices, has_uv`, then `f32` positions, normals, optional UVs and `u32` indices), textures (`u32 kind` 0 PNG / 1 JPEG, `u32 length`, bytes padded to 4).

`memory_pages` is the guest's linear-memory size at exit; WASM memory never shrinks, so it is the guest peak.

## Resource limits

ufbx's `memory_limit` bounds inflated zlib arrays (a few MiB of compressed zeros cannot exhaust the host), `node_depth_limit` bounds recursion, the triangle budget is checked before output allocation, and the output writer is bounded both inside the module and by the host. wazero enforces the page ceiling and the context deadline (`WithCloseOnContextDone`). The numbers in `Limits`/`DefaultLimits` are the prototype's measurement parameters; product values belong in the Product Schema.

wazero's default allocator grows guest memory by append, which leaves old buffers as Go heap garbage (host RSS 2-3x the guest peak). `mmap_unix.go` reserves the guest maximum once with an anonymous mapping and never moves it, so host RSS tracks the guest peak; other platforms fall back to the default allocator.

## Source and rebuild

`manifest.json` pins ufbx 0.24.0 (tag `v0.24.0`, SPDX `MIT OR Unlicense`), the archive digest, the digests of the unmodified `ufbx.c` and `ufbx.h`, WASI SDK 34.0 and its libc/LLVM commits, and the digests of `extract.c` and `extract.wasm`. `build.sh` downloads and verifies the archive, compiles `csrc/extract.c` plus the unmodified `ufbx.c`, and replaces `extract.wasm` only if the result matches the manifest. Set `WASI_SDK_PATH` to the official SDK and run `./build.sh`. A rebuild from a different temporary directory produced a byte-identical binary on the same host architecture; no path strings are embedded. Changing the toolchain or source requires reviewing the new binary and updating the manifest deliberately.

The output includes ufbx and WASI libc/LLVM compiler-runtime code; the adjacent `LICENSE.*` files preserve their notices (`LICENSE.ufbx` is the upstream dual licence; the `LICENSE.wasi-*` and `LICENSE.llvm` files are the same texts as in `../draco`, for the same SDK commits). No `.c` file sits next to the Go files: the wrapper lives in `csrc/` and the dlmalloc notice is stored as `LICENSE.wasi-dlmalloc-src-malloc.c.txt`, because the Go tool refuses a package directory with C sources when cgo is enabled (`go vet`, `go test -race`).

## Validation

Fixtures are generated in `fixture_test.go` (binary FBX 7.1-7.7 and ASCII from one node tree), so they carry the repository licence; no third-party FBX file is committed. `fbx_test.go` covers: a skinned, animated, textured cube in both encodings (stored pose kept, Z-up centimetres to Y-up metres, 24 welded vertices, texture retained, output accepted by `modelinput.ValidateGLBBytes`), right/left-handed winding, mirrored (negative-scale) nodes, per-material primitives, anonymous embedded textures kept apart, `DiffuseFactor`, the internal-status decoding (the module cannot be driven into status 5 by a well-formed file, so only the host decoding is tested), malformed/truncated/non-FBX input, budgets, an inflate bomb, context cancellation, mutated fixtures, file versions, and the host-import audit. Environment-gated runs: `PLINTH_FBX_BIG=1` or `PLINTH_FBX_FILE=<path>` (size/memory measurement, one file per process), `PLINTH_FBX_CORPUS=<dir>` (survey of a local FBX corpus, not committed), `PLINTH_FBX_DUMP=<dir>` (write fixtures).
