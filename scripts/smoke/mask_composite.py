"""Fixtures and pixel checks of the masked edit of a transparent part (#1107, #1349), for smoke-fake-stack.py."""
import struct
import zlib

from agent_quality import png_rgba

CELLS = 64  # the fixtures are drawn on this grid; a cell is `scale` pixels wide
SELECTION = (24, 16, 56, 48)  # x0, y0, x1, y1 in cells; covers part of the block and transparent canvas beside it
BLOCK = (20, 20, 30, 44)


def _inside(box, x, y):
    return box[0] <= x < box[2] and box[1] <= y < box[3]


def _rgba_png(cell, scale):
    def chunk(kind, data):
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    rows = b"".join((b"\x00" + b"".join(bytes(cell(x, y)) * scale for x in range(CELLS))) * scale for y in range(CELLS))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", CELLS * scale, CELLS * scale, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b""))


def transparent_part(scale):
    """A red block with a half-transparent rim on a fully transparent canvas."""
    rim = (BLOCK[0] - 1, BLOCK[1] - 1, BLOCK[2] + 1, BLOCK[3] + 1)
    return _rgba_png(lambda x, y: (200, 40, 40, 255) if _inside(BLOCK, x, y)
                     else (201, 41, 43, 90) if _inside(rim, x, y) else (0, 0, 0, 0), scale)


def selection_mask(scale):
    return _rgba_png(lambda x, y: (0, 0, 0, 0) if _inside(SELECTION, x, y) else (255, 255, 255, 255), scale)


def problems(source, output, scale):
    """What is wrong with the delivered picture; empty when the composition holds."""
    stored, delivered = png_rgba(source), png_rgba(output)
    if delivered is None:
        return ["the delivered picture is not a PNG with an alpha channel"]
    if delivered[:2] != stored[:2]:
        return [f"size {delivered[:2]}, want {stored[:2]}"]
    x0, y0, x1, y1 = (edge * scale for edge in SELECTION)
    outside = stayed = restored = drawn = 0
    for y, (before, after) in enumerate(zip(stored[2], delivered[2])):
        if not y0 <= y < y1:
            outside += before != after
            continue
        outside += before[:4 * x0] != after[:4 * x0] or before[4 * x1:] != after[4 * x1:]
        for alpha in range(4 * x0 + 3, 4 * x1, 4):
            if before[alpha] and after[alpha] == 255:
                stayed += 1  # the fake draws beside the block and leaves its white backdrop over it (#1349)
            elif after[alpha] == 0:
                restored += 1
            else:
                drawn += 1
    centre = tuple(delivered[2][32 * scale][4 * 40 * scale:4 * 40 * scale + 4])
    found = []
    if outside:
        found.append(f"{outside} rows changed outside the selection")
    if stayed:
        found.append(f"{stayed} pixels of the block the model removed are opaque")
    if not restored or not drawn:
        found.append(f"inside the selection {restored} pixels are transparent and {drawn} drawn, want both")
    if centre != (255, 255, 255, 255):
        found.append(f"the white enclosed by the drawing is {centre}")
    return found


def check_transparent_part(smoke, api, work, session, model, scale, requested):
    """Run the edit through the Agent and the approval card; smoke is the smoke-fake-stack module, requested the size
    the model has to be asked for so the answer fits the board (not the highest one of its ratio, #653)."""
    side = CELLS * scale
    label = f"#1107 masked edit of a transparent part on a {side}x{side} board keeps its pixels and alpha outside the selection"
    source = transparent_part(scale)
    source_id = smoke.upload_asset(api, "part.png", source, "image/png")
    mask_id = smoke.upload_asset(api, "part-mask.png", selection_mask(scale), "image/png")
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
    found = problems(source, output, scale) if status == 200 else [f"download {status}"]
    size = (smoke._latest_prepared_input(work, "mask", session).get("normalized_input") or {}).get("size")
    if size != requested:
        found.append(f"asked for {size}, want {requested}")
    smoke.record(label, not found, "; ".join(found))


def check_transparent_parts(smoke, api, work, session, model):
    """A 64 board, below the model's smallest size, and the 2048 board a session starts with."""
    for scale, requested in ((1, "816x816"), (32, "2048x2048")):
        check_transparent_part(smoke, api, work, session, model, scale, requested)
