#!/usr/bin/env python3
"""Offline tests of the import-model fixtures of #951 (no stack, no network).

scripts/smoke/import_model_fixtures.py builds every model the "import-model" group of smoke-fake-stack.py uploads:
the byte sizes and structures the scenarios rely on are checked here, so a fixture that drifts fails in seconds
and not after a stack start.
"""
import json
import os
import struct
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "smoke"))
import import_model_fixtures as fixtures  # noqa: E402


class GlbFixtures(unittest.TestCase):
    def test_container_is_consistent(self):
        for name, data in {"sphere": fixtures.sphere_glb(), "motion": fixtures.motion_glb(), "draco": fixtures.draco_glb(),
                           "degenerate": fixtures.degenerate_glb(1000)}.items():
            with self.subTest(name):
                self.assertEqual(struct.unpack_from("<I", data, 8)[0], len(data))
                self.assertEqual(len(data) % 4, 0)
                self.assertIsNotNone(fixtures.glb_document(data))

    def test_sphere_is_above_the_texture_floor(self):
        # The fake Hyper3D Texture refuses a model under 2,048 bytes the way the real service does.
        data = fixtures.sphere_glb()
        self.assertGreater(len(data), 2048)
        document = fixtures.glb_document(data)
        self.assertEqual(sorted(document["meshes"][0]["primitives"][0]["attributes"]), ["NORMAL", "POSITION", "TEXCOORD_0"])
        self.assertNotIn("skins", document)

    def test_motion_has_a_skin_and_an_animation(self):
        document = fixtures.glb_document(fixtures.motion_glb())
        self.assertEqual(len(document["skins"]), 1)
        self.assertEqual(len(document["animations"]), 1)
        self.assertEqual(document["nodes"][0]["scale"], [0.01, 0.01, 0.01])

    def test_draco_requires_the_extension(self):
        self.assertIn("KHR_draco_mesh_compression", fixtures.glb_document(fixtures.draco_glb())["extensionsRequired"])

    def test_broken_is_only_a_header(self):
        self.assertIsNone(fixtures.glb_document(fixtures.broken_glb()))

    def test_flat_grid_bounds_are_exact_and_size_matches_the_100_mib_profile(self):
        small = fixtures.glb_document(fixtures.grid_glb(8))
        position = small["accessors"][0]
        self.assertEqual((position["count"], position["min"], position["max"]), (64, [0, 0, 0], [1, 1, 0]))
        self.assertEqual(small["accessors"][3]["count"], 2 * 7 * 7 * 3)
        # The side-1360 grid is 103,513,212 bytes: inside the 104,857,600 limit and over the 50 MiB image limit.
        side = 1360
        vertices, triangles = side * side, 2 * (side - 1) ** 2
        size = 12 + 8 + 0 + 8 + vertices * (12 + 12 + 8) + triangles * 12
        self.assertLess(size + 1200, 104857600)
        self.assertGreater(size, 100_000_000)

    def test_degenerate_triangle_count(self):
        document = fixtures.glb_document(fixtures.degenerate_glb(600000))
        self.assertEqual(document["accessors"][1]["count"], 1800000)

    def test_oversize_is_one_byte_over(self):
        self.assertEqual(len(fixtures.oversize_glb(10_000)), 10_001)
        self.assertEqual(fixtures.oversize_glb(10_000)[:4], b"glTF")


class OtherFormats(unittest.TestCase):
    def test_obj_stl_ply_gltf(self):
        self.assertEqual(fixtures.obj_text().count(b"\nf "), 6)
        stl = fixtures.stl_binary()
        self.assertEqual(len(stl), 80 + 4 + 4 * 50)
        self.assertEqual(struct.unpack_from("<I", stl, 80)[0], 4)
        self.assertTrue(fixtures.ply_ascii().startswith(b"ply\nformat ascii 1.0\n"))
        document = json.loads(fixtures.gltf_self_contained())
        self.assertTrue(document["buffers"][0]["uri"].startswith("data:application/octet-stream;base64,"))

    def test_stored_png_size_follows_the_pixel_count(self):
        data = fixtures.stored_png(64, 64)
        self.assertEqual(data[:8], b"\x89PNG\r\n\x1a\n")
        self.assertAlmostEqual(len(data), 64 * 64 * 3, delta=1500)
        # 4096 x 4150 is under the 50 MiB image limit and 4096 x 4300 over it: the pair #952 keeps apart.
        self.assertLess(4096 * 4150 * 3 + 4150 * 4, 50 * 1024 * 1024)
        self.assertGreater(4096 * 4300 * 3 + 4300 * 4, 50 * 1024 * 1024)


if __name__ == "__main__":
    unittest.main()
