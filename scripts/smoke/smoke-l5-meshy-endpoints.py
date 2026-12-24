#!/usr/bin/env python3
"""L5: every Meshy API function once, through Plinth's public task API (#539). Default target: the fake.

Chain (one request per step, fixed Offerings, prepare -> grants -> tasks):

  t2i (nano-banana-2, T-pose humanoid) > i2i (side view of the t2i picture)
  > t25_text (meshy-t2.5 text-to-3D: preview and refine inside one Task)
  > t25_image (meshy-t2.5 image-to-3D from the t2i picture, 2k)
  > multiview (meshy-7.5 multi-image, t2i + i2i, 2k geometry, 8K texture; if the service refuses 8K with a
    definite answer, one extra request multiview_2k with a 2K texture is sent, a new request not a replay)
  > remesh (source t25_image, triangle, 10000 faces)
  > convert, retexture, rigging, uv_unwrap, resize, analyze, multi_color (all from the remesh task)
  > animation (from rigging)
  > motion (text-to-motion, independent)

Spending (Meshy credits; the Catalog's estimates, which the frozen quotes replace where a quote exists), by step:
t2i 6, i2i 6, t25_text 15, t25_image 20, multiview 40, remesh 5, convert 1, retexture 10, rigging 5,
animation 3, uv_unwrap 5, resize 1, analyze 0, multi_color 10, motion 10: about 137 in all. (Before #633 this
line gave the bare numbers in step order, which does not follow the chain above, so multi_color read as 0.)
The audit's list price for the same chain is about 132 (t2.5 image-to-3D 15); the retexture step is sent at 2K, and
since #1025 its frozen quote is the official 10 (2K and 4K 10, 8K 15), no longer the old fixed 15. The unit price of a
credit, and the price of the t2.5 refine step, are not listed by Meshy. The default ceiling --max-credits is 160:
a step whose frozen quote would cross it, and every later step, is not sent. The 40-credit multi-image step is
the dearest; with the 8K refusal fallback the worst case adds 35 more, so raise the ceiling on purpose for that.

Gate (AGENTS.md "上游接口与 Fake"): a fake-shaped target runs with no switch and refuses --live; any other
target needs --live AND ART_AI_LIVE_ACK=1 or the script exits 2 before a request. The shape comes from
ART_AI_UPSTREAM_SHAPE (release-env.py smoke sets it). Each real run also needs the user's consent first, and a
declared Issue: --live-issue N and --live-register ENTRY_ID (live_guard.py, #1004), or the run exits 2.

  python3 scripts/release-env.py smoke dev-test -- python3 scripts/smoke/smoke-l5-meshy-endpoints.py
  ART_AI_UPSTREAM_SHAPE=fake BASE=... ADMIN_USERNAME=... ADMIN_PASSWORD=... python3 scripts/smoke/smoke-l5-meshy-endpoints.py
  python3 scripts/release-env.py smoke dev-test -- env ART_AI_LIVE_ACK=1 python3 scripts/smoke/smoke-l5-meshy-endpoints.py --live --report DIR

#581 probe (--probe-untextured-pbr, off by default): one extra image-to-3d (meshy-t2.5, from the t2i picture) with
should_texture=false and enable_pbr=true. Expected against a build before the #581 fix: Meshy answers 400 ("enable_pbr is
only supported when should_texture is true") and spends no credits; the 2026-11-25 run did exactly that. From the #581
fix on, the Catalog forces enable_pbr to false and leaves it off the wire when should_texture is false, so the same
step is an accepted mesh-only generation that spends credits (its frozen quote counts against --max-credits).

Every POST is sent once; a failure or timeout is only observed. Re-run a failed step with --only STEP --seed
SOURCE=TASK_ID (a new request, after reading why). Raw payloads and downloaded bytes live in a 0700 directory
outside the checkout and are removed at the end (--keep-raw keeps them).

Meshy keeps a result for three days. Plinth's public API has no upstream delete and does not name the upstream
job, so the end-of-run clean-up is a separate, explicit command: the run writes the Plinth task IDs in
reverse dependency order to its evidence file (cleanup); the operator maps each to the upstream IDs (the server's
generation_attempts.upstream_job_id) and runs

  python3 scripts/smoke/smoke-l5-meshy-endpoints.py --cleanup EVIDENCE.json --remote-ids MAP.json [--live]

with MESHY_API_KEY (and MESHY_BASE_URL when it is not the official one) and BASE (the Plinth origin) in the
environment. When the run's own environment also has MESHY_API_KEY (the script never sends it in a run), the evidence
records its fingerprint (key_fingerprint, the first 8 hex digits of its SHA-256, never the key) and --cleanup compares it
with the key it is given: a different key sends no DELETE and exits 1 (#1067), because another account's key answers 404
for jobs it cannot see. Evidence without a fingerprint is cleaned as before, with a NOTICE. Each DELETE is sent once, dependents first; a real clean-up needs both live switches like a run, a loopback
base (the fake) needs none.

The routes in the evidence are this script's table, not what the deployment sent (#1016). The run records the
deployment's Catalog revision (GET /api/v1/schema, schema.revision) and the checkout's own; the clean-up deletes only when
those two and the deployment's revision now are the same. Otherwise (a new script on an old deployment, a deployment
changed since, old evidence with no revision, BASE unset or unreadable) it sends no DELETE, lists each job with its
upstream ID, says what to do next, and exits 1. A 404 on DELETE is "gone" only when the job's other route (a read-only
GET) also answers 404; a job found there, an unreadable answer or an unknown Offering is reported and exits 1.

Exit 0 = every check passed, 1 = a check failed, 2 = refused or misused. It never prints credentials, cookies,
signed URLs or full prompts.
"""
import hashlib
import http.client
import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import l5_common as common  # noqa: E402
import l5_endpoints as engine  # noqa: E402
import live_guard  # noqa: E402
import upstream_shape  # noqa: E402

NAME = "smoke-l5-meshy-endpoints"
PROVIDER = "meshy"
UNIT = "Meshy credits"
DEFAULT_CEILING = 160

T2I = "meshy/nano-banana-2/text-to-image"
I2I = "meshy/nano-banana-2/image-to-image"
T25_TEXT = "meshy/meshy-t2.5/text-to-3d"
T25_IMAGE = "meshy/meshy-t2.5/image-to-3d"
MULTIVIEW = "meshy/meshy-7.5-multiview/image-to-3d"
REMESH = "meshy/processing/remesh"
CONVERT = "meshy/processing/convert"
RETEXTURE = "meshy/processing/retexture"
RIGGING = "meshy/processing/rigging"
ANIMATION = "meshy/processing/animation"
UV_UNWRAP = "meshy/processing/uv-unwrap"
RESIZE = "meshy/processing/resize"
ANALYZE = "meshy/processing/analyze-printability"
MULTI_COLOR = "meshy/processing/multi-color-print"
MOTION = "meshy/prime/text-to-motion"

# Where each Offering's upstream job lives (Catalog provider_options: api_version and task_endpoint, else endpoint; the
# Text to 3D Offerings read and delete on the v2 unified task route since #835, the Image to 3D and Multi Image to 3D
# Offerings since #943, Remesh, Convert, Retexture, UV Unwrap and Resize since #944, Analyze Printability and
# Multi-Color Print since #946, the four picture Offerings since #947, Rigging, Animation and Text to Motion
# since #945), for the clean-up.
# scripts/tests/test_l5_meshy_cleanup_routes.py checks every entry against the default Catalog.
UPSTREAM_PATH = {
    T2I: "/openapi/v2/tasks", I2I: "/openapi/v2/tasks",
    T25_TEXT: "/openapi/v2/tasks", T25_IMAGE: "/openapi/v2/tasks",
    MULTIVIEW: "/openapi/v2/tasks", REMESH: "/openapi/v2/tasks", CONVERT: "/openapi/v2/tasks",
    RETEXTURE: "/openapi/v2/tasks", RIGGING: "/openapi/v2/tasks", ANIMATION: "/openapi/v2/tasks",
    UV_UNWRAP: "/openapi/v2/tasks", RESIZE: "/openapi/v2/tasks", ANALYZE: "/openapi/v2/tasks",
    MULTI_COLOR: "/openapi/v2/tasks", MOTION: "/openapi/v2/tasks",
}
SIX_FORMATS = ("glb", "obj", "fbx", "stl", "usdz", "3mf")
# target_polycount is a target, not a ceiling: the 1.9 real round (2026-11-24, #568) asked meshy-t2.5 text-to-3D for
# 15000 and got a GLB of 15804 triangles, +5.4%, the largest overshoot measured. The bound allows +10%, about twice that,
# and still catches what would be a real fault: a quad counted as two triangles (+100%) or a target that is ignored.
# The fake's model is one fixed fixture and is not sized to the request, so the bound is enforced against a real
# upstream only (the count is recorded either way).
BOUND_SLACK = 1.10

CHARACTER = ("A single full-body low-poly humanoid game character standing upright in a T-pose, "
             "arms straight out to the sides, plain neutral clothing, plain white background, no text")
SIDE_VIEW = "The same character seen from the side, side view, T-pose, plain white background, no text"
ROBOT = "A low-poly humanoid robot character standing upright in a T-pose, plain grey metal, no text"
RETEXTURE_PROMPT = "weathered bronze with a green patina, plain matte finish"
MOTION_PROMPT = "a person waves one hand"


# ------------------------------------------------------------------ verification

def model_formats(task):
    return sorted({asset.get("variant") for asset in task.get("assets") or []
                   if asset.get("role") == "model" and asset.get("variant")})


def check_formats(task, wanted):
    present = set(model_formats(task))
    missing = sorted(set(wanted) - present)
    return ("formats", not missing, f"missing {missing}" if missing else f"{len(set(wanted))} requested format(s) delivered")


def glb_checks(ctx, name, bound=None, textured=True, height=None):
    path = ctx.file(name, "model", "glb")
    summary = engine.glb_summary(path) if path else None
    checks = [("GLB readable", summary is not None, "GLB 2.0 read from its own bytes" if summary else "no readable GLB")]
    if not summary:
        return checks
    if textured:
        checks.append(("GLB textured", summary["materials"] > 0 and summary["images"] > 0,
                       f"{summary['materials']} material(s), {summary['images']} image(s), edges {summary['texture_edges']}"))
    if bound is not None:
        enforce = not ctx.fake
        within = summary["triangles"] <= bound * BOUND_SLACK
        checks.append(("GLB triangles", within or not enforce,
                       f"{summary['triangles']} triangles, target {bound}, limit {int(bound * BOUND_SLACK)}" + ("" if enforce else " (recorded; enforced on a real upstream only)")))
    if height is not None and summary["height"] is not None:
        enforce = not ctx.fake
        near = abs(summary["height"] - height) <= height * 0.05
        checks.append(("GLB height", near or not enforce,
                       f"{summary['height']:.3f} m, want {height}" + ("" if enforce else " (recorded; enforced on a real upstream only)")))
    return checks


def verify_t2i(ctx, task):
    asset = engine.find_asset(task, "image")
    dims = None
    if ctx.file("t2i", "image"):
        with open(ctx.file("t2i", "image"), "rb") as handle:
            dims = common.image_dimensions(handle.read(64 << 10))
    return [("one PNG picture", bool(asset) and asset.get("media_type") == "image/png", f"{asset and asset.get('media_type')}, {dims}")]


def verify_i2i(ctx, task):
    images = [asset for asset in task.get("assets") or [] if asset.get("role") == "image"]
    source = engine.find_asset(ctx.task("t2i"), "image")
    different = bool(images) and bool(source) and images[0].get("sha256") != source.get("sha256")
    return [("exactly one picture", len(images) == 1, f"{len(images)} picture(s)"),
            ("differs from the reference", different or ctx.fake, "bytes differ from the reference" if different
             else "same bytes (accepted on the fake only)")]


def verify_t25_text(ctx, task):
    return [check_formats(task, SIX_FORMATS)] + glb_checks(ctx, "t25_text", bound=15000)


def verify_t25_image(ctx, task):
    return [check_formats(task, SIX_FORMATS)] + glb_checks(ctx, "t25_image", bound=15000)


def verify_multiview(name):
    def verify(ctx, task):
        return [check_formats(task, SIX_FORMATS)] + glb_checks(ctx, name)
    return verify


def verify_remesh(ctx, task):
    return [check_formats(task, SIX_FORMATS)] + glb_checks(ctx, "remesh", bound=10000, textured=False)


def verify_convert(ctx, task):
    formats = model_formats(task)
    only = set(formats) == {"stl", "usdz"}
    return [check_formats(task, ("stl", "usdz")),
            ("only the requested formats", only or ctx.fake, f"delivered {formats}" + ("" if only else " (the fake delivers every format)"))]


def verify_retexture(ctx, task):
    texture = engine.find_asset(task, "texture")
    source = engine.find_asset(ctx.task("remesh"), "texture")
    changed = bool(texture) and bool(source) and texture.get("sha256") != source.get("sha256")
    return [check_formats(task, ("glb", "obj", "fbx", "usdz")),
            ("texture differs from the source", changed or ctx.fake or not texture,
             "bytes differ" if changed else "same or no texture bytes (accepted on the fake only)")]


def verify_rigging(ctx, task):
    variants = {asset.get("variant") for asset in task.get("assets") or []}
    both = {"rigged_character_glb_url", "rigged_character_fbx_url"} <= variants
    return [("rigged character GLB and FBX", both, f"{len([v for v in variants if v])} variant(s) delivered")]


def verify_animation(ctx, task):
    return [("animation GLB", engine.find_asset(task, "model", "animation_glb_url") is not None, "animation_glb_url delivered")]


def verify_uv_unwrap(ctx, task):
    return [("GLB and thumbnail", engine.find_asset(task, "model", "glb") is not None and engine.find_asset(task, "thumbnail") is not None,
             "glb + thumbnail")] + glb_checks(ctx, "uv_unwrap", textured=False)


def verify_resize(ctx, task):
    return glb_checks(ctx, "resize", textured=False, height=1.0)


def verify_analyze(ctx, task):
    path = ctx.file("analyze", "report", "printability.v1.json") or ctx.file("analyze", "report")
    try:
        with open(path, "rb") as handle:
            report = json.loads(handle.read())
    except (OSError, TypeError, ValueError):
        return [("printability report readable", False, "not a JSON document")]
    keys = sorted(report) if isinstance(report, dict) else []
    return [("printability report readable", isinstance(report, dict), f"top-level keys {keys[:12]}")]


def verify_multi_color(ctx, task):
    archive = engine.find_asset(task, "print-archive", "3mf")
    path = ctx.file("multi_color", "print-archive", "3mf")
    head = b""
    if path:
        with open(path, "rb") as handle:
            head = handle.read(4)
    return [("3MF archive", archive is not None and head == engine.ZIP_MAGIC, f"ZIP magic {head[:4]!r}")]


def verify_motion(ctx, task):
    return [("motion clip FBX", engine.find_asset(task, "clip", "fbx") is not None, "clip/fbx delivered")]


# ------------------------------------------------------------------ the chain

def build_t2i(ctx):
    return {"prompt": CHARACTER, "aspect_ratio": "1:1", "pose_mode": "t-pose"}


def build_i2i(ctx):
    return {"prompt": SIDE_VIEW, "aspect_ratio": "1:1", "reference_assets": [ctx.asset_id("t2i", "image")]}


def build_t25_text(ctx):
    return {"prompt": ROBOT}


def build_t25_image(ctx):
    return {"reference_assets": [ctx.asset_id("t2i", "image")], "texture_resolution": "2k", "target_polycount": 15000}


def build_t25_image_untextured(ctx):
    """#581 probe: should_texture off with enable_pbr on. Before the #581 fix Plinth sent the pair and Meshy answered
    400 with no charge; since the fix the Catalog drops enable_pbr and the step is a paid mesh-only generation."""
    return {"reference_assets": [ctx.asset_id("t2i", "image")], "should_texture": False, "enable_pbr": True,
            "target_polycount": 15000}


def verify_untextured_probe(ctx, task):
    state = (task or {}).get("state") if isinstance(task, dict) else None
    failure = engine.failure_evidence(task) or {}
    return [("#581 probe outcome", True, f"state={state} failure_class={failure.get('class')} ambiguous={failure.get('ambiguous')}")]


def probe_enabled(ctx):
    return bool(ctx.arguments.probe_untextured_pbr)


def multiview_build(resolution_of):
    def build(ctx):
        return {"reference_assets": [ctx.asset_id("t2i", "image"), ctx.asset_id("i2i", "image")],
                "geometry_resolution": "2k", "texture_resolution": resolution_of(ctx), "enable_pbr": True}
    return build


def multiview_refused(ctx):
    """The 8K multi-image request got a definite refusal (nothing was created upstream), so a 2K one is a new request."""
    result = ctx.results.get("multiview") or {}
    failure = engine.failure_evidence(result.get("task")) or {}
    ctx.skip_reason = "the 8K multi-image step was not refused with a definite answer"
    return result.get("state") == "FAILED" and failure.get("class") in engine.DEFINITE_REFUSALS and not failure.get("ambiguous") \
        and ctx.arguments.multiview_texture != "2k"


def from_remesh(extra):
    def build(ctx):
        params = {"source_task": ctx.task_id("remesh")}
        params.update(extra)
        return params
    return build


def steps():
    remesh_needs = ("remesh",)
    return [
        engine.Step("t2i", T2I, "text-to-image", build_t2i, verify=verify_t2i),
        engine.Step("i2i", I2I, "image-to-image", build_i2i, needs=("t2i",), verify=verify_i2i),
        engine.Step("t25_text", T25_TEXT, "text-to-3d", build_t25_text, verify=verify_t25_text),
        engine.Step("t25_image", T25_IMAGE, "image-to-3d", build_t25_image, needs=("t2i",), verify=verify_t25_image),
        engine.Step("t25_image_untextured", T25_IMAGE, "image-to-3d", build_t25_image_untextured, needs=("t2i",),
                    optional=True, only_if=probe_enabled, verify=verify_untextured_probe,
                    reason="#581 probe: should_texture=false with enable_pbr=true (400 with no charge before the #581 fix)"),
        engine.Step("multiview", MULTIVIEW, "image-to-3d", multiview_build(lambda ctx: ctx.arguments.multiview_texture),
                    needs=("t2i", "i2i"), verify=verify_multiview("multiview")),
        engine.Step("multiview_2k", MULTIVIEW, "image-to-3d", multiview_build(lambda ctx: "2k"), needs=("t2i", "i2i"),
                    optional=True, only_if=multiview_refused, verify=verify_multiview("multiview_2k")),
        engine.Step("remesh", REMESH, "remesh",
                    lambda ctx: {"source_task": ctx.task_id("t25_image"), "topology": "triangle", "target_polycount": 10000},
                    needs=("t25_image",), verify=verify_remesh),
        engine.Step("convert", CONVERT, "format-conversion", from_remesh({"target_formats": ["stl", "usdz"]}),
                    needs=remesh_needs, verify=verify_convert),
        engine.Step("retexture", RETEXTURE, "retexture",
                    from_remesh({"prompt": RETEXTURE_PROMPT, "texture_resolution": "2k", "enable_pbr": True,
                                 "target_formats": ["glb", "obj", "fbx", "usdz"]}),
                    needs=remesh_needs, verify=verify_retexture),
        engine.Step("rigging", RIGGING, "rigging", from_remesh({"include_fingers": False}), needs=remesh_needs,
                    verify=verify_rigging),
        engine.Step("animation", ANIMATION, "animation",
                    lambda ctx: {"source_task": ctx.task_id("rigging"), "action_id": 10}, needs=("rigging",),
                    verify=verify_animation),
        engine.Step("uv_unwrap", UV_UNWRAP, "uv-unwrap", from_remesh({}), needs=remesh_needs, verify=verify_uv_unwrap),
        engine.Step("resize", RESIZE, "resize", from_remesh({"resize_height": 1.0, "origin_at": "bottom"}),
                    needs=remesh_needs, verify=verify_resize),
        engine.Step("analyze", ANALYZE, "analyze-printability", from_remesh({"intended_print_height_mm": 50}),
                    needs=remesh_needs, free=True, verify=verify_analyze),
        engine.Step("multi_color", MULTI_COLOR, "multi-color-print",
                    from_remesh({"style": "realistic", "max_colors": 16, "max_depth": 6, "printer_brand": "bambu"}),
                    needs=remesh_needs, verify=verify_multi_color),
        engine.Step("motion", MOTION, "text-to-motion", lambda ctx: {"prompt": MOTION_PROMPT, "duration": "2"},
                    verify=verify_motion),
    ]


def add_arguments(parser):
    parser.add_argument("--multiview-texture", choices=("8k", "2k"), default="8k",
                        help="texture resolution of the multi-image step (default %(default)s, the Offering's own default)")
    parser.add_argument("--probe-untextured-pbr", action="store_true",
                        help="also run the #581 probe (image-to-3d with should_texture=false and enable_pbr=true): expect "
                             "400 with no charge before the #581 fix; a paid mesh-only task after it (see the header)")
    parser.add_argument("--cleanup", metavar="EVIDENCE.json",
                        help="instead of a run: delete the upstream jobs of an earlier run (see the header)")
    parser.add_argument("--remote-ids", metavar="MAP.json",
                        help="with --cleanup: {plinth task id: [upstream job id, ...]} in creation order")


def key_fingerprint(key):
    """The first 8 hex digits of the SHA-256 of a Meshy key (#1067): enough to tell two accounts' keys apart, not the
    key and not a way back to it. "" for no key."""
    return hashlib.sha256(key.encode("utf-8")).hexdigest()[:8] if key else ""


def add_cleanup(ctx, report, evidence, environ=None):
    """The clean-up list: each task in reverse dependency order with the upstream path its job lives under."""
    # #1067: a 404 on both routes does not prove "gone" under another account's key. When the run's environment has
    # MESHY_API_KEY (the same key the deployment used; the script never sends it in a run), its fingerprint goes into
    # the evidence and --cleanup compares. Without the key the field is absent and --cleanup says so.
    environ = os.environ if environ is None else environ
    fingerprint = key_fingerprint(environ.get("MESHY_API_KEY") or "")
    if fingerprint:
        evidence["key_fingerprint"] = fingerprint
    else:
        print("NOTICE: MESHY_API_KEY is not set in this run's environment, so the evidence carries no key fingerprint "
              "and --cleanup cannot check that its key is the account that created these jobs", flush=True)
    offerings = {step["task_id"]: step["offering"] for step in evidence.get("steps", []) if step.get("task_id")}
    evidence["cleanup"] = [{"task_id": task_id, "path": UPSTREAM_PATH.get(offerings.get(task_id), "")}
                           for task_id in evidence.get("cleanup_order", [])]
    # #1004: the api_version each job was created on, beside its path, so a clean-up never has to guess the route.
    evidence["cleanup_api_versions"] = {entry["task_id"]: route_version(entry["path"]) or ""
                                        for entry in evidence["cleanup"]}
    # #1016: the paths above are this script's table, not what the deployment sent. The clean-up trusts them only when
    # the deployment that created the jobs and the checkout the table comes from are the same Catalog revision, and the
    # deployment is still that revision. "" is "could not read it", never a guess.
    # Read once more at the end: a deployment that changed during the run (a release mid-chain) created the jobs at two
    # revisions, so neither is recorded.
    at_end = run_deployed_revision(ctx)
    at_start = getattr(ctx, "meshy_catalog_revision_at_start", None)
    evidence["catalog_revision"] = at_end if at_start is None or at_start == at_end else ""
    evidence["script_catalog_revision"] = checkout_catalog_revision()
    if not evidence["catalog_revision"] or evidence["catalog_revision"] != evidence["script_catalog_revision"]:
        print(f"NOTICE: the deployment's Catalog revision ({evidence['catalog_revision'] or 'unreadable'}) is not this "
              f"checkout's ({evidence['script_catalog_revision'] or 'unreadable'}): the clean-up routes in the evidence are "
              "this script's inference, so --cleanup will not delete on them; check these jobs by hand", flush=True)


def record_start_revision(ctx, report, before):
    """The deployment's Catalog revision before any step is sent (#1016); add_cleanup compares it with the one at the end."""
    ctx.meshy_catalog_revision_at_start = run_deployed_revision(ctx)


# The public schema is cacheable (Catalog application.runtime.http.schema_cache_control, "public, max-age=60, ..."): ask
# any cache on the way for a fresh answer, so a release during or after the run is not hidden behind the previous
# deployment's revision. A shared cache configured to ignore request directives is not covered by this header.
SCHEMA_FRESH = {"Cache-Control": "no-cache"}


def run_deployed_revision(ctx):
    """The Catalog revision of the deployment under test, read through the run's own API client; "" when unreadable."""
    try:
        return deployed_revision_from(ctx.api.json("GET", "/api/v1/schema", headers=SCHEMA_FRESH)) if ctx else ""
    except Exception:  # a failed read leaves "unconfirmed" in the evidence; it must not turn a finished run into a crash
        return ""


def deployed_revision_from(answer):
    """The Catalog revision of a GET /api/v1/schema answer ((status, {"schema": {"revision": ...}})), or "" when the
    answer is not a readable schema."""
    try:
        status, data = answer
        schema = data.get("schema")
        revision = schema.get("revision") if isinstance(schema, dict) else None
    except (AttributeError, TypeError, ValueError):
        return ""
    return revision.strip() if status == 200 and isinstance(revision, str) else ""


def checkout_catalog_revision():
    """application.revision of this checkout's default Catalog, the one UPSTREAM_PATH follows; "" when unreadable."""
    try:
        with open(os.path.join(live_guard.REPO, *live_guard.CATALOG_PATH.split("/")), encoding="utf-8") as handle:
            revision = json.load(handle)["application"]["revision"]
    except (OSError, ValueError, KeyError, TypeError):
        return ""
    return revision.strip() if isinstance(revision, str) else ""


ROUTE_VERSION = re.compile(r"^/openapi/(v\d+)/")
# The routes before #835, #943, #944, #946, #947 and #945 moved Text to 3D, Image to 3D, Multi Image to 3D, seven
# processing Offerings, the four picture Offerings and Rigging, Animation and Text to Motion to the v2 unified task
# route (#1004; Text to 3D's earlier route is the legacy v2 one, /openapi/v2/text-to-3d).
# Since #1016 it is never used to guess a route for evidence that recorded none; a 404 on DELETE reads the job's other
# route (this table or UPSTREAM_PATH) before it counts as gone: a v1 job is not found on a v2 route.
LEGACY_V1_PATH = {
    T2I: "/openapi/v1/text-to-image", I2I: "/openapi/v1/image-to-image",
    T25_TEXT: "/openapi/v2/text-to-3d", T25_IMAGE: "/openapi/v1/image-to-3d",
    MULTIVIEW: "/openapi/v1/multi-image-to-3d", REMESH: "/openapi/v1/remesh", CONVERT: "/openapi/v1/convert",
    RETEXTURE: "/openapi/v1/retexture", RIGGING: "/openapi/v1/rigging", ANIMATION: "/openapi/v1/animations",
    UV_UNWRAP: "/openapi/v1/uv-unwrap", RESIZE: "/openapi/v1/resize", ANALYZE: "/openapi/v1/print/analyze",
    MULTI_COLOR: "/openapi/v1/print/multi-color", MOTION: "/openapi/v1/text-to-motion",
}


def route_version(path):
    """The api_version segment of an upstream path ("/openapi/v2/tasks" -> "v2"), or None."""
    match = ROUTE_VERSION.match(path or "")
    return match.group(1) if match else None


def cleanup_entries(evidence):
    """The clean-up list of the evidence: [{"task_id", "path"}], from the recorded entries, else from the task order with
    no path (never a guessed one: an entry with no route is a problem, #1016)."""
    entries = evidence.get("cleanup")
    if entries is None:
        entries = [{"task_id": task_id} for task_id in evidence.get("cleanup_order") or []]
    return [entry for entry in entries if isinstance(entry, dict)]


def route_unconfirmed(evidence, current):
    """Why the routes recorded in the evidence cannot be trusted, or None (#1016). They are the run script's table; they
    are right when the deployment that created the jobs, the checkout the table came from and the deployment now are one
    Catalog revision. `current` is the deployment's revision read now ("" when it could not be read)."""
    created, script = evidence.get("catalog_revision"), evidence.get("script_catalog_revision")
    if created is None and script is None:
        return "this evidence records no Catalog revision (it is from before #1016)"
    if not created or not script:
        return "the run could not read the deployment's or the checkout's Catalog revision"
    if created != script:
        return (f"the run used a script from Catalog revision {script} against a deployment at {created}: its routes "
                "are the script's inference, not what the deployment sent")
    if not current:
        return "the deployment's Catalog revision cannot be read now (set BASE to the Plinth origin)"
    if current != created:
        return f"the deployment is at Catalog revision {current} now, the jobs were created at {created}"
    return None


def alternate_routes(offering, used):
    """The other routes a job of this Offering may live on: the Catalog's current route and the one before #835/#943/#944/#945/#946,
    minus the route tried. Empty when the Offering has one route only or is unknown."""
    return sorted({path for path in (UPSTREAM_PATH.get(offering), LEGACY_V1_PATH.get(offering)) if path and path != used})


# ------------------------------------------------------------------ clean-up (the only direct upstream calls)

def cleanup_refusal(base, live_flag, environ):
    """Why the clean-up must not run, or None. A loopback base is the fake and needs no switch; any other base
    deletes real jobs and needs both live switches."""
    if not environ.get("MESHY_API_KEY"):
        return "MESHY_API_KEY is not set"
    parsed = urllib.parse.urlparse(base)
    if parsed.scheme not in ("http", "https") or not parsed.netloc or parsed.query or parsed.fragment or parsed.username:
        return "the Meshy base URL must be an http(s) origin without credentials or a query"
    if parsed.hostname in ("127.0.0.1", "localhost", "::1"):
        return "refusing to run: --live was given but the Meshy base is a loopback fake" if live_flag else None
    return upstream_shape.live_switch_error(live_flag, environ)


def cleanup_plan(evidence, remote_ids):
    """[(plinth task id, path)] to DELETE, dependents first: every upstream job of a task, the newest first (a
    refine before its preview), and the problems (a task with no upstream ID or no recorded path)."""
    plan, problems = [], []
    versions = evidence.get("cleanup_api_versions") or {}
    for entry in cleanup_entries(evidence):
        task_id, path = entry.get("task_id"), entry.get("path")
        ids = (remote_ids or {}).get(task_id)
        if path and versions.get(task_id) and route_version(path) != versions[task_id]:
            problems.append(f"{task_id}: the recorded path does not match its api_version {versions[task_id]}")
        elif not path:
            problems.append(f"{task_id}: no upstream path")
        elif not ids:
            problems.append(f"{task_id}: no upstream ID in the map")
        else:
            plan.extend((task_id, f"{path}/{urllib.parse.quote(str(remote), safe='')}") for remote in reversed(ids))
    return plan, problems


def request_once(method, base, path, key):
    request = urllib.request.Request(base.rstrip("/") + path, method=method)
    request.add_header("Authorization", "Bearer " + key)
    try:
        with urllib.request.urlopen(request, timeout=60) as response:
            return response.status
    except urllib.error.HTTPError as error:
        error.close()
        return error.code
    except (urllib.error.URLError, TimeoutError, OSError, http.client.HTTPException):
        return 0


def delete_once(base, path, key):
    return request_once("DELETE", base, path, key)


def read_deployed_revision(environ):
    """The Catalog revision of the deployment at BASE now, from its public schema; "" when BASE is missing or the schema
    cannot be read. Plain GET, no login."""
    base = environ.get("BASE") or ""
    if common.validate_base(base):
        return ""
    try:
        request = urllib.request.Request(base.rstrip("/") + "/api/v1/schema", headers=SCHEMA_FRESH)
        with urllib.request.urlopen(request, timeout=30) as response:
            return deployed_revision_from((response.status, json.loads(response.read())))
    except (urllib.error.URLError, TimeoutError, OSError, ValueError, http.client.HTTPException):
        return ""


def confirm_gone(base, key, offering, used_path, quoted_id):
    """(ok, detail) of a 404 on DELETE: the job is gone only when the other route of the same job agrees (a read-only
    GET) or the Offering has no other route. A job found elsewhere, an unreadable answer, or an Offering the evidence does
    not name is not "already deleted"."""
    if not offering:
        return False, "the evidence names no Offering for this job, so no other route can be tried and the 404 may be a wrong route"
    if offering not in UPSTREAM_PATH and offering not in LEGACY_V1_PATH:
        return False, (f"this checkout has no route for {offering}, so no other route can be tried and the 404 may be a "
                       "wrong route")
    others = alternate_routes(offering, used_path)
    for other in others:
        status = request_once("GET", base, f"{other}/{quoted_id}", key)
        if status == 200:
            return False, f"HTTP 404 on {used_path}, but the job exists on {other}: it was created on another route"
        if status != 404:
            return False, f"HTTP 404 on {used_path}; the job cannot be read on {other} (HTTP {status}), cannot tell whether it is gone"
    if others:
        return True, f"gone: HTTP 404 on {used_path} and on {', '.join(others)}"
    return True, f"gone: HTTP 404 on {used_path}, the only route this Offering has"


ROUTE_NEXT = ("NEXT: delete them by hand after reading each job on the route its deployment used (Meshy dashboard, or GET "
              "before DELETE on the v1 and the v2 route), or check out the Catalog revision the jobs were created at, point "
              "BASE at a deployment of it, and run --cleanup again.")
KEY_NEXT = ("NEXT: set MESHY_API_KEY to the key of the account the run's deployment used (the one whose fingerprint the "
            "evidence records) and run --cleanup again, or delete the jobs by hand in that account's Meshy dashboard.")


def print_unconfirmed(evidence, remote_ids, next_step=ROUTE_NEXT):
    """Every job the clean-up leaves undeleted (route not confirmed, or a key that is not the run's), with the upstream
    IDs to look for and the next step for that reason."""
    print("NOT deleted: no DELETE was sent. The jobs below stay upstream until someone removes them.", flush=True)
    for entry in cleanup_entries(evidence):
        ids = (remote_ids or {}).get(entry.get("task_id"))
        print(f"  {entry.get('task_id')}: upstream ID(s) {', '.join(map(str, ids)) if ids else 'not in the map'}", flush=True)
    print(next_step, flush=True)


def cleanup_input_problem(evidence, remote_ids):
    """Why the clean-up inputs are not the shapes this script writes and reads, or None. A wrong shape is a misuse (exit
    2), never a crash or a guess: a string where the ID list belongs would otherwise be split into one DELETE per
    character, and a list where the clean-up list belongs would read as "nothing to delete"."""
    if not isinstance(evidence, dict) or not isinstance(remote_ids, dict):
        return "the evidence and the remote ID map must be JSON objects"
    for task_id, ids in remote_ids.items():
        if not isinstance(ids, list) or not all(isinstance(remote, str) and remote for remote in ids):
            return f"the remote ID map entry {task_id} must be a JSON list of upstream ID strings"
    if evidence.get("key_fingerprint") is not None and not isinstance(evidence["key_fingerprint"], str):
        return "the evidence field key_fingerprint must be a string"
    for key, kind, name in (("cleanup", list, "a list"), ("cleanup_order", list, "a list"), ("steps", list, "a list"),
                            ("cleanup_api_versions", dict, "an object")):
        if evidence.get(key) is not None and not isinstance(evidence[key], kind):
            return f"the evidence field {key} must be {name}"
    return None


def cleanup_main(arguments, argv, environ):
    base = environ.get("MESHY_BASE_URL", "https://api.meshy.ai")
    refusal = cleanup_refusal(base, upstream_shape.LIVE_FLAG in argv, environ)
    if refusal:
        print(refusal, file=sys.stderr)
        return 2
    if not arguments.remote_ids:
        print("--cleanup needs --remote-ids", file=sys.stderr)
        return 2
    try:
        with open(arguments.cleanup, encoding="utf-8") as handle:
            evidence = json.load(handle)
        with open(arguments.remote_ids, encoding="utf-8") as handle:
            remote_ids = json.load(handle)
    except (OSError, ValueError) as error:
        print(f"cannot read the clean-up inputs: {type(error).__name__}", file=sys.stderr)
        return 2
    problem = cleanup_input_problem(evidence, remote_ids)
    if problem:
        print(f"cannot read the clean-up inputs: {problem}", file=sys.stderr)
        return 2
    report = common.Report(NAME + "-cleanup", arguments.report)
    # #1067: another account's key answers 404 for jobs it cannot see, which would read as "already deleted". A key that
    # is not the run's fails closed before any request; an evidence file without a fingerprint is only noted.
    recorded = evidence.get("key_fingerprint") or ""
    if cleanup_entries(evidence):
        if recorded and recorded != key_fingerprint(environ["MESHY_API_KEY"]):
            report.failed("key does not match the run", "MESHY_API_KEY is not the key the run recorded (fingerprint differs), "
                          "so a 404 would not prove a job is gone")
            print_unconfirmed(evidence, remote_ids, KEY_NEXT)
            return report.finish()
        if not recorded:
            print("NOTICE: the evidence has no key fingerprint; make sure MESHY_API_KEY is the account that created these "
                  "jobs, or a 404 may not mean deleted", flush=True)
    # Nothing to delete needs no route; otherwise a run whose every step failed would exit 1 here.
    reason = route_unconfirmed(evidence, read_deployed_revision(environ)) if cleanup_entries(evidence) else None
    if reason:
        report.failed("route cannot be confirmed", reason)
        print_unconfirmed(evidence, remote_ids)
        return report.finish()
    plan, problems = cleanup_plan(evidence, remote_ids)
    offerings = {step.get("task_id"): step.get("offering") for step in evidence.get("steps") or [] if isinstance(step, dict)}
    for problem in problems:
        report.failed("clean-up input", problem)
    for task_id, path in plan:
        status = delete_once(base, path, environ["MESHY_API_KEY"])
        # 200 deleted; 404 gone only after the other route agrees (#1016); 409 still running (left alone, never retried).
        if status == 404:
            used, quoted_id = path.rsplit("/", 1)
            ok, detail = confirm_gone(base, environ["MESHY_API_KEY"], offerings.get(task_id), used, quoted_id)
            report.check(f"DELETE {task_id}", ok, detail)
            if not ok:
                print(f"NOT deleted: {task_id} ({quoted_id}). NEXT: read the job on the other route and delete it by hand "
                      "there, or confirm it is gone in the Meshy dashboard.", flush=True)
        else:
            report.check(f"DELETE {task_id}", status in (200, 204), f"HTTP {status}")
    return report.finish()


def main(argv=None, environ=None):
    argv = sys.argv[1:] if argv is None else list(argv)
    environ = os.environ if environ is None else environ
    if "--cleanup" in argv or any(item.startswith("--cleanup=") for item in argv):
        arguments = engine.parse_arguments(argv, __doc__, DEFAULT_CEILING, UNIT, add_arguments)
        return cleanup_main(arguments, argv, environ)
    return engine.execute(NAME, PROVIDER, steps(), __doc__, DEFAULT_CEILING, UNIT, argv=argv, environ=environ,
                          add_arguments=add_arguments, after=lambda ctx, report, evidence: add_cleanup(ctx, report, evidence, environ),
                          start=record_start_revision)


if __name__ == "__main__":
    sys.exit(main())
