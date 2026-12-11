#!/usr/bin/env python3
"""The byte checks of the image-parts scenario of smoke-fake-stack.py (#1154, R-1149b) and its registration.

Offline, no stack: the PNG and JPEG readers and the transparent-delivery verdict are plain functions of bytes, so a
cut-out that is not a PNG, has no alpha, is fully transparent or fully opaque, or has another size than the part it was
cut from must be a problem, and a real RGBA matte (every row filter, palette and key-colour transparency) must not be.
"""
import importlib.util
import inspect
import os
import struct
import sys
import unittest
import zlib

sys.dont_write_bytecode = True

SCRIPTS = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ROOT = os.path.dirname(SCRIPTS)
spec = importlib.util.spec_from_file_location("fakestack_parts", os.path.join(SCRIPTS, "smoke", "smoke-fake-stack.py"))
fs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fs)

SIGNATURE = b"\x89PNG\r\n\x1a\n"


def chunk(kind, data):
    body = kind + data
    return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)


def paeth(left, up, corner):
    estimate = left + up - corner
    distances = (abs(estimate - left), abs(estimate - up), abs(estimate - corner))
    return (left, up, corner)[distances.index(min(distances))]


def filtered(rows, kind, bpp):
    """The scanlines with row filter `kind` (0..4) applied: the inverse of what png_unfilter undoes."""
    out, previous = bytearray(), bytes(len(rows[0]))
    for row in rows:
        line = bytearray()
        for index, value in enumerate(row):
            left = row[index - bpp] if index >= bpp else 0
            up = previous[index]
            corner = previous[index - bpp] if index >= bpp else 0
            predicted = (0, left, up, (left + up) >> 1, paeth(left, up, corner))[kind]
            line.append((value - predicted) & 255)
        out += bytes([kind]) + bytes(line)
        previous = row
    return bytes(out)


def png(width, height, colour, rows, kind=0, extra=b"", depth=8):
    channels = {0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[colour]
    raw = filtered(rows, kind, channels)
    return (SIGNATURE + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, depth, colour, 0, 0, 0)) + extra
            + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


def matte(width, height):
    """An RGBA picture: transparent border, solid middle, like the matting fake's answer."""
    rows = []
    for y in range(height):
        row = bytearray()
        for x in range(width):
            middle = width // 4 <= x < width - width // 4 and height // 4 <= y < height - height // 4
            row += bytes((52, 58, 70, 255 if middle else 0))
        rows.append(bytes(row))
    return width, height, rows


class ReadersTests(unittest.TestCase):
    def test_picture_size_of_png_and_jpeg(self):
        width, height, rows = matte(16, 8)
        self.assertEqual(fs.picture_size(png(width, height, 6, rows)), (16, 8))
        self.assertEqual(fs.picture_size(fs.JPEG_64), (64, 64))
        self.assertIsNone(fs.picture_size(b"GIF89a....................."))
        self.assertIsNone(fs.picture_size(b"\xff\xd8\xff\xe0\x00\x02"))
        # fill bytes (0xFF) before a marker are allowed and skipped
        filled = b"\xff\xd8\xff\xff\xc0\x00\x11\x08\x00\x30\x00\x40\x03" + bytes(16)
        self.assertEqual(fs.picture_size(filled), (64, 48))

    def test_every_row_filter_gives_the_same_alpha_range(self):
        width, height, rows = matte(12, 12)
        for kind in range(5):
            facts = fs.png_transparency(png(width, height, 6, rows, kind))
            self.assertEqual((facts["colour_type"], facts["alpha_min"], facts["alpha_max"]), (6, 0, 255), kind)

    def test_grayscale_alpha_palette_and_key_colour_transparency(self):
        grey_alpha = [bytes(value for x in range(4) for value in (90, 0 if x < 2 else 255)) for _ in range(4)]
        facts = fs.png_transparency(png(4, 4, 4, grey_alpha, 1))
        self.assertEqual((facts["alpha_min"], facts["alpha_max"]), (0, 255))
        palette = chunk(b"PLTE", bytes((1, 2, 3, 4, 5, 6))) + chunk(b"tRNS", bytes((0,)))
        facts = fs.png_transparency(png(4, 4, 3, [bytes((0, 0, 1, 1)) for _ in range(4)], 2, palette))
        self.assertEqual((facts["colour_type"], facts["trns"], facts["alpha_min"], facts["alpha_max"]), (3, True, 0, 255))
        key = chunk(b"tRNS", struct.pack(">HHH", 0, 0, 0))
        rows = [bytes((0, 0, 0, 9, 9, 9)) for _ in range(3)]
        facts = fs.png_transparency(png(2, 3, 2, rows, 3, key))
        self.assertEqual((facts["colour_type"], facts["trns"], facts["alpha_min"], facts["alpha_max"]), (2, True, 0, 255))

    def test_an_opaque_picture_has_no_alpha_range(self):
        facts = fs.png_transparency(png(2, 2, 2, [bytes(6), bytes(6)]))
        self.assertEqual((facts["trns"], facts["alpha_min"], facts["alpha_max"]), (False, None, None))

    def test_unreadable_pictures_raise(self):
        with self.assertRaises(ValueError):
            fs.png_transparency(b"not a png")
        with self.assertRaises(ValueError):
            fs.png_transparency(png(2, 2, 6, [bytes(8), bytes(8)], depth=16))


class VerdictTests(unittest.TestCase):
    def verdict(self, data, size=(16, 16)):
        return fs.transparent_delivery_problems("cut-out", data, size)

    def test_a_real_matte_passes(self):
        width, height, rows = matte(16, 16)
        self.assertEqual(self.verdict(png(width, height, 6, rows)), [])

    def test_a_jpeg_or_text_is_not_a_cut_out(self):
        self.assertIn("not a PNG", " ".join(self.verdict(fs.JPEG_64)))
        self.assertIn("not a PNG", " ".join(self.verdict(b"")))

    def test_an_opaque_rgb_png_has_no_transparency(self):
        problems = " ".join(self.verdict(png(16, 16, 2, [bytes(48)] * 16)))
        self.assertIn("without tRNS has no transparency", problems)
        self.assertIn("no pixel is transparent", problems)
        self.assertIn("no pixel is solid", problems)

    def test_an_rgba_png_that_is_all_opaque_fails(self):
        rows = [bytes((10, 20, 30, 255)) * 16] * 16
        problems = " ".join(self.verdict(png(16, 16, 6, rows)))
        self.assertIn("no pixel is transparent (smallest alpha 255)", problems)

    def test_an_rgba_png_that_is_all_transparent_fails(self):
        rows = [bytes((10, 20, 30, 0)) * 16] * 16
        problems = " ".join(self.verdict(png(16, 16, 6, rows)))
        self.assertIn("no pixel is solid (largest alpha 0)", problems)

    def test_a_half_transparent_picture_without_a_solid_pixel_fails(self):
        rows = [bytes((10, 20, 30, 128)) * 16] * 16
        self.assertIn("no pixel is solid", " ".join(self.verdict(png(16, 16, 6, rows))))

    def test_another_size_than_the_part_fails(self):
        width, height, rows = matte(16, 16)
        problems = self.verdict(png(width, height, 6, rows), size=(32, 16))
        self.assertEqual(len(problems), 1)
        self.assertIn("size 16x16, want 32x16", problems[0])

    def test_a_trns_chunk_counts_as_transparency_for_a_palette_picture(self):
        palette = chunk(b"PLTE", bytes((1, 2, 3, 4, 5, 6))) + chunk(b"tRNS", bytes((0,)))
        data = png(4, 4, 3, [bytes((0, 0, 1, 1))] * 4, 0, palette)
        self.assertEqual(self.verdict(data, size=(4, 4)), [])

    def test_a_grayscale_alpha_matte_passes(self):
        rows = [bytes(value for x in range(4) for value in (90, 0 if x < 2 else 255)) for _ in range(4)]
        self.assertEqual(self.verdict(png(4, 4, 4, rows, 1), size=(4, 4)), [])

    def test_a_corrupt_stream_is_a_problem_not_a_crash(self):
        width, height, rows = matte(16, 16)
        data = png(width, height, 6, rows)
        cut = data[:data.index(b"IDAT") + 8] + b"garbage"
        self.assertIn("cannot be read", " ".join(self.verdict(cut)))


class RegistrationTests(unittest.TestCase):
    """The scenario is written in several places; a forgotten place is a scenario the gate does not run."""

    def test_the_script_selects_documents_and_dispatches_it(self):
        source = inspect.getsource(fs.main)
        self.assertGreaterEqual(source.count('"image-parts"'), 3, "default set, stack group and dispatch")
        self.assertIn("scenario_image_parts(work, api, offerings)", source)
        self.assertIn("scenario_parts_compliance(api)", source)
        self.assertIn('"image-parts" the', fs.__doc__)

    def test_the_gate_subset_runs_it(self):
        with open(os.path.join(SCRIPTS, "verify-local.py"), encoding="utf-8") as handle:
            line = next(item for item in handle.read().splitlines() if item.startswith("FAKE_STACK_SCENARIOS"))
        self.assertIn("image-parts", line.split("'")[1].split(","))

    def test_the_scenario_uses_the_documented_cell_and_offerings(self):
        self.assertEqual(fs.PARTS_OFFERING, "gemini/gemini-nano-banana-3/image-to-image")
        self.assertEqual(fs.PARTS_SIDE, 1024)
        self.assertEqual(fs.PARTS_CARD["options"][1]["step"]["tool"], "create_model_3d_from_image")
        self.assertEqual(sorted(fs.PARTS_CAPABILITIES), ["background-removal", "image-to-image"])


if __name__ == "__main__":
    unittest.main()
