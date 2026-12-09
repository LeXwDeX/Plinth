"""Programmatic model fixtures for the import-model fake-stack regression (#951).

Every byte is generated here from scratch, so nothing binary is committed and the fixtures carry the repository's
own licence. Importing this module opens no socket and touches no stack; scripts/smoke/smoke-fake-stack.py (group
"import-model") and scripts/tests/test_import_model_fixtures.py are its users. The FBX fixtures are the Go
generator's (internal/testutil/fbxfixture) and come from scripts/smoke/import_fixtures.go.

The static GLBs follow the platform's model input check (static-glb-v1): one embedded buffer, exact POSITION
min/max, no extensions. A file that merely looks like a GLB is refused at upload with "结构无效", so the bounds
are not approximations.
"""
import array
import base64
import json
import math
import struct
import zlib


def pack_glb(document, binary=b""):
    """A GLB 2.0 container: the JSON chunk (space padded) and, when there are bytes, a BIN chunk (zero padded)."""
    text = json.dumps(document, separators=(",", ":")).encode()
    text += b" " * (-len(text) % 4)
    binary += b"\x00" * (-len(binary) % 4)
    total = 12 + 8 + len(text) + ((8 + len(binary)) if binary else 0)
    out = struct.pack("<4sII", b"glTF", 2, total) + struct.pack("<I4s", len(text), b"JSON") + text
    if binary:
        out += struct.pack("<I4s", len(binary), b"BIN\x00") + binary
    return out


def glb_document(data):
    """The JSON chunk of a GLB 2.0, or None when the bytes are not one."""
    if len(data) < 20 or data[:4] != b"glTF" or struct.unpack_from("<I", data, 4)[0] != 2:
        return None
    length, kind = struct.unpack_from("<I4s", data, 12)
    return json.loads(data[20:20 + length]) if kind == b"JSON" else None


def _views(parts, index_view):
    """Consecutive bufferViews over `parts`; the one at `index_view` is an index buffer."""
    views, offset = [], 0
    for position, part in enumerate(parts):
        views.append({"buffer": 0, "byteOffset": offset, "byteLength": len(part),
                      "target": 34963 if position == index_view else 34962})
        offset += len(part)
    return views, offset


def sphere_glb(stacks=12, slices=16):
    """A textured-ready UV sphere: positions, normals, UVs and uint16 indices (10,200 bytes at the defaults). It is
    larger than the 2,048 bytes below which the fake Hyper3D Texture takes a model for the tiny one the real service
    refuses (hyper3d-api-v2/texture-failed-tiny-model), so it can go through the Texture step."""
    positions, normals, uvs, indices = array.array("f"), array.array("f"), array.array("f"), array.array("H")
    for row in range(stacks + 1):
        v = row / stacks
        phi = math.pi * v
        for column in range(slices + 1):
            u = column / slices
            theta = 2 * math.pi * u
            x, y, z = math.sin(phi) * math.cos(theta), math.cos(phi), math.sin(phi) * math.sin(theta)
            positions.extend((x * 0.5, y * 0.5, z * 0.5))
            normals.extend((x, y, z))
            uvs.extend((u, v))
    for row in range(stacks):
        for column in range(slices):
            a = row * (slices + 1) + column
            b = a + slices + 1
            indices.extend((a, b, a + 1, a + 1, b, b + 1))
    count = (stacks + 1) * (slices + 1)
    parts = [positions.tobytes(), normals.tobytes(), uvs.tobytes(), indices.tobytes()]
    views, size = _views(parts, 3)
    # The extremes of a unit sphere are on the axes: with a whole number of slices and stacks they are hit exactly
    # only up to float rounding, so the bounds are read back from the float32 values that were written.
    low = [min(positions[i::3]) for i in range(3)]
    high = [max(positions[i::3]) for i in range(3)]
    document = {
        "asset": {"version": "2.0", "generator": "import-model fixture"}, "scene": 0, "scenes": [{"nodes": [0]}],
        "nodes": [{"mesh": 0}],
        "meshes": [{"primitives": [{"attributes": {"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2}, "indices": 3}]}],
        "buffers": [{"byteLength": size}], "bufferViews": views,
        "accessors": [
            {"bufferView": 0, "componentType": 5126, "count": count, "type": "VEC3", "min": low, "max": high},
            {"bufferView": 1, "componentType": 5126, "count": count, "type": "VEC3"},
            {"bufferView": 2, "componentType": 5126, "count": count, "type": "VEC2"},
            {"bufferView": 3, "componentType": 5123, "count": len(indices), "type": "SCALAR"}],
    }
    return pack_glb(document, b"".join(parts))


def grid_glb(side):
    """The flat grid of internal/assets/modelinput/modelinputtest.Large: side*side vertices in z=0 with +Z normals and
    matching UVs, 2*(side-1)^2 uint32 triangles. side=1360 is 103,513,212 bytes (about 98.7 MiB, 1.85M vertices and
    3.7M triangles): the largest geometry the 100 MiB static profile holds. The bounds are exact (z is always 0), as
    the input check needs; a surface with a ripple has no exact bound and is refused at upload."""
    vertices = side * side
    triangles = 2 * (side - 1) * (side - 1)
    step = [index / (side - 1) for index in range(side)]
    positions, uvs = array.array("f"), array.array("f")
    for y in range(side):
        for x in range(side):
            positions.extend((step[x], step[y], 0.0))
            uvs.extend((step[x], step[y]))
    normals = array.array("f", (0.0, 0.0, 1.0)) * vertices
    indices = array.array("I")
    for y in range(side - 1):
        row = y * side
        for x in range(side - 1):
            a = row + x
            b, c, d = a + 1, a + side, a + side + 1
            indices.extend((a, b, c, b, d, c))
    parts = [positions.tobytes(), normals.tobytes(), uvs.tobytes(), indices.tobytes()]
    views, size = _views(parts, 3)
    document = {
        "asset": {"version": "2.0", "generator": "import-model fixture"}, "scene": 0, "scenes": [{"nodes": [0]}],
        "nodes": [{"mesh": 0}],
        "meshes": [{"primitives": [{"attributes": {"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2}, "indices": 3, "mode": 4}]}],
        "buffers": [{"byteLength": size}], "bufferViews": views,
        "accessors": [
            {"bufferView": 0, "componentType": 5126, "count": vertices, "type": "VEC3", "min": [0, 0, 0], "max": [1, 1, 0]},
            {"bufferView": 1, "componentType": 5126, "count": vertices, "type": "VEC3"},
            {"bufferView": 2, "componentType": 5126, "count": vertices, "type": "VEC2"},
            {"bufferView": 3, "componentType": 5125, "count": triangles * 3, "type": "SCALAR"}],
    }
    return pack_glb(document, b"".join(parts))


def degenerate_glb(triangles):
    """A GLB of `triangles` triangles that all repeat vertex 0: three vertices with exact bounds and zeroed uint32
    indices, so a count over a triangle ceiling costs 12 bytes a triangle, not a real mesh."""
    positions = struct.pack("<9f", 0, 0, 0, 1, 0, 0, 0, 1, 0)
    indices = bytes(triangles * 12)
    views, size = _views([positions, indices], 1)
    document = {
        "asset": {"version": "2.0", "generator": "import-model fixture"}, "scene": 0, "scenes": [{"nodes": [0]}],
        "nodes": [{"mesh": 0}], "meshes": [{"primitives": [{"attributes": {"POSITION": 0}, "indices": 1, "mode": 4}]}],
        "buffers": [{"byteLength": size}], "bufferViews": views,
        "accessors": [
            {"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3", "min": [0, 0, 0], "max": [1, 1, 0]},
            {"bufferView": 1, "componentType": 5125, "count": triangles * 3, "type": "SCALAR"}],
    }
    return pack_glb(document, positions + indices)


def oversize_glb(limit):
    """A file one byte over `limit` that starts like a GLB. The size check comes before any parsing, so what follows
    the header does not matter."""
    head = sphere_glb(2, 3)
    return head + bytes(limit + 1 - len(head))


def motion_glb():
    """A Mixamo-shaped rigged figure: an Armature scaled by 0.01 over two joints (Hips, Head), a four-vertex body
    skinned to them, and one rotation animation. The body is 170 high in file units, so a correct import (the rest
    pose baked, the armature scale applied) is 1.7 high. It is the figure internal/assets/modelimport's tests call
    skinnedFigure; here it is built from numbers."""
    positions = struct.pack("<12f", -50, 0, 0, 50, 0, 0, 50, 170, 0, -50, 170, 0)
    normals = struct.pack("<12f", *([0, 0, 1] * 4))
    joints = bytes([0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0])
    weights = struct.pack("<16f", *([1, 0, 0, 0] * 4))
    identity = [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1]
    head_inverse = [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, -100, 0, 1]
    inverse_bind = struct.pack("<32f", *(identity + head_inverse))
    times = struct.pack("<2f", 0, 1)
    rotations = struct.pack("<8f", 0, 0, 0, 1, 0, 0, 0.7071068, 0.7071068)
    indices = struct.pack("<6H", 0, 1, 2, 0, 2, 3)
    parts = [positions, normals, joints, weights, inverse_bind, times, rotations, indices]
    views, offset = [], 0
    for position, part in enumerate(parts):
        view = {"buffer": 0, "byteOffset": offset, "byteLength": len(part)}
        if position < 4:
            view["target"] = 34962
        if position == 7:
            view["target"] = 34963
        views.append(view)
        offset += len(part)
    document = {
        "asset": {"version": "2.0", "generator": "import-model fixture"}, "scene": 0, "scenes": [{"nodes": [0, 3]}],
        "nodes": [{"name": "Armature", "scale": [0.01, 0.01, 0.01], "children": [1]},
                  {"name": "Hips", "children": [2]}, {"name": "Head", "translation": [0, 100, 0]},
                  {"name": "Body", "mesh": 0, "skin": 0}],
        "meshes": [{"primitives": [{"attributes": {"POSITION": 0, "NORMAL": 1, "JOINTS_0": 2, "WEIGHTS_0": 3}, "indices": 7}]}],
        "skins": [{"joints": [1, 2], "inverseBindMatrices": 4, "skeleton": 1}],
        "animations": [{"channels": [{"sampler": 0, "target": {"node": 2, "path": "rotation"}}],
                        "samplers": [{"input": 5, "output": 6}]}],
        "buffers": [{"byteLength": offset}], "bufferViews": views,
        "accessors": [
            {"bufferView": 0, "componentType": 5126, "count": 4, "type": "VEC3", "min": [-50, 0, 0], "max": [50, 170, 0]},
            {"bufferView": 1, "componentType": 5126, "count": 4, "type": "VEC3"},
            {"bufferView": 2, "componentType": 5121, "count": 4, "type": "VEC4"},
            {"bufferView": 3, "componentType": 5126, "count": 4, "type": "VEC4"},
            {"bufferView": 4, "componentType": 5126, "count": 2, "type": "MAT4"},
            {"bufferView": 5, "componentType": 5126, "count": 2, "type": "SCALAR", "min": [0], "max": [1]},
            {"bufferView": 6, "componentType": 5126, "count": 2, "type": "VEC4"},
            {"bufferView": 7, "componentType": 5123, "count": 6, "type": "SCALAR"}],
    }
    return pack_glb(document, b"".join(parts))


def draco_glb():
    """A GLB that requires KHR_draco_mesh_compression: the import refuses it with the Draco reason."""
    return pack_glb({
        "asset": {"version": "2.0"}, "extensionsUsed": ["KHR_draco_mesh_compression"],
        "extensionsRequired": ["KHR_draco_mesh_compression"], "buffers": [{"byteLength": 4}],
        "bufferViews": [{"buffer": 0, "byteLength": 4}], "accessors": [{"componentType": 5126, "count": 3, "type": "VEC3"}],
        "meshes": [{"primitives": [{"attributes": {"POSITION": 0},
                                    "extensions": {"KHR_draco_mesh_compression": {"bufferView": 0, "attributes": {"POSITION": 0}}}}]}],
        "nodes": [{"mesh": 0}], "scenes": [{"nodes": [0]}], "scene": 0}, bytes(4))


def broken_glb():
    """A header and nothing else: the import reads it as truncated and says so."""
    return b"glTF"


def obj_text():
    """A unit cube as OBJ: eight vertices, six quads (the importer triangulates them: twelve triangles)."""
    corners = [(0, 0, 0), (1, 0, 0), (1, 1, 0), (0, 1, 0), (0, 0, 1), (1, 0, 1), (1, 1, 1), (0, 1, 1)]
    faces = [(1, 4, 3, 2), (5, 6, 7, 8), (1, 2, 6, 5), (2, 3, 7, 6), (3, 4, 8, 7), (4, 1, 5, 8)]
    lines = ["# import-model fixture"] + [f"v {x} {y} {z}" for x, y, z in corners] + \
            ["f " + " ".join(str(i) for i in face) for face in faces]
    return ("\n".join(lines) + "\n").encode()


def stl_binary():
    """A tetrahedron as binary STL (80-byte header, count, four 50-byte triangles)."""
    corners = [(0, 0, 0), (1, 0, 0), (0, 1, 0), (0, 0, 1)]
    triangles = [(0, 2, 1), (0, 1, 3), (1, 2, 3), (0, 3, 2)]
    out = bytes(80) + struct.pack("<I", len(triangles))
    for a, b, c in triangles:
        out += struct.pack("<12fH", 0, 0, 0, *corners[a], *corners[b], *corners[c], 0)
    return out


def ply_ascii():
    """A tetrahedron as ASCII PLY."""
    return (b"ply\nformat ascii 1.0\nelement vertex 4\nproperty float x\nproperty float y\nproperty float z\n"
            b"element face 4\nproperty list uchar int vertex_indices\nend_header\n"
            b"0 0 0\n1 0 0\n0 1 0\n0 0 1\n3 0 2 1\n3 0 1 3\n3 1 2 3\n3 0 3 2\n")


def gltf_self_contained():
    """A self-contained glTF 2.0 (the buffer is a data URI): one triangle with exact bounds."""
    positions = struct.pack("<9f", 0, 0, 0, 1, 0, 0, 0, 1, 0)
    document = {
        "asset": {"version": "2.0"}, "scene": 0, "scenes": [{"nodes": [0]}], "nodes": [{"mesh": 0}],
        "meshes": [{"primitives": [{"attributes": {"POSITION": 0}}]}],
        "buffers": [{"byteLength": len(positions), "uri": "data:application/octet-stream;base64," + base64.b64encode(positions).decode()}],
        "bufferViews": [{"buffer": 0, "byteLength": len(positions), "target": 34962}],
        "accessors": [{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3", "min": [0, 0, 0], "max": [1, 1, 0]}]}
    return json.dumps(document, separators=(",", ":")).encode()


def stored_png(width, height):
    """A valid RGB PNG whose rows are stored, not compressed: the file is about width*height*3 bytes however flat the
    picture is, so a size around an upload ceiling needs no noise and no imaging library."""
    def chunk(kind, data):
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)
    packer = zlib.compressobj(0)
    pixels = packer.compress((b"\x00" + bytes(width * 3)) * height) + packer.flush()
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", pixels) + chunk(b"IEND", b""))


FILES = {
    "sphere.glb": lambda: sphere_glb(),
    "motion.glb": lambda: motion_glb(),
    "draco.glb": lambda: draco_glb(),
    "broken.glb": lambda: broken_glb(),
    "cube.obj": lambda: obj_text(),
    "tetra.stl": lambda: stl_binary(),
    "tetra.ply": lambda: ply_ascii(),
    "triangle.gltf": lambda: gltf_self_contained(),
    "picture.png": lambda: stored_png(64, 64),
}
LARGE_FILE = "large-100mib.glb"
FBX_FILES = ("plain.fbx", "motion.fbx", "motion-ascii.fbx")


def write_all(directory, large=True, fbx=True):
    """Write every fixture into `directory` and return the names written. The 100 MiB model is the flat grid of side 1360
    (103,513,212 bytes); the FBX files come from the Go generator through `go run` (set fbx=False where there is no Go
    toolchain: the Python-only fixtures are still written)."""
    import os
    # `go run` (write_fbx) runs from the repository root: an absolute path keeps the FBX files beside the others when the
    # caller passed a relative directory from somewhere else.
    directory = os.path.abspath(directory)
    os.makedirs(directory, exist_ok=True)
    names = []
    for name, make in FILES.items():
        with open(os.path.join(directory, name), "wb") as handle:
            handle.write(make())
        names.append(name)
    if large:
        with open(os.path.join(directory, LARGE_FILE), "wb") as handle:
            handle.write(grid_glb(1360))
        names.append(LARGE_FILE)
    if fbx:
        names.extend(write_fbx(directory))
    return names


def write_fbx(directory):
    """The FBX fixtures, from the Go generator through `go run` (raises OSError without Go, CalledProcessError when
    the generator fails)."""
    import os
    import subprocess
    directory = os.path.abspath(directory)
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    subprocess.run(["go", "run", os.path.join("scripts", "smoke", "import_fixtures.go"), directory], cwd=root, check=True,
                   stdout=subprocess.DEVNULL)
    return list(FBX_FILES)


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description="Write the import-model regression fixtures (#951) into a directory.")
    parser.add_argument("directory")
    parser.add_argument("--no-large", action="store_true", help="skip the 100 MiB model")
    parser.add_argument("--no-fbx", action="store_true", help="skip the FBX files (they need the Go toolchain)")
    options = parser.parse_args()
    # The Python-built files first (an error writing them is an error); the FBX files only after, so a missing Go
    # toolchain neither rebuilds the 100 MiB model nor hides a failed write behind the FBX warning.
    names = write_all(options.directory, large=not options.no_large, fbx=False)
    if not options.no_fbx:
        try:
            names.extend(write_fbx(options.directory))
        except (OSError, __import__("subprocess").CalledProcessError) as error:
            # No Go toolchain (or the generator failed): keep every Python-built file and say what is missing.
            print(f"warning: the FBX fixtures were not written ({error}); the rest are", file=__import__("sys").stderr)
    for written in names:
        print(written)
