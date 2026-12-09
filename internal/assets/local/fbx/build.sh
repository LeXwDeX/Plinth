#!/bin/sh
# Rebuild the checked-in WASM. The WASI SDK is a build-time tool only.
set -eu
: "${WASI_SDK_PATH:?Set WASI_SDK_PATH to the official WASI SDK 34.0 directory}"
root=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/plinth-ufbx.XXXXXX")
trap 'rm -rf "$work"' EXIT HUP INT TERM
curl -fL 'https://github.com/ufbx/ufbx/archive/refs/tags/v0.24.0.tar.gz' -o "$work/source.tar.gz"
python3 - "$root" "$work/source.tar.gz" <<'PY'
import hashlib,json,pathlib,sys
manifest=json.loads((pathlib.Path(sys.argv[1])/'manifest.json').read_text())
if hashlib.sha256(open(sys.argv[2],'rb').read()).hexdigest()!=manifest['source_sha256']:raise SystemExit('ufbx source digest mismatch')
PY
tar -xzf "$work/source.tar.gz" -C "$work"
src="$work/ufbx-0.24.0"
python3 - "$root" "$src" <<'PY'
import hashlib,json,pathlib,sys
manifest=json.loads((pathlib.Path(sys.argv[1])/'manifest.json').read_text())
for name in ['ufbx.c','ufbx.h']:
 if hashlib.sha256((pathlib.Path(sys.argv[2])/name).read_bytes()).hexdigest()!=manifest['source_files'][name]:raise SystemExit(name+' digest mismatch')
PY
# ufbx.c is compiled unmodified. The wrapper is the only Plinth code; OBJ parsing,
# geometry caches, subdivision, NURBS tessellation, animation baking and stdio are
# compiled out so they are not part of the attack surface.
"$WASI_SDK_PATH/bin/clang" --target=wasm32-wasip1 --sysroot="$WASI_SDK_PATH/share/wasi-sysroot" \
 -O2 -DNDEBUG -std=c99 -fno-exceptions \
 -DUFBX_NO_FORMAT_OBJ -DUFBX_NO_GEOMETRY_CACHE -DUFBX_NO_SUBDIVISION -DUFBX_NO_TESSELLATION \
 -DUFBX_NO_ANIMATION_BAKING -DUFBX_NO_STDIO \
 -I"$src" "$root/csrc/extract.c" "$src/ufbx.c" \
 -Wl,-z,stack-size=1048576 -Wl,--max-memory=2147483648 -Wl,--strip-all -o "$work/extract.wasm"
python3 - "$root" "$work/extract.wasm" <<'PY'
import hashlib,json,pathlib,sys
root=pathlib.Path(sys.argv[1]);manifest=json.loads((root/'manifest.json').read_text())
if hashlib.sha256((root/'csrc'/'extract.c').read_bytes()).hexdigest()!=manifest['files']['extract.c']:raise SystemExit('extract.c source digest mismatch')
wasm=pathlib.Path(sys.argv[2]).read_bytes()
if hashlib.sha256(wasm).hexdigest()!=manifest['files']['extract.wasm']:raise SystemExit('Rebuilt WASM digest differs; review toolchain/source before replacing manifest')
(root/'extract.wasm').write_bytes(wasm)
print('Rebuilt WASM matches the reviewed manifest')
PY
