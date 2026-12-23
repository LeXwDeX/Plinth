"""Fixtures and pixel checks of the masked edit of a transparent part (#1107), for smoke-fake-stack.py."""
import struct
import zlib

from agent_quality import png_rgba

SIZE = 64
SELECTION = (24, 16, 56, 48)  # x0, y0, x1, y1; covers part of the block and transparent canvas beside it
BLOCK = (20, 20, 30, 44)


def _inside(box, x, y):
    return box[0] <= x < box[2] and box[1] <= y < box[3]


def _rgba_png(pixel):
    def chunk(kind, data):
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    rows = b"".join(b"\x00" + b"".join(bytes(pixel(x, y)) for x in range(SIZE)) for y in range(SIZE))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", SIZE, SIZE, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b""))


def transparent_part():
    """A red block with a half-transparent rim on a fully transparent canvas."""
    rim = (BLOCK[0] - 1, BLOCK[1] - 1, BLOCK[2] + 1, BLOCK[3] + 1)
    return _rgba_png(lambda x, y: (200, 40, 40, 255) if _inside(BLOCK, x, y)
                     else (201, 41, 43, 90) if _inside(rim, x, y) else (0, 0, 0, 0))


def selection_mask():
    return _rgba_png(lambda x, y: (0, 0, 0, 0) if _inside(SELECTION, x, y) else (255, 255, 255, 255))


def problems(source, output):
    """What is wrong with the delivered picture; empty when the composition holds."""
    stored, delivered = png_rgba(source), png_rgba(output)
    if delivered is None:
        return ["the delivered picture is not a PNG with an alpha channel"]
    if delivered[:2] != stored[:2]:
        return [f"size {delivered[:2]}, want {stored[:2]}"]
    outside = holes = restored = drawn = 0
    for y in range(SIZE):
        for x in range(SIZE):
            before, after = stored[2][y][4 * x:4 * x + 4], delivered[2][y][4 * x:4 * x + 4]
            if not _inside(SELECTION, x, y):
                outside += before != after
            elif before[3] and after[3] != 255:
                holes += 1
            elif after[3] == 0:
                restored += 1
            else:
                drawn += 1
    centre = tuple(delivered[2][32][4 * 40:4 * 40 + 4])
    found = []
    if outside:
        found.append(f"{outside} pixels outside the selection changed")
    if holes:
        found.append(f"{holes} pixels of the block became transparent")
    if not restored or not drawn:
        found.append(f"inside the selection {restored} pixels are transparent and {drawn} drawn, want both")
    if centre != (255, 255, 255, 255):
        found.append(f"the white enclosed by the drawing is {centre}")
    return found


def check_transparent_part(smoke, api, session, model):
    """Run the edit through the Agent and the approval card; smoke is the smoke-fake-stack module."""
    label = "#1107 masked edit of a transparent part keeps its pixels and alpha outside the selection"
    source = transparent_part()
    source_id = smoke.upload_asset(api, "part.png", source, "image/png")
    mask_id = smoke.upload_asset(api, "part-mask.png", selection_mask(), "image/png")
    before = {item.get("id") for item in smoke.session_tasks(api, session)}
    marker = '[[fake:tool:refine_image {"prompt":"add a blue handle","model":"' + model + '"}]]'
    if not smoke._mask_send(api, session, {
            "content": "在这里加一个把手 " + marker, "creative_domain": "image", "ai_model": model, "inputSource": "canvas",
            "selection": [{"kind": "image", "assetId": source_id, "url": f"/api/v1/assets/{source_id}"}],
            "selectionMask": {"maskAssetId": mask_id}}):
        smoke.record(label, False, "send refused")
        return
    card = smoke._mask_approve(api, session)
    if card:
        api.json("PUT", f"/api/v1/tasks/grants/{card['request_id']}", smoke.decision_body(api, "approve"))
    task = smoke._mask_new_task(api, session, before)
    if task.get("state") != "SUCCEEDED" or not task.get("assets"):
        smoke.record(label, False, f"state={task.get('state')}")
        return
    status, output, _headers = api.call("GET", task["assets"][0]["url"])
    found = problems(source, output) if status == 200 else [f"download {status}"]
    smoke.record(label, not found, "; ".join(found))
