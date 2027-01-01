#!/usr/bin/env python3
"""Fake-upstream stack smoke (issue #96): zero cost, loopback only, offline.

One command starts the fake upstream (cmd/fake-upstream), then a Plinth stack in
live mode whose Tripo, Meshy, Hyper3D and LLM base URLs point at it, and drives the
same HTTP API the browser uses:

  * the Tripo, Meshy and Hyper3D balances show up in the provider balance panel;
  * Meshy text-to-3d (one call, v2) -> remesh -> rigging -> animation, and
    text-to-3d -> retexture / convert, and Hyper3D Rodin text-to-3d -> Bang and
    Rodin image-to-3d with five pictures, run to SUCCEEDED with the same file
    checks as the Tripo chains, and the delivered Rodin pack follows its request
    (#303): the display request's 6144 base color, a game character's 17,440
    triangles for 8000 Quad faces and 2048 textures for texture_mode high;
  * Tripo text-to-3d -> rig-check -> rigging -> animation, and
    segmentation -> part completion, run to SUCCEEDED with every required output
    slot present, every file's size and SHA-256 matching, and authenticated
    delivery (no cookie, no bytes);
  * the Agent turn (fake OpenAI-compatible LLM -> tool call -> approval -> 3D
    task -> final reply) completes, the L1 Agent equivalent; the Hyper3D Agent
    chain (create_model_3d on Rodin -> process_model Bang rodin-task ->
    retexture_model Texture local-model with a picture attached to the chat) is
    approved step by step and delivers every step's files;
  * a batched Agent turn (a generation step and the three-view SkillRun in one
    completion) stops waiting, keeps both Tasks running, ends with the Schema
    note and finishes the three-view group in the background;
  * the external MCP listener (#332) runs the whole generation loop with an
    access key and no cookie or browser: upload -> image-to-3D -> poll -> the
    twelve delivered files with their SHA-256 -> keyed and signed downloads ->
    inspect_model -> remesh, with the status block's step counts unchanged by
    reads and replays (the "mcp" group);
  * Hyper3D texture (a local model + a reference picture), the OpenAI, Gemini, Jimeng and Bailian
    image Offerings (text-to-image and image-to-image) and the matting service run to
    SUCCEEDED with the same delivery checks;
  * the Tripo picture and model-upload endpoints (image-to-3D, splat, multiview and its
    edit, Smart Segmentation of a picture and of a model) and the triangle decimation run
    to SUCCEEDED too (the "tripo" group);
  * the three Tripo P2 low-poly endpoints expose the official P Series quote (100
    credits, standard texture +10), require the hidden extra-credit consent, and run
    text/image/multiview to SUCCEEDED with delivery checks (the "p2" group);
  * each fault scenario, selected by a fake test API key, ends the public Task of
    every provider in the expected state and error class; artifact-expired (the
    first signed URLs have expired) heals on the next read of the job, and
    artifact-expired-stuck (every URL issued before a renewal has expired) fails the
    Task until the fake renews its URLs; then the free result refetch of Tripo,
    Meshy and Hyper3D delivers it;
  * the production list workflow (#327) proposes a draft through the chat tool, edits
    it under expected_version, confirms and replaces it, rejects another, expires a
    one-second draft, keeps an unavailable route with its reason, plans no 3D step for
    a 2D-only list, and answers a foreign owner with 404 (the "asset-list" group,
    three private stacks).
  * the scene decomposition flow (#331) cuts two regions out of a synthetic scene
    picture at original resolution, pixel-compares them with the source, proves a
    repeated rectangle shares one asset across calls and turns, refuses invalid
    regions without storing anything, re-cuts the merged union region through an
    edit's crop instruction, proposes with reference_input_asset_ids and confirms
    the list onto the board, all with no Task, step or charge (the
    "asset-list-crops" group).
  * the direction card (#374, kind next_step) under a fixed function: the session
    fixes a function the way the Harness panel saves it, the Agent still opens a
    two-option card whose first option clears the selection, a tool outside the
    function (update_production_brief) is not offered and writes nothing, the
    page's order (clear the selection with the latest revision, then answer the
    card) keeps the enabled operations, marks the card answered and hands the
    chosen direction to the Agent, and the same call then runs (the "next-step"
    group).
  * the acceptance board (#329): both items of a confirmed list reach review
    with their snapshot, one item is accepted (project asset registered) and
    the other is returned with a declared reason, the returned item reworks in
    its own sub-session to round two, and the batch ZIP then packs both
    accepted items with a manifest and a README whose bytes match every
    snapshot digest; only accepted items are ever packed, and a foreign owner
    reads and decides nothing (the "asset-list-review" group).
  * the automatic completion (#461): a Meshy text-to-3D run succeeds owing the
    glTF it never exported, the platform's own round fills that row without a
    补齐格式 request, a chat message or an approval card, the task ZIP then
    carries the glTF, the run is the platform's (a grant decided by policy
    alone, not eligible for the session budget, the 3D step settings
    untouched), and the free local route fills it so the paid Meshy Convert
    route never starts (the "auto-completion" group; every other private
    Catalog declares no automatic completion, so their Tasks, steps and ZIP
    bytes are the pre-#461 ones).

Usage: python3 scripts/smoke/smoke-fake-stack.py [--only NAME[,NAME]] [--keep] [--work DIR]
(NAME: balance, chain, meshy, hyper3d, hyper3d-agent, images, matting-faults, model-parts, model-convert, tripo, p2, project, agent, agent-background,
agent-quality, image-self-check, image-purpose, next-step, image-parts, self-check, offering-knowledge, work-ledger, vision-budget, visual-anchors, plan-checkpoint, plan-providers, preferences, mcp, asset-list, asset-list-crops, asset-list-run, asset-list-review, auto-completion, faults, meshy-endpoints, hyper3d-endpoints, tripo-endpoints, l5-direct;
"meshy-endpoints", "hyper3d-endpoints" (#539) and "tripo-endpoints" (#567) run the L5 endpoint-chain scripts
smoke-l5-meshy-endpoints.py, smoke-l5-hyper3d.py and smoke-l5-tripo-endpoints.py as processes against the main stack,
with the fake target shape and no live switch: every Meshy, Rodin and Tripo API function once through prepare, grants
and tasks (the Tripo chain with a ceiling above its whole price; they are in the full run, not in the gate subset);
"mcp" runs the external MCP listener's generation loop on the main stack (access key, upload, image-to-3D, the twelve
files, keyed and signed downloads, inspect_model, remesh, call_service once for 2D and once for 3D); the listener binds loopback port 19413
(FAKE_STACK_MCP_PORT) and the run still proves zero real upstream requests;
"model-convert" the free local conversions of a static model (no upstream): an uploaded GLB through
local/static-glb/to-gltf and that Task through local/static-gltf/to-glb, the round trip keeping the triangles,
nodes and meshes, and a file that is not a GLB creating no Task;
"model-parts" the free local split (by node and by connected component, with the parts manifest) and merge of a
model's parts (no upstream), and a merge of a single model refused before any Task exists;
"matting-faults" the #301 matting fault paths chosen by the uploaded pictures themselves (the only way a deployed
stack reaches them): #284's notice naming the pictures that were not matted, #299's out-of-memory batch as a
partial success and as a capacity failure, and an unmarked batch (scripts/smoke/fake_faults.py,
scripts/smoke/smoke-fake-faults.py runs the same checks on a fake-shaped dev-test);
"l5-direct" the #540 acceptance scripts of the 2D image providers and the matting service run on the fake:
six native 2D tasks (smoke-l5-2d-direct.py), a three-file matting batch (smoke-l5-matting.py) and the read-only
service probes (matting-probe.py); the fake's gaps (small fixed pictures, an opaque matting square, no OpenAPI
document) are INFO lines there, not passes;
"import-model" the #951 import chain on its own stacks (the default Catalog, and a private one with a 3-step approval
window): a static GLB imported in one step keeps its SHA-256, then the stage screenshot (model_captures) and the
Agent's 2D redraw from it, and the Hyper3D Texture (model file) from the import with a reference picture, by the direct
path and the Agent's; motion fixtures built in the script (a GLB with a skin and an animation, a skeleton-animation
FBX in binary and ASCII, from scripts/smoke/import_fixtures.go; --motion-glb PATH adds a real export) import to a
static model with the Schema's 已忽略骨骼与动画 notice and the same chain; one file per format (OBJ, STL, PLY, glTF,
FBX); Draco, a truncated GLB and an OBJ without triangles fail with the Schema's reasons and the next import runs
in one step; the #953 gates (plain uploads become import-source, never an image; the picker and source-asset
parameters refuse it); the #952 invariants (downstream uploaded_model limits unchanged, images still 50 MiB, a GLB over
100 MiB, a model over a target input's limit and the triangle limits get the Schema's text; source_not_glb); a 98.7 MiB
model (upload, import, delivery, the server-side render with its time and process memory on record); and the approval
window (strict mode shows no card for an import; in auto the card comes at the window and one approval continues).
--import-browser chromium,webkit also runs scripts/regression/import-fake-stack.mjs (the browser half) against
the same stack; it needs node, Playwright and a frontend build, so it is off by default;
"auto-approval" the #406/#432 automatic default: a new session and the public Schema start in auto,
an existing session keeps its mode, the unplanned steps after a generation (retexture, resize, convert,
an image-to-image rework) submit without a card, one paid call past the private stack's per-turn guard
(FAKE_TURN_LIMIT; the shipped 200 is asserted) is refused with the Schema sentence, strict and
budget-without-a-plan raise a card, and extra credits are granted with the step;
"plan-checkpoint" the #251 budget plan checkpoint: a failed inherited check pauses the next step,
the declared contingency is inserted within the approved budget, and no second approval card appears;
"plan-providers" the #866 plan card for a candidate group that spans two providers followed by a rigging step:
one rigging quote per provider (the second optional, in its own unit) and one repair quote per provider (#922);
the proposal is denied, no 3D Task starts;
"preferences" the #241 session choices: four candidates, pick/reject with reasons, the next prompt carrying them,
the framed block surviving compaction, edit/delete effects, and a second owner's 404;
"agent" runs both agent scenarios and the #810 model line (the picker shows another model than the one the server
chooses: no card, and the reply ends with the model that ran), "hyper3d-agent" the Hyper3D chain alone,
"p2" the Tripo P2 quote/chain, "agent-background" the batched wait that keeps both Tasks running,
"project" the #240 project inheritance: promote a finished picture, new session, reused style reference,
"image-purpose" the #239 2D purpose card, brief, purpose-driven model and 2D lock, and the #816 default size
(a GPT Image text-to-image nobody gave a size runs and is drawn at 2880x2880),
"next-step" the #374 direction card under a fixed function: the card opens, a tool outside the function
is not offered, clearing the selection and answering the card follow the page's order and give every tool back,
"image-parts" the #1154 2D element-parts chain of #1149 with no 3D Task (R-1149b): a picture and "把这个拆件" open one
next_step card (parts2d, parts3d with the 3D image-to-model step; no Task, no brief), picking 2D starts no Task, 开始 draws
four parts that are transparent PNGs in one step (#1150, no removal; #1315: background=transparent on each call, at the
default 2K, and nothing of it stays for the next pictures), then the fallback draws
four parts in parallel on Nano Banana 3 (several fake:tool markers of one completion run together; set_params 1:1 1K makes
the fake draw the source's own 1024x1024, the fake draws at the official aspect_ratio and image_size cell, never at the
reference's size), one remove_background over the part handles delivers four PNGs (signature, colour type 6, smallest alpha
below 255, largest 255, the part's size), and a batch holding a picture marked with scripts/smoke/fake_faults.py succeeds
with the Schema's partial_inputs notice naming it, delivers nothing for it and hands the notice to the Agent; it then runs
scripts/regression/parts-compliance-live.py (R-1149-1, the fake chat model: the script writes an obedient Agent's markers)
once on the same stack, so the sampling script's measuring is proved on a real stack,
"skill-draft" the #548 personal Skill draft: the fake model drafts, nothing is saved until the creation route,
PATCH changes one field, the catalog lists slug and description, a deleted Skill leaves it,
"style-skill" the #620 style Skill models: list_offerings marks the Offerings that apply a style Skill, use_skill
names them, and a style Skill on another model is refused with them and submits nothing; #621: use_skill notes a
Skill the Agent read itself as used this turn and a Chinese turn carries the reply language rule,
"offering-knowledge" the #249 knowledge projection, derived model list, purpose coverage,
over-limit refusal and final_prompt report,
"work-ledger" the #248 frozen prompts, compaction, style anchor and self-check leftovers,
"self-check" the #246 persisted 3D self-check contract: reference comparison, records,
limits, corrections, compaction and background results,
"vision-budget" the #247 image detail, contact sheet and vision token accounting,
"visual-anchors" the #250 system-prompt visibility, confirmation card, priority trim and retexture style reference,
"mask-selection" the #244 frozen selection mask, mask binding, approval-card note,
mask-unsupported refusal and create_selection_mask;
"asset-list-review" the #329 acceptance board: both items reach review with their snapshot,
one is accepted and one returned with a declared reason, the returned item reworks in its own
sub-session to round two, and the batch ZIP packs only accepted items with a manifest, a README
and bytes matching every snapshot digest, all on a private stack with execution turned on)
Needs `go`. Exit 0 = every selected check passed.

The stack runs inside the internal/app test binary (TestFakeUpstreamStack, built with -tags fakestack), not
cmd/art-ai: Tripo's native processing only reads source models from public HTTPS
hosts, and the test binary maps one reserved ".test" host to the loopback fake
instead of loosening that rule. Nothing here touches dev-test, prod or a
real upstream. Ports stay away from 18631-18635 (the #62 local stacks); the
external MCP listener defaults to 19413 (FAKE_STACK_MCP_PORT).
"""
import argparse
import base64
import datetime
import decimal
import hashlib
import http.cookiejar
import importlib.util
import json
import os
import re
import secrets
import shutil
import signal
import socket
import struct
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
import zlib

# The gate runs this script and then checks the tree is unchanged: importing the sibling module must not
# leave a __pycache__ behind (this script had no sibling import before #301).
sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import fake_faults  # noqa: E402  (sibling module; the script runs from any directory)
import import_model_fixtures as imf  # noqa: E402  (#951: every model the import-model group uploads, built from numbers)
import mcp_client  # noqa: E402  (the external MCP listener's wire client, #332)

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
FAKE_PORT = int(os.environ.get("FAKE_STACK_FAKE_PORT", "19410"))
STACK_PORT = int(os.environ.get("FAKE_STACK_PORT", "19411"))
# The external MCP listener (#332) is another listener of the same stack; keep it
# off 19410/19411/19412 and the 18631-18635 local stacks.
MCP_PORT = int(os.environ.get("FAKE_STACK_MCP_PORT", str(STACK_PORT + 2)))
ASSET_HOST = "fake-assets.example.test"  # keep in sync with internal/app/fake_upstream_stack_test.go
GOOD_KEY = "fake-test-key"
# The external MCP listener authenticates a key against the user directory, so
# the key's owner must be a persisted, active user; the development mock
# identity is not one. The stack bootstraps this local administrator for the
# "mcp" scenario. The password is random per run and lives only in the stack's
# environment, never in the source tree.
MCP_OWNER_USERNAME = "fake-stack-mcp-owner"
MCP_OWNER_PASSWORD = "fake-stack-" + secrets.token_urlsafe(18)

TEXT_TO_3D = "tripo/tripo-v3.1-full/text-to-3d"
MESHY_TEXT_TO_3D = "meshy/meshy-7.5/text-to-3d"
MESHY_IMAGE_TO_3D = "meshy/meshy-7.5/image-to-3d"
MESHY_MULTIVIEW_TO_3D = "meshy/meshy-7.5-multiview/image-to-3d"
MESHY_REMESH = "meshy/processing/remesh"
MESHY_RESIZE = "meshy/processing/resize"
MESHY_RETEXTURE = "meshy/processing/retexture"
MESHY_CONVERT = "meshy/processing/convert"
MESHY_RIGGING = "meshy/processing/rigging"
MESHY_ANIMATION = "meshy/processing/animation"
# The free automatic route of #461: the platform's own GLB -> glTF package.
LOCAL_GENERATED_GLB_TO_GLTF = "local/generated-glb/to-gltf"
# The free local processing Offerings (no upstream): GLB <-> glTF of a static model and the
# split/merge of a model's parts.
LOCAL_STATIC_GLB_TO_GLTF = "local/static-glb/to-gltf"
LOCAL_STATIC_GLTF_TO_GLB = "local/static-gltf/to-glb"
LOCAL_MODEL_SPLIT = "local/model-parts/split"
LOCAL_MODEL_MERGE = "local/model-parts/merge"
# The fake's image-to-3D answer (#332): six model formats (glb, obj, fbx, stl,
# usdz, 3mf), the textured OBJ's MTL, four PBR maps (base_color, metallic,
# normal, roughness) and one thumbnail.
MCP_IMAGE_TO_3D_ASSET_COUNT = 12
HYPER3D_TEXT_TO_3D = "hyper3d/rodin-gen-2.5/text-to-3d"
HYPER3D_IMAGE_TO_3D = "hyper3d/rodin-gen-2.5/image-to-3d"
HYPER3D_BANG = "hyper3d/bang/rodin-task"
HYPER3D_TEXTURE = "hyper3d/texture/local-model"
# provider -> (text-to-image, image-to-image); the matting service has one Offering.
IMAGE_OFFERINGS = {
    # Meshy's Nano Banana images use Meshy's own text-to-image / image-to-image routes (the Meshy fake).
    "meshy": ("meshy/nano-banana-3/text-to-image", "meshy/nano-banana-3/image-to-image"),
    "openai": ("openai/gpt-image-2/text-to-image", "openai/gpt-image-2/image-to-image"),
    # Nano Banana 3 rides the native generateContent connection (GEMINI_NATIVE_BASE_URL, #1119). It is the only
    # Google image model since gemini-3-pro-image was removed (#1124); the chat/completions Gemini connection is gone.
    "gemini-native": ("gemini/gemini-nano-banana-3/text-to-image", "gemini/gemini-nano-banana-3/image-to-image"),
    "jimeng": ("jimeng/seedream-5-5/text-to-image", "jimeng/seedream-5-5/image-to-image"),  # 4.5 was retired for 5.5 (#840)
    "bailian": ("bailian/qwen-image-3.5/text-to-image", "bailian/qwen-image-3.5/image-to-image"),  # #1480
}
MATTING = "matting/default/background-removal"
PROVIDER_HOSTS = ("tripo", "meshy", "hyper3d")
IMAGE_PROVIDERS = ("jimeng", "matting")  # connections the fake serves artifacts to (URLs or batches)
RIG_CHECK = "tripo/processing/rig-check"
RIGGING = "tripo/processing/rigging-v3"
ANIMATION = "tripo/processing/animation"
TRIPO_TEXTURE = "tripo/processing/texture"
TRIPO_IMAGE_TO_3D = "tripo/tripo-v3.1-full/image-to-3d"
TRIPO_MULTIVIEW_TO_3D = "tripo/tripo-v3.1-multiview/image-to-3d"
TRIPO_P2_TEXT_TO_3D = "tripo/tripo-p2/text-to-3d"
TRIPO_P2_IMAGE_TO_3D = "tripo/tripo-p2/image-to-3d"
TRIPO_P2_MULTIVIEW_TO_3D = "tripo/tripo-p2-multiview/image-to-3d"
TRIPO_SPLAT = "tripo/image-to-splat"
TRIPO_MULTIVIEW = "tripo/image-to-multiview"
TRIPO_EDIT_MULTIVIEW = "tripo/edit-multiview"
TRIPO_DECIMATE = "tripo/geometry/decimate-triangle"
TRIPO_SMARTSEGMENT_IMAGE = "tripo/geometry/smartsegment-image"
TRIPO_SMARTSEGMENT_MODEL = "tripo/geometry/smartsegment-model"
SEGMENT = "tripo/geometry/segment"
COMPLETE = "tripo/geometry/complete"

results = []


def record(name, ok, detail):
    results.append((name, ok))
    print(f"{'PASS' if ok else 'FAIL'}: {name} | {detail}", flush=True)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class Api:
    def __init__(self, base):
        self.base = base.rstrip("/")
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(NoRedirect(), urllib.request.HTTPCookieProcessor(self.jar))

    def lock_picked_model(self, path, body):
        """#810: the model picker's value alone is a display value, not a decision. In the browser a real pick in the
        picker also writes the session's explicit lock (PUT model3d / model2d) before the message is sent; a scenario
        that sends `ai_model` means exactly that pick, so the lock is written the same way first. A scenario that
        wants the picker's bare display value (no pick) passes picker_lock=False. A model the lock route refuses is
        left alone: the turn then runs without a lock, as a restored display value would."""
        match = re.fullmatch(r"/api/chat/sessions/([^/]+)/messages", path)
        model = str((body or {}).get("ai_model") or "")
        if not match or not model:
            return
        domain = str(body.get("creative_domain") or "")
        if domain not in ("image", "3d", "model-3d"):
            domain = "image" if model.endswith(("/text-to-image", "/image-to-image")) else "3d"
        route, member = ("model2d", "explicit_model_2d") if domain == "image" else ("model3d", "explicit_model_3d")
        lock_path = f"/api/v1/chat/sessions/{match.group(1)}/{route}"
        # A scenario that set its own lock (a different model, a cleared one on purpose) keeps it. A lock this helper
        # wrote for an earlier message is the picker's earlier pick: a new pick in the browser replaces it, so a later
        # message of the same session with another ai_model moves it too.
        written = getattr(self, "_picker_locks", None)
        if written is None:
            written = self._picker_locks = {}
        status, current = self.json("GET", lock_path, picker_lock=False)
        locked = str(current.get(member) or "") if status == 200 and isinstance(current, dict) else ""
        if locked == model or (locked and written.get(lock_path) != locked):
            return
        status, stored = self.json("PUT", lock_path, {member: model}, picker_lock=False)
        if 200 <= status < 300:
            # The route may store the model under another name than the one sent; remember the stored one.
            written[lock_path] = str((stored.get(member) if isinstance(stored, dict) else "") or model)

    def call(self, method, path, body=None, headers=None, cookies=True, picker_lock=True):
        if picker_lock and method == "POST" and isinstance(body, dict) and "ai_model" in body:
            self.lock_picked_model(path, body)
        data = None
        merged = {"Origin": self.base, **(headers or {})}
        if body is not None:
            data = json.dumps(body).encode()
            merged["Content-Type"] = "application/json"
        request = urllib.request.Request(self.base + path, data=data, method=method, headers=merged)
        opener = self.opener if cookies else urllib.request.build_opener(NoRedirect())
        try:
            response = opener.open(request, timeout=60)
        except urllib.error.HTTPError as error:
            response = error
        except Exception as error:  # connection problems are test failures, not crashes
            return 0, b"", {}
        raw = response.read()
        return getattr(response, "status", None) or response.code, raw, dict(response.headers)

    def upload(self, path, field, filename, data, mime):
        """POST one file as multipart/form-data (the library upload); returns (status, json)."""
        boundary = "----fakestack" + hashlib.sha256(data).hexdigest()[:16]
        body = (f"--{boundary}\r\nContent-Disposition: form-data; name=\"{field}\"; filename=\"{filename}\"\r\n"
                f"Content-Type: {mime}\r\n\r\n").encode() + data + f"\r\n--{boundary}--\r\n".encode()
        request = urllib.request.Request(self.base + path, data=body, method="POST", headers={
            "Origin": self.base, "Content-Type": f"multipart/form-data; boundary={boundary}"})
        try:
            response = self.opener.open(request, timeout=60)
        except urllib.error.HTTPError as error:
            response = error
        raw = response.read()
        try:
            return getattr(response, "status", None) or response.code, json.loads(raw)
        except ValueError:
            return getattr(response, "status", None) or response.code, {}

    def json(self, *args, **kwargs):
        status, raw, _headers = self.call(*args, **kwargs)
        try:
            return status, json.loads(raw)
        except ValueError:
            return status, {}

    def login(self):
        return self.json("POST", "/api/auth/mock", {})


FAKE_CONTROL = f"http://127.0.0.1:{FAKE_PORT}"

# The one route whose whole POST bodies the fake archives (requestArchivePath in
# cmd/fake-upstream/main.go). The per-request record behind ChatRequestsPath
# keeps only a short summary of each message, which cannot carry a whole system
# prompt, so a scenario that reads one reads it from the archive.
CHAT_COMPLETIONS_PATH = "/openai/v1/chat/completions"


def fake_control(method="GET", path="/fake/control/chat-requests", body=None):
    """Read, set or clear the fake's own control plane (never a real upstream)."""
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Content-Type": "application/json"} if body is not None else {}
    request = urllib.request.Request(FAKE_CONTROL + path, data=data, method=method, headers=headers)
    try:
        response = urllib.request.urlopen(request, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    raw = response.read()
    return getattr(response, "status", None) or response.code, raw


def fake_chat_requests():
    status, raw = fake_control()
    if status != 200:
        return []
    try:
        return json.loads(raw).get("requests", [])
    except ValueError:
        return []


def last_request_with(predicate):
    """The newest recorded chat request whose messages satisfy predicate."""
    for request in reversed(fake_chat_requests()):
        if predicate(request.get("messages") or []):
            return request
    return None


class Processes:
    """Owns the processes this script started and nothing else."""

    def __init__(self):
        self.children = []

    def start(self, argv, env, log):
        handle = open(log, "ab")
        child = subprocess.Popen(argv, env=env, cwd=REPO, stdout=handle, stderr=subprocess.STDOUT, start_new_session=True)
        self.children.append(child)
        return child

    @staticmethod
    def stop(child):
        if child.poll() is None:
            try:
                os.killpg(child.pid, signal.SIGTERM)
            except ProcessLookupError:
                return
            try:
                child.wait(10)
            except subprocess.TimeoutExpired:
                os.killpg(child.pid, signal.SIGKILL)

    def stop_all(self):
        for child in self.children:
            self.stop(child)


def port_busy(port):
    try:
        socket.create_connection(("127.0.0.1", port), timeout=1).close()
        return True
    except OSError:
        return False


def require_free(port, what, env_hint="FAKE_STACK_FAKE_PORT / FAKE_STACK_PORT"):
    """Refuse a port something else already listens on: a health answer from a
    foreign process must never be taken for our own instance."""
    if port_busy(port):
        raise RuntimeError(f"port {port} for the {what} is already in use; stop that process or set {env_hint}")


def wait_http(url, child, seconds=30):
    """Healthy only while the child we started is still alive."""
    end = time.time() + seconds
    while time.time() < end:
        if child.poll() is not None:
            return False
        try:
            if urllib.request.urlopen(url, timeout=1).status == 200 and child.poll() is None:
                return True
        except Exception:
            time.sleep(0.25)
    return False


def wait_port(port, child, seconds=15):
    end = time.time() + seconds
    while time.time() < end:
        if child.poll() is not None:
            return False
        if port_busy(port):
            return child.poll() is None
        time.sleep(0.2)
    return False


def build(work):
    fake = os.path.join(work, "fake-upstream")
    stack = os.path.join(work, "stack.test")
    subprocess.check_call(["go", "build", "-o", fake, "./cmd/fake-upstream"], cwd=REPO)
    subprocess.check_call(["go", "test", "-c", "-tags", "fakestack", "-o", stack, "./internal/app"], cwd=REPO)
    return fake, stack


# The per-turn paid-call guard of the private stack (see private_catalog, #702).
FAKE_TURN_LIMIT = 20


def private_catalog(work, jimeng_urls=False, disabled=(), prompt_limits=None, self_check=False, name="catalog.json", manual_image_edits=False, preferences=True, preference_compaction=False, draft_ttl_seconds=None, execution_enabled=None, poll_interval_milliseconds=None, presence_heartbeat_seconds=None, presence_grace_seconds=None, max_parallel_items=None, max_rounds_per_item=None, continuation_message=None, rework_message=None, plan_continuation_message=None, auto_completion=False, auto_completion_scan_milliseconds=None, auto_completion_poll_milliseconds=None, generation_checkpoint=None):
    """The default Catalog with four changes for Tripo, Meshy and Hyper3D: the fake
    artifact host is an allowed asset host, they poll once a second, and a failing
    materialization is retried once. The matting service polls once a second too,
    and the Jimeng Offerings accept the fake artifact host. With jimeng_urls the
    Jimeng Offerings also ask for a signed picture URL instead of an inline picture
    (the Schema fixes response_format to b64_json, so a URL, and with it a
    missing, corrupt or expired URL, never occurs in production); the fault runs
    use that catalog. The background-wait threshold drops to one second so a test
    Task reaches it while the fake still polls; the shipped value stays untouched.
    draft_ttl_seconds shortens the production list's draft TTL (#327), so the
    expiry arm does not wait the shipped week. The execution_* and continuation
    options override application.asset_list.execution (#328), which is disabled
    in the shipped Catalog: a smoke run turns it on and makes polling, presence
    and the per-item round limit short enough to observe, and replaces the
    continuation text with the fake script marker that drives each item.
    rework_message replaces the returned item's rework copy (#329b) the same
    way, so the second round is driven by the fake too. auto_completion is off
    by default: the private Catalog declares no automatic completion, so a
    scenario's Tasks, steps and ZIP bytes are exactly the pre-#461 ones and the
    reconciler never starts a plan. The "auto-completion" scenario passes it on
    and shortens the scan interval so the platform's own round is observable;
    the *_milliseconds options only apply with it. The default Catalog file and
    its base URLs stay untouched."""
    with open(os.path.join(REPO, "internal/catalog/default_catalog.json"), encoding="utf-8") as handle:
        catalog = json.load(handle)
    catalog["application"]["chat"]["agent"]["background_wait"]["after_seconds"] = 1
    # #702: the shipped per-turn guard (200) lies past the session's approval
    # window (100), so one turn of a fake stack cannot reach it without a card
    # in between; the private stack keeps the guard at FAKE_TURN_LIMIT so the
    # "auto-approval" scenario can still exceed it in one turn.
    catalog["application"]["chat"]["agent"]["max_generation_calls_per_turn"] = FAKE_TURN_LIMIT
    delivery = catalog["application"]["model_delivery"]
    if auto_completion:
        # The shipped block, with the two intervals a smoke run needs: the
        # reconciler's own round and the App's ticker.
        if auto_completion_scan_milliseconds is not None:
            delivery["auto_completion"]["scan_interval_milliseconds"] = auto_completion_scan_milliseconds
            # The loader refuses a slot wait longer than the scan (#510).
            delivery["auto_completion"]["slot_wait_interval_milliseconds"] = min(
                delivery["auto_completion"]["slot_wait_interval_milliseconds"],
                auto_completion_scan_milliseconds)
        if auto_completion_poll_milliseconds is not None:
            delivery["auto_completion"]["poll_interval_milliseconds"] = auto_completion_poll_milliseconds
    else:
        # The Catalog refuses an automatic route whose block lost its lists
        # (auto_completion.source_capabilities 不能为空, route_order 不能为空),
        # so "no automatic completion" is declared the only way the loader has
        # for it: both lists empty and no conversion declaring auto. The
        # conversions themselves stay, so the manual 补齐格式 action is
        # untouched and only the platform's own round is gone.
        delivery["auto_completion"]["source_capabilities"] = []
        delivery["auto_completion"]["route_order"] = []
        for conversion in delivery["conversions"]:
            for key in ("auto", "max_credits", "max_native_amount"):
                conversion.pop(key, None)
    # #241: a preferences-off Catalog disables the feature server-side (no
    # injection, no writes), which is the "before" arm of the #238 comparison.
    # The preferences scenario keeps only one recent round so a manual
    # compaction really has something to summarise.
    if not preferences:
        catalog["application"]["chat"]["preferences"]["maximum_entries"] = 0
    if preference_compaction:
        catalog["application"]["chat"]["context_compaction"]["keep_recent_rounds"] = 1
    if draft_ttl_seconds is not None:
        catalog["application"]["asset_list"]["limits"]["draft_ttl_seconds"] = draft_ttl_seconds
    execution = catalog["application"]["asset_list"]["execution"]
    if execution_enabled is not None:
        execution["enabled"] = execution_enabled
    if poll_interval_milliseconds is not None:
        execution["poll_interval_milliseconds"] = poll_interval_milliseconds
    if presence_heartbeat_seconds is not None:
        execution["presence"]["heartbeat_seconds"] = presence_heartbeat_seconds
    if presence_grace_seconds is not None:
        execution["presence"]["grace_seconds"] = presence_grace_seconds
    if max_parallel_items is not None:
        execution["max_parallel_items"] = max_parallel_items
    if max_rounds_per_item is not None:
        execution["max_rounds_per_item"] = max_rounds_per_item
    if continuation_message is not None:
        execution["continuation"]["message"] = continuation_message
    if rework_message is not None:
        catalog["application"]["asset_list"]["review"]["messages"]["rework_message"] = rework_message
    if plan_continuation_message is not None:
        # #410: the go-ahead of an approved plan is the last user message of its
        # turn, so the fake marker in it drives the step the plan continues with.
        catalog["application"]["chat"]["approval_policy"]["budget"]["continuation"]["message"] = plan_continuation_message
    if generation_checkpoint is not None:
        # #951: the approval window (shipped 100 per mode) is too long for a smoke to reach; the import-model approval
        # arm shortens it on its own stack and leaves the shipped value untouched.
        catalog["application"]["chat"]["approval_policy"]["generation_checkpoint"] = dict(generation_checkpoint)
    if manual_image_edits:
        # The mask scenario needs an approval card for a 2D edit step (#244);
        # the shipped policy asks a human only for the listed capabilities.
        policy = catalog["application"]["chat"]["approval_policy"]
        for capability in ("image-to-image", "text-to-image"):
            if capability not in policy["manual_approval_capabilities"]:
                policy["manual_approval_capabilities"].append(capability)
    for offering in catalog["offerings"]:
        provider = offering.get("provider_id")
        if offering.get("id") in disabled:
            offering["enabled"] = False
        if prompt_limits and offering.get("id") in prompt_limits:
            for parameter in offering.get("parameters", []):
                if parameter.get("semantic") == "prompt":
                    parameter["max_length"] = prompt_limits[offering["id"]]
        if provider in PROVIDER_HOSTS:
            offering["asset_hosts"] = sorted(set(offering.get("asset_hosts", [])) | {ASSET_HOST})
            offering["poll_interval_seconds"] = 1
            # Fault runs must end in minutes, not in the production retry budget.
            offering["materialize_attempts"] = 2
        elif provider == "matting":
            offering["poll_interval_seconds"] = 1
        elif provider == "jimeng":
            offering["asset_hosts"] = sorted(set(offering.get("asset_hosts", [])) | {ASSET_HOST})
            offering["materialize_attempts"] = 2
            for parameter in offering.get("parameters", []):
                if jimeng_urls and parameter.get("name") == "response_format":
                    parameter["options"] = list(parameter.get("options", [])) + [{"value": "url", "label": "url"}]
                    parameter["default"] = "url"
                    parameter.pop("forced_when", None)
                    parameter.pop("fixed", None)
    if disabled:
        # The Catalog refuses a legacy model projection whose capability lost
        # its last enabled Offering. Apply the Catalog's own counting rule
        # (enabled; a native-priced Offering counts only when its model
        # declares native_pricing) and drop the projections and models that no
        # enabled Offering serves, so an arm that disables a whole capability
        # still loads. A model id another enabled Offering keeps (the
        # offering-knowledge arm's Tripo P2) stays untouched.
        discovery = catalog["application"].get("provider_discovery") or {}
        models = discovery.get("legacy_models") or []
        configured = {model.get("model_id"): model for model in models}
        enabled_models = {}
        for offering in catalog["offerings"]:
            if not offering.get("enabled", True):
                continue
            model_id = offering.get("model_id")
            if offering.get("native_pricing") is not None and not (
                    model_id in configured and configured[model_id].get("native_pricing")):
                continue
            enabled_models.setdefault(model_id, set()).add(offering.get("capability"))
        kept = []
        for model in models:
            capabilities = enabled_models.get(model.get("model_id"))
            if not capabilities:
                continue
            for field in ("parameter_projections", "constraint_projections"):
                projections = model.get(field) or {}
                model[field] = {capability: value for capability, value in projections.items()
                                if capability in capabilities}
            kept.append(model)
        discovery["legacy_models"] = kept
    if self_check:
        chat = catalog["application"]["chat"]
        chat["self_check"]["limits"] = {
            "max_rounds_per_result": 2,
            "max_corrections_per_result": 1,
            "max_renders_per_round": 2,
        }
        chat["self_check"]["reference"]["size"] = 256
    path = os.path.join(work, "catalog-urls.json" if jimeng_urls else name)
    with open(path, "w", encoding="utf-8") as handle:
        json.dump(catalog, handle, ensure_ascii=False)
    return path


def web_assets_root(work):
    """The static shell the stack serves. The API under test does not depend on it, so a
    checkout without a frontend build (a worktree, or the host CI container, which does not
    build the frontend) falls back to the common checkout's build and then to a minimal shell."""
    web = os.environ.get("WEB_ASSETS_ROOT") or os.path.join(REPO, "build", "go-web")
    if os.path.isfile(os.path.join(web, "index.html")):
        return web
    common = subprocess.run(["git", "rev-parse", "--path-format=absolute", "--git-common-dir"], cwd=REPO,
                            capture_output=True, text=True).stdout.strip()
    if common:
        shared = os.path.join(os.path.dirname(common), "build", "go-web")
        if os.path.isfile(os.path.join(shared, "index.html")):
            return shared
    shell = os.path.join(work, "web-shell")
    os.makedirs(shell, exist_ok=True)
    with open(os.path.join(shell, "index.html"), "w", encoding="utf-8") as handle:
        handle.write("<!doctype html><meta charset=\"utf-8\"><title>fake stack</title>\n")
    return shell


def stack_env(work, name, catalog, key):
    root = os.path.join(work, name)
    for sub in ("storage", "logs"):
        os.makedirs(os.path.join(root, sub), exist_ok=True)
    web = web_assets_root(work)
    env = {
        "HOME": os.environ.get("HOME", ""), "PATH": os.environ["PATH"],
        "APP_ENV": "development", "PROVIDER_MODE": "live", "AGENT_MODE": "live", "AUTH_MODE": "development",
        "DEV_MOCK_AUTH": "true", "DEV_MOCK_AUTH_BYPASS_USER_STATE": "true",
        "DEV_MOCK_USER": '{"id":"fake_stack","name":"fake stack","email":"fake@example.test"}',
        # The bootstrap administrator owns the "mcp" scenario's access key (the
        # listener checks the key's owner in the user directory).
        "ADMIN_USERNAME": MCP_OWNER_USERNAME, "ADMIN_PASSWORD": MCP_OWNER_PASSWORD,
        "APP_ADDR": f"127.0.0.1:{STACK_PORT}", "DATABASE_PATH": os.path.join(root, "app.db"),
        # The external MCP listener (#332) is loopback-only, like everything else.
        "MCP_PUBLIC_LISTEN_ADDR": f"127.0.0.1:{MCP_PORT}",
        "STORAGE_ROOT": os.path.join(root, "storage"), "LOG_DIR": os.path.join(root, "logs"),
        "WEB_ASSETS_ROOT": web, "CATALOG_FILE": catalog,
        "TRIPO_API_KEY": key, "TRIPO_BASE_URL": f"http://127.0.0.1:{FAKE_PORT}/tripo/v3",
        # Meshy's adapter appends openapi/v1 or openapi/v2, so its base stops at /meshy.
        "MESHY_API_KEY": key, "MESHY_BASE_URL": f"http://127.0.0.1:{FAKE_PORT}/meshy",
        "HYPER3D_API_KEY": key, "HYPER3D_BASE_URL": f"http://127.0.0.1:{FAKE_PORT}/hyper3d/api/v2",
        # Meshy processing needs both (the Catalog's conditional capabilities).
        "PUBLIC_BASE_URL": f"http://127.0.0.1:{STACK_PORT}", "ASSET_SIGNING_KEY": "fake-stack-asset-signing-key-0123456789",
        "LLM_API_KEY": key, "LLM_BASE_URL": f"http://127.0.0.1:{FAKE_PORT}/openai/v1", "LLM_MODEL": "deepseek",
        # The image providers and the matting service (phase 3). Jimeng's adapter appends
        # api/v3 and the matting adapter api/v1 to their bases.
        "OPENAI_API_KEY": key, "OPENAI_BASE_URL": f"http://127.0.0.1:{FAKE_PORT}/openai/images/v1",
        "GEMINI_API_KEY": key,
        # Nano Banana 3 (native generateContent): the adapter appends v1beta/models/<model>:generateContent.
        "GEMINI_NATIVE_BASE_URL": f"http://127.0.0.1:{FAKE_PORT}/gemini/images",
        "JIMENG_API_KEY": key, "JIMENG_BASE_URL": f"http://127.0.0.1:{FAKE_PORT}/jimeng",
        "DASHSCOPE_API_KEY": key, "DASHSCOPE_BASE_URL": f"http://127.0.0.1:{FAKE_PORT}/bailian/compatible-mode/v1",
        "MATTING_API_KEY": key, "MATTING_BASE_URL": f"http://127.0.0.1:{FAKE_PORT}/matting",
        "FAKE_UPSTREAM_STACK_URL": f"http://127.0.0.1:{FAKE_PORT}",
    }
    return env, root


def start_stack(processes, stack_binary, work, name, catalog, key, llm_key=None):
    env, root = stack_env(work, name, catalog, key)
    if llm_key:
        # A provider key that names a fault must not break the chat model too.
        env["LLM_API_KEY"] = llm_key
    require_free(STACK_PORT, "stack")
    require_free(MCP_PORT, "external MCP listener", "FAKE_STACK_MCP_PORT")
    child = processes.start([stack_binary, "-test.run", "^TestFakeUpstreamStack$", "-test.timeout", "0"], env,
                            os.path.join(root, "stack.log"))
    if not wait_http(f"http://127.0.0.1:{STACK_PORT}/healthz", child):
        tail = ""
        try:
            with open(os.path.join(root, "stack.log"), encoding="utf-8", errors="replace") as handle:
                tail = "".join(handle.readlines()[-20:])
        except OSError:
            pass
        raise RuntimeError(f"stack {name} did not become healthy (exited={child.poll() is not None}); "
                           f"see {root}/stack.log; last lines:\n{tail}")
    api = Api(f"http://127.0.0.1:{STACK_PORT}")
    api.login()
    return child, api


# ---- API helpers ----

def new_session(api, project_id=""):
    body = {"title": ""}
    if project_id:
        body["project_id"] = project_id
    return api.json("POST", "/api/chat/sessions", body)[1]["id"]


def decision_body(api, decision):
    """The approval decision body with the public Schema's member (chat.api.fields.decision, #120),
    read once like the browser reads it. Without the declaration the body is empty, so the server
    refuses the decision and the step reports it instead of guessing a member name."""
    if not hasattr(api, "decision_member"):
        status, schema = api.json("GET", "/api/v1/schema")
        schema = schema.get("schema", schema) if status == 200 and isinstance(schema, dict) else {}
        api.decision_member = (((schema.get("chat") or {}).get("api") or {}).get("fields") or {}).get("decision")
    return {api.decision_member: decision} if api.decision_member else {}


def chat_schema_facts(api):
    """The public Schema's chat field names and the turn-background route, read once
    like the browser reads them. Without them the background choice is not offered."""
    if not hasattr(api, "chat_schema_facts"):
        status, schema = api.json("GET", "/api/v1/schema")
        schema = schema.get("schema", schema) if status == 200 and isinstance(schema, dict) else {}
        fields = ((schema.get("chat") or {}).get("api") or {}).get("fields") or {}
        routes = ((schema.get("runtime") or {}).get("http") or {}).get("legacy_routes") or {}
        api.chat_schema_facts = (fields, routes.get("chat_turn_background") or "")
    return api.chat_schema_facts


def chat_context_facts(api):
    """The public Schema's context response members and session-context route, read
    once like the browser reads them (#247)."""
    if not hasattr(api, "chat_context_facts"):
        status, schema = api.json("GET", "/api/v1/schema")
        schema = schema.get("schema", schema) if status == 200 and isinstance(schema, dict) else {}
        response_fields = ((schema.get("chat") or {}).get("api") or {}).get("response_fields") or {}
        routes = ((schema.get("runtime") or {}).get("http") or {}).get("routes") or {}
        api.chat_context_facts = (response_fields, routes.get("chat_session_context") or "")
    return api.chat_context_facts


def submit(api, offering, capability, payload, session, style_lock_skipped=False, reasons=None):
    """prepare -> grant (-> human approval) -> submit. Returns (task_id, why).
    style_lock_skipped is the direct prepare's one-turn exemption (#187); reasons
    explains each advised parameter the request changed (#295)."""
    body = {"session_id": session, "capability": capability, "offering_id": offering, "input": payload}
    if style_lock_skipped:
        body["style_lock_skipped"] = True
    if reasons:
        body["parameter_reasons"] = reasons
    status, prepared = api.json("POST", "/api/v1/tasks/prepare", body)
    if status not in (200, 201):
        return None, f"prepare {status} {prepared}"
    pid = prepared["prepared_input_id"]
    key = {"Idempotency-Key": "fake-stack-" + pid}
    status, grant = api.json("POST", "/api/v1/tasks/grants", {"prepared_input_id": pid}, headers=key)
    if status not in (200, 201):
        return None, f"grant {status} {grant}"
    request_id = grant.get("request_id")
    if grant.get("status") == "pending":
        status, decided = api.json("PUT", f"/api/v1/tasks/grants/{request_id}", decision_body(api, "approve"))
        if status != 200:
            return None, f"approve {status} {decided}"
    status, task = api.json("POST", "/api/v1/tasks", {"prepared_input_id": pid, "authorization_request_id": request_id}, headers=key)
    if status not in (200, 201, 202):
        return None, f"submit {status} {task}"
    return task.get("task_id") or task.get("id"), ""


def wait_task(api, task_id, seconds=90):
    end = time.time() + seconds
    task = {}
    while time.time() < end:
        status, task = api.json("GET", f"/api/v1/tasks/{task_id}")
        if status == 200 and task.get("state") in ("SUCCEEDED", "FAILED", "CANCELED"):
            return task
        time.sleep(0.5)
    return task


def check_delivery(api, task, offering, submitted=None):
    """Required slots present; every asset's bytes match its declared size and
    hash and arrive with the sandboxed delivery headers. An unknown asset id is
    a 404. (The development mock login makes every request the one mock user,
    so cross-user denial is not observable here; internal/transport/httpapi
    tests cover it.)"""
    problems = []
    # A slot with a minimum of 0 is delivered when the upstream offers it; a slot
    # without a variant is met by any asset of its role.
    delivered = {(a.get("role"), a.get("variant")) for a in task.get("assets") or []}
    for output in offering["outputs"]:
        if output.get("delivery") != "required" or output.get("minimum", 1) == 0:
            continue
        # A conditional slot (the views of an edited multiview) is due when its condition holds for the
        # submitted input. Only the "present" operator is evaluated; any other counts as due.
        condition = output.get("required_when")
        if condition and condition.get("operator") == "present" and not (submitted or {}).get(condition.get("parameter")):
            continue
        slot = (output["role"], output.get("variant"))
        if not any(role == slot[0] and (slot[1] is None or variant == slot[1]) for role, variant in delivered):
            problems.append(f"missing required slot {slot}")
    for asset in task.get("assets") or []:
        status, raw, headers = api.call("GET", asset["url"])
        label = f"{asset.get('role')}/{asset.get('variant')}"
        if status != 200 or len(raw) != asset["size"] or hashlib.sha256(raw).hexdigest() != asset["sha256"]:
            problems.append(f"bytes of {label}: status {status}, {len(raw)} bytes")
        lowered = {name.lower(): value for name, value in headers.items()}
        if lowered.get("x-content-type-options") != "nosniff" or "sandbox" not in lowered.get("content-security-policy", ""):
            problems.append(f"{label} lacks the sandboxed delivery headers")
    if task.get("assets"):
        status, _, _ = api.call("GET", task["assets"][0]["url"].rsplit("/", 1)[0] + "/asset_does_not_exist")
        if status != 404:
            problems.append(f"unknown asset answered {status}")
    return problems, len(task.get("assets") or [])


def run_step(api, offerings, label, offering, capability, payload, session, expect_state="SUCCEEDED", style_lock_skipped=False,
             reasons=None):
    task_id, why = submit(api, offering, capability, payload, session, style_lock_skipped=style_lock_skipped, reasons=reasons)
    if not task_id:
        record(label, False, why)
        return None
    task = wait_task(api, task_id)
    if task.get("state") != expect_state:
        record(label, False, f"state {task.get('state')} failure {json.dumps(task.get('failure'), ensure_ascii=False)}")
        return task
    problems, count = check_delivery(api, task, offerings[offering], payload)
    record(label, not problems, f"{task['state']}, {count} assets verified (size, SHA-256, sandboxed delivery headers)" if not problems else "; ".join(problems))
    return task


# ---- scenarios ----

def make_png(size=64):
    """A deterministic solid PNG (no third-party imaging library): the picture the
    image-to-image, texture and matting steps upload as their input."""
    def chunk(kind, data):
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)
    rows = b"".join(b"\x00" + bytes((200, 60, 60)) * size for _ in range(size))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b""))


def make_picture(width, height, background, subjects):
    """A deterministic RGB PNG: a plain or busy background with solid rectangles."""
    def chunk(kind, data):
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    rows = []
    for y in range(height):
        row = bytearray()
        for x in range(width):
            colour = background(x, y) if callable(background) else background
            for (x0, y0, x1, y1), fill in subjects:
                if x0 <= x < x1 and y0 <= y < y1:
                    colour = fill
                    break
            row.extend(colour)
        rows.append(b"\x00" + bytes(row))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(b"".join(rows))) + chunk(b"IEND", b""))


def make_rgba_picture(width, height, transparent=None):
    """A deterministic RGBA PNG: opaque white everywhere except the transparent
    rectangle. This is the selection mask the tests upload (#244)."""

    def chunk(kind, data):
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    rows = []
    for y in range(height):
        row = bytearray()
        for x in range(width):
            clear = transparent is not None and (transparent[0] <= x < transparent[2] and transparent[1] <= y < transparent[3])
            row.extend((0, 0, 0, 0) if clear else (255, 255, 255, 255))
        rows.append(b"\x00" + bytes(row))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(b"".join(rows))) + chunk(b"IEND", b""))


def make_solid_png(width, height, colour=(200, 60, 60), alpha=None):
    """A solid PNG of any size, deflated row by row so a multi-megapixel picture
    costs little memory and time: RGB (colour type 2), or RGBA (6) when alpha is
    given. The pixels do not matter to the #812 checks, only the header and size."""
    def chunk(kind, data):
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    pixel = bytes(colour) + (bytes((alpha,)) if alpha is not None else b"")
    row = b"\x00" + pixel * width
    compressor = zlib.compressobj(1)
    parts = [compressor.compress(row) for _ in range(height)]
    parts.append(compressor.flush())
    header = struct.pack(">IIBBBBB", width, height, 8, 6 if alpha is not None else 2, 0, 0, 0)
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", b"".join(parts)) + chunk(b"IEND", b""))


# A 64x64 baseline JPEG (Go image/jpeg, quality 75): the script has no imaging
# library, and the #582 checks need a picture that is no PNG.
JPEG_64 = base64.b64decode(
    "/9j/2wCEAAgGBgcGBQgHBwcJCQgKDBQNDAsLDBkSEw8UHRofHh0aHBwgJC4nICIsIxwcKDcpLDAxNDQ0Hyc5PTgyPC4zNDIBCQkJDAsMGA0NGDIhHCEyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMv/AABEIAEAAQAMBIgACEQEDEQH/xAGiAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgsQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+gEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoLEQACAQIEBAMEBwUEBAABAncAAQIDEQQFITEGEkFRB2FxEyIygQgUQpGhscEJIzNS8BVictEKFiQ04SXxFxgZGiYnKCkqNTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqCg4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2dri4+Tl5ufo6ery8/T19vf4+fr/2gAMAwEAAhEDEQA/AMWiiivKPvgooooAKKKKACiiigAooooAKKKKACiiigAooooAKKKKACiiigAooooAKKKKACiiigAooooAKKKKACiiigD/2Q==")


def upload_asset(api, filename, data, mime):
    """Library upload (POST /api/v1/assets); returns the asset id or None."""
    status, body = api.upload("/api/v1/assets", "file", filename, data, mime)
    return body.get("id") if status in (200, 201) else None


def payload_for(offering, base):
    """The request payload: the given fields, the extra-credit authorization when
    the Offering declares it, and the declared default of every required
    parameter left out (a multi-format Offering needs its formats spelled out)."""
    declared = {p["name"]: p for p in offering.get("parameters") or []}
    payload = dict(base)
    if "authorize_extra_credits" in declared:
        payload["authorize_extra_credits"] = True
    for name, parameter in declared.items():
        if name not in payload and parameter.get("required") and parameter.get("default") is not None:
            payload[name] = parameter["default"]
    return payload


def scenario_balance(api, offerings):
    status, body = api.json("GET", "/api/meshy/balance")
    accounts = {a.get("provider"): (a.get("native_balance") or {}).get("amount") for a in body.get("accounts", [])}
    want = {"tripo": "5000", "meshy": "1000", "hyper3d": "100"}
    got = {name: accounts.get(name) for name in want}
    record("balance panel shows the Tripo, Meshy and Hyper3D balances", status == 200 and got == want,
           f"status {status}, native balances {got} (want {want})")


def scenario_chain(api, offerings):
    session = new_session(api)
    gen = run_step(api, offerings, "tripo text-to-3d", TEXT_TO_3D, "text-to-3d",
                   {"prompt": "a plain cube", "authorize_extra_credits": True}, session)
    if not gen or gen.get("state") != "SUCCEEDED":
        return
    run_step(api, offerings, "tripo rig-check", RIG_CHECK, "rig-check", {"source_task": gen["id"]}, session)
    rig = run_step(api, offerings, "tripo rigging", RIGGING, "rigging",
                   {"source_task": gen["id"], "authorize_extra_credits": True}, session)
    if rig and rig.get("state") == "SUCCEEDED":
        run_step(api, offerings, "tripo animation", ANIMATION, "animation", {"source_task": rig["id"]}, session)
        # #277: another preset of the biped rig, and a quadruped skeleton with its own preset (the request
        # values are constructed from the official pages; the fake does not tell a quadruped model apart).
        run_step(api, offerings, "tripo animation (run)", ANIMATION, "animation",
                 {"source_task": rig["id"], "animation_action": "preset:run"}, session)
    quad = run_step(api, offerings, "tripo rigging (quadruped)", RIGGING, "rigging",
                    {"source_task": gen["id"], "rig_type": "quadruped", "authorize_extra_credits": True}, session)
    if quad and quad.get("state") == "SUCCEEDED":
        run_step(api, offerings, "tripo animation (quadruped walk)", ANIMATION, "animation",
                 {"source_task": quad["id"], "animation_action": "preset:quadruped:walk"}, session)
    run_step(api, offerings, "tripo texture", TRIPO_TEXTURE, "retexture",
             {"source_task": gen["id"], "prompt": "plain matte grey", "authorize_extra_credits": True}, session)
    seg = run_step(api, offerings, "tripo segment", SEGMENT, "mesh-segmentation",
                   {"source_task": gen["id"], "authorize_extra_credits": True}, session)
    if seg and seg.get("state") == "SUCCEEDED":
        run_step(api, offerings, "tripo complete (after segment)", COMPLETE, "mesh-completion",
                 {"source_task": seg["id"], "authorize_extra_credits": True}, session)


def scenario_tripo_images(api, offerings):
    """The Tripo endpoints that take a picture or a model upload (image-to-3D, splat,
    multiview and its edit, Smart Segmentation of a picture and of a model) and the
    triangle decimation: every one runs to SUCCEEDED with its files delivered."""
    session = new_session(api)
    picture = upload_asset(api, "reference.png", make_png(), "image/png")
    if not picture:
        record("tripo images: upload the reference picture", False, "the library upload was refused")
        return
    gen = step(api, offerings, "tripo image-to-3d", TRIPO_IMAGE_TO_3D, "image-to-3d", {"reference_assets": [picture]}, session)
    # Multiview-to-3D sends the ordered pictures as view-key `inputs` (front, left by default).
    step(api, offerings, "tripo multiview-to-3d", TRIPO_MULTIVIEW_TO_3D, "image-to-3d",
         {"reference_assets": [picture, picture], "reference_views": ["front", "back"]}, session)
    step(api, offerings, "tripo image-to-splat", TRIPO_SPLAT, "image-to-splat", {"image": picture}, session)
    views = step(api, offerings, "tripo image-to-multiview", TRIPO_MULTIVIEW, "image-to-multiview", {"image": picture}, session)
    if views and views.get("state") == "SUCCEEDED":
        step(api, offerings, "tripo edit-multiview", TRIPO_EDIT_MULTIVIEW, "edit-multiview",
             {"source_task": views["id"], "front_prompt": "make the object green"}, session)
        # Other views than the front: the result carries exactly the views asked for.
        step(api, offerings, "tripo edit-multiview (left and back)", TRIPO_EDIT_MULTIVIEW, "edit-multiview",
             {"source_task": views["id"], "left_prompt": "make it red", "back_prompt": "make it blue"}, session)
    step(api, offerings, "tripo smartsegment (picture)", TRIPO_SMARTSEGMENT_IMAGE, "image-to-3d", {"image": picture}, session)
    if gen and gen.get("state") == "SUCCEEDED":
        step(api, offerings, "tripo decimate (triangle)", TRIPO_DECIMATE, "remesh", {"source_task": gen["id"]}, session)
        # Smart Segmentation of a model takes a library model file, so a binary GLB is uploaded:
        # the Meshy text-to-3D delivers one (the Tripo fake's GLTF export is a GLB too since #293,
        # but this step does not depend on which task it came from).
        source = step(api, offerings, "tripo smartsegment (model): source GLB from meshy text-to-3d", MESHY_TEXT_TO_3D, "text-to-3d",
                      {"prompt": "a plain cube"}, session)
        model = next((a for a in (source or {}).get("assets") or [] if a.get("role") == "model" and a.get("variant") == "glb"), None)
        status, raw, _headers = api.call("GET", model["url"]) if model else (0, b"", {})
        upload_status, uploaded = api.upload("/api/v1/assets", "file", "model.glb", raw, "model/gltf-binary") if status == 200 else (0, {})
        model_id = uploaded.get("id") if upload_status in (200, 201) else None
        if model_id:
            step(api, offerings, "tripo smartsegment (model)", TRIPO_SMARTSEGMENT_MODEL, "mesh-segmentation", {"source_asset": model_id}, session)
        else:
            record("tripo smartsegment (model)", False,
                   f"could not prepare the model upload (download {status}, upload {upload_status} {json.dumps(uploaded, ensure_ascii=False)[:200]}, {len(raw)} bytes starting {raw[:4]!r})")


def p2_prepare(api, session, offering, capability, payload):
    return api.json("POST", "/api/v1/tasks/prepare", {
        "session_id": session, "capability": capability, "offering_id": offering, "input": payload})


def scenario_p2(api, offerings):
    """Tripo P2: the official P Series price is public (base 100 credits, standard
    texture +10); prepare quotes 110 for a textured model, the hidden consent is
    required above the base price, the Agent path freezes 100/110 for the
    untextured and fast variants, and the text, image and multiview endpoints run
    to SUCCEEDED with the same delivery checks as the rest."""
    ids = (TRIPO_P2_TEXT_TO_3D, TRIPO_P2_IMAGE_TO_3D, TRIPO_P2_MULTIVIEW_TO_3D)
    missing = [name for name in ids if name not in offerings]
    if missing:
        record("tripo P2: Offerings listed", False, f"missing {missing}")
        return
    public = []
    for name in ids:
        offering = offerings[name]
        quote = offering.get("default_native_quote") or {}
        ok = (offering.get("price_mode") == "native" and quote.get("unit") == "tripo.credit"
              and quote.get("total_amount") == "110" and "estimated_credits" not in offering
              and "native_pricing" not in offering)
        public.append(ok)
        record(f"tripo P2: {name} public quote", ok,
               f"price_mode {offering.get('price_mode')}, unit {quote.get('unit')}, total {quote.get('total_amount')}, "
               f"estimated_credits {'present' if 'estimated_credits' in offering else 'absent'}")
    if not all(public):
        return
    session = new_session(api)
    picture = upload_asset(api, "p2-reference.png", make_png(), "image/png")
    if not picture:
        record("tripo P2: upload the reference picture", False, "the library upload was refused")
        return
    cases = {
        TRIPO_P2_TEXT_TO_3D: ("text-to-3d", {"prompt": "a game-ready wooden crate"}),
        TRIPO_P2_IMAGE_TO_3D: ("image-to-3d", {"reference_assets": [picture]}),
        TRIPO_P2_MULTIVIEW_TO_3D: ("image-to-3d",
                                   {"reference_assets": [picture, picture], "reference_views": ["front", "back"]}),
    }
    for name, (capability, base) in cases.items():
        short = name.split("/")[1]
        payload = payload_for(offerings[name], base)
        status, prepared = p2_prepare(api, session, name, capability, payload)
        quote = prepared.get("native_quote") or {}
        record(f"tripo P2 {short}: prepare with consent quotes 110", status == 201 and quote.get("total_amount") == "110",
               f"status {status}, native_quote {quote}")
        refused = dict(payload)
        refused.pop("authorize_extra_credits", None)
        status, body = p2_prepare(api, session, name, capability, refused)
        record(f"tripo P2 {short}: prepare without consent is refused", status == 400,
               f"status {status} {json.dumps(body, ensure_ascii=False)[:200]}")
        standard = dict(payload, texture_quality="standard")
        status, prepared = p2_prepare(api, session, name, capability, standard)
        quote = prepared.get("native_quote") or {}
        record(f"tripo P2 {short}: standard texture quotes 110", status == 201 and quote.get("total_amount") == "110",
               f"status {status}, native_quote {quote}")
    # The 100 (texture=false) and fast-tier quotes cannot be reached through the
    # public prepare body: changing an advised parameter there needs a reason, and
    # the public body carries none. TestTripoP2NativeQuoteUsesOnlyTheOfficiallyListedPrices
    # covers that matrix at the Catalog layer.
    for name, (capability, base) in cases.items():
        short = name.split("/")[1]
        task = run_step(api, offerings, f"tripo P2 {short}: submit and deliver", name, capability,
                        payload_for(offerings[name], base), session)
        if task and task.get("state") == "SUCCEEDED":
            quote = task.get("native_quote") or {}
            record(f"tripo P2 {short}: task keeps the frozen 110 quote",
                   quote.get("unit") == "tripo.credit" and quote.get("total_amount") == "110",
                   f"native_quote {quote}")


def step(api, offerings, label, offering, capability, base, session, style_lock_skipped=False, reasons=None):
    return run_step(api, offerings, label, offering, capability, payload_for(offerings[offering], base), session,
                    style_lock_skipped=style_lock_skipped, reasons=reasons)




def scenario_meshy(api, offerings):
    """Meshy: text-to-3d runs preview and refine inside one Task; the processing
    steps take it as their source (input_task_id), as the Plinth chain does."""
    session = new_session(api)
    gen = step(api, offerings, "meshy text-to-3d (one call, v2)", MESHY_TEXT_TO_3D, "text-to-3d",
               {"prompt": "a plain humanoid robot"}, session)
    if not gen or gen.get("state") != "SUCCEEDED":
        return
    remesh = step(api, offerings, "meshy remesh", MESHY_REMESH, "remesh",
                  {"source_task": gen["id"], "topology": "triangle", "target_polycount": 10000}, session)
    if remesh and remesh.get("state") == "SUCCEEDED":
        rig = step(api, offerings, "meshy rigging", MESHY_RIGGING, "rigging", {"source_task": remesh["id"]}, session)
        if rig and rig.get("state") == "SUCCEEDED":
            step(api, offerings, "meshy animation", MESHY_ANIMATION, "animation",
                 {"source_task": rig["id"], "action_id": 0}, session)
    step(api, offerings, "meshy retexture", MESHY_RETEXTURE, "retexture",
         {"source_task": gen["id"], "prompt": "plain matte grey"}, session)
    step(api, offerings, "meshy convert", MESHY_CONVERT, "format-conversion", {"source_task": gen["id"]}, session)


def glb_summary(data):
    """The triangles and the edge of every embedded PNG of a GLB, read from its own
    bytes (the index accessors and the PNG headers) the way Plinth's checks read a
    delivered model. None when the bytes are not a GLB 2.0 with PNG images."""
    if len(data) < 20:
        return None
    magic, version, _total, json_length, chunk = struct.unpack_from("<4sIII4s", data)
    if magic != b"glTF" or version != 2 or chunk != b"JSON":
        return None
    document = json.loads(data[20:20 + json_length])
    binary = 20 + json_length + 8
    triangles = 0
    for mesh in document.get("meshes", []):
        for primitive in mesh.get("primitives", []):
            if primitive.get("mode", 4) != 4:
                continue
            accessor = primitive.get("indices", primitive["attributes"]["POSITION"])
            triangles += document["accessors"][accessor]["count"] // 3
    edges = []
    for image in document.get("images", []):
        offset = binary + document["bufferViews"][image["bufferView"]].get("byteOffset", 0)
        header = data[offset:offset + 24]
        if header[:8] != b"\x89PNG\r\n\x1a\n":
            return None
        width, height = struct.unpack(">II", header[16:24])
        edges.append(max(width, height))
    return triangles, edges


# The most triangles the fake's sized model carries (fakeupstream.MaxSizedModelTriangles,
# #303: the humanoid fixture cut into 41 x 41 squares); a Rodin request for more is
# held at it. Keep in sync with internal/testutil/fakeupstream/sizedmodel.go.
FAKE_MAX_MODEL_TRIANGLES = 121032


def check_rodin_pack(api, label, task, want):
    """The delivered PBR pack follows the request (#303): its triangles and the edge of
    every embedded texture, read back through the stack. Returns the model's bytes."""
    model = next((a for a in (task or {}).get("assets") or [] if a.get("role") == "model" and a.get("variant") == "glb"), None)
    status, raw, _headers = api.call("GET", model["url"]) if model else (0, b"", {})
    got = glb_summary(raw) if status == 200 else None
    record(label, got == want, f"model (triangles, texture edges) {got}, want {want}")
    return raw if status == 200 else None


def scenario_hyper3d(api, offerings):
    session = new_session(api)
    # The display request (the Offering's defaults: Raw, 2,000,000 faces, texture_mode
    # extreme-high) delivers the 6144 base color beside two 2048 maps and the fake's
    # triangle ceiling. Such a model is too large to be uploaded as a Texture source
    # (static-glb-v1 takes textures up to 4096), as with the real service.
    display = step(api, offerings, "hyper3d rodin text-to-3d (display request)", HYPER3D_TEXT_TO_3D, "text-to-3d",
                   {"prompt": "a plain cube"}, session)
    if display and display.get("state") == "SUCCEEDED":
        check_rodin_pack(api, "hyper3d rodin display pack: 6K base color", display, (FAKE_MAX_MODEL_TRIANGLES, [6144, 2048, 2048]))
    # The game character the way the phone budget asks for it: 8000 Quad faces (2.18
    # triangles each), the 2K texture mode, the pose and bake switches. The three
    # parameters that leave their advised defaults carry a reason, as a purpose gives
    # it (#295).
    reason = "the game character purpose asks for it"
    character = step(api, offerings, "hyper3d rodin text-to-3d (game character)", HYPER3D_TEXT_TO_3D, "text-to-3d",
                     {"prompt": "a game character standing in an A pose", "mesh_mode": "Quad", "quality_override": 8000,
                      "texture_mode": "high", "TAPose": True, "quad_normal": True}, session,
                     reasons={"mesh_mode": reason, "quality_override": reason, "texture_mode": reason})
    if character and character.get("state") == "SUCCEEDED":
        check_rodin_pack(api, "hyper3d rodin game character pack: 17,440 triangles, 2K textures", character,
                         (17440, [2048, 2048, 2048]))
    # The chain's model: the 2K texture mode, small enough for the Texture upload.
    gen = step(api, offerings, "hyper3d rodin text-to-3d", HYPER3D_TEXT_TO_3D, "text-to-3d",
               {"prompt": "a plain cube", "texture_mode": "high"}, session,
               reasons={"texture_mode": "the model is chained into the Texture step, whose upload takes textures up to 4096"})
    # Rodin documents 1-5 reference images; the fake enforces that bound (#191), so
    # five images exercise the widest multipart body the Offering accepts.
    pictures = [upload_asset(api, f"view-{index}.png", make_png(32 + index), "image/png") for index in range(5)]
    if all(pictures):
        step(api, offerings, "hyper3d rodin image-to-3d (5 images)", HYPER3D_IMAGE_TO_3D, "image-to-3d",
             {"reference_assets": pictures}, session)
    else:
        record("hyper3d rodin image-to-3d (5 images)", False, "the library refused one of the five pictures")
    if gen and gen.get("state") == "SUCCEEDED":
        step(api, offerings, "hyper3d bang", HYPER3D_BANG, "mesh-segmentation", {"source_task": gen["id"]}, session)
        # Texture takes a local model and a reference picture, both library assets: the
        # generated GLB is downloaded with the session cookie and uploaded as a model file.
        raw = check_rodin_pack(api, "hyper3d rodin pack: 2K textures", gen, (FAKE_MAX_MODEL_TRIANGLES, [2048, 2048, 2048]))
        model_id = upload_asset(api, "model.glb", raw, "model/gltf-binary") if raw else None
        picture_id = upload_asset(api, "reference.png", make_png(), "image/png")
        if not model_id or not picture_id:
            record("hyper3d texture", False, f"could not prepare the inputs (model asset {model_id}, picture {picture_id})")
        else:
            step(api, offerings, "hyper3d texture (local model + reference picture)", HYPER3D_TEXTURE, "retexture",
                 {"source_asset": model_id, "reference_image": picture_id, "prompt": "plain matte red"}, session)


def task_prompt(task):
    return ((task or {}).get("input") or {}).get("prompt") or ""


def scenario_style_lock_direct(api, offerings):
    """#187: canvas direct prepare carries the session lock, the one-turn
    exemption removes it, and matting/3D stay outside the lock."""
    session = new_session(api)
    source = upload_asset(api, "style-source.png", make_png(), "image/png")
    style = upload_asset(api, "style-reference.png", make_png(32), "image/png")
    if not source or not style:
        record("style lock: upload the pictures", False, "the library upload was refused")
        return
    status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/style-lock",
                            {"enabled": True, "text": "ink and paper", "references": [style]})
    record("style lock: save the session lock",
           status == 200 and (body.get("styleLock") or {}).get("enabled") is True,
           f"status {status} {json.dumps(body, ensure_ascii=False)[:200]}")
    locked = step(api, offerings, "style lock: image-to-image carries the lock", IMAGE_OFFERINGS["openai"][1],
                  "image-to-image", {"prompt": "make the cube blue", "reference_assets": [source]}, session)
    locked_prompt = task_prompt(locked)
    record("style lock: the frozen task prompt carries the style",
           "Style lock:" in locked_prompt and "ink and paper" in locked_prompt,
           f"prompt {locked_prompt[-160:]!r}")
    skipped = step(api, offerings, "style lock: one-turn exemption", IMAGE_OFFERINGS["openai"][1],
                   "image-to-image", {"prompt": "make the cube blue", "reference_assets": [source]}, session,
                   style_lock_skipped=True)
    skipped_prompt = task_prompt(skipped)
    record("style lock: the exempt task prompt stays clean",
           "Style lock" not in skipped_prompt and "ink and paper" not in skipped_prompt,
           f"prompt {skipped_prompt!r}")
    matting = step(api, offerings, "style lock: matting stays outside", MATTING, "background-removal",
                   {"source_assets": [source]}, session)
    matting_input = json.dumps((matting or {}).get("input") or {}, ensure_ascii=False)
    record("style lock: matting input has no style text",
           "ink and paper" not in matting_input and "Style lock" not in matting_input, matting_input[:160])
    three_d = step(api, offerings, "style lock: 3D stays outside", TEXT_TO_3D, "text-to-3d",
                   {"prompt": "a plain cube"}, session)
    three_d_prompt = task_prompt(three_d)
    record("style lock: 3D prompt has no style text",
           "Style lock" not in three_d_prompt and "ink and paper" not in three_d_prompt,
           f"prompt {three_d_prompt!r}")


def scenario_images(api, offerings):
    """The image Offerings (OpenAI, Gemini, Jimeng, Bailian) and the matting service: each
    runs to SUCCEEDED with its required image delivered, intact and sandboxed."""
    session = new_session(api)
    picture = upload_asset(api, "reference.png", make_png(), "image/png")
    if not picture:
        record("images: upload the reference picture", False, "the library upload was refused")
        return
    for provider, (text_to_image, image_to_image) in IMAGE_OFFERINGS.items():
        step(api, offerings, f"{provider} text-to-image", text_to_image, "text-to-image", {"prompt": "a plain red cube"}, session)
        step(api, offerings, f"{provider} image-to-image", image_to_image, "image-to-image",
             {"prompt": "make the cube blue", "reference_assets": [picture]}, session)
    step(api, offerings, "matting background-removal", MATTING, "background-removal", {"source_assets": [picture]}, session)
    scenario_style_lock_direct(api, offerings)
    scenario_openai_json_edit()
    scenario_seedream_large_opaque(api, offerings, session)


SEEDREAM_GENERATIONS = "/jimeng/api/v3/images/generations"


def scenario_seedream_large_opaque(api, offerings, session):
    """#812: a PNG over the Offering's alpha_flatten.max_pixels (20,000,000) whose
    header proves it opaque (colour type 2, no tRNS) is sent to Seedream as the
    stored bytes and the task succeeds; the same size with an alpha channel is
    still refused before any task exists, and nothing reaches the fake for it."""
    offering = IMAGE_OFFERINGS["jimeng"][1]
    side = 5000  # 25,000,000 pixels: over 20,000,000, within the 36,000,000 the model takes
    opaque = make_solid_png(side, side)
    asset = upload_asset(api, "large-opaque.png", opaque, "image/png")
    if not asset:
        record("jimeng image-to-image: upload a 25-megapixel opaque PNG (#812)", False, "the library upload was refused")
        return
    # The fake keeps only the newest bodies of a path, so a full archive does not
    # grow: requests are matched by their unique prompt, not by a count.
    prompt = "keep the picture as it is (#812 opaque)"
    run_step(api, offerings, "jimeng image-to-image: a 25-megapixel opaque PNG is accepted (#812)", offering, "image-to-image",
             {"prompt": prompt, "reference_assets": [asset]}, session)
    sent = [body for body in fake_request_bodies(SEEDREAM_GENERATIONS) if body.get("prompt") == prompt]
    references = (sent[-1].get("image") if sent else None) or []
    references = [references] if isinstance(references, str) else references
    received = base64.b64decode(references[0].split(",", 1)[1]) if references and "," in references[0] else b""
    record("jimeng image-to-image: the fake received the stored bytes unchanged (#812)", len(sent) == 1 and received == opaque,
           f"{len(sent)} requests, {len(received)} bytes received, {len(opaque)} stored")

    transparent = upload_asset(api, "large-rgba.png", make_solid_png(side, side, alpha=0), "image/png")
    if not transparent:
        record("jimeng image-to-image: upload a 25-megapixel RGBA PNG (#812)", False, "the library upload was refused")
        return
    rgba_prompt = "keep (#812 rgba)"
    task_id, why = submit(api, offering, "image-to-image", {"prompt": rgba_prompt, "reference_assets": [transparent]}, session)
    record("jimeng image-to-image: a 25-megapixel RGBA PNG is still refused before any task (#812)",
           task_id is None and why.startswith("prepare 4"),
           f"task {task_id}, {why[:200]}")
    reached = sum(1 for body in fake_request_bodies(SEEDREAM_GENERATIONS) if body.get("prompt") == rgba_prompt)
    record("jimeng image-to-image: the refused RGBA picture never reached the fake (#812)", reached == 0,
           f"{reached} requests with its prompt at the fake")


def scenario_openai_json_edit():
    """#582: the fake upstream's OpenAI image edit takes the JSON body the
    Create image edit reference lists (images[] and mask by image_url), with the
    multipart edit's rules, and refuses a mask beside a picture of another
    format. Plinth sends the multipart edit, so this posts to the fake itself."""
    url = f"http://127.0.0.1:{FAKE_PORT}/openai/images/v1/images/edits"

    def post(body):
        request = urllib.request.Request(url, data=json.dumps(body).encode(), method="POST", headers={
            "Content-Type": "application/json", "Authorization": f"Bearer {GOOD_KEY}"})
        try:
            with urllib.request.urlopen(request, timeout=60) as response:
                return response.status, json.loads(response.read())
        except urllib.error.HTTPError as error:
            try:
                return error.code, json.loads(error.read())
            except ValueError:
                return error.code, {}
        except (OSError, ValueError) as error:
            return 0, {"error": {"message": str(error)}}

    def data_url(data):
        return "data:image/png;base64," + base64.b64encode(data).decode()

    mask = {"image_url": data_url(make_rgba_picture(64, 64, (16, 16, 48, 48)))}
    status, body = post({"prompt": "repaint the middle", "images": [{"image_url": data_url(make_png(64))}], "mask": mask})
    data = body.get("data") or [{}]
    record("fake OpenAI JSON edit is taken (#582)", status == 200 and bool(data[0].get("b64_json")) and body.get("size") == "64x64",
           f"status {status}, size {body.get('size')}")
    status, body = post({"prompt": "repaint the middle", "images": [{"image_url": data_url(JPEG_64)}], "mask": mask})
    problem = body.get("error") or {}
    record("fake OpenAI JSON edit refuses a mask of another format (#582)",
           status == 400 and problem.get("code") == "invalid_image" and problem.get("param") == "mask"
           and "same format" in (problem.get("message") or ""),
           f"status {status}, code {problem.get('code')}, param {problem.get('param')}")


def scenario_matting_faults(api, offerings):
    """#301: the matting paths only a fault reaches, chosen by the uploaded pictures (the way a
    deployed dev-test stack must, scripts/smoke/smoke-fake-faults.py): #284's notice naming the
    pictures that were not matted, #299's out-of-memory batch as a partial success and as a capacity
    failure, and an unmarked batch that says nothing. The public Task is held against the Schema's own
    sentences; the stack's Adapter sends no test header and its key selects no scenario."""
    if MATTING not in offerings:
        record("matting-faults: the matting Offering is registered", False, f"{MATTING} is not in the public Offerings")
        return
    fake_faults.run(api, record)


def make_static_glb(parts):
    """A valid static GLB 2.0 built here, byte by byte, with no imaging or glTF library: one
    node and one mesh per part, each a single indexed triangle of the same size laid out side
    by side along X (so the parts are disjoint in space too), each with its own base-color
    material. `parts` is a list of (name, rgba); positions carry the exact min/max the
    platform's model input check requires. Returns the file's bytes."""
    binary = bytearray()
    views, accessors, meshes, nodes, materials = [], [], [], [], []
    for index, (name, rgba) in enumerate(parts):
        positions = struct.pack("<9f", index * 2.0, 0.0, 0.0, index * 2.0 + 1.0, 0.0, 0.0, index * 2.0, 1.0, 0.0)
        views.append({"buffer": 0, "byteOffset": len(binary), "byteLength": len(positions), "target": 34962})
        binary += positions
        accessors.append({"bufferView": len(views) - 1, "componentType": 5126, "count": 3, "type": "VEC3",
                          "min": [index * 2.0, 0.0, 0.0], "max": [index * 2.0 + 1.0, 1.0, 0.0]})
        indices = struct.pack("<3H", 0, 1, 2) + b"\x00\x00"
        views.append({"buffer": 0, "byteOffset": len(binary), "byteLength": 6, "target": 34963})
        binary += indices
        accessors.append({"bufferView": len(views) - 1, "componentType": 5123, "count": 3, "type": "SCALAR"})
        materials.append({"name": f"{name}-material", "pbrMetallicRoughness": {"baseColorFactor": list(rgba)}})
        meshes.append({"name": name, "primitives": [{"attributes": {"POSITION": len(accessors) - 2},
                                                      "indices": len(accessors) - 1, "material": index, "mode": 4}]})
        nodes.append({"name": name, "mesh": index})
    document = {"asset": {"version": "2.0", "generator": "smoke-fake-stack"}, "scene": 0,
                "scenes": [{"nodes": list(range(len(nodes)))}], "nodes": nodes, "meshes": meshes,
                "materials": materials, "bufferViews": views, "accessors": accessors,
                "buffers": [{"byteLength": len(binary)}]}
    text = json.dumps(document, separators=(",", ":")).encode()
    text += b" " * (-len(text) % 4)
    binary += b"\x00" * (-len(binary) % 4)
    total = 12 + 8 + len(text) + 8 + len(binary)
    return (struct.pack("<4sII", b"glTF", 2, total) + struct.pack("<I4s", len(text), b"JSON") + text
            + struct.pack("<I4s", len(binary), b"BIN\x00") + bytes(binary))


def glb_document(data):
    """The JSON chunk of a GLB 2.0, or None when the bytes are not one."""
    if len(data) < 20 or data[:4] != b"glTF" or struct.unpack_from("<I", data, 4)[0] != 2:
        return None
    length, kind = struct.unpack_from("<I4s", data, 12)
    return json.loads(data[20:20 + length]) if kind == b"JSON" else None


def model_shape(document):
    """(triangles, node names, mesh count) of a glTF document: the facts a lossless conversion,
    a split and a merge must each account for."""
    triangles = 0
    for mesh in document.get("meshes", []):
        for primitive in mesh.get("primitives", []):
            if primitive.get("mode", 4) == 4:
                accessor = primitive.get("indices", primitive["attributes"]["POSITION"])
                triangles += document["accessors"][accessor]["count"] // 3
    return triangles, sorted(node.get("name", "") for node in document.get("nodes", [])), len(document.get("meshes", []))


def task_asset(task, role, variant):
    return next((a for a in (task or {}).get("assets") or [] if a.get("role") == role and a.get("variant") == variant), None)


def fetch_asset(api, task, role, variant):
    """The bytes of a Task's asset read back through the stack, or None."""
    asset = task_asset(task, role, variant)
    if not asset:
        return None
    status, raw, _headers = api.call("GET", asset["url"])
    return raw if status == 200 else None


def scenario_model_convert(api, offerings):
    """The free local GLB <-> glTF conversions of a static model (no upstream is involved): an
    uploaded GLB becomes a glTF through local/static-glb/to-gltf, and that Task is the source of
    local/static-gltf/to-glb, which returns a GLB with the same triangles, nodes and meshes. Each
    Task's delivery is checked (size, SHA-256, sandboxed headers); a source that is not a GLB is
    refused before any Task exists."""
    missing = [o for o in (LOCAL_STATIC_GLB_TO_GLTF, LOCAL_STATIC_GLTF_TO_GLB) if o not in offerings]
    if missing:
        record("model-convert: the local conversion Offerings are registered", False, f"not in the public Offerings: {missing}")
        return
    session = new_session(api)
    source = make_static_glb([("body", (0.8, 0.2, 0.2, 1.0)), ("head", (0.2, 0.2, 0.8, 1.0))])
    want = model_shape(glb_document(source))
    asset = upload_asset(api, "static.glb", source, "model/gltf-binary")
    if not asset:
        record("model-convert: upload the static GLB", False, "the library refused the file")
        return
    gltf_task = run_step(api, offerings, "local static-glb to-gltf", LOCAL_STATIC_GLB_TO_GLTF, "format-conversion",
                         payload_for(offerings[LOCAL_STATIC_GLB_TO_GLTF], {"source_asset": asset}), session)
    if not gltf_task or gltf_task.get("state") != "SUCCEEDED":
        return
    raw = fetch_asset(api, gltf_task, "model", "gltf")
    try:
        document = json.loads(raw) if raw else None
    except ValueError:
        document = None
    got = model_shape(document) if document else None
    record("local static-glb to-gltf: the glTF keeps the triangles, nodes and meshes", got == want, f"glTF {got}, source {want}")
    glb_task = run_step(api, offerings, "local static-gltf to-glb", LOCAL_STATIC_GLTF_TO_GLB, "format-conversion",
                        payload_for(offerings[LOCAL_STATIC_GLTF_TO_GLB], {"source_task": gltf_task["id"]}), session)
    if glb_task and glb_task.get("state") == "SUCCEEDED":
        back = fetch_asset(api, glb_task, "model", "glb")
        document = glb_document(back) if back else None
        got = model_shape(document) if document else None
        record("local static-gltf to-glb: the round trip returns a GLB with the same triangles, nodes and meshes",
               got == want, f"GLB {got}, source {want}")
    # A file that is not a GLB is refused up front: the Offering needs a model, so no Task is created.
    garbage = upload_asset(api, "garbage.glb", b"this is not a glb", "model/gltf-binary")
    if garbage:
        task_id, why = submit(api, LOCAL_STATIC_GLB_TO_GLTF, "format-conversion",
                              payload_for(offerings[LOCAL_STATIC_GLB_TO_GLTF], {"source_asset": garbage}), session)
        record("local static-glb to-gltf: a file that is not a GLB creates no Task", task_id is None, why[:160] or "a Task was created")
    else:
        record("local static-glb to-gltf: a file that is not a GLB creates no Task", True, "the library upload itself refused the file")


def task_glb_in_session(api, offerings, session, label, data):
    """A GLB that is a Task's model output in `session`. The parts Offerings read only such files (the
    same owner and chat session), not a library upload, so the fixture goes through the free
    conversions once: GLB -> glTF -> GLB. Returns the output's asset id, or None."""
    asset = upload_asset(api, f"{label}.glb", data, "model/gltf-binary")
    if not asset:
        record(f"model-parts source {label}: upload", False, "the library refused the file")
        return None
    gltf = run_step(api, offerings, f"model-parts source {label}: to-gltf", LOCAL_STATIC_GLB_TO_GLTF, "format-conversion",
                    payload_for(offerings[LOCAL_STATIC_GLB_TO_GLTF], {"source_asset": asset}), session)
    if not gltf or gltf.get("state") != "SUCCEEDED":
        return None
    glb = run_step(api, offerings, f"model-parts source {label}: to-glb", LOCAL_STATIC_GLTF_TO_GLB, "format-conversion",
                   payload_for(offerings[LOCAL_STATIC_GLTF_TO_GLB], {"source_task": gltf["id"]}), session)
    model = task_asset(glb, "model", "glb")
    return (model or {}).get("id")


def scenario_model_parts(api, offerings):
    """The free local split and merge of a model's parts (no upstream is involved): a three-part model is
    split by node and by connected component, each Task delivering one GLB per part and a parts manifest
    that names every part with its triangles, and two models are merged into one whose triangles are the
    sum of its sources. The sources are Task outputs of the session (see task_glb_in_session). A merge of
    a single model is refused before any Task exists."""
    wanted = (LOCAL_MODEL_SPLIT, LOCAL_MODEL_MERGE, LOCAL_STATIC_GLB_TO_GLTF, LOCAL_STATIC_GLTF_TO_GLB)
    missing = [o for o in wanted if o not in offerings]
    if missing:
        record("model-parts: the local parts Offerings are registered", False, f"not in the public Offerings: {missing}")
        return
    session = new_session(api)
    names = ["arm", "leg", "torso"]
    source_three = task_glb_in_session(api, offerings, session, "three", make_static_glb([(name, (0.5, 0.5, 0.5, 1.0)) for name in names]))
    source_two = task_glb_in_session(api, offerings, session, "two", make_static_glb([("hat", (0.1, 0.9, 0.1, 1.0)), ("cape", (0.9, 0.1, 0.9, 1.0))]))
    if not source_three or not source_two:
        record("model-parts: both source models are Task outputs of the session", False, f"three-part {source_three}, two-part {source_two}")
        return
    for mode in ("node", "connected_component"):
        task = run_step(api, offerings, f"local model-parts split ({mode})", LOCAL_MODEL_SPLIT, "model-split",
                        payload_for(offerings[LOCAL_MODEL_SPLIT], {"source_asset": source_three, "mode": mode}), session)
        if not task or task.get("state") != "SUCCEEDED":
            continue
        raw = fetch_asset(api, task, "parts_manifest", "json")
        try:
            manifest = json.loads(raw) if raw else {}
        except ValueError:
            manifest = {}
        parts = manifest.get("parts") or []
        problems = []
        if manifest.get("mode") != mode:
            problems.append(f"mode {manifest.get('mode')}")
        if len(parts) != len(names):
            problems.append(f"{len(parts)} parts, want {len(names)}")
        if [part.get("ordinal") for part in parts] != list(range(1, len(parts) + 1)):
            problems.append("ordinals are not 1..n")
        if any(part.get("triangles") != 1 for part in parts):
            problems.append(f"triangles {[part.get('triangles') for part in parts]}")
        if mode == "node":
            nodes = sorted(node for part in parts for node in (part.get("source") or {}).get("nodes") or [])
            if nodes != sorted(names):
                problems.append(f"source nodes {nodes}")
        # Every part is its own GLB (one model/glb asset per part) beside the manifest: each carries one
        # triangle and the part's name, so the manifest and the files describe the same parts.
        shapes = []
        for asset in (a for a in task.get("assets") or [] if a.get("role") == "model" and a.get("variant") == "glb"):
            status, body, _headers = api.call("GET", asset["url"])
            document = glb_document(body) if status == 200 else None
            shapes.append(model_shape(document) if document else None)
        if len(shapes) != len(parts) or any(shape is None or shape[0] != 1 for shape in shapes):
            problems.append(f"{len(shapes)} part GLBs {shapes}, want {len(parts)} of one triangle each")
        else:
            carried = {name for shape in shapes for name in shape[1]}
            missing_names = [part.get("name") for part in parts if part.get("name") not in carried]
            if missing_names:
                problems.append(f"the manifest names {missing_names}, no part GLB carries them")
        record(f"local model-parts split ({mode}): the manifest names every part and each part is its own GLB",
               not problems, "; ".join(problems) or f"{len(parts)} parts, manifest and files agree")
    merged = run_step(api, offerings, "local model-parts merge (two models)", LOCAL_MODEL_MERGE, "model-merge",
                      payload_for(offerings[LOCAL_MODEL_MERGE], {"source_assets": [source_three, source_two]}), session)
    if merged and merged.get("state") == "SUCCEEDED":
        raw = fetch_asset(api, merged, "model", "glb")
        document = glb_document(raw) if raw else None
        got = model_shape(document) if document else None
        want = 5  # three triangles and two
        record("local model-parts merge: the GLB carries both sources' triangles",
               bool(got) and got[0] == want, f"merged {got}, want {want} triangles")
    task_id, why = submit(api, LOCAL_MODEL_MERGE, "model-merge",
                          payload_for(offerings[LOCAL_MODEL_MERGE], {"source_assets": [source_three]}), session)
    record("local model-parts merge: a single model is refused and creates no Task", task_id is None, why[:160] or "a Task was created")

def scenario_l5_direct(api):
    """#540: the direct L5 scripts of the 2D image providers and the matting service, on the fake. They are
    the scripts a real round runs (--live, ART_AI_LIVE_ACK=1), here at no cost under the fake shape; a script
    passes when it has no FAIL and at least one PASS. Their deviations the fake does not model yet are INFO
    lines in the captured output, shown only when a script fails."""
    import contextlib
    import io

    def load(name, filename):
        spec = importlib.util.spec_from_file_location(name, os.path.join(os.path.dirname(os.path.abspath(__file__)), filename))
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        return module

    import l5_common
    import l5_direct

    def verdict(label, report, output):
        counts = report.counts()
        ok = counts["FAIL"] == 0 and counts["PASS"] > 0
        record(label, ok, f"PASS={counts['PASS']} FAIL={counts['FAIL']} SKIP={counts['SKIP']}")
        if not ok:
            print(output.getvalue(), flush=True)

    for label, name, filename in (("l5-direct 2D image tasks", "smoke-l5-2d-direct", "smoke-l5-2d-direct.py"),
                                  ("l5-direct matting batch", "smoke-l5-matting", "smoke-l5-matting.py")):
        module = load(name.replace("-", "_"), filename)
        client = l5_common.Client(api.base)
        client.call("POST", "/api/auth/mock", {})
        report = l5_common.Report(name)
        live = l5_common.Live(client, report, l5_common.parse_arguments([], "", module.add_arguments))
        live.shape = "fake"
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            module.body(live, report)
        verdict(label, report, output)
    probe = load("matting_probe", "matting-probe.py")
    report = l5_common.Report("matting-probe")
    findings = l5_direct.Findings(report, False)
    private = l5_direct.PrivateDir()
    output = io.StringIO()
    try:
        with contextlib.redirect_stdout(output):
            probe.run_probe(probe.make_call(f"http://127.0.0.1:{FAKE_PORT}/matting"), GOOD_KEY, report, findings, private, {})
    finally:
        private.close()
    verdict("l5-direct matting service probes", report, output)


def mcp_wait_task(mcp, task_id, seconds=90):
    """Poll get_task with the listener's suggested interval (or five seconds)
    until the view is terminal; returns (task view, last tool result)."""
    deadline = time.time() + seconds
    view, last = {}, {}
    while time.time() < deadline:
        last = mcp.tool("get_task", {"task_id": task_id})
        task = last["structured"].get("task")
        view = task if isinstance(task, dict) else {}
        if view.get("terminal"):
            return view, last
        try:
            wait = float(view.get("poll_after_seconds") or 5)
        except (TypeError, ValueError):
            wait = 5
        time.sleep(max(0.2, min(wait, 5)))
    return view, last


def mcp_tasks_wait(client, task_id, seconds=90):
    """Poll tasks/get until the Tasks extension status is terminal; returns the
    last result object (the task status and, once completed, the tool result)."""
    deadline = time.time() + seconds
    last = {}
    while time.time() < deadline:
        status, _headers, raw = client.call("tasks/get", {"taskId": task_id})
        payload = {}
        try:
            payload = json.loads(raw)
        except (TypeError, ValueError):
            payload = {}
        last = (payload.get("result") or {}) if isinstance(payload, dict) else {}
        if last.get("status") in ("completed", "failed", "cancelled"):
            return last
        try:
            wait = float(last.get("pollIntervalMs") or 1000) / 1000.0
        except (TypeError, ValueError):
            wait = 1
        time.sleep(max(0.2, min(wait, 5)))
    return last


def mcp_downloads(client, assets):
    """Fetch every asset's bytes; keyed by asset id, never by URL (a signed URL
    is a credential until it expires)."""
    blobs = {}
    for asset in assets:
        status, headers, data = client.get(asset.get("download_url") or "")
        blobs[str(asset.get("id") or "")] = {"status": status, "bytes": data, "headers": headers}
    return blobs


def mcp_tampered_token(url):
    """The same signed address with the last token character changed. The last
    base64 digit carries the signature's final bits, so flipping its top two
    bits always changes the signed bytes (changing only the padding bits would
    not)."""
    head, _separator, token = url.rpartition("/")
    if not token:
        return url
    alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
    index = alphabet.find(token[-1])
    replacement = alphabet[index ^ 0b110000] if index >= 0 else "A"
    return head + "/" + token[:-1] + replacement


def mcp_rfc3339(value):
    """True when the value is an RFC 3339 timestamp with a zone."""
    if not isinstance(value, str):
        return False
    try:
        parsed = datetime.datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return False
    return parsed.tzinfo is not None


def scenario_mcp(api, mcp_base):
    """The external MCP listener (#332): a personal access key, no browser.

    The stack's bootstrap administrator only signs in to issue the key (a
    person does that in the account settings); everything after it carries
    nothing but the Bearer key, and the signed downloads carry no credential at
    all. The listener is on loopback, and the run still fails on any
    non-loopback upstream request."""
    base = mcp_base.rstrip("/")
    keyless = mcp_client.McpClient(base)
    status, headers, _raw = keyless.call("tools/list", {})
    record("mcp tools/list without a key is 401", status == 401 and "Bearer" in mcp_client.header(headers, "WWW-Authenticate"),
           f"status {status}")

    # The key's owner must be a persisted user (the listener checks it), which
    # the development mock identity is not. A separate client signs in as the
    # stack's bootstrap administrator, so the other scenarios keep their mock
    # cookie.
    owner = Api(api.base)
    status, _signed_in = owner.json("POST", "/api/auth/login",
                                    {"username": MCP_OWNER_USERNAME, "password": MCP_OWNER_PASSWORD})
    record("mcp access key owner signs in", status == 200, f"status {status}")
    status, created = owner.json("POST", "/api/v1/account/access-keys",
                                 {"name": "fake stack mcp", "scopes": ["generate"], "ttl_days": 1})
    key = (created or {}).get("key") or ""
    record("mcp access key issued", status == 201 and key.startswith("plk_"), f"status {status}")
    if not key:
        return
    mcp = mcp_client.McpClient(base, key)

    status, _headers, raw = mcp.call("tools/list", {})
    names = set()
    try:
        names = {tool.get("name") for tool in (json.loads(raw).get("result") or {}).get("tools") or []}
    except (AttributeError, TypeError, ValueError):
        pass
    wanted = {"upload_image", "create_model", "process_model", "get_task", "get_task_assets", "inspect_model", "get_status"}
    record("mcp tools/list lists the generated-work tools", status == 200 and wanted <= names, f"status {status}, {len(names)} tools")

    # #1496: the overview fits a model's context; one named service comes in full.
    overview, capability, detail = (mcp.tool("list_services", arguments) for arguments in
                                    ({}, {"capability": "image-to-3d"}, {"service": MESHY_IMAGE_TO_3D}))
    sizes = [len("".join(answer["text"][:1]).encode()) for answer in (overview, capability, detail)]
    told = [service for group in detail["structured"].get("groups") or [] for entry in group["capabilities"] for service in entry["services"]]
    record("mcp list_services is an overview first and one service in full",
           0 < sizes[0] <= 25 * 1024 and 0 < sizes[1] <= 30 * 1024 and "service" in (overview["structured"].get("hint") or "")
           and [service.get("id") for service in told] == [MESHY_IMAGE_TO_3D] and bool(told[0].get("rules"))
           and any("options" in parameter for parameter in told[0]["parameters"]), f"bytes {sizes}")
    unknown = mcp.tool("list_services", {"service": "no/such/service"})
    record("mcp list_services names an unknown service", unknown["is_error"] and "no/such/service" in "".join(unknown["text"]),
           str((unknown["structured"].get("error") or {}).get("code")))

    status, _headers, raw = mcp.call("server/discover", {})
    discover_capabilities = {}
    try:
        discover_capabilities = (json.loads(raw).get("result") or {}).get("capabilities") or {}
    except (TypeError, ValueError):
        discover_capabilities = {}
    extensions = discover_capabilities.get("extensions") or {}
    record("mcp discover advertises the Tasks extension",
           status == 200 and mcp_client.TASKS_EXTENSION in extensions,
           f"status {status}, extensions {sorted(extensions)}")

    upload = mcp.tool("upload_image", {"data": base64.b64encode(make_png(512)).decode(), "filename": "mcp-fake-stack.png"})
    image = upload["structured"].get("image") or {}
    image_id = image.get("id") or ""
    record("mcp upload_image stores a 512x512 PNG",
           not upload["is_error"] and bool(image_id) and image.get("media_type") == "image/png",
           f"status {upload['http_status']}, media {image.get('media_type')}")
    if not image_id:
        return

    # #582: the image-edit wire takes a mask of the first picture's format only;
    # a JPEG first picture is refused before a Task exists, with the Schema
    # sentence that names both formats and says to convert to PNG.
    jpeg = mcp.tool("upload_image", {"data": base64.b64encode(JPEG_64).decode(), "filename": "mcp-mask-reference.jpg"})
    mask = mcp.tool("upload_image", {"data": base64.b64encode(make_rgba_picture(64, 64, (16, 16, 48, 48))).decode(),
                                     "filename": "mcp-mask.png"})
    jpeg_id = (jpeg["structured"].get("image") or {}).get("id") or ""
    mask_id = (mask["structured"].get("image") or {}).get("id") or ""
    refused = mcp.tool("generate_image", {"prompt": "repaint the middle", "images": [jpeg_id], "mask": mask_id,
                                          "idempotency_key": "mcp-mask-format-" + uuid.uuid4().hex})
    problem = refused["structured"].get("error") or {}
    message = problem.get("message") or ""
    record("mcp generate_image refuses a PNG mask beside a JPEG first picture (#582)",
           bool(jpeg_id) and bool(mask_id) and refused["is_error"] and problem.get("code") == "mask_format_mismatch"
           and "JPEG" in message and "PNG" in message and "upload_image" in message,
           f"jpeg {bool(jpeg_id)}, mask {bool(mask_id)}, code {problem.get('code')}")

    asset = "mcp-fake-stack"
    idem = "mcp-" + uuid.uuid4().hex
    started = mcp.tool("create_model", {"images": [image_id], "asset": asset, "idempotency_key": idem})
    data = started["structured"]
    block = data.get("status") or {}
    service = data.get("service") or {}
    task_id = data.get("task_id") or ""
    balances = {entry.get("provider") for entry in block.get("balances") or [] if isinstance(entry, dict)}
    record("mcp create_model starts a counted image-to-3D step",
           not started["is_error"] and bool(task_id) and data.get("step_counted") is True
           and service.get("id") == MESHY_IMAGE_TO_3D and block.get("step_mode") == "agent"
           and (block.get("asset") or {}).get("used_steps") == 1 and block.get("total_used_steps") == 1
           and balances == {"meshy", "tripo", "hyper3d"},
           f"status {started['http_status']}, service {service.get('id')}, "
           f"steps {(block.get('asset') or {}).get('used_steps')}, balances {sorted(balances)}")
    if not task_id:
        return

    replay = mcp.tool("create_model", {"images": [image_id], "asset": asset, "idempotency_key": idem})
    replay_data = replay["structured"]
    replay_block = replay_data.get("status") or {}
    record("mcp create_model replay is the same task without another step",
           not replay["is_error"] and replay_data.get("task_id") == task_id and replay_data.get("replayed") is True
           and (replay_block.get("asset") or {}).get("used_steps") == 1,
           f"status {replay['http_status']}, replayed {replay_data.get('replayed')}, "
           f"steps {(replay_block.get('asset') or {}).get('used_steps')}")

    conflict = mcp.tool("create_model", {"images": [image_id], "asset": asset + "-other", "idempotency_key": idem})
    conflict_data = conflict["structured"]
    conflict_error = conflict_data.get("error") or {}
    conflict_block = conflict_data.get("status") or {}
    record("mcp create_model with the same key and another asset is a conflict",
           conflict["is_error"] and conflict_error.get("code") == "idempotency_conflict"
           and conflict_block.get("total_used_steps") == 1,
           f"status {conflict['http_status']}, code {conflict_error.get('code')}, "
           f"steps {conflict_block.get('total_used_steps')}")

    view, _last = mcp_wait_task(mcp, task_id)
    record("mcp get_task reaches SUCCEEDED", view.get("state") == "SUCCEEDED", f"state {view.get('state')}")

    files = mcp.tool("get_task_assets", {"task_id": task_id, "signed": False})
    assets = files["structured"].get("assets") or []
    record("mcp get_task_assets lists the twelve image-to-3D files",
           files["structured"].get("complete") is True and len(assets) == MCP_IMAGE_TO_3D_ASSET_COUNT,
           f"complete {files['structured'].get('complete')}, {len(assets)} assets")

    blobs = mcp_downloads(mcp, assets)
    problems = mcp_client.asset_problems(assets, blobs)
    record("mcp keyed downloads match size and SHA-256", bool(assets) and not problems,
           f"{len(assets)} files" + ("" if not problems else "; " + "; ".join(problems[:5])))

    urls_keyed = bool(assets) and all("/mcp/tasks/" in (asset.get("download_url") or "") for asset in assets)
    record("mcp unsigned download addresses are keyed",
           urls_keyed and files["structured"].get("download_expires_at") is None,
           f"expires_at {files['structured'].get('download_expires_at')}")
    refused = [keyless.get(asset.get("download_url") or "")[0] for asset in assets]
    record("mcp unsigned downloads without a key are 401",
           bool(refused) and all(status == 401 for status in refused), f"{len(refused)} links, {sorted(set(refused))}")
    if assets:
        unknown = (assets[0].get("download_url") or "").rsplit("/", 1)[0] + "/asset_does_not_exist"
        status, _headers, _raw = mcp.get(unknown)
    else:
        status = 0
    record("mcp unknown asset download is 404", status == 404, f"status {status}")

    signed = mcp.tool("get_task_assets", {"task_id": task_id, "signed": True})
    signed_data = signed["structured"]
    signed_assets = signed_data.get("assets") or []
    urls_signed = bool(signed_assets) and all("/mcp/signed-assets/" in (asset.get("download_url") or "") for asset in signed_assets)
    record("mcp signed download addresses are short-lived",
           urls_signed and mcp_rfc3339(signed_data.get("download_expires_at")),
           f"{len(signed_assets)} links, expires_at {signed_data.get('download_expires_at')}")
    signed_blobs = mcp_downloads(keyless, signed_assets)
    signed_problems = mcp_client.asset_problems(signed_assets, signed_blobs)
    record("mcp signed downloads need no key and match SHA-256", bool(signed_assets) and not signed_problems,
           f"{len(signed_assets)} files" + ("" if not signed_problems else "; " + "; ".join(signed_problems[:5])))
    if signed_assets:
        status, _headers, _raw = keyless.get(mcp_tampered_token(signed_assets[0].get("download_url") or ""))
    else:
        status = 0
    record("mcp tampered signed token is 404", status == 404, f"status {status}")

    inspect = mcp.tool("inspect_model", {"task_id": task_id})
    inspected = inspect["structured"]
    report = inspected.get("report") or {}
    usage = inspected.get("usage_check") or {}
    checks = usage.get("checks") or []
    complete_checks = all(isinstance(item, dict) and bool(item.get("check")) and bool(item.get("status"))
                          and "actual" in item and isinstance(item.get("budget"), dict) for item in checks)
    record("mcp inspect_model reads the saved GLB",
           not inspect["is_error"] and isinstance(report.get("triangles"), (int, float)) and report["triangles"] > 0
           and bool(checks) and complete_checks and isinstance(inspected.get("status"), dict),
           f"status {inspect['http_status']}, triangles {report.get('triangles')}, checks {len(checks)}")

    status_result = mcp.tool("get_status", {})
    status_block = status_result["structured"].get("status") or {}
    record("mcp inspect_model and get_status count no step",
           not status_result["is_error"] and status_block.get("total_used_steps") == 1,
           f"total steps {status_block.get('total_used_steps')}")

    again = mcp.tool("get_task", {"task_id": task_id})
    assets_again = mcp.tool("get_task_assets", {"task_id": task_id})
    inspection_null = ((again["structured"].get("status") or {}).get("inspection") is None
                       and (assets_again["structured"].get("status") or {}).get("inspection") is None)
    record("mcp-only tasks have no platform inspection", inspection_null, "inspection is null on both reads")

    remesh_idem = "mcp-remesh-" + uuid.uuid4().hex
    remesh = mcp.tool("process_model", {"operation": "remesh", "source_task_id": task_id,
                                        "asset": asset, "idempotency_key": remesh_idem})
    remesh_data = remesh["structured"]
    remesh_block = remesh_data.get("status") or {}
    remesh_task_id = remesh_data.get("task_id") or ""
    record("mcp process_model remesh counts the second step",
           not remesh["is_error"] and bool(remesh_task_id) and remesh_data.get("step_counted") is True
           and (remesh_block.get("asset") or {}).get("used_steps") == 2,
           f"status {remesh['http_status']}, steps {(remesh_block.get('asset') or {}).get('used_steps')}")
    if not remesh_task_id:
        return

    remesh_view, _last = mcp_wait_task(mcp, remesh_task_id)
    record("mcp remesh reaches SUCCEEDED", remesh_view.get("state") == "SUCCEEDED", f"state {remesh_view.get('state')}")

    remesh_files = mcp.tool("get_task_assets", {"task_id": remesh_task_id})
    remesh_assets = remesh_files["structured"].get("assets") or []
    _status, offerings = api.json("GET", "/api/v1/offerings")
    offering = next((entry for entry in (offerings or {}).get("offerings") or [] if entry.get("id") == MESHY_REMESH), {})
    slots = mcp_client.required_slots(offering)
    delivered = {(entry.get("role"), entry.get("variant")) for entry in remesh_assets}
    missing = [slot for slot in slots
               if not any(role == slot[0] and (slot[1] is None or variant == slot[1]) for role, variant in delivered)]
    record("mcp remesh delivers every required slot",
           bool(slots) and remesh_files["structured"].get("complete") is True and not missing,
           f"{len(slots)} required slots, {len(remesh_assets)} files"
           + ("" if not missing else "; missing " + str(missing[:5])))
    remesh_blobs = mcp_downloads(mcp, remesh_assets)
    remesh_problems = mcp_client.asset_problems(remesh_assets, remesh_blobs)
    record("mcp remesh files match size and SHA-256", bool(remesh_assets) and not remesh_problems,
           f"{len(remesh_assets)} files" + ("" if not remesh_problems else "; " + "; ".join(remesh_problems[:5])))

    # The Tasks extension (#332 stage 2): a client that declares it receives a
    # CreateTaskResult from a generation tool and polls it with tasks/get;
    # tasks/cancel cancels a running task through the same generation kernel.
    tasks = mcp_client.McpClient(base, key, tasks=True)
    task_start = tasks.tool("generate_image", {"prompt": "tasks extension smoke", "asset": asset,
                                               "idempotency_key": "mcp-tasks-" + uuid.uuid4().hex})
    task_ref = task_start.get("result") or {}
    task_ref_id = task_ref.get("taskId") or ""
    record("mcp tools/call returns a CreateTaskResult to a Tasks client",
           not task_start["is_error"] and task_ref.get("resultType") == "task" and bool(task_ref_id)
           and task_ref.get("status") in ("working", "completed")
           and isinstance(task_ref.get("ttlMs"), (int, float))
           and isinstance(task_ref.get("pollIntervalMs"), (int, float)),
           f"status {task_start['http_status']}, type {task_ref.get('resultType')}, task {bool(task_ref_id)}")
    if task_ref_id:
        completed_task = mcp_tasks_wait(tasks, task_ref_id)
        completed_result = completed_task.get("result") or {}
        completed_structured = completed_result.get("structuredContent") or {}
        completed_view = completed_structured.get("task") or {}
        record("mcp tasks/get reaches completed with the get_task result",
               completed_task.get("status") == "completed" and completed_view.get("id") == task_ref_id
               and isinstance(completed_structured.get("status"), dict),
               f"status {completed_task.get('status')}, task {completed_view.get('id') == task_ref_id}")

    status, _headers, raw = tasks.call("tasks/get", {"taskId": "task_does_not_exist"})
    missing_code = None
    try:
        missing_code = ((json.loads(raw).get("error") or {}).get("code"))
    except (TypeError, ValueError):
        missing_code = None
    record("mcp tasks/get refuses an unknown task", status == 404 and missing_code == -32004,
           f"status {status}, code {missing_code}")

    # A 2D task can finish while the cancel request travels, so retry a few
    # times; at least one cancellation must find the task still running.
    cancel_detail, cancel_id = {}, ""
    for _attempt in range(6):
        started_cancel = tasks.tool("generate_image", {"prompt": "cancel me", "asset": asset,
                                                       "idempotency_key": "mcp-cancel-" + uuid.uuid4().hex})
        cancel_id = (started_cancel.get("result") or {}).get("taskId") or ""
        if not cancel_id:
            continue
        cancel_status, _headers, cancel_raw = tasks.call("tasks/cancel", {"taskId": cancel_id})
        if cancel_status != 200:
            # The task finished before the request arrived (the same race): try a new one.
            continue
        try:
            cancel_result = json.loads(cancel_raw).get("result") or {}
        except (TypeError, ValueError):
            cancel_result = {}
        cancel_detail = (cancel_result.get("_meta") or {}).get(mcp_client.TASKS_EXTENSION) or {}
        if cancel_detail.get("alreadyTerminal") is False:
            break
    record("mcp tasks/cancel cancels a running task",
           cancel_detail.get("status") == "cancelled" and cancel_detail.get("taskId") == cancel_id,
           f"status {cancel_detail.get('status')}, task {bool(cancel_id)}")
    if cancel_detail:
        canceled_view, _last = mcp_wait_task(mcp, cancel_id, seconds=30)
        record("mcp canceled task is CANCELED", canceled_view.get("state") == "CANCELED",
               f"state {canceled_view.get('state')}")
        status, _headers, raw = tasks.call("tasks/cancel", {"taskId": cancel_id})
        try:
            again = ((json.loads(raw).get("result") or {}).get("_meta") or {}).get(mcp_client.TASKS_EXTENSION) or {}
        except (TypeError, ValueError):
            again = {}
        record("mcp tasks/cancel on a terminal task says so",
               status == 200 and again.get("alreadyTerminal") is True,
               f"status {status}, already {again.get('alreadyTerminal')}")

    # call_service (#1496): one 2D and one 3D service, run with the input as written.
    for label, service, values in (
            ("2D", "openai/gpt-image-2/text-to-image", {"prompt": "call_service smoke", "quality": "low"}),
            ("3D", MESHY_IMAGE_TO_3D, {"reference_assets": [image_id], "target_polycount": 20000})):
        request = {"service": service, "input": values, "asset": asset + "-direct", "idempotency_key": "mcp-call-" + uuid.uuid4().hex}
        called = mcp.tool("call_service", request)
        answer = called["structured"]
        record(f"mcp call_service starts the {label} service and answers the Task only",
               not called["is_error"] and answer.get("service") == service and "status" not in answer and len(called["text"]) == 1,
               f"status {called['http_status']}, fields {sorted(answer)}")
        called_view, _last = mcp_wait_task(mcp, answer.get("task_id") or "")
        again_id = mcp.tool("call_service", request)["structured"].get("task_id")
        record(f"mcp call_service {label} task reaches SUCCEEDED and a retry finds it",
               called_view.get("state") == "SUCCEEDED" and again_id == answer.get("task_id"), f"state {called_view.get('state')}")
    refused = mcp.tool("call_service", {"service": MESHY_IMAGE_TO_3D, "asset": asset + "-direct", "idempotency_key": "mcp-call-" + uuid.uuid4().hex,
                                        "input": {"reference_assets": [image_id], "authorize_extra_credits": True}})
    steps = (mcp.tool("get_status")["structured"].get("status") or {}).get("total_used_steps")
    record("mcp call_service names a parameter it does not take and counts one 3D step",
           refused["is_error"] and "authorize_extra_credits" in "".join(refused["text"]) and steps == 3, f"total steps {steps}")


def scenario_endpoint_script(api, label, script, extra=()):
    """#539: an L5 endpoint-chain script, run as a process against the main stack the way an operator runs it: the fake
    target shape, no live switch, the stack's bootstrap administrator. Every request of its chain goes through the
    public task API, so a Catalog or Adapter that sends the fake something it refuses fails the script. The fake's
    balances do not move and the multi-image 2K fallback is not needed, so skips are expected; a failed check is not."""
    environ = {"PATH": os.environ["PATH"], "HOME": os.environ.get("HOME", ""), "BASE": api.base,
               "ADMIN_USERNAME": MCP_OWNER_USERNAME, "ADMIN_PASSWORD": MCP_OWNER_PASSWORD,
               "ART_AI_UPSTREAM_SHAPE": "fake", "PYTHONDONTWRITEBYTECODE": "1"}
    started = time.time()
    try:
        done = subprocess.run([sys.executable, os.path.join(os.path.dirname(os.path.abspath(__file__)), script),
                               "--poll", "1", "--task-timeout", "300", *extra], env=environ, capture_output=True, text=True, timeout=1800)
    except subprocess.TimeoutExpired:
        record(f"{label}: the script finishes", False, "no result in 1800 seconds")
        return
    lines = [line for line in done.stdout.splitlines() if line.startswith("=== ")]
    failed = [line for line in done.stdout.splitlines() if line.startswith("FAIL: ")]
    summary = lines[-1] if lines else "no summary line"
    record(f"{label}: the script's chain passes on the fake", done.returncode == 0 and not failed and bool(lines),
           f"exit {done.returncode}, {summary}, {int(time.time() - started)}s" + ("; " + "; ".join(failed[:3]) if failed else ""))


def scenario_agent(api, offerings):
    """The L1 Agent equivalent: fake LLM -> tool call -> approval -> 3D task -> reply."""
    session = new_session(api)
    # A new session is in the auto mode (#406), where nobody approves the 3D step; this scenario is about the
    # approval card, so it puts the session in the strict mode first.
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "manual"})
    if status != 200:
        record("agent turn: switch the session to strict approval", False, f"approval mode {status}")
        return
    marker = '[[fake:tool:create_model_3d {"prompt":"a plain cube"}]]'
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", {
        "content": "make a cube " + marker, "creative_domain": "3d", "ai_model": TEXT_TO_3D})
    if status not in (200, 201, 202):
        record("agent turn", False, f"send {status}")
        return
    pending = []
    end = time.time() + 30
    while time.time() < end and not pending:
        time.sleep(0.5)
        pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items", [])
    if not pending:
        record("agent turn", False, "the tool call produced no approval card")
        return
    status, decision = api.json("PUT", f"/api/v1/tasks/grants/{pending[0]['request_id']}", decision_body(api, "approve"))
    task_id = decision.get("task_id")
    if status != 200 or not task_id:
        record("agent turn", False, f"approve {status} {decision}")
        return
    task = wait_task(api, task_id)
    reply = ""
    end = time.time() + 30
    while time.time() < end and "Fake upstream reply" not in reply:
        time.sleep(0.5)
        messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
        messages = messages if isinstance(messages, list) else messages.get("messages", [])
        reply = " ".join(str(m.get("content")) for m in messages if m.get("role") == "assistant")
    # The tool takes the account's default 3D model; with Meshy configured that is
    # no longer Tripo, so the delivery is checked against the Offering the Task ran.
    used = task.get("offering_id")
    problems, count = check_delivery(api, task, offerings[used]) if task.get("state") == "SUCCEEDED" and used in offerings else (["task not SUCCEEDED"], 0)
    ok = task.get("state") == "SUCCEEDED" and not problems and "Fake upstream reply" in reply
    record("agent turn: chat -> tool call -> approval -> 3D task -> reply", ok,
           f"{used} task {task.get('state')}, {count} assets verified, assistant reply present={'Fake upstream reply' in reply}"
           + ("" if not problems else "; " + "; ".join(problems)))


def scenario_model_used_note(api, offerings):
    """#810: the workspace picker's value is a display value, not a decision. A turn whose picker shows another 3D
    model than the one the server chooses (no session lock, so the purpose's recommendation or the Offering
    default decides) neither opens a model choice card nor asks: the step runs, and the reply ends with the
    server's own line naming the model the Task actually ran and on what basis."""
    session = new_session(api)
    shown = next((item for item in offerings.values()
                  if item.get("capability") == "text-to-3d" and item.get("available") and not item.get("default")), None)
    if shown is None:
        record("model used note: a second 3D model to show in the picker", False, "no available non-default text-to-3d Offering")
        return
    marker = '[[fake:tool:create_model_3d {"prompt":"a plain cube"}]]'
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", {
        "content": "make a cube " + marker, "creative_domain": "3d", "ai_model": shown["model_id"]}, picker_lock=False)
    if status not in (200, 201, 202):
        record("model used note", False, f"send {status}")
        return
    task_id, end = None, time.time() + 60
    while time.time() < end and not task_id:
        time.sleep(0.5)
        # An approval card is answered as a person would, so the scenario also holds in a manual session.
        pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items", [])
        if pending:
            _status, decision = api.json("PUT", f"/api/v1/tasks/grants/{pending[0]['request_id']}", decision_body(api, "approve"))
            task_id = decision.get("task_id")
            break
        fresh = sorted(session_tool_calls(api, session))
        task_id = fresh[0] if fresh else None
    if not task_id:
        record("model used note", False, "the tool call produced no task")
        return
    task = wait_task(api, task_id)
    ran = offerings.get(task.get("offering_id"), {})
    line, end = "", time.time() + 60
    while time.time() < end and not line:
        time.sleep(0.5)
        messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
        messages = messages if isinstance(messages, list) else messages.get("messages", [])
        replies = [str(m.get("content")) for m in messages if m.get("role") == "assistant" and m.get("content")]
        tail = replies[-1].rsplit("\n\n", 1)[-1] if replies else ""
        line = tail if "本次使用的模型" in tail else ""
    cards = [card for card in _choice_cards(api, session) if card.get("state") == "pending"]
    ok = (task.get("state") == "SUCCEEDED" and not cards and bool(ran.get("model_name"))
          and bool(line) and ran.get("model_name") in line and "{" not in line)
    record("model used note: the picker shows another model, no card, the reply ends with the model that ran", ok,
           f"picker={shown['model_id']} ran={task.get('offering_id')} task {task.get('state')} cards={len(cards)} line={line!r}")


def assistant_reply_count(api, session):
    messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
    messages = messages if isinstance(messages, list) else messages.get("messages", [])
    return sum(1 for message in messages
               if message.get("role") == "assistant" and "Fake upstream reply" in str(message.get("content")))


def session_tool_calls(api, session):
    """The session's accepted tool-call results as task_id -> approval source."""
    messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
    messages = messages if isinstance(messages, list) else messages.get("messages", [])
    found = {}
    for message in messages:
        raw = message.get("toolCalls")
        if not raw:
            continue
        try:
            calls = json.loads(raw) if isinstance(raw, str) else raw
        except ValueError:
            continue
        for call in calls if isinstance(calls, list) else []:
            task_id = call.get("taskId")
            if task_id:
                found[task_id] = call.get("approvalSource") or ""
    return found


def agent_tool_turn(api, session, content, image_urls=None, creative_domain=None, ai_model=None):
    """One chat turn whose fake LLM answer is the tool call embedded in content.
    A paid step that asks for a card is approved once; a step the session's
    approval policy grants automatically (manual mode leaves mesh-segmentation
    to policy) is followed through its tool-call result instead. Waits for the
    Task, then returns (task, why, approval source)."""
    body = {"content": content}
    if image_urls:
        body["image_urls"] = image_urls
    if creative_domain:
        body["creative_domain"] = creative_domain
    if ai_model:
        body["ai_model"] = ai_model
    replies = assistant_reply_count(api, session)
    known = set(session_tool_calls(api, session))
    # The approved continuation may still own the session for a moment after its
    # Task ends; a 409 means another turn is active, so retry briefly.
    end = time.time() + 30
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    while status == 409 and time.time() < end:
        time.sleep(0.5)
        status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    if status not in (200, 201, 202):
        return None, f"send {status}", ""
    task_id, source = None, ""
    end = time.time() + 30
    while time.time() < end:
        pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items", [])
        if pending:
            status, decision = api.json("PUT", f"/api/v1/tasks/grants/{pending[0]['request_id']}", decision_body(api, "approve"))
            task_id = decision.get("task_id")
            if status != 200 or not task_id:
                return None, f"approve {status} {decision}", ""
            source = "human"
            break
        granted = session_tool_calls(api, session)
        fresh = set(granted) - known
        if fresh:
            task_id = sorted(fresh)[0]
            source = granted[task_id] or "policy"
            break
        time.sleep(0.5)
    if not task_id:
        return None, "the tool call produced no approval card or task", ""
    task = wait_task(api, task_id)
    end = time.time() + 60
    while time.time() < end and assistant_reply_count(api, session) <= replies:
        time.sleep(0.5)
    return task, "", source


def scenario_plan_providers(api, offerings):
    """#866: a candidate group that spans two providers ([Tripo Full, Hyper3D Rodin]) followed by a rigging step.
    The Tripo candidate is the Full model, the one Tripo rigging accepts as a source, so the rigging the card quotes
    is the one that would run (#923).
    The person's pick decides which provider rigs, so the plan card quotes the first provider's rigging as the step
    and the other provider's rigging as an optional alternative in its own unit, and the plan's totals and the
    approved budget cover both units. Only the proposal runs on the fake stack: the plan is denied afterwards,
    so no 3D Task starts."""
    session = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "budget"})
    if status != 200:
        record("plan-providers: budget approval mode", False, f"PUT {status}")
        return
    plan = {
        "title": "候选后绑骨",
        "steps": [
            {"capability": "text-to-3d", "purpose": "候选",
             "candidates": {"source": "provider", "models": [TEXT_TO_3D, HYPER3D_TEXT_TO_3D]}},
            {"capability": "rigging", "purpose": "绑骨"},
        ],
        # #922: the repair of the rigging is quoted for each provider as well.
        "correction_capabilities": ["rigging"],
        "contingencies": [{"id": "retry", "trigger": ["task_failed"], "step": {"capability": "rigging", "purpose": "重新绑骨"}}],
        "budgets": [{"unit": "tripo.credit", "amount": 1000}, {"unit": "hyper3d.credit", "amount": 100}],
    }
    marker = "[[fake:tool:propose_production_plan " + json.dumps(plan, ensure_ascii=False, separators=(",", ":")) + "]]"
    status, _ = _send_chat(api, session, {"content": "两家模型各做一个候选，再绑骨 " + marker,
                                          "creative_domain": "model-3d", "ai_model": TEXT_TO_3D}, picker_lock=False)
    if status not in (200, 201, 202):
        record("plan-providers: propose the plan", False, f"send {status}")
        return
    card = None
    end = time.time() + 40
    while time.time() < end and not card:
        pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
        card = next((item for item in pending if item.get("kind") == "plan"), None)
        if not card:
            time.sleep(0.4)
    if not card:
        record("plan-providers: the plan card appears", False, "no plan card")
        return
    steps = (card.get("plan") or {}).get("steps") or []
    rigs = [step for step in steps if step.get("capability") == "rigging"]
    units = [(step.get("estimate") or {}).get("unit") for step in rigs]
    optional = [bool(step.get("optional")) for step in rigs]
    record("plan-providers: the card quotes one rigging per provider of the candidates, the second one optional",
           len(steps) == 4 and units == ["tripo.credit", "hyper3d.credit"] and optional == [False, True],
           f"steps={[(step.get('capability'), step.get('optional'), (step.get('estimate') or {}).get('unit')) for step in steps]}")
    repairs = [(item.get("id"), (item.get("step") or {}).get("offering_id"), ((item.get("step") or {}).get("estimate") or {}).get("unit"))
               for item in (card.get("plan") or {}).get("contingencies") or []]
    record("plan-providers: the card quotes the repair for each provider too (#922)",
           len(repairs) == 2 and repairs[0][0] == "retry" and repairs[0][2] == "tripo.credit" and
           str(repairs[1][0] or "").startswith("retry@") and repairs[1][2] == "hyper3d.credit" and repairs[0][1] != repairs[1][1],
           f"contingencies={repairs}")
    budget_id = card.get("request_id") or ""
    status, rejected = api.json("PUT", f"/api/v1/chat/sessions/{session}/budgets/{budget_id}",
                                decision_body(api, "deny"))
    record("plan-providers: the proposal-only plan is denied and no 3D Task starts",
           status == 200 and not [task for task in session_tasks(api, session) if task.get("capability") == "text-to-3d"],
           f"PUT {status} {json.dumps(rejected, ensure_ascii=False)[:160]}")


def scenario_hyper3d_agent(api, offerings):
    """The Agent's Hyper3D chain (#191): create_model_3d on Rodin, process_model
    mesh-segmentation on the Hyper3D Bang (rodin-task), then retexture_model on
    Hyper3D Texture (local-model) with a picture attached to the chat. Every card
    the policy raises is approved (mesh-segmentation itself is granted by the
    shipped manual policy), and every step must deliver its required files."""
    session = new_session(api)
    # Strict (manual) approval: the steps the shipped manual policy asks about wait for
    # their own card instead of a budget plan approving them automatically.
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "manual"})
    if status != 200:
        record("hyper3d agent: switch the session to manual approval", False, f"approval mode {status}")
        return
    status, uploaded = api.upload("/api/v1/assets", "file", "reference.png", make_png(), "image/png")
    picture_id = uploaded.get("id") if status in (200, 201) else None
    if not picture_id:
        record("hyper3d agent: upload the reference picture", False, f"the library upload was refused ({status})")
        return
    picture_url = uploaded.get("url") or f"/api/v1/assets/{picture_id}"

    def check(label, task, why, approval, offering):
        if not task or why:
            record(label, False, why or "no task")
            return None
        if task.get("state") != "SUCCEEDED":
            record(label, False, f"state {task.get('state')} failure {json.dumps(task.get('failure'), ensure_ascii=False)}")
            return None
        used = task.get("offering_id")
        if used != offering:
            record(label, False, f"ran {used}, want {offering}")
            return None
        problems, count = check_delivery(api, task, offerings[used])
        detail = f"{used} {task['state']}, {approval or 'unknown'} approval, {count} assets verified (size, SHA-256, sandboxed delivery headers)"
        if problems:
            detail += "; " + "; ".join(problems)
        record(label, not problems, detail)
        return task if not problems else None

    create = '[[fake:tool:create_model_3d {"prompt":"a plain cube","model":"rodin-gen-2.5"}]]'
    model, why, approval = agent_tool_turn(api, session, "make a cube " + create, creative_domain="3d")
    model = check("hyper3d agent: create_model_3d -> Rodin", model, why, approval, HYPER3D_TEXT_TO_3D)
    if not model:
        return
    process = ('[[fake:tool:process_model {"step":"mesh-segmentation","source_task_id":"'
               + model["id"] + '","offering_id":"' + HYPER3D_BANG + '"}]]')
    bang, why, approval = agent_tool_turn(api, session, "split the cube " + process)
    bang = check("hyper3d agent: process_model -> Bang rodin-task", bang, why, approval, HYPER3D_BANG)
    if not bang:
        return
    texture = ('[[fake:tool:retexture_model {"offering_id":"' + HYPER3D_TEXTURE
               + '","source_task_id":"' + bang["id"]
               + '","prompt":"plain matte red","reference_handles":["@img1"]}]]')
    texture_task, why, approval = agent_tool_turn(api, session, "retexture it " + texture, image_urls=[picture_url])
    check("hyper3d agent: retexture_model -> Texture local-model with the chat picture",
          texture_task, why, approval, HYPER3D_TEXTURE)


def session_tasks(api, session):
    """The session's Tasks (the browser's task list)."""
    status, body = api.json("GET", f"/api/v1/tasks?session_id={session}&limit=50")
    if status != 200:
        return []
    return body.get("tasks") or body.get("data") or []


THREE_VIEW_IMAGE = IMAGE_OFFERINGS["openai"][1]


def _three_view_groups(api, session):
    body = api.json("GET", f"/api/v1/chat/sessions/{session}/three-views")[1]
    return body.get("items") or []


def _three_view_group(api, session):
    groups = _three_view_groups(api, session)
    return groups[0] if groups else None


def _wait_three_view(api, session, seconds=120):
    """Waits for the group's required views to finish (accepted or not)."""
    end = time.time() + seconds
    group = None
    while time.time() < end:
        group = _three_view_group(api, session)
        if group:
            slots = {slot.get("key"): slot for slot in group.get("slots") or []}
            required = [slot for slot in slots.values() if not slot.get("optional")]
            if required and all(slot.get("status") in ("succeeded", "failed", "rejected", "denied", "canceled")
                                for slot in required):
                return group
        time.sleep(0.3)
    return group


def _prepared_inputs(work, stack, session):
    """Every frozen prepared input of the session (the normalized input and the Offering), oldest first."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        # rowid is the insertion order; created_at is RFC3339Nano text, whose byte order is not time order once
        # trailing fractional zeros are trimmed ("...52.588Z" sorts after "...52.5881Z").
        rows = db.execute("SELECT payload_json FROM generation_prepared_inputs WHERE session_id=? "
                          "ORDER BY rowid", (session,)).fetchall()
        db.close()
    except sqlite3.Error:
        return []
    parsed = []
    for (payload,) in rows:
        try:
            parsed.append(json.loads(payload))
        except (TypeError, ValueError):
            continue
    return parsed


def _prepared_reference_assets(payload):
    normalized = payload.get("normalized_input")
    if isinstance(normalized, str):
        try:
            normalized = json.loads(normalized)
        except ValueError:
            return []
    return normalized.get("reference_assets") or [] if isinstance(normalized, dict) else []


def _prepared_size(payload):
    """The frozen output size of a prepared image step ("WxH"), or ""."""
    normalized = payload.get("normalized_input")
    if isinstance(normalized, str):
        try:
            normalized = json.loads(normalized)
        except ValueError:
            return ""
    return normalized.get("size") or "" if isinstance(normalized, dict) else ""


def _send_chat(api, session, body, seconds=45, picker_lock=True):
    """Sends one chat message, retrying while a continuation turn still owns it. picker_lock=False sends the picker's
    value as a bare display value (no session lock), as a picker nobody touched would."""
    end = time.time() + seconds
    status, payload = 0, {}
    while time.time() < end:
        status, payload = api.json("POST", f"/api/chat/sessions/{session}/messages", body, picker_lock=picker_lock)
        if status != 409:
            return status, payload
        time.sleep(0.5)
    return status, payload


def scenario_three_view(work, api, offerings):
    _three_view_budget_and_strict(work, api, offerings)
    _three_view_auto(work, api, offerings)
    _three_view_heavy_front(work, api, offerings)
    _three_view_front_redraw(api)
    _three_view_stopped_start(work, api)


def _restart_front(api, session, seconds=20):
    """Draws the front view again as the person does on its card, once the stop has settled."""
    status, state, before, end = None, None, len(session_tasks(api, session)), time.time() + seconds
    while time.time() < end:
        group = _three_view_group(api, session) or {}
        front = next((slot for slot in group.get("slots") or [] if slot.get("key") == "front"), {})
        state = front.get("status")
        if state == "succeeded":
            break
        action = "retry" if front.get("retryable") else "start" if front.get("startable") else None
        if action:
            status, _ = api.json("POST", f"/api/v1/chat/sessions/{session}/three-views/{group.get('run_id')}/views/front",
                                 {"action": action, "attempt": front.get("attempt", 0)})
            if status == 200:
                break
        time.sleep(0.5)
    return status, state, before, len(session_tasks(api, session))


def _three_view_front_redraw(api):
    """A front view the consistency check refuses is drawn once more, while the chat call
    keeps the first attempt's Task. The turn must go on after the redraw and end by
    itself, and a stop during or after the redraw must end it too: before the fix both
    met a checkpoint conflict, and the reply stayed pending for good. The reference is
    fifteen loose blocks, more parts than a front view may have, so the fake's picture
    of it is refused every time."""
    blocks = [((x, y, x + 10, y + 10), (52, 58, 70)) for x in (16, 43, 70) for y in (24, 56, 88, 120, 150)]
    picture = upload_asset(api, "loose-blocks.png", make_picture(96, 192, (255, 255, 255), blocks), "image/png")
    if not picture:
        record("three-view front redraw: upload the reference picture", False, "upload refused")
        return
    marker = "[[fake:tool:create_three_view " + json.dumps(
        {"reference_image_indices": [1], "subject_type": "humanoid", "purpose": "design_sheet"}) + "]]"
    for stop in (False, True):
        label = "three-view front redraw, stopped" if stop else "three-view front redraw"
        session = new_session(api)
        api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
        status, _ = _send_chat(api, session, {"content": "生成三视图 " + marker, "creative_domain": "image",
                                               "ai_model": THREE_VIEW_IMAGE,
                                               "image_urls": [f"/api/v1/assets/{picture}"]})
        if status not in (200, 201, 202):
            record(f"{label}: start the views", False, f"send {status}")
            continue
        front, stopped = {}, None
        end = time.time() + 60
        while time.time() < end:
            slots = (_three_view_group(api, session) or {}).get("slots") or []
            front = next((slot for slot in slots if slot.get("key") == "front"), {})
            if front.get("attempt") == 1:
                break
            time.sleep(0.05)
        if stop:
            # The turn may end between the read and the stop; then there is nothing to stop.
            stopped = api.json("POST", f"/api/chat/sessions/{session}/turn/cancel", {})[1].get("stopped")
        done = _quality_turn_done(api, session, timeout=30)
        replies = [item for item in _quality_messages(api, session) if item.get("role") == "assistant"]
        pending = bool(replies and replies[-1].get("isPending"))
        tasks = len(session_tasks(api, session))
        # A stop may land before the redraw is submitted; then there is only the first Task.
        record(f"{label}: the turn ends and the reply is no longer pending",
               front.get("attempt") == 1 and done and bool(replies) and not pending
               and (tasks == 2 or (bool(stopped) and tasks == 1)),
               f"front attempt {front.get('attempt')}, stopped {stopped}, done {done}, pending {pending}, tasks {tasks}")
        if stopped:
            # The redraw may have finished before the stop reached it; then its picture is there.
            status, state, before, after = _restart_front(api, session)
            record(f"{label}: the person can draw the front view again",
                   (status == 200 and after == before + 1) or (status is None and state == "succeeded" and tasks == 2),
                   f"status {status}, front {state}, tasks {before} -> {after}")


def _three_view_stopped_start(work, api):
    """#1478: a stop between the front view's approval and its submission left it "starting" for good. A trigger in the
    private stack's database stores the stop's intent together with the approval, so it always lands there."""
    import sqlite3
    label = "three-view start, stopped after the approval"
    picture = upload_asset(api, "stopped-start.png", make_picture(96, 192, (255, 255, 255), [((30, 20, 66, 180), (52, 58, 70))]),
                           "image/png")
    session = new_session(api)
    api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
    db = sqlite3.connect(f"{work}/main/app.db", timeout=10, isolation_level=None)
    db.execute("CREATE TRIGGER smoke_stop_1478 AFTER UPDATE OF status ON execution_grants "
               f"WHEN NEW.status='approved' AND NEW.source='agent_human_decision' AND NEW.session_id='{session}' BEGIN "
               "UPDATE go_chat_turns SET stop_requested=1 WHERE assistant_message_id=NEW.trigger_turn_id; END")
    try:
        _send_chat(api, session, {"content": "生成三视图 [[fake:tool:create_three_view " + json.dumps(
            {"reference_image_indices": [1], "subject_type": "humanoid", "purpose": "design_sheet"}) + "]]",
            "creative_domain": "image", "ai_model": THREE_VIEW_IMAGE, "image_urls": [f"/api/v1/assets/{picture}"]})
        front, end = {}, time.time() + 30
        while time.time() < end and front.get("status") != "denied":
            time.sleep(0.2)
            slots = (_three_view_group(api, session) or {}).get("slots") or []
            front = next((slot for slot in slots if slot.get("key") == "front"), {})
    finally:
        db.execute("DROP TRIGGER smoke_stop_1478")
        db.close()
    record(f"{label}: the front view reads as retryable and nothing was submitted",
           front.get("status") == "denied" and front.get("retryable") is True and not session_tasks(api, session),
           f"front {front.get('status')}, retryable {front.get('retryable')}, tasks {len(session_tasks(api, session))}")
    status, _, before, after = _restart_front(api, session)
    record(f"{label}: one click draws it, once", (status, before, after) == (200, 0, 1), f"status {status}, tasks {before} -> {after}")


def _three_view_auto_arm(work, api, picture_url, label, optional=()):
    """One auto-mode session: a single create_three_view call (with include_<view> for
    each optional view) finishes every asked-for view in the same turn, with no
    click and no approval card. Returns the group, or None when the arm stopped."""
    session = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
    if status != 200:
        record(f"{label}: auto approval mode", False, f"PUT {status}")
        return None
    args = {"reference_image_indices": [1], "subject_type": "humanoid"}
    args.update({f"include_{key}": True for key in optional})
    marker = "[[fake:tool:create_three_view " + json.dumps(args, separators=(",", ":")) + "]]"
    words = "生成四视图 " if "right" in optional else "生成三视图 "
    # #611: the Skill is picked by hand, so the call is marked with it as the person's.
    picked = {"id": "system-four-view", "name": "四视图"} if "right" in optional else THREE_VIEW_PICK
    status, _ = _send_chat(api, session, {"content": words + marker, "creative_domain": "image",
                                           "ai_model": THREE_VIEW_IMAGE, "image_urls": [picture_url],
                                           "_skill": picked})
    if status not in (200, 201, 202):
        record(f"{label}: start the views", False, f"send {status}")
        return None
    keys = ("front", "left", "back", *optional)
    # Watch for an approval card the whole time the views run, not only at the end.
    seen_pending = []
    end = time.time() + 180
    group = None
    while time.time() < end:
        pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
        seen_pending.extend((item.get("kind"), item.get("capability")) for item in pending)
        group = _three_view_group(api, session)
        slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
        if slots and all(slots.get(key, {}).get("status") in
                         ("succeeded", "failed", "rejected", "denied", "canceled") for key in keys):
            break
        time.sleep(0.3)
    done = _quality_turn_done(api, session, timeout=60)
    slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
    statuses = {key: slot.get("status") for key, slot in slots.items()}
    # The count the card shows (#633): every required view plus a started optional one.
    asked = [slot for slot in slots.values() if not slot.get("optional") or slot.get("status") != "not_started"]
    finished = [slot for slot in asked if slot.get("status") == "succeeded"]
    want = len(keys)
    record(f"{label}: one turn finishes {', '.join(keys)}"
           f" without a click, group {want}/{want}",
           bool(group) and group.get("complete") is True and len(asked) == want and len(finished) == want
           and all(statuses.get(key) == "succeeded" for key in keys)
           and all(statuses.get(key) == "not_started" for key in ("right", "perspective") if key not in optional),
           f"progress {len(finished)}/{len(asked)} complete={group.get('complete') if group else None} slots={statuses}")
    image_tasks = [task for task in session_tasks(api, session)
                   if task.get("capability") == "image-to-image" and task.get("state") != "CANCELED"]
    record(f"{label}: exactly {want} image tasks run, no optional view that was not asked for",
           len(image_tasks) == want, f"image tasks {[t.get('state') for t in image_tasks]}")
    pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
    record(f"{label}: no approval card appears while the views run or after",
           not seen_pending and not pending, f"seen {sorted(set(seen_pending))} left {len(pending)}")
    calls = _tool_call_arguments(work, "main", session, "create_three_view")
    turns = _session_turn_count(work, "main", session)
    record(f"{label}: one create_three_view call in one turn, and the turn ends by itself",
           len(calls) == 1 and {key for key in calls[0] if key.startswith("include_")} == {f"include_{key}" for key in optional} and turns == 1 and done,
           f"calls={json.dumps(calls, ensure_ascii=False)[:200]} turns={turns} done={done}")
    _record_picked_skill_mark(api, session, label, picked["id"])
    front_asset = (slots.get("front") or {}).get("output_asset_id") or ""
    prepared = _prepared_inputs(work, "main", session)
    fed_front = {}
    needles = [("clean left view", "left"), ("clean back view", "back")]
    needles += [item for item in (("clean right view", "right"), ("three-quarter perspective view", "perspective")) if item[1] in optional]
    left_asset = (slots.get("left") or {}).get("output_asset_id") or ""
    for needle, key in needles:
        match = next((item for item in prepared
                      if needle in json.dumps(item.get("normalized_input"), ensure_ascii=False)), None)
        assets = _prepared_reference_assets(match) if match else []
        fed_front[key] = bool(front_asset) and assets == ([front_asset, left_asset] if key == "perspective" else [front_asset])
    record(f"{label}: the later views' frozen inputs use the front output as their source, the perspective view also the left one",
           bool(front_asset) and all(fed_front.get(key) for _, key in needles),
           f"front asset {front_asset or 'none'}, fed front {fed_front}")
    return group


THREE_VIEW_PICK = {"id": "system-three-view", "name": "三视图"}


def _record_picked_skill_mark(api, session, label, skill_id):
    """#611: the create_three_view call of a hand-picked Skill marks the reply with
    it as the person's, whatever the approval mode and however the call ended."""
    _quality_turn_done(api, session, timeout=60)
    used = [item for message in _quality_messages(api, session) if message.get("role") == "assistant"
            for item in message.get("used_skills") or []]
    record(f"{label}: the reply is marked with the hand-picked Skill as the person's (#611)",
           any(item.get("id") == skill_id and item.get("source") == "user" for item in used),
           f"used_skills={used}")


def _session_turn_count(work, stack, session):
    """How many chat turns the session holds (go_chat_turns rows), or -1 when unreadable."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        row = db.execute("SELECT COUNT(*) FROM go_chat_turns WHERE session_id=?", (session,)).fetchone()
        db.close()
    except sqlite3.Error:
        return -1
    return row[0] if row else -1


def _three_view_auto(work, api, offerings):
    """#663: in the auto approval mode one create_three_view call makes every view
    in the same turn (the server continues as a person clicking each view would);
    include_right also makes the right view, so the group reads 4/4, and
    include_perspective (#1429) the perspective view, last. No click, no approval card."""
    picture = upload_asset(api, "auto-reference.png",
                           make_picture(96, 192, (255, 255, 255), [((32, 24, 64, 168), (52, 58, 70))]), "image/png")
    if not picture:
        record("three-view auto: upload the reference picture", False, "upload refused")
        return
    picture_url = f"/api/v1/assets/{picture}"
    _three_view_auto_arm(work, api, picture_url, "three-view auto")
    _three_view_auto_arm(work, api, picture_url, "four-view auto", ("right",))
    _three_view_auto_arm(work, api, picture_url, "perspective auto", ("perspective",))


def _approve_view_card(api, session, request_id):
    """Approve a three-view view's grant the way the chat's approval card does."""
    return api.json("PUT", f"/api/v1/agent/consent?scope={session}", {"request_id": request_id, "approved": True})


def _wait_view_grant(api, session, key, seconds=45):
    """The grant request id of a three-view slot that waits on its approval card
    (status awaiting_approval) within seconds, or "". A view's card lives on the
    three-view card, not in the session's pending-approvals list."""
    end = time.time() + seconds
    while time.time() < end:
        slots = {slot.get("key"): slot for slot in (_three_view_group(api, session) or {}).get("slots") or []}
        slot = slots.get(key) or {}
        if slot.get("status") == "awaiting_approval" and slot.get("request_id"):
            return slot["request_id"]
        time.sleep(0.3)
    return ""


def _three_view_budget_and_strict(work, api, offerings):
    """#243: an approved budget finishes front, left and back without a click,
    feeds the front output into the later views and submits a P2 multiview 3D
    step; manual mode asks a card for the Agent's front view (#702), and the
    person's approval of it consents the rest of the group (#808): left and back
    follow without a click or a second card. #283: the reference is a tall character (32x144 in a 96x192
    picture), so the frozen size of every view is a portrait one instead of the
    model's default square."""
    picture = upload_asset(api, "reference.png",
                           make_picture(96, 192, (255, 255, 255), [((32, 24, 64, 168), (52, 58, 70))]), "image/png")
    if not picture:
        record("three-view: upload the reference picture", False, "upload refused")
        return
    picture_url = f"/api/v1/assets/{picture}"
    plan = {
        "title": "三视图链路",
        "steps": [
            {"capability": "image-to-image", "purpose": "三视图正面"},
            {"capability": "image-to-image", "purpose": "三视图左侧"},
            {"capability": "image-to-image", "purpose": "三视图背面"},
            {"capability": "image-to-3d", "model": TRIPO_P2_MULTIVIEW_TO_3D, "purpose": "多视图生成 3D"},
        ],
        "budgets": [{"unit": "legacy.credits", "amount": 100}, {"unit": "tripo.credit", "amount": 200}],
    }
    session = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "budget"})
    if status != 200:
        record("three-view: budget approval mode", False, f"PUT {status}")
        return
    marker = "[[fake:tool:propose_production_plan " + json.dumps(plan, ensure_ascii=False, separators=(",", ":")) + "]]"
    status, _ = _send_chat(api, session, {"content": "按计划做三视图 " + marker,
                                           "creative_domain": "image", "ai_model": THREE_VIEW_IMAGE,
                                           "image_urls": [picture_url]})
    if status not in (200, 201, 202):
        record("three-view: propose the plan", False, f"send {status}")
        return
    budget_id, why = "", ""
    end = time.time() + 30
    while time.time() < end:
        pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
        plan_card = next((item for item in pending if item.get("kind") == "plan"), None)
        if plan_card:
            budget_id = plan_card.get("request_id") or ""
            break
        time.sleep(0.4)
    if not budget_id:
        record("three-view: budget card appears", False, "no plan card")
        return
    status, approved = api.json("PUT", f"/api/v1/chat/sessions/{session}/budgets/{budget_id}",
                                decision_body(api, "approve"))
    if status != 200 or approved.get("state") != "active":
        record("three-view: approve the plan", False, f"PUT {status} {approved}")
        return
    record("three-view: plan approved and active", True, f"budget {budget_id} state {approved.get('state')}")

    views = '[[fake:tool:create_three_view {"reference_image_indices":[1],"subject_type":"humanoid"}]]'
    status, _ = _send_chat(api, session, {"content": "生成三视图 " + views, "creative_domain": "image",
                                           "ai_model": THREE_VIEW_IMAGE, "image_urls": [picture_url],
                                           "_skill": THREE_VIEW_PICK})
    if status not in (200, 201, 202):
        record("three-view: start the views", False, f"send {status}")
        return
    group = _wait_three_view(api, session)
    _record_picked_skill_mark(api, session, "three-view", THREE_VIEW_PICK["id"])
    slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
    front = slots.get("front") or {}
    record("three-view: the budget finishes front, left and back without a click",
           bool(group) and group.get("complete") is True
           and slots.get("front", {}).get("status") == "succeeded"
           and slots.get("left", {}).get("status") == "succeeded"
           and slots.get("back", {}).get("status") == "succeeded"
           and slots.get("right", {}).get("status") == "not_started",
           f"complete={group.get('complete') if group else None} slots={ {k: v.get('status') for k, v in slots.items()} }")
    image_tasks = [task for task in session_tasks(api, session)
                   if task.get("capability") == "image-to-image" and task.get("state") != "CANCELED"]
    record("three-view: exactly three image tasks run, the optional right view does not",
           len(image_tasks) == 3, f"image tasks {[t.get('state') for t in image_tasks]}")
    pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
    record("three-view: no approval card is left pending", len(pending) == 0,
           f"pending {[(item.get('kind'), item.get('status')) for item in pending]}")
    front_asset = front.get("output_asset_id") or ""
    prepared = _prepared_inputs(work, "main", session)
    fed_front = {}
    for needle, key in (("clean left view", "left"), ("clean back view", "back")):
        match = next((item for item in prepared
                      if needle in json.dumps(item.get("normalized_input"), ensure_ascii=False)), None)
        assets = _prepared_reference_assets(match) if match else []
        fed_front[key] = bool(front_asset) and bool(assets) and assets[0] == front_asset
    record("three-view: left and back frozen inputs use the front output as their source",
           fed_front.get("left") and fed_front.get("back") and bool(front_asset),
           f"front asset {front_asset or 'none'}, left/back fed front {fed_front}")
    sizes = {}
    for needle, key in (("clean, neutral front view", "front"), ("clean left view", "left"),
                        ("clean back view", "back")):
        match = next((item for item in prepared
                      if needle in json.dumps(item.get("normalized_input"), ensure_ascii=False)), None)
        sizes[key] = _prepared_size(match) if match else ""

    def portrait(size):
        try:
            width, height = (int(part) for part in size.split("x"))
        except ValueError:
            return False
        return 0 < width < height

    record("three-view: a tall character's views are framed as portraits, not the default square",
           all(portrait(size) for size in sizes.values()), f"frozen sizes {sizes}")
    run_id = (group or {}).get("run_id") or ""

    # The accepted group feeds the multiview 3D step of the same plan.
    before = {task.get("id") for task in session_tasks(api, session)}
    submit = ('[[fake:tool:create_model_3d_from_views {"three_view_group":"' + run_id
              + '","model":"tripo-p2-multiview"}]]')
    status, _ = _send_chat(api, session, {"content": "用三视图生成 3D " + submit,
                                           "creative_domain": "model-3d", "ai_model": TRIPO_P2_MULTIVIEW_TO_3D,
                                           "domainModels": {"model-3d": TRIPO_P2_MULTIVIEW_TO_3D}})
    if status not in (200, 201, 202):
        record("three-view: submit the multiview 3D step", False, f"send {status}")
        return
    task = None
    end = time.time() + 60
    while time.time() < end and not task:
        for candidate in session_tasks(api, session):
            if candidate.get("id") in before or candidate.get("capability") != "image-to-3d":
                continue
            task = candidate
            break
        time.sleep(0.3)
    if task:
        task = wait_task(api, task.get("id"))
    record("three-view: the group submits a P2 multiview 3D task",
           bool(task) and task.get("state") == "SUCCEEDED" and task.get("offering_id") == TRIPO_P2_MULTIVIEW_TO_3D,
           f"task {task.get('id') if task else None} state {task.get('state') if task else None} "
           f"offering {task.get('offering_id') if task else None}")

    # Manual (strict) mode asks for every step the Agent starts, 2D too (#702):
    # the front view waits on a card first and starts once the person approves
    # it; the person then clicks the left view, which starts on that click (no
    # second card), and whose frozen input names the front output.
    strict = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{strict}/approval", {"approvalMode": "manual"})
    if status != 200:
        record("three-view strict: manual approval mode", False, f"PUT {status}")
        return
    status, _ = _send_chat(api, strict, {"content": "生成三视图 " + views, "creative_domain": "image",
                                          "ai_model": THREE_VIEW_IMAGE, "image_urls": [picture_url],
                                          "_skill": THREE_VIEW_PICK})
    if status not in (200, 201, 202):
        record("three-view strict: start the front view", False, f"send {status}")
        return
    request_id = _wait_view_grant(api, strict, "front")
    group = _three_view_group(api, strict)
    slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
    record("three-view strict: the front view waits on an approval card and nothing runs",
           bool(request_id) and not slots.get("front", {}).get("task_id") and
           not [t for t in session_tasks(api, strict) if t.get("capability") == "image-to-image"],
           f"grant {request_id or 'none'}, front {slots.get('front', {}).get('status')}")
    if not request_id:
        return
    status, _ = _approve_view_card(api, strict, request_id)
    group = None
    end = time.time() + 60
    while time.time() < end:
        group = _three_view_group(api, strict)
        slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
        if slots.get("front", {}).get("task_id"):
            break
        time.sleep(0.3)
    slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
    front = slots.get("front") or {}
    record("three-view strict: the approved front view starts",
           status == 200 and bool(group) and front.get("status") in ("succeeded", "running"),
           f"approve {status}, front {front.get('status')}")
    if front.get("task_id"):
        wait_task(api, front.get("task_id"))
    else:
        record("three-view strict: front task exists", False, "no front task")
        return
    _record_picked_skill_mark(api, strict, "three-view strict", THREE_VIEW_PICK["id"])
    # #808: the person's approval of the group's first view consents the rest of the
    # group, so left and back follow on their own: no click, no second card.
    end = time.time() + 120
    group = None
    while time.time() < end:
        group = _three_view_group(api, strict)
        slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
        if all(slots.get(key, {}).get("status") in ("succeeded", "failed", "rejected", "denied", "canceled")
               for key in ("left", "back")):
            break
        time.sleep(0.3)
    slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
    strict_tasks = [t for t in session_tasks(api, strict)
                    if t.get("capability") == "image-to-image" and t.get("state") != "CANCELED"]
    pending_cards = api.json("GET", f"/api/v1/chat/sessions/{strict}/pending-approvals")[1].get("items") or []
    record("three-view strict: the approved front consents left and back, which finish without a click",
           bool(group) and slots.get("left", {}).get("status") == "succeeded" and
           slots.get("back", {}).get("status") == "succeeded" and len(strict_tasks) == 3 and not pending_cards,
           f"left {slots.get('left', {}).get('status')}, back {slots.get('back', {}).get('status')}, "
           f"tasks {[t.get('state') for t in strict_tasks]}")
    record("three-view strict: the projection says three views and no longer continuing",
           bool(group) and group.get("requested_views") == 3 and group.get("continuing") is False,
           f"requested_views {(group or {}).get('requested_views')}, continuing {(group or {}).get('continuing')}")
    prepared = _prepared_inputs(work, "main", strict)
    match = next((item for item in prepared
                  if "clean left view" in json.dumps(item.get("normalized_input"), ensure_ascii=False)), None)
    assets = _prepared_reference_assets(match) if match else []
    front_asset = (slots.get("front") or {}).get("output_asset_id") or ""
    record("three-view strict: the frozen left input contains the front output",
           bool(front_asset) and bool(assets) and assets[0] == front_asset,
           f"front {front_asset or 'none'} left source {assets[:1]}")


# #629: the PROD front view was a 3072x5504 Gemini picture over the 14,625,000-byte
# reference limit of the Gemini image-to-image Offering, so starting the left view
# re-encoded it (#276) before freezing. The fake's pictures are light by default; the
# stack-wide picture weight (fakeupstream weight.go) makes every generated picture
# heavier than that limit for this scenario only.
HEAVY_FRONT_IMAGE = IMAGE_OFFERINGS["gemini-native"][1]
HEAVY_FRONT_LIMIT = 14_625_000
HEAVY_FRONT_BYTES = 20_000_000
PICTURE_WEIGHT_PATH = "/fake/control/picture-weight"


def _input_asset_derivation(work, stack, asset_id):
    """(derived_from_asset_id, derivation_method, source_size_bytes) of an input asset, or None."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        row = db.execute("SELECT derived_from_asset_id, derivation_method, source_size_bytes "
                         "FROM generation_input_assets WHERE id=?", (asset_id,)).fetchone()
        db.close()
    except sqlite3.Error:
        return None
    return row


def _three_view_heavy_front(work, api, offerings):
    """#629: a generated front view heavier than the Offering's reference limit.
    In manual mode the front starts by itself; the person then starts the left
    view (the card's 「继续生成」), whose source must be re-encoded before it is
    frozen. The start answers 200 (no three_view_conflict), the left input is
    the re-encoded copy whose derivation names the front output, the back view
    reuses the same copy and both finish. First, the prompt marker (the only
    selector a deployed fake stack's chat reaches) makes one generated picture
    heavy through Plinth's own prompt."""
    marked = step(api, offerings, "three-view heavy front: a prompt-marked Nano Banana 3 picture", IMAGE_OFFERINGS["gemini-native"][0],
                  "text-to-image", {"prompt": f"a plain red cube [[fake:picture-bytes:{HEAVY_FRONT_BYTES}]]"},
                  new_session(api))
    sizes = [asset.get("size") or 0 for asset in (marked or {}).get("assets") or [] if asset.get("role") == "image"]
    record("three-view heavy front: the prompt marker makes the generated picture heavier than the reference limit",
           bool(sizes) and min(sizes) >= HEAVY_FRONT_BYTES > HEAVY_FRONT_LIMIT, f"image sizes {sizes}")
    status, _ = fake_control("PUT", PICTURE_WEIGHT_PATH, {"bytes": HEAVY_FRONT_BYTES})
    if status != 200:
        record("three-view heavy front: set the fake picture weight", False, f"PUT {status}")
        return
    try:
        picture = upload_asset(api, "heavy-reference.png",
                               make_picture(96, 192, (255, 255, 255), [((32, 24, 64, 168), (52, 58, 70))]), "image/png")
        if not picture:
            record("three-view heavy front: upload the reference picture", False, "upload refused")
            return
        session = new_session(api)
        status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "manual"})
        if status != 200:
            record("three-view heavy front: manual approval mode", False, f"PUT {status}")
            return
        views = '[[fake:tool:create_three_view {"reference_image_indices":[1],"subject_type":"humanoid"}]]'
        status, _ = _send_chat(api, session, {"content": "生成三视图 " + views, "creative_domain": "image",
                                               "ai_model": HEAVY_FRONT_IMAGE,
                                               "image_urls": [f"/api/v1/assets/{picture}"]})
        if status not in (200, 201, 202):
            record("three-view heavy front: start the front view", False, f"send {status}")
            return
        # Strict asks a card for the Agent's front view (#702); the person approves it.
        front_card = _wait_view_grant(api, session, "front")
        if front_card:
            _approve_view_card(api, session, front_card)
        group, front = None, {}
        end = time.time() + 120
        while time.time() < end:
            group = _three_view_group(api, session)
            slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
            front = slots.get("front") or {}
            if front.get("status") in ("succeeded", "failed", "rejected", "denied", "canceled"):
                break
            time.sleep(0.3)
        front_asset = front.get("output_asset_id") or ""
        record("three-view heavy front: the front view succeeds", front.get("status") == "succeeded" and bool(front_asset),
               f"front {front.get('status')} asset {front_asset or 'none'}")
        if not front_asset:
            return
        run_id = (group or {}).get("run_id") or ""
        # #808: the person's approval of the front is consent for the rest of the group, so left and back follow
        # on their own; a second click on a started view answers 409. Nothing is started by hand here.
        end = time.time() + 120
        while time.time() < end:
            group = _three_view_group(api, session)
            slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
            if all(slots.get(key, {}).get("status") in ("succeeded", "failed", "rejected", "denied", "canceled")
                   for key in ("left", "back")):
                break
            time.sleep(0.3)
        slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
        record("three-view heavy front: left and back succeed on their own after the front is approved",
               slots.get("left", {}).get("status") == "succeeded" and slots.get("back", {}).get("status") == "succeeded",
               f"left {slots.get('left', {}).get('status')}, back {slots.get('back', {}).get('status')}")
        prepared = _prepared_inputs(work, "main", session)
        frozen = {}
        for needle, key in (("clean left view", "left"), ("clean back view", "back")):
            match = next((item for item in prepared
                          if needle in json.dumps(item.get("normalized_input"), ensure_ascii=False)), None)
            assets = _prepared_reference_assets(match) if match else []
            frozen[key] = assets[0] if assets else ""
        derivation = _input_asset_derivation(work, "main", frozen.get("left")) if frozen.get("left") else None
        record("three-view heavy front: left and back freeze one re-encoded copy of the heavy front output",
               bool(derivation) and derivation[0] == front_asset and (derivation[2] or 0) > HEAVY_FRONT_LIMIT
               and frozen.get("left") != front_asset and frozen.get("back") == frozen.get("left"),
               f"front {front_asset} frozen {frozen} derivation {derivation}")
    finally:
        fake_control("DELETE", PICTURE_WEIGHT_PATH)


FOUR_VIEW_IMAGE = IMAGE_OFFERINGS["openai"][1]
FOUR_VIEW_KEYS = ("front", "left", "back", "right")


def _native_amount(value):
    """A non-negative native amount ("12.5", 10) as a Decimal, or None."""
    if isinstance(value, bool):
        return None
    try:
        amount = decimal.Decimal(str(value))
    except (decimal.InvalidOperation, ValueError, TypeError):
        return None
    return amount if amount.is_finite() and amount >= 0 else None


def _four_view_group(api, session, keys, seconds=180):
    """Waits until every named view of the session's group is terminal."""
    end = time.time() + seconds
    group = None
    while time.time() < end:
        group = _three_view_group(api, session)
        slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
        if slots and all(slots.get(key, {}).get("status") in
                         ("succeeded", "failed", "rejected", "denied", "canceled") for key in keys):
            return group
        time.sleep(0.3)
    return group


def _tool_call_arguments(work, stack, session, tool_name):
    """The arguments of every assistant tool call of one tool, oldest first.

    The public messages wire carries only the call summary, so the fake LLM's own
    argument shape (#416: a call that omits `model`) is read from the persisted
    checkpoint the Agent saw."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        rows = db.execute(
            "SELECT checkpoint_json FROM go_chat_turns WHERE session_id=? ORDER BY rowid ASC",
            (session,)).fetchall()
        db.close()
    except sqlite3.Error:
        return []
    calls = []
    for (checkpoint_json,) in rows:
        try:
            checkpoint = json.loads(checkpoint_json or "{}")
        except ValueError:
            continue
        for call in (checkpoint.get("assistant") or {}).get("ToolCalls") or []:
            if call.get("Name") != tool_name:
                continue
            raw = call.get("Arguments")
            # The checkpoint stores the arguments as the Go byte slice the
            # orchestrator keeps: base64 of the JSON text.
            if isinstance(raw, str):
                try:
                    raw = base64.b64decode(raw, validate=True)
                except (ValueError, TypeError):
                    pass
            if isinstance(raw, (bytes, bytearray)):
                raw = raw.decode("utf-8", "replace")
            if isinstance(raw, str):
                try:
                    raw = json.loads(raw or "{}")
                except ValueError:
                    raw = {}
            calls.append(raw if isinstance(raw, dict) else {})
    return calls


def scenario_four_view(work, api, offerings):
    """#416: the art report of #417 on the fake stack, where the chain must pass
    (#380 fixed the three causes): four views -> Meshy 7.5 multiview 3D under an
    approved budget plan. The 3D workspace is locked to the single-image Meshy
    7.1, the plan's fifth step is its multiview shape, and the four views run
    from the three-view recipe with the optional right view the person starts.
    The scenario asserts what the person saw: the plan card's multiview estimate
    equals the quote the Task froze, the plan's own turn ends by itself, and no
    per-step approval card appears outside the plan. The variant calls
    create_model_3d_from_views without `model`, as a real model does: the lock's
    family shape must run, not the lock's single-picture shape and not a
    plan-external Tripo."""
    picture = upload_asset(api, "four-view-reference.png",
                           make_picture(96, 192, (255, 255, 255), [((32, 24, 64, 168), (52, 58, 70))]), "image/png")
    if not picture:
        record("four-view: upload the reference picture", False, "upload refused")
        return
    picture_url = f"/api/v1/assets/{picture}"
    session = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "budget"})
    if status != 200:
        record("four-view: budget approval mode", False, f"PUT {status}")
        return
    # The artist's own pick: the 3D workspace stays on the single-image model.
    status, locked = api.json("PUT", f"/api/v1/chat/sessions/{session}/model3d",
                              {"explicit_model_3d": "meshy-7.5"})
    record("four-view: the 3D workspace is locked to meshy-7.5", status == 200,
           f"PUT {status} {json.dumps(locked, ensure_ascii=False)[:160]}")
    plan = {
        "title": "四视图到多视图 3D",
        "steps": [
            {"capability": "image-to-image", "purpose": "四视图正面"},
            {"capability": "image-to-image", "purpose": "四视图左侧"},
            {"capability": "image-to-image", "purpose": "四视图背面"},
            {"capability": "image-to-image", "purpose": "四视图右侧"},
            {"capability": "image-to-3d", "model": "meshy-7.5-multiview", "purpose": "多视图生成 3D"},
        ],
        "budgets": [{"unit": "legacy.credits", "amount": 100}, {"unit": "meshy.credit", "amount": 40}],
    }
    marker = "[[fake:tool:propose_production_plan " + json.dumps(plan, ensure_ascii=False, separators=(",", ":")) + "]]"
    status, _ = _send_chat(api, session, {"content": "按计划做四视图 " + marker, "creative_domain": "image",
                                          "ai_model": FOUR_VIEW_IMAGE, "image_urls": [picture_url]})
    if status not in (200, 201, 202):
        record("four-view: propose the plan", False, f"send {status}")
        return
    card, budget_id = None, ""
    end = time.time() + 40
    while time.time() < end and not card:
        pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
        card = next((item for item in pending if item.get("kind") == "plan"), None)
        if card:
            budget_id = card.get("request_id") or ""
            break
        time.sleep(0.4)
    if not card:
        record("four-view: budget card appears", False, "no plan card")
        return
    steps = (card.get("plan") or {}).get("steps") or []
    fifth = steps[4] if len(steps) > 4 else {}
    estimate = fifth.get("estimate") or {}
    planned = _native_amount(estimate.get("amount"))
    record("four-view: the plan card quotes the multiview step at its full default price",
           len(steps) == 5 and fifth.get("capability") == "image-to-3d"
           and fifth.get("offering_id") == MESHY_MULTIVIEW_TO_3D
           and estimate.get("unit") == "meshy.credit" and planned is not None and planned == 40,
           f"steps={[(step.get('capability'), step.get('offering_id'), (step.get('estimate') or {}).get('amount')) for step in steps]}")
    status, approved = api.json("PUT", f"/api/v1/chat/sessions/{session}/budgets/{budget_id}",
                                decision_body(api, "approve"))
    if status != 200 or approved.get("state") != "active":
        record("four-view: approve the plan", False, f"PUT {status} {approved}")
        return
    record("four-view: plan approved and active", True,
           f"budget {budget_id} state {approved.get('state')}")

    views = '[[fake:tool:create_three_view {"reference_image_indices":[1],"subject_type":"humanoid"}]]'
    status, _ = _send_chat(api, session, {"content": "生成四视图 " + views, "creative_domain": "image",
                                          "ai_model": FOUR_VIEW_IMAGE, "image_urls": [picture_url]})
    if status not in (200, 201, 202):
        record("four-view: start the views", False, f"send {status}")
        return
    # The recipe's right view is optional, so the server never starts it: the
    # person starts it, exactly as the three-view card's button does.
    group = _four_view_group(api, session, ("front",), 180)
    slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
    right = slots.get("right") or {}
    run_id = (group or {}).get("run_id") or ""
    status, started = api.json("POST", f"/api/v1/chat/sessions/{session}/three-views/{run_id}/views/right",
                               {"action": "start", "attempt": right.get("attempt", 0)})
    record("four-view: the person starts the optional right view",
           status == 200 and run_id != "" and (started.get("group") is not None),
           f"POST {status} startable={right.get('startable')} status={right.get('status')}")
    group = _four_view_group(api, session, FOUR_VIEW_KEYS, 240)
    slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
    record("four-view: front, left, back and right all succeed and the group is complete",
           bool(group) and group.get("complete") is True
           and all(slots.get(key, {}).get("status") == "succeeded" for key in FOUR_VIEW_KEYS),
           f"complete={group.get('complete') if group else None} slots={ {k: v.get('status') for k, v in slots.items()} }")

    # The plan's fifth step, called the way a real model does: no `model`.
    before = {task.get("id") for task in session_tasks(api, session)}
    submit = '[[fake:tool:create_model_3d_from_views {"three_view_group":"' + run_id + '"}]]'
    status, _ = _send_chat(api, session, {"content": "用这四视图生成 3D " + submit,
                                          "creative_domain": "model-3d", "ai_model": MESHY_IMAGE_TO_3D,
                                          "domainModels": {"model-3d": MESHY_IMAGE_TO_3D}})
    if status not in (200, 201, 202):
        record("four-view: submit the multiview 3D step", False, f"send {status}")
        return
    task = None
    end = time.time() + 90
    while time.time() < end and not task:
        task = next((candidate for candidate in session_tasks(api, session)
                     if candidate.get("id") not in before and candidate.get("capability") == "image-to-3d"), None)
        time.sleep(0.3)
    if task:
        task = wait_task(api, task.get("id"))
    quote = (task or {}).get("native_quote") or {}
    actual = _native_amount(quote.get("total_amount"))
    record("four-view: the plan's fifth step runs Meshy 7.5 multiview",
           bool(task) and task.get("state") == "SUCCEEDED" and task.get("offering_id") == MESHY_MULTIVIEW_TO_3D,
           f"task {(task or {}).get('id')} state {(task or {}).get('state')} "
           f"offering {(task or {}).get('offering_id')}")
    record("four-view: the executed quote is the plan card's estimate",
           quote.get("unit") == "meshy.credit" and actual is not None and planned is not None and actual == planned,
           f"planned {estimate.get('amount')} {estimate.get('unit')}, actual {quote.get('total_amount')} {quote.get('unit')}")
    calls = _tool_call_arguments(work, "main", session, "create_model_3d_from_views")
    record("four-view: the call ran the lock's multiview shape without a model",
           bool(calls) and all("model" not in call for call in calls)
           and task is not None and task.get("offering_id") == MESHY_MULTIVIEW_TO_3D,
           f"arguments={json.dumps(calls, ensure_ascii=False)[:200]}")

    # The turn the plan's fifth step ran in ends by itself, and nothing outside
    # the plan ever waited for a person.
    done = _quality_turn_done(api, session, timeout=60)
    pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
    record("four-view: the turn ends by itself with no per-step approval card",
           done and len(pending) == 0,
           f"turn done={done} pending={[(item.get('kind'), item.get('capability')) for item in pending]}")


def running_replies(api, session):
    """#403: the assistant messages the two reads the browser uses (the whole list and the newest page) report as
    running, as {read: [(message id, stored tool call count)]}. The stored count tells a reply that already holds
    its first round apart from the placeholder."""
    found = {}
    for name, path in (("list", f"/api/chat/sessions/{session}/messages"),
                       ("page", f"/api/chat/sessions/{session}/messages?limit=50")):
        body = api.json("GET", path)[1]
        messages = body if isinstance(body, list) else body.get("messages", [])
        running = []
        for message in messages:
            if message.get("role") != "assistant" or message.get("isPending") is not True:
                continue
            raw = message.get("toolCalls") or "[]"
            try:
                calls = json.loads(raw) if isinstance(raw, str) else raw
            except ValueError:
                calls = []
            running.append((message.get("id"), len(calls) if isinstance(calls, list) else 0))
        found[name] = running
    return found


def scenario_multiview_text(work, api, offerings):
    """#550: "生成一个圣母玛丽亚的4视图" with no picture. The Agent is told the
    one-picture-per-view rule (since #548 a resident route
    plus the four-view Skill it reads with use_skill), draws one front source with refine_image, starts
    create_three_view from it, and the four views end as four separate pictures:
    no second refine_image draws the views into one composite. Auto approval (the
    default) submits only the front view; the person starts left, back and right
    on the three-view card, as the card's buttons do. No 2D model is picked for
    the source, so the purpose recommendation chooses it and no model conflict
    card opens."""
    # #593: choosing the four-view Skill by hand with no picture is sent as is; the
    # Skill tells the Agent to draw a source first instead of refusing the turn.
    picked = new_session(api)
    rule = "没给图就先用 2D 文生图出图"
    replies = _visual_anchor_reply_count(api, picked)
    status, _ = api.json("POST", f"/api/chat/sessions/{picked}/messages", {
        "content": f"我要圣母玛丽亚雕像的图 [[fake:system-contains {rule}]]", "creative_domain": "image",
        "_skill": {"id": "system-four-view", "name": "四视图"}})
    answered = status in (200, 201, 202) and _visual_anchor_wait_reply(api, picked, replies)
    reply = str((_quality_final_reply(_quality_messages(api, picked)) or {}).get("content") or "") if answered else ""
    record("multiview-text: a hand-picked four-view Skill with no picture is sent and tells the Agent to draw a source first",
           answered and f"present: {rule}" in reply, f"send {status} reply={reply[:120]!r}")
    # #611: with four-view picked the directory no longer lists three-view, the turn block names four-view, and
    # use_skill("three-view") neither returns the three-view body nor marks the reply 三视图.
    picked_skill = {"id": "system-four-view", "name": "四视图"}
    for marker, want in (("- three-view（", "absent"), ("「四视图」（four-view）", "present")):
        replies = _visual_anchor_reply_count(api, picked)
        status, _ = api.json("POST", f"/api/chat/sessions/{picked}/messages", {
            "content": f"我要一把剑的四视图 [[fake:system-contains {marker}]]", "creative_domain": "image",
            "_skill": picked_skill})
        answered = status in (200, 201, 202) and _visual_anchor_wait_reply(api, picked, replies)
        reply = str((_quality_final_reply(_quality_messages(api, picked)) or {}).get("content") or "") if answered else ""
        record(f"multiview-text: with four-view picked the system context reads {want}: {marker}",
               answered and f"{want}: {marker}" in reply, f"send {status} reply={reply[:120]!r}")
    replies = _visual_anchor_reply_count(api, picked)
    status, _ = api.json("POST", f"/api/chat/sessions/{picked}/messages", {
        "content": '我要一把剑的四视图 [[fake:tool:use_skill {"name":"three-view"}]]', "creative_domain": "image",
        "_skill": picked_skill})
    answered = status in (200, 201, 202) and _visual_anchor_wait_reply(api, picked, replies)
    receipts = _tool_message_contents(work, "main", picked, "use_skill") if answered else []
    used = ((_quality_final_reply(_quality_messages(api, picked)) or {}).get("used_skills") or []) if answered else []
    record("multiview-text: with four-view picked use_skill(three-view) is answered with the pick, not marked 三视图",
           answered and any("四视图" in text and "three-view" in text and "正面、左侧、背面各一张" not in text
                            for text in receipts)
           and not any(item.get("id") == "system-three-view" for item in used),
           f"send {status} receipts={[text[:80] for text in receipts]} used_skills={used}")
    session = new_session(api)
    # #548: the resident craft keeps only the route; the four-view rule itself
    # lives in the system four-view Skill, which the Agent reads with use_skill.
    route = "否则先 use_skill 读"
    ask = f"生成一个圣母玛丽亚的4视图 [[fake:system-contains {route}]]"
    if not _visual_anchor_turn(api, session, ask, domain="image"):
        record("multiview-text: the four-view route reaches the Agent", False, "turn did not finish")
        return
    reply = str((_quality_final_reply(_quality_messages(api, session)) or {}).get("content") or "")
    record("multiview-text: the four-view route reaches the Agent", f"present: {route}" in reply,
           f"reply={reply[:120]!r}")
    read = '[[fake:tool:use_skill {"name":"four-view"}]]'
    if not _image_message(api, session, "生成一个圣母玛丽亚的4视图 " + read):
        record("multiview-text: use_skill reads the four-view rule", False, "turn did not finish")
        return
    instructions = [str(result.get("instructions") or "")
                    for result in _tool_results(work, "main", session, "use_skill")]
    record("multiview-text: use_skill reads the four-view rule",
           any("四视图再加右侧" in text for text in instructions),
           f"results={len(instructions)} head={(instructions[-1] if instructions else '')[:80]!r}")
    used = (_quality_final_reply(_quality_messages(api, session)) or {}).get("used_skills") or []
    record("multiview-text: the reply records the four-view Skill as used by the Agent",
           any(item.get("id") == "system-four-view" and item.get("source") == "agent" for item in used),
           f"used_skills={used}")

    # The front source: one refine_image, no picture of several views.
    source = ('[[fake:tool:refine_image {"prompt":"Full-body front view of the Virgin Mary, one subject, '
              'plain light background"}]]')
    if not _image_message(api, session, "生成一个圣母玛丽亚的4视图 " + source):
        record("multiview-text: draw the front source", False, "turn did not finish")
        return
    end = time.time() + 90
    while time.time() < end and not [task for task in session_tasks(api, session)
                                     if task.get("state") == "SUCCEEDED"]:
        time.sleep(0.4)
    # The views start from that source. The image-to-image model is picked the
    # way the three-view Skill needs one (the purpose's recommended family).
    views = '[[fake:tool:create_three_view {"reference_handles":["@img1"],"purpose":"design_sheet"}]]'
    status, _ = _send_chat(api, session, {"content": "用这张正面图出四视图 " + views, "creative_domain": "image",
                                          "ai_model": IMAGE_OFFERINGS["gemini-native"][1]})
    if status not in (200, 201, 202):
        record("multiview-text: start the views", False, f"send {status}")
        return
    group, end = None, time.time() + 120
    while time.time() < end:
        group = _three_view_group(api, session)
        front = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}.get("front") or {}
        if front.get("status") in ("succeeded", "failed", "rejected", "denied", "canceled"):
            break
        time.sleep(0.4)
    slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
    started = bool(group) and slots.get("front", {}).get("status") == "succeeded"
    detail = f"slots={ {k: v.get('status') for k, v in slots.items()} }"
    if not started:
        replies = [str(message.get("content") or "")[:160] for message in _quality_messages(api, session)
                   if message.get("role") == "assistant"]
        tasks = [(task.get("capability"), task.get("state")) for task in session_tasks(api, session)]
        detail += f" replies={replies} tasks={tasks}"
    record("multiview-text: create_three_view starts from the drawn source and finishes the front view",
           started, detail)
    if not started:
        return
    run_id = (group or {}).get("run_id") or ""
    for key in ("left", "back", "right"):
        # Read the slot again: the run may have moved on since the front view finished. "start" does not check the
        # attempt (only "retry" does), so this keeps the request what the card would send, not a guard.
        current = {item.get("key"): item for item in (_three_view_group(api, session) or {}).get("slots") or []}
        slot = current.get(key) or slots.get(key) or {}
        status, _ = api.json("POST", f"/api/v1/chat/sessions/{session}/three-views/{run_id}/views/{key}",
                             {"action": "start", "attempt": slot.get("attempt", 0)})
        # A source picture that passes every check lets the group continue on its own (#970): a view the run has
        # already started answers 409 to the person's click, which is the same outcome as starting it. A 409 on a
        # view in any other state (not started, awaiting approval, denied, failed, rejected, canceled) is a real
        # refusal and is reported with that state here.
        if status == 409:
            after = {item.get("key"): item for item in (_three_view_group(api, session) or {}).get("slots") or []}
            if (after.get(key) or {}).get("status") not in ("starting", "running", "succeeded"):
                record(f"multiview-text: the person starts the {key} view", False,
                       f"POST 409 while the view is {(after.get(key) or {}).get('status')}")
                return
        elif status != 200:
            record(f"multiview-text: the person starts the {key} view", False, f"POST {status}")
            return
        group = _four_view_group(api, session, (key,), 120)
    slots = {slot.get("key"): slot for slot in (group or {}).get("slots") or []}
    outputs = [slots.get(key, {}).get("output_asset_id") or "" for key in FOUR_VIEW_KEYS]
    record("multiview-text: front, left, back and right are four separate pictures",
           all(slots.get(key, {}).get("status") == "succeeded" for key in FOUR_VIEW_KEYS)
           and all(outputs) and len(set(outputs)) == 4,
           f"slots={ {k: v.get('status') for k, v in slots.items()} } outputs={outputs}")
    refines = _tool_call_arguments(work, "main", session, "refine_image")
    tasks = [task for task in session_tasks(api, session) if task.get("state") != "CANCELED"]
    text_tasks = [task for task in tasks if task.get("capability") == "text-to-image"]
    view_tasks = [task for task in tasks if task.get("capability") == "image-to-image"]
    record("multiview-text: one refine_image draws only the front source, the views are four image tasks",
           len(refines) == 1 and len(text_tasks) == 1 and len(view_tasks) == 4,
           f"refine_image calls {len(refines)}, text-to-image {len(text_tasks)}, image-to-image {len(view_tasks)}")


def scenario_agent_background(api, offerings):
    """#189: one assistant completion submits a generation step and the
    three-view SkillRun. With the session in auto mode both submit in that one
    pass, the SkillRun Task joins the generation wait, and stopping the wait
    keeps both running; the turn ends with the Schema note and the three-view
    group finishes in the background."""
    session = new_session(api)
    picture = upload_asset(api, "reference.png", make_png(), "image/png")
    fields, route = chat_schema_facts(api)
    available_member = fields.get("turn_background_available", "")
    backgrounded_member = fields.get("turn_backgrounded", "")
    if not picture or not route or not available_member or not backgrounded_member:
        record("agent background: Schema and picture available", False,
               f"picture={picture} route={route!r} fields={available_member!r}/{backgrounded_member!r}")
        return
    # Auto mode submits both paid steps inside the turn; budget mode would move
    # the 3D approval to a card, so that call would never wait in the batch.
    approval_field = fields.get("approval_mode", "approvalMode")
    status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {approval_field: "auto"})
    if status != 200:
        record("agent background: session switches to auto mode", False, f"approval {status} {body}")
        return
    background_path = route.replace("{sessionID}", session)
    markers = ('[[fake:tool:create_model_3d {"prompt":"a plain cube"}]] '
               '[[fake:tool:create_three_view {"reference_image_indices":[1]}]]')
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", {
        "content": "make a cube and three views of this picture " + markers,
        "creative_domain": "image",
        "ai_model": IMAGE_OFFERINGS["meshy"][1],
        "domainModels": {"model-3d": MESHY_TEXT_TO_3D},
        "image_urls": [f"/api/v1/assets/{picture}"],
    })
    if status not in (200, 201, 202):
        record("agent background: send the batched turn", False, f"send {status}")
        return

    # Wait for the batch: the generation call submits and waits, so the
    # three-view receipt joins the same wait. The three-view group is read
    # here too, while its front Task still runs.
    generation_task, three_view_task, front_status = "", "", ""
    available = False
    deadline = time.time() + 45
    while time.time() < deadline:
        if not generation_task:
            for task in session_tasks(api, session):
                if task.get("capability") == "text-to-3d" and task.get("state") != "CANCELED":
                    generation_task = task.get("task_id") or task.get("id") or ""
                    break
        if not three_view_task:
            items = api.json("GET", f"/api/v1/chat/sessions/{session}/three-views")[1].get("items", [])
            if items:
                front = next((slot for slot in items[0].get("slots", []) if slot.get("key") == "front"), {})
                three_view_task, front_status = front.get("task_id", ""), front.get("status", "")
        status, body = api.json("GET", background_path)
        if status == 200 and body.get(available_member):
            available = True
            break
        time.sleep(0.2)
    record("agent background: batched turn becomes background-ready", available and bool(three_view_task),
           f"available={available}, 3D task {generation_task or 'none'}, three-view task {three_view_task or 'none'}")
    if not available or not three_view_task:
        return
    record("agent background: three-view front waits in its group", front_status == "running",
           f"front status {front_status!r}, task {three_view_task}")
    # #403: the turn is parked on its Tasks after its first round stored the tool calls. Reading the messages now
    # must still report the reply as running; it used to read as finished, because only the placeholder text counted.
    parked = running_replies(api, session)
    record("agent background: the parked turn's reply is reported as running, with its stored tool calls (#403)",
           all(len(parked[name]) == 1 and parked[name][0][1] > 0 for name in ("list", "page")), str(parked))

    status, body = api.json("POST", background_path)
    record("agent background: POST ends the wait", status == 200 and body.get(backgrounded_member) is True,
           f"POST {status} {body}")
    second_status, _ = api.json("POST", background_path)
    record("agent background: the second POST is refused", second_status == 409, f"second POST {second_status}")

    three_view = wait_task(api, three_view_task)
    items = api.json("GET", f"/api/v1/chat/sessions/{session}/three-views")[1].get("items", [])
    front = next((slot for slot in items[0].get("slots", []) if slot.get("key") == "front"), {}) if items else {}
    record("agent background: three-view front finishes in the background",
           three_view.get("state") == "SUCCEEDED" and front.get("status") == "succeeded" and len(items) == 1,
           f"task {three_view.get('state')}, group front {front.get('status')!r}, groups {len(items)}")

    generation = wait_task(api, generation_task) if generation_task else {}
    used = generation.get("offering_id")
    problems, count = check_delivery(api, generation, offerings[used]) if generation.get("state") == "SUCCEEDED" and used in offerings else (["task not SUCCEEDED"], 0)
    record("agent background: the generation task keeps running",
           generation.get("state") == "SUCCEEDED" and not problems,
           f"{used} task {generation.get('state')}, {count} assets verified" + ("" if not problems else "; " + "; ".join(problems)))
    record("agent background: neither task was cancelled",
           three_view.get("state") != "CANCELED" and generation.get("state") != "CANCELED",
           f"three-view {three_view.get('state')}, generation {generation.get('state')}")

    reply = ""
    deadline = time.time() + 30
    while time.time() < deadline and "已停止等待" not in reply:
        time.sleep(0.3)
        messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
        messages = messages if isinstance(messages, list) else messages.get("messages", [])
        reply = " ".join(str(m.get("content")) for m in messages if m.get("role") == "assistant")
    record("agent background: the ended turn names the background Task",
           "已停止等待" in reply and "三视图卡片" in reply, reply[:160])
    # #403: the mark goes away with the turn. The reply text is written first, so give the turn's end a moment.
    ended = running_replies(api, session)
    deadline = time.time() + 15
    while time.time() < deadline and any(ended.values()):
        time.sleep(0.3)
        ended = running_replies(api, session)
    record("agent background: the ended turn's reply is no longer reported as running (#403)",
           not any(ended.values()), str(ended))


# scenario -> provider -> (expected state, expected failure class). The fault is
# chosen by the stack's API key, so one stack per scenario exercises every provider.
# provider -> (Offering, capability, input); "$picture" is the uploaded reference picture.
FAULT_OFFERINGS = {
    "tripo": (TEXT_TO_3D, "text-to-3d", {"prompt": "a plain cube"}),
    "meshy": (MESHY_TEXT_TO_3D, "text-to-3d", {"prompt": "a plain cube"}),
    "hyper3d": (HYPER3D_TEXT_TO_3D, "text-to-3d", {"prompt": "a plain cube"}),
    "openai": (IMAGE_OFFERINGS["openai"][0], "text-to-image", {"prompt": "a plain red cube"}),
    "gemini-native": (IMAGE_OFFERINGS["gemini-native"][0], "text-to-image", {"prompt": "a plain red cube"}),
    "jimeng": (IMAGE_OFFERINGS["jimeng"][0], "text-to-image", {"prompt": "a plain red cube"}),
    "bailian": (IMAGE_OFFERINGS["bailian"][0], "text-to-image", {"prompt": "a plain red cube"}),
    "matting": (MATTING, "background-removal", {"source_assets": ["$picture"]}),
}
THREE_D = ("tripo", "meshy", "hyper3d")
IMAGES = ("openai", "gemini-native", "jimeng", "bailian", "matting")
REFETCHABLE = THREE_D  # matting is refetchable too, but its downloads are not signed URLs
FAULTS = {
    "insufficient-balance": {**{p: ("FAILED", "insufficient_balance") for p in THREE_D},
                             **{p: ("FAILED", "insufficient_balance") for p in ("openai", "gemini-native", "jimeng", "bailian")}},
    # A key credit limit is its own class for Meshy (credential_quota, #73); the OpenAI image gateway and the
    # Gemini connection (#139) answer it like an empty balance (insufficient_quota code); Ark documents it as a
    # 429 QuotaExceeded, which the Jimeng connection declares credential_quota (#139: it used to read as a
    # retryable rate limit); Model Studio documents AllocationQuota.FreeTierOnly (#1480). None of the four image answers was observed on the real service.
    "key-quota": {"tripo": ("FAILED", "insufficient_balance"), "meshy": ("FAILED", "credential_quota"),
                  "hyper3d": ("FAILED", "insufficient_balance"), "openai": ("FAILED", "insufficient_balance"),
                  "gemini-native": ("FAILED", "insufficient_balance"), "jimeng": ("FAILED", "credential_quota"),
                  "bailian": ("FAILED", "credential_quota")},
    # The image fakes fail a task with their vendor's content-safety refusal, read as content_rejected (#35).
    # Tripo's injected failure carries task-level error_code 1001, which the official error table
    # calls transient: the task ends as upstream_unavailable (#487) after one upstream task, since the
    # Catalog's resend budget is zero (#1215). It used to read as rejected, when 1001 was not yet classified.
    "task-failed": {"tripo": ("FAILED", "upstream_unavailable"), "meshy": ("FAILED", "invalid_input"), "hyper3d": ("FAILED", "rejected"),
                    "openai": ("FAILED", "content_rejected"), "gemini-native": ("FAILED", "content_rejected"),
                    "jimeng": ("FAILED", "content_rejected"), "bailian": ("FAILED", "content_rejected"), "matting": ("FAILED", "rejected")},
    # An inline picture that is not a picture is a protocol failure; a corrupt download fails the integrity check.
    "artifact-corrupt": {**{p: ("FAILED", "integrity_failure") for p in THREE_D}, "openai": ("FAILED", "protocol"),
                         "gemini-native": ("FAILED", "protocol"), "bailian": ("FAILED", "protocol"), "jimeng": ("FAILED", "integrity_failure"),
                         "matting": ("FAILED", "integrity_failure")},
    # A download that fails after the upstream finished is the platform's own materialization failing: every
    # Provider ends integrity_failure, whatever the transport error was (#563).
    "artifact-404": {**{p: ("FAILED", "integrity_failure") for p in THREE_D}, "jimeng": ("FAILED", "integrity_failure"),
                     "matting": ("FAILED", "integrity_failure")},
    # The signed URLs of the first read have expired. Tripo, Meshy and Hyper3D read the job again on the
    # materialization retry and get fresh URLs, so the Task still ends SUCCEEDED (self-healing) ...
    "artifact-expired": {**{p: ("SUCCEEDED", None) for p in THREE_D}, "jimeng": ("FAILED", "integrity_failure")},
    # ... and when every URL issued before a renewal has expired (the key asks for 1000 issues; Tripo re-reads
    # its task for the format conversions too, so no small count is reliable), the Task fails like a missing
    # artifact. After the fake renews its URLs (POST /fake/control/renew-artifacts) the free result refetch
    # delivers it. Jimeng's one-shot answer has no job to read again.
    # The upstream had already finished and charged: a download that never succeeds is a charged failure of
    # the platform's own materialization, class integrity_failure, which the #294 recharge guard knows (#563).
    "artifact-expired-stuck": {**{p: ("FAILED", "integrity_failure") for p in THREE_D}, "jimeng": ("FAILED", "integrity_failure")},
}
# The API key a stack uses for a scenario, where it is not just fake-<scenario>.
FAULT_KEYS = {"artifact-expired-stuck": "fake-artifact-expired-1000"}


def _shipped_schema_value(path):
    """One value of the shipped Product Schema, read from the same file the stack
    loads (private_catalog copies it). The Agent's per-turn limit sentence is
    server-side copy, so a scenario that asserts the refusal reads it here."""
    with open(os.path.join(REPO, "internal/catalog/default_catalog.json"), encoding="utf-8") as handle:
        value = json.load(handle)
    for key in path:
        value = value[key]
    return value


def _auto_card(api, session):
    """The session's one pending approval card, or None (the plan card included)."""
    items = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
    return items[0] if items else None


def _auto_turn(api, session, content, seconds=240, **fields):
    """One chat turn that must finish by itself: returns (ok, why). A card left
    behind is reported by the caller through _auto_card, not approved here."""
    before = assistant_reply_count(api, session)
    body = {"content": content}
    body.update(fields)
    status, payload = _send_chat(api, session, body)
    if status not in (200, 201, 202):
        return False, f"send {status} {json.dumps(payload, ensure_ascii=False)[:200]}"
    end = time.time() + seconds
    while time.time() < end:
        if assistant_reply_count(api, session) > before:
            return True, ""
        time.sleep(0.4)
    return False, "the turn did not finish"


def scenario_auto_approval(work, api, offerings):
    """#406/#432: the automatic approval default on the paid paths the fake can
    express. The public Schema and a new session both start in auto; an existing
    session keeps the mode it was given. Under auto the unplanned steps after a
    generation (retexture, resize, convert, an image-to-image rework) submit with
    no card, report the policy as the approval source and land in the session's
    credit estimate and the account usage; the paid call past the per-turn guard is
    refused with the Schema's own limit sentence and creates no Task; the same
    call under strict (manual) and under budget without an approved plan raises a
    card and submits nothing; and extra credits are granted with the step. The
    per-turn refusal runs at the private stack's FAKE_TURN_LIMIT (#702).
    What a real model would decide to append is not expressible here: that is
    #407's live measurement."""
    fields, _route = chat_schema_facts(api)
    approval_field = fields.get("approval_mode", "approvalMode")
    limit_text = _shipped_schema_value(["application", "chat", "agent", "consent_limit_content"])
    status, schema = api.json("GET", "/api/v1/schema")
    schema = schema.get("schema", schema) if status == 200 and isinstance(schema, dict) else {}
    policy = (schema.get("chat") or {}).get("approval_policy") or {}
    record("auto-approval: the public Schema defaults a new session to auto",
           policy.get("default_mode") == "auto" and policy.get("modes") == ["auto", "budget", "manual"],
           f"default_mode={policy.get('default_mode')!r}, modes={policy.get('modes')}")

    auto = new_session(api)
    status, body = api.json("GET", f"/api/chat/sessions/{auto}")
    record("auto-approval: a new session reads auto", status == 200 and body.get(approval_field) == "auto",
           f"status {status}, approval={body.get(approval_field)!r}")

    # #406: the default is a session's own value; a session saved in another mode
    # keeps it while the session created after it is auto.
    strict = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{strict}/approval", {approval_field: "manual"})
    if status != 200:
        record("auto-approval: switch a session to strict", False, f"PUT {status}")
        return
    fresh = new_session(api)
    modes = {}
    for name, session in (("saved", strict), ("new", fresh), ("default", auto)):
        status, body = api.json("GET", f"/api/chat/sessions/{session}")
        modes[name] = body.get(approval_field) if status == 200 else None
    record("auto-approval: a saved session keeps its mode and a new one is auto",
           modes.get("saved") == "manual" and modes.get("new") == "auto" and modes.get("default") == "auto",
           f"modes {modes}")

    # (a) The unplanned chain: auto submits every paid step, each with the policy
    # as its approval source and none of them with a card.
    def step(label, marker, text, **extra):
        task, why, source = agent_tool_turn(api, auto, text + " " + marker, **extra)
        if not task or task.get("state") != "SUCCEEDED":
            record(f"auto-approval: {label}", False, why or f"state {(task or {}).get('state')}")
            return None
        used = task.get("offering_id")
        problems, count = check_delivery(api, task, offerings[used]) if used in offerings else ([f"unknown offering {used}"], 0)
        card = _auto_card(api, auto)
        record(f"auto-approval: auto submits {label} without a card",
               source == "policy" and not problems and card is None,
               f"{used} {task.get('state')}, {count} assets, approval {source}, pending {card.get('kind') if card else 'none'}"
               + ("" if not problems else "; " + "; ".join(problems)))
        return task

    model = step("text-to-3d", '[[fake:tool:create_model_3d {"prompt":"a plain cube","model":"meshy-7.5"}]]',
                 "make a cube", creative_domain="model-3d", ai_model=MESHY_TEXT_TO_3D)
    if not model:
        return
    retexture = step("retexture", '[[fake:tool:retexture_model {"offering_id":"' + MESHY_RETEXTURE +
                     '","source_task_id":"' + model["id"] + '","prompt":"plain matte grey"}]]',
                     "retexture it", creative_domain="model-3d", ai_model=MESHY_TEXT_TO_3D)
    if not retexture:
        return
    resized = step("resize", '[[fake:tool:process_model {"step":"resize","offering_id":"' + MESHY_RESIZE +
                   '","source_task_id":"' + retexture["id"] + '","resize_longest_side":0.2}]]',
                   "resize it", creative_domain="model-3d", ai_model=MESHY_TEXT_TO_3D)
    if not resized:
        return
    step("convert", '[[fake:tool:convert_model_format {"source_task_id":"' + resized["id"] + '","format":"glb"}]]',
         "convert it", creative_domain="model-3d", ai_model=MESHY_TEXT_TO_3D)

    # (b) A 2D rework: an image-to-image step the person did not plan either.
    picture = upload_asset(api, "auto-rework.png", make_png(), "image/png")
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{auto}/model2d",
                         {"explicit_model_2d": IMAGE_OFFERINGS["openai"][1]})
    rework_marker = ('[[fake:tool:refine_image {"prompt":"warm sunset light on the same cube",'
                     '"reference_image_indices":[1]}]]')
    rework, why, source = agent_tool_turn(api, auto, "rework the picture " + rework_marker,
                                          creative_domain="image", ai_model=IMAGE_OFFERINGS["openai"][1],
                                          image_urls=[f"/api/v1/assets/{picture}"] if picture else None)
    record("auto-approval: auto submits an image-to-image rework without a card",
           bool(rework) and rework.get("state") == "SUCCEEDED" and source == "policy"
           and rework.get("capability") == "image-to-image" and _auto_card(api, auto) is None,
           f"{why or (rework or {}).get('state')} {(rework or {}).get('capability')}, approval {source}")

    # (c) The money the session accepted and the account usage agree with the steps.
    status, auto_body = api.json("GET", f"/api/chat/sessions/{auto}")
    status_usage, usage = api.json("GET", "/api/v1/account/usage")
    estimated = auto_body.get("estimatedCredits", auto_body.get("estimated_credits")) if isinstance(auto_body, dict) else None
    # The usage projection keeps either the legacy total or, when a step priced in
    # its own unit, the per-unit price totals (and then drops the legacy field).
    legacy = next((item.get("amount") for item in usage.get("price_totals") or []
                   if item.get("unit") == "legacy.credits"), None)
    recorded = usage.get("estimated_credits") if usage.get("estimated_credits") is not None else legacy
    # The session projection follows the same rule (#626): once a step is priced in its own unit it drops the
    # legacy integer and carries price_totals, whose legacy.credits entry is the legacy part.
    session_legacy = next((item.get("amount") for item in (auto_body.get("price_totals") if isinstance(auto_body, dict) else None) or []
                           if item.get("unit") == "legacy.credits"), None)
    accepted = estimated if isinstance(estimated, int) else (float(session_legacy) if session_legacy is not None else None)
    record("auto-approval: the session estimate and the account usage carry the steps",
           accepted is not None and accepted > 0 and status_usage == 200
           and recorded is not None and float(recorded) >= accepted,
           f"session estimated_credits={estimated}, session legacy.credits={session_legacy}, "
           f"usage estimated_credits={usage.get('estimated_credits')}, "
           f"legacy.credits={legacy}, succeeded={usage.get('succeeded_tasks')}")

    # (d) Extra credits: a step whose declared price includes an extra part (Tripo
    # P2's standard texture, 100 + 10) and whose consent parameter therefore could
    # ask for a card. Auto grants it with the step and records the quote.
    extra = new_session(api)
    marker = '[[fake:tool:create_model_3d {"prompt":"a wooden crate","model":"tripo-p2-text"}]]'
    meshy_marker = '[[fake:tool:create_model_3d {"prompt":"a plain cube","model":"meshy-7.5"}]]'
    base, why, source = agent_tool_turn(api, extra, "make a crate " + marker,
                                        creative_domain="model-3d", ai_model=TRIPO_P2_TEXT_TO_3D)
    detail = [item for item in _tool_results(work, "main", extra, "create_model_3d")
              if item.get("task_id")]
    quote = (detail[-1] if detail else {}).get("native_quote") or {}
    task_quote = (base or {}).get("native_quote") or {}
    record("auto-approval: auto grants extra credits without a card",
           bool(base) and base.get("state") == "SUCCEEDED" and source == "policy"
           and quote.get("total_amount") == "110" and quote.get("extra_amount") == "10"
           and task_quote.get("total_amount") == "110" and _auto_card(api, extra) is None,
           f"{why or (base or {}).get('state')}, approval {source}, quote "
           f"base={quote.get('base_amount')} extra={quote.get('extra_amount')} total={quote.get('total_amount')}, "
           f"task quote={task_quote.get('total_amount')}")

    # (e) The same step under strict and under budget without a plan: a card, no
    # Task, and approving the strict card runs exactly that step.
    for label, session, mode in (("strict", strict, "manual"), ("budget", new_session(api), "budget")):
        status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {approval_field: mode})
        if status != 200:
            record(f"auto-approval: {label} approval mode", False, f"PUT {status}")
            continue
        before = {task.get("id") for task in session_tasks(api, session)}
        status, _ = _send_chat(api, session, {"content": "make a cube " + meshy_marker,
                                              "creative_domain": "model-3d", "ai_model": MESHY_TEXT_TO_3D,
                                              "domainModels": {"model-3d": MESHY_TEXT_TO_3D}})
        card = None
        end = time.time() + 45
        while time.time() < end and card is None:
            card = _auto_card(api, session)
            if card is None:
                time.sleep(0.4)
        new_tasks = [task for task in session_tasks(api, session) if task.get("id") not in before]
        record(f"auto-approval: {label} raises a card and submits nothing",
               status in (200, 201, 202) and card is not None and not new_tasks,
               f"send {status}, card={bool(card)}, new tasks "
               f"{[(t.get('capability'), t.get('state')) for t in new_tasks]}")
        if label != "strict" or not card:
            continue
        status, decision = api.json("PUT", f"/api/v1/tasks/grants/{card['request_id']}",
                                    decision_body(api, "approve"))
        task_id = decision.get("task_id")
        if status != 200 or not task_id:
            record("auto-approval: the strict card runs its step once approved", False,
                   f"approve {status} {json.dumps(decision, ensure_ascii=False)[:200]}")
            continue
        task = wait_task(api, task_id)
        record("auto-approval: the strict card runs its step once approved",
               task.get("state") == "SUCCEEDED", f"task {task.get('state')}")

    # (f) The per-turn guard (#665, #702). The shipped value is a loose runaway
    # bound past the approval window; the private stack keeps it at
    # FAKE_TURN_LIMIT, so one turn of limit+1 paid calls submits the limit and
    # the last call is refused with the Schema sentence, without a Task.
    shipped = _shipped_schema_value(["application", "chat", "agent", "max_generation_calls_per_turn"])
    window = _shipped_schema_value(["application", "chat", "approval_policy", "generation_checkpoint"])
    record("auto-approval: the shipped per-turn guard is 200, past the approval window",
           shipped == 200 and all(shipped > value for value in window.values()),
           f"max_generation_calls_per_turn={shipped}, generation_checkpoint={window}")
    stress = new_session(api)
    markers = " ".join(
        '[[fake:tool:create_model_3d {"prompt":"a plain cube %d","model":"meshy-7.5"}]]' % index
        for index in range(1, FAKE_TURN_LIMIT + 2))
    ok, why = _auto_turn(api, stress, "make one cube too many " + markers,
                         creative_domain="model-3d", ai_model=MESHY_TEXT_TO_3D,
                         domainModels={"model-3d": MESHY_TEXT_TO_3D})
    contents = _tool_message_contents(work, "main", stress, "create_model_3d")
    submitted = []
    for content in contents:
        try:
            payload = json.loads(content)
        except ValueError:
            continue
        if isinstance(payload, dict) and payload.get("task_id"):
            submitted.append(payload["task_id"])
    refused = [content for content in contents if content.strip() == limit_text]
    stress_tasks = [task for task in session_tasks(api, stress) if task.get("capability") == "text-to-3d"]
    record(f"auto-approval: paid call {FAKE_TURN_LIMIT + 1} of one turn is refused with the Schema sentence",
           ok and len(submitted) == FAKE_TURN_LIMIT and len(refused) == 1 and len(stress_tasks) == FAKE_TURN_LIMIT
           and _auto_card(api, stress) is None,
           f"{why or 'turn finished'}, receipts={len(submitted)}, refusals={len(refused)}, "
           f"tasks={len(stress_tasks)}, pending={_auto_card(api, stress) is not None}")

def scenario_recharge_unconfirmed(api):
    """#1321: under auto, a 3D step whose creation the fake accepted (and billed) without an answer ends
    submission_unknown. The Agent's next step of the same kind waits on a card that says the charge is not
    confirmed; approving it, twice, submits one Task."""
    session = new_session(api)
    marker = '[[fake:tool:create_model_3d {"prompt":"%s"}]]'
    ok, why = _auto_turn(api, session, "make a cube " + marker % "a plain cube", creative_domain="3d", ai_model=TEXT_TO_3D)
    tasks = session_tasks(api, session)
    first = tasks[0] if len(tasks) == 1 else {}
    if first:
        first = wait_task(api, first["id"])
    failure = first.get("failure") or {}
    record("recharge-unconfirmed: a lost creation answer ends submission_unknown",
           ok and first.get("state") == "FAILED" and failure.get("class") == "submission_unknown",
           f"{why} {len(tasks)} tasks, state {first.get('state')}, class {failure.get('class')}")
    ok, why = _auto_turn(api, session, "try again " + marker % "a plain cube, again", creative_domain="3d", ai_model=TEXT_TO_3D)
    card = _auto_card(api, session) or {}
    record("recharge-unconfirmed: the repeat waits on a card that names the unconfirmed attempt, whatever the auto mode",
           ok and card.get("recharge_task_id") == first.get("id") and card.get("recharge_unconfirmed") is True
           and len(session_tasks(api, session)) == 1,
           f"{why} card {card.get('recharge_task_id')!r} unconfirmed={card.get('recharge_unconfirmed')!r}, {len(session_tasks(api, session))} tasks")
    if not card:
        return
    answers = [api.json("PUT", f"/api/v1/tasks/grants/{card['request_id']}", decision_body(api, "approve")) for _ in range(2)]
    ids = {body.get("task_id") for _status, body in answers if isinstance(body, dict) and body.get("task_id")}
    record("recharge-unconfirmed: approving the card twice submits one Task",
           len(ids) == 1 and len(session_tasks(api, session)) == 2,
           f"approve {[status for status, _body in answers]}, {len(session_tasks(api, session))} tasks in all")


def refetch_delivers(api, task, offerings, offering):
    """The free path after an expired URL: POST the Task's refetch, wait for the new
    Task and check it delivered the same files. Returns (ok, detail)."""
    status, body = api.json("POST", f"/api/v1/tasks/{task['id']}/refetch")
    new_id = body.get("task_id")
    if status not in (200, 201, 202) or not new_id:
        return False, f"refetch {status} {json.dumps(body, ensure_ascii=False)[:200]}"
    fresh = wait_task(api, new_id, seconds=120)
    if fresh.get("state") != "SUCCEEDED":
        return False, f"refetch task {fresh.get('state')} {json.dumps(fresh.get('failure'), ensure_ascii=False)}"
    problems, count = check_delivery(api, fresh, offering)
    return not problems, f"refetch task SUCCEEDED, {count} assets verified" if not problems else "; ".join(problems)


def _choice_cards(api, session):
    status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/choices")
    if status != 200:
        return []
    return body.get("choices") or body.get("items") or []


def _latest_prepared_input(work, stack, session):
    """The session's newest frozen prepared input, or an empty object."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        db.row_factory = sqlite3.Row
        row = db.execute("SELECT payload_json FROM generation_prepared_inputs "
                         "WHERE session_id=? ORDER BY rowid DESC LIMIT 1", (session,)).fetchone()
        db.close()
    except sqlite3.Error:
        return {}
    try:
        return json.loads(row["payload_json"]) if row and row["payload_json"] else {}
    except ValueError:
        return {}


def _image_message(api, session, content, domain="image", image_urls=None):
    """Send one turn with a fake-LLM tool marker; wait for its final reply."""
    before = assistant_reply_count(api, session)
    body = {"content": content, "creative_domain": domain}
    if image_urls:
        body["image_urls"] = image_urls
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    if status not in (200, 201, 202):
        return False
    end = time.time() + 45
    while time.time() < end:
        if assistant_reply_count(api, session) > before:
            return True
        time.sleep(0.5)
    return False


def _image_default_size_816(api, offerings, work):
    """#816: the GPT Image default size, checked on its own session before the #239 steps so an early
    return there does not skip it."""
    # #816: under the default auto approval, a GPT Image text-to-image that nobody gave a size (no panel
    # choice, no Agent size, no reference picture, no canvas) runs at the Schema's highest 1:1 size, 2880x2880,
    # and the fake draws exactly that picture. The Offering is pinned through the session's 2D lock so the
    # purpose profile does not pick another model; the quality default is untouched.
    gpt_session = new_session(api)
    gpt_offering = IMAGE_OFFERINGS["openai"][0]
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{gpt_session}/model2d", {"explicit_model_2d": gpt_offering})
    declared = next((parameter.get("default") for parameter in (offerings.get(gpt_offering) or {}).get("parameters") or []
                     if parameter.get("name") == "size"), None)
    check = "#816 GPT Image default size is the highest 1:1 size, drawn by the fake"
    before_tasks = {item.get("id") for item in session_tasks(api, gpt_session)}
    if status != 200 or not _image_message(api, gpt_session, "画一个红色方块 [[fake:tool:refine_image {\"prompt\":\"a plain red cube\"}]]"):
        record(check, False, f"model2d PUT {status} or the turn did not finish")
    else:
        task = {}
        deadline = time.time() + 90
        while time.time() < deadline:
            fresh = [item for item in session_tasks(api, gpt_session) if item.get("id") not in before_tasks]
            if fresh:
                task = wait_task(api, fresh[0]["id"], 120)
                break
            time.sleep(0.5)
        normalized = _latest_prepared_input(work, "main", gpt_session).get("normalized_input") or {}
        delivered = (0, 0)
        for asset in task.get("assets") or []:
            if asset.get("role") == "image":
                status, raw, _headers = api.call("GET", asset["url"])
                if status == 200 and raw[:8] == b"\x89PNG\r\n\x1a\n":
                    delivered = struct.unpack(">II", raw[16:24])
                break
        record(check,
               task.get("state") == "SUCCEEDED" and task.get("offering_id") == gpt_offering
               and declared == "2880x2880" and normalized.get("size") == "2880x2880"
               and normalized.get("quality") == "max" and delivered == (2880, 2880),
               f"offering={task.get('offering_id')} state={task.get('state')} declared={declared} "
               f"size={normalized.get('size')} quality={normalized.get('quality')} picture={delivered}")


def scenario_image_purpose(api, offerings, work):
    """#239: 2D purpose card, brief, purpose-driven model and parameters, the
    explicit 2D lock, and the 3D input checklist, all through the fake stack."""
    _image_default_size_816(api, offerings, work)
    session = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
    if status != 200:
        record("#239 auto approval", False, f"PUT {status}")
        return

    # (a) the 2D purpose card, still offered to a person who wants to choose
    # (#964): its options are exactly the declared image2d_usage profiles.
    card = '[[fake:tool:ask_choice {"kind":"image_usage_profile"}]]'
    if not _image_message(api, session, "画一张游戏角色立绘 " + card):
        record("#239 2D purpose card", False, "turn did not finish")
    else:
        cards = [item for item in _choice_cards(api, session) if item.get("kind") == "image_usage_profile"]
        _, schema = api.json("GET", "/api/v1/schema")
        schema = schema.get("schema", schema) if isinstance(schema, dict) else {}
        declared = [profile.get("id") for profile in
                    ((schema.get("chat") or {}).get("image2d_usage") or {}).get("profiles") or []]
        options = [option.get("id") for option in (cards[-1].get("options") or [])] if cards else []
        record("#239 2D purpose card", bool(cards) and options == declared,
               f"kind={cards[-1].get('kind') if cards else None} options={options} declared={declared}")

    # (b) the answer writes the 2D purpose into the brief.
    if not _image_message(api, session, "用途是角色立绘 [[fake:tool:update_production_brief "
                                        '{"image_use":"illustration","image_transparent":false}]]'):
        record("#239 2D brief write", False, "turn did not finish")
    else:
        status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/brief")
        brief = (body or {}).get("brief") or {}
        record("#239 2D brief write", status == 200 and brief.get("image_use") == "illustration",
               f"status={status} brief={brief}")

    # (c) refine_image follows the purpose: the recommended model and its
    # overrides are frozen into the input, and the result names model_choice.
    draw = ('[[fake:tool:refine_image {"prompt":"full-body cyberpunk female assassin, clean digital illustration, '
            'confident pose, transparent background, no text, no watermark"}]]')
    task = {}
    before_tasks = {item.get("id") for item in session_tasks(api, session)}
    if not _image_message(api, session, "开始画 " + draw):
        record("#239 2D purpose-driven generation", False, "turn did not finish")
    else:
        deadline = time.time() + 90
        while time.time() < deadline:
            fresh = [item for item in session_tasks(api, session) if item.get("id") not in before_tasks]
            if fresh:
                task = wait_task(api, fresh[0]["id"], 90)
                break
            time.sleep(0.5)
        task = task or {}
        prepared = _latest_prepared_input(work, "main", session)
        normalized = prepared.get("normalized_input") or {}
        used = task.get("offering_id")
        contents = _checkpoint_completed_contents(work, "main", session)
        reported = any('"model_choice"' in content and '"profile"' in content for content in contents)
        ok = (task.get("state") == "SUCCEEDED" and used == "gemini/gemini-nano-banana-3/text-to-image"
              and normalized.get("aspect_ratio") == "3:4" and normalized.get("image_size") == "4K"
              and (prepared.get("model_choice") or {}).get("source") == "profile"
              and (prepared.get("model_choice") or {}).get("profile") == "illustration"
              and reported)
        record("#239 2D purpose-driven generation", ok,
               f"offering={used} state={task.get('state')} aspect_ratio={normalized.get('aspect_ratio')} "
               f"model_choice={prepared.get('model_choice')} result_model_choice={reported}")

    # (c2) #282: the delivery checklist judges the picture against the purpose.
    # The 2D fakes draw the picture at the size the request names (I17), so this
    # Nano Banana 3 3:4 4K picture is 3504x4672 (the official table), far above the 1536 short edge of the
    # illustration purpose: short_edge must pass and no failed check may name a
    # stronger model. (Before I17 the fake picture was 64x64 and this step
    # asserted the failure; the failing path is now covered by the unit tests of
    # internal/chat/imagereview, which use their own small pictures.)
    handles = image_handles(api, session)
    if not handles:
        record("#282 delivery checklist judges the purpose", False, "no generated image handle")
    else:
        handle = handles[-1]
        inspect = '[[fake:tool:inspect_image {"image":"' + handle + '"}]]'
        if not _image_message(api, session, "交付前检查 " + inspect):
            record("#282 delivery checklist judges the purpose", False, "turn did not finish")
        else:
            summaries = _image_self_check_summaries(api, session)
            summary = next((item for item in reversed(summaries) if item.get("handle") == handle), None) or {}
            failed = [item.get("check") for item in summary.get("failed_checks") or []]
            contents = _checkpoint_completed_contents(work, "main", session)
            named = any('"check":"short_edge"' in content and "Nano Banana 3" in content
                        and '"purpose":"illustration"' in content for content in contents)
            record("#282 delivery checklist judges the purpose", "short_edge" not in failed and not named,
                   f"handle={handle} failed={failed} short_edge_failure_named={named} summary={summary}")

    # (d) the explicit 2D lock wins: a different named model is refused before
    # submission, and a later call without a model runs the locked one.
    lock = api.json("PUT", f"/api/v1/chat/sessions/{session}/model2d", {"explicit_model_2d": "nano-banana-3"})
    record("#239 2D lock writes", lock[0] == 200 and "nano-banana-3" in json.dumps(lock[1]),
           f"status={lock[0]} body={lock[1]}")
    before_tasks = {item.get("id") for item in session_tasks(api, session)}
    conflict = ('[[fake:tool:refine_image {"model":"gemini-nano-banana-3","prompt":"a red cube"}]]')
    _image_message(api, session, "用另一个模型画 " + conflict)
    no_task = {item.get("id") for item in session_tasks(api, session)} == before_tasks
    contents = _checkpoint_completed_contents(work, "main", session)
    refused = any("与用户在本会话明确选定的模型" in content for content in contents)
    record("#239 shared model conflict is not silently overridden", no_task and refused,
           f"new_tasks={len({item.get('id') for item in session_tasks(api, session)} - before_tasks)} refusal={refused}")
    locked = ('[[fake:tool:refine_image {"prompt":"a red cube"}]]')
    before_tasks = {item.get("id") for item in session_tasks(api, session)}
    if not _image_message(api, session, "按锁定的模型画 " + locked):
        record("#239 locked 2D model runs", False, "turn did not finish")
    else:
        task = {}
        deadline = time.time() + 90
        while time.time() < deadline:
            fresh = [item for item in session_tasks(api, session) if item.get("id") not in before_tasks]
            if fresh:
                task = wait_task(api, fresh[0]["id"], 90)
                break
            time.sleep(0.5)
        record("#239 locked 2D model runs", task.get("offering_id") == "meshy/nano-banana-3/text-to-image",
               f"offering={task.get('offering_id')} state={task.get('state')}")

    # (e) a single-subject, solid-background picture passes the 3d_input
    # checklist through inspect_image.
    white, red = (250, 250, 250), (200, 30, 30)
    status, uploaded = api.upload("/api/v1/assets", "file", "3d-input.png",
                                  make_picture(128, 128, white, [((40, 32, 88, 96), red)]), "image/png")
    asset_id = uploaded.get("id") if status in (200, 201) else None
    if not asset_id:
        record("#239 3D input picture upload", False, f"HTTP {status}")
        return
    picture_url = uploaded.get("url") or f"/api/v1/assets/{asset_id}"
    _image_message(api, session, "这张图作为 3D 输入素材", image_urls=[picture_url])
    handle = ""
    status, body = api.json("GET", f"/api/chat/sessions/{session}/messages")
    for message in (body if isinstance(body, list) else body.get("messages", [])):
        for attachment in message.get("attachments") or []:
            if attachment.get("kind") == "image" and attachment.get("handle"):
                handle = attachment["handle"]
    if not handle:
        record("#239 3D input picture handle", False, "no image handle")
        return
    inspect = '[[fake:tool:inspect_image {"image":"' + handle + '","checklist":"3d_input"}]]'
    if not _image_message(api, session, "检查 3D 输入 " + inspect):
        record("#239 3D input checklist", False, "turn did not finish")
        return
    summaries = _image_self_check_summaries(api, session)
    summary = next((item for item in reversed(summaries) if item.get("handle") == handle), None)
    failed = (summary or {}).get("checks", {}).get("failed")
    record("#239 3D input checklist", summary is not None and failed == 0,
           f"handle={handle} failed={failed} summary={summary}")

    # (f) without image_use the default 2D purpose applies: an empty brief still
    # gets the default recommendation and its frame override (#239 review).
    default_session = new_session(api)
    api.json("PUT", f"/api/v1/chat/sessions/{default_session}/approval", {"approvalMode": "auto"})
    default_draw = ('[[fake:tool:refine_image {"prompt":"a lone lighthouse on a cliff at dusk, '
                    'clean digital concept art, no text, no watermark"}]]')
    before_tasks = {item.get("id") for item in session_tasks(api, default_session)}
    if not _image_message(api, default_session, "随便画一张概念图 " + default_draw):
        record("#239 default 2D purpose applies", False, "turn did not finish")
    else:
        task = {}
        deadline = time.time() + 90
        while time.time() < deadline:
            fresh = [item for item in session_tasks(api, default_session) if item.get("id") not in before_tasks]
            if fresh:
                task = wait_task(api, fresh[0]["id"], 90)
                break
            time.sleep(0.5)
        task = task or {}
        prepared = _latest_prepared_input(work, "main", default_session)
        normalized = prepared.get("normalized_input") or {}
        model_choice = prepared.get("model_choice") or {}
        ok = (task.get("state") == "SUCCEEDED"
              and task.get("offering_id") == "gemini/gemini-nano-banana-3/text-to-image"
              and normalized.get("aspect_ratio") == "16:9"
              and model_choice.get("source") == "profile"
              and model_choice.get("profile") == "concept_art")
        record("#239 default 2D purpose applies", ok,
               f"offering={task.get('offering_id')} state={task.get('state')} "
               f"aspect_ratio={normalized.get('aspect_ratio')} model_choice={model_choice}")


# ---- #374: the direction card (kind next_step) under a fixed function ----

# The function the scenario fixes. UV unwrap has one available service in the shipped Catalog and takes no parameter
# besides its source model, so the Harness panel adopts that service by itself (harnessAutoSelectOffering) and saves
# no fixed or fillable parameter. With no source model in the session the harness reports needs_input and the
# function's own tool stays hidden: the scenario needs the tool set a fixed function leaves, not a runnable step.
NEXT_STEP_OPERATION = "uv-unwrap"
# A free session write that belongs to no function and is not among chat.harness.base_tools. Its effect is one GET
# away, so it shows whether the Agent was offered the tool without a Task, an approval or a charge in the way.
NEXT_STEP_BRIEF_CALL = '[[fake:tool:update_production_brief {"purpose":"game_prop"}]]'
NEXT_STEP_BRIEF_REQUEST = "这个模型是游戏道具，把用途记进简报 "


def _harness_source_role(parameter):
    """sourceParameterRole of src/lib/workspace/processing-source.ts: which source a parameter takes, or None."""
    semantic = parameter.get("semantic")
    if semantic:
        return {"source-task": "task", "source-asset": "asset", "source-url": "url"}.get(semantic)
    name, kind = parameter.get("name"), parameter.get("type")
    if (name, kind) == ("source_task", "task"):
        return "task"
    if (name, kind) == ("source_asset", "asset") or name == "source_assets":
        return "asset"
    if (name, kind) == ("source_url", "text"):
        return "url"
    return None


def _harness_pin_selection(saved, declaration, operation, offering):
    """The selection the Harness panel saves when the person picks `operation` and its only available service:
    harnessOperationSelection (the first explicit goal adopts the Schema's allowed-operation defaults), then
    harnessOfferingSelection and harnessSelectionInput (src/components/workspace/harness-panel.tsx). The default
    source is the Agent's own choice among the session's models (harnessDefaultModelSources). Only valid for an
    offering that takes no parameter besides its source, which the caller checks."""
    started = bool(saved.get("operation_id")) or bool(saved.get("enabled_operations"))
    enabled = saved.get("enabled_operations") if started else declaration.get("default_enabled_operations")
    agent_source = (declaration.get("default_task_source_mode") == "agent"
                    and any(mode.get("id") == "agent" for mode in declaration.get("task_source_modes") or [])
                    and any(_harness_source_role(parameter) in ("task", "asset") for parameter in offering.get("parameters") or []))
    pinned = dict(saved)
    pinned.update({
        "operation_id": operation["id"], "enabled_operations": sorted(set(enabled or []) | {operation["id"]}),
        "allow_prerequisites": (saved.get("allow_prerequisites") if saved.get("operation_id")
                                else declaration.get("default_allow_prerequisites")),
        "offering_id": offering["id"], "offering_revision": offering["revision"],
        "sources": [{"kind": "task_asset", "selection_mode": "agent", "parameter": "*"}] if agent_source else [],
        "fixed_parameters": {}, "fillable_parameters": []})
    return pinned


def _harness_clear_selection(saved):
    """harnessClearSelection: the saved selection without its operation, service, sources and parameters. The
    enabled operations stay exactly as saved, so clearing changes nothing else."""
    cleared = {key: value for key, value in saved.items() if key not in ("operation_id", "offering_id", "offering_revision")}
    cleared.update({"enabled_operations": list(saved.get("enabled_operations") or []), "sources": [],
                    "fixed_parameters": {}, "fillable_parameters": []})
    return cleared


def _session_brief(api, session):
    """The session's production brief, or None when it cannot be read."""
    status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/brief")
    return ((body or {}).get("brief") or {}) if status == 200 else None


def _session_tool_names(api, session):
    """Every tool the session's assistant messages called, oldest first (the browser's tool-call list)."""
    messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
    messages = messages if isinstance(messages, list) else messages.get("messages", [])
    names = []
    for message in messages:
        raw = message.get("toolCalls")
        try:
            calls = (json.loads(raw) if isinstance(raw, str) else raw) or []
        except ValueError:
            continue
        names.extend(call.get("name") for call in calls if isinstance(call, dict))
    return names


def _next_step_turn(api, session, content, domain="3d", seconds=60, **fields):
    """One chat turn whose fake LLM answer is the tool call embedded in content; retries while another turn still
    owns the session and waits for this turn's reply. Returns (finished, why)."""
    before = assistant_reply_count(api, session)
    status, _ = _send_chat(api, session, {"content": content, "creative_domain": domain, **fields})
    if status not in (200, 201, 202):
        return False, f"send {status}"
    end = time.time() + seconds
    while time.time() < end:
        if assistant_reply_count(api, session) > before:
            return True, ""
        time.sleep(0.4)
    return False, f"no reply within {seconds}s"


def scenario_style_skill(work, api):
    """#620: which models can apply a style Skill is read from the Schema (the Offerings that declare the Skill
    feature), not learnt by submitting. list_offerings marks them, use_skill on a personal style Skill names them,
    and a refine_image that passes the Skill on a model without the feature is refused with the same list and
    creates no Task. Fake LLM tool markers only; nothing is charged."""
    base = "/api/v1/chat/skills/personal"
    status, body = api.json("POST", base, {"name": "骑砍图标", "prompt": "骑砍风格的物品图标，金属与皮革质感。", "slug": "mb-icon-style",
                                           "description": "骑砍风格物品图标：画游戏物品图标时使用。", "apply": "generation-prompt",
                                           "recommended_size": "2048x2048"})
    skill = (body or {}).get("skill") or {}
    record("#620 style-skill: a personal style Skill is saved", status == 201 and skill.get("slug") == "mb-icon-style",
           f"status={status} body={body}")
    if not skill.get("id"):
        return
    supported = IMAGE_OFFERINGS["openai"][0]
    other = IMAGE_OFFERINGS["jimeng"][0]
    session = new_session(api)
    marks, model_id = {}, ""
    if not _image_message(api, session, '看看文生图模型 [[fake:tool:list_offerings {"capability":"text-to-image"}]]'):
        record("#620 style-skill: list_offerings marks the style Skill offerings", False, "turn did not finish")
    else:
        for result in _tool_results(work, "main", session, "list_offerings"):
            for capability in result.get("capabilities") or []:
                for offering in capability.get("offerings") or []:
                    marks[offering.get("offering_id")] = bool(offering.get("style_skill"))
                    if offering.get("offering_id") == supported:
                        model_id = offering.get("model_id") or ""
        record("#620 style-skill: list_offerings marks the style Skill offerings",
               marks.get(supported) is True and marks.get(other) is False and bool(model_id), f"marks={marks} model_id={model_id!r}")
    if not _image_message(api, session, '骑砍风格背包道具图标 [[fake:tool:use_skill {"name":"mb-icon-style"}]]'):
        record("#620 style-skill: use_skill names the models that apply it", False, "turn did not finish")
        return
    instructions = [str(result.get("instructions") or "") for result in _tool_results(work, "main", session, "use_skill")]
    record("#620 style-skill: use_skill names the models that apply it",
           bool(model_id) and any("能套用画风 Skill 的模型只有" in text and model_id in text for text in instructions),
           f"model_id={model_id!r} instructions={[text[-120:] for text in instructions]}")
    # #621: a Skill the Agent read on its own is "本轮使用", not the person's pick, and a Chinese turn carries
    # the rule that English tool results do not change the reply language.
    notes = [str(result.get("note") or "") for result in _tool_results(work, "main", session, "use_skill")]
    record("#621 style-skill: use_skill notes a Skill the Agent read itself as used this turn",
           any("本轮使用" in note and "你选的" in note for note in notes), f"notes={notes}")
    rule = "工具结果是英文也不改"
    chinese = new_session(api)
    if not _visual_anchor_turn(api, chinese, f"同一套背包图标再画一个 [[fake:system-contains {rule}]]"):
        record("#621 style-skill: a Chinese turn carries the reply language rule", False, "turn did not finish")
    else:
        reply = str((_quality_final_reply(_quality_messages(api, chinese)) or {}).get("content") or "")
        record("#621 style-skill: a Chinese turn carries the reply language rule", f"present: {rule}" in reply, f"reply={reply[:120]!r}")
    before = len(session_tasks(api, session))
    call = json.dumps({"prompt": "A Norman nasal helmet icon", "skill": "mb-icon-style", "model": other})
    if not _image_message(api, session, f"诺曼护鼻盔 [[fake:tool:refine_image {call}]]"):
        record("#620 style-skill: another model is refused with the models that apply it", False, "turn did not finish")
        return
    receipts = _tool_message_contents(work, "main", session, "refine_image")
    record("#620 style-skill: another model is refused with the models that apply it",
           bool(model_id) and any("不支持画风 Skill" in text and model_id in text for text in receipts)
           and len(session_tasks(api, session)) == before,
           f"tasks {before}->{len(session_tasks(api, session))} receipts={[text[:160] for text in receipts]}")
    api.json("DELETE", base + "/" + skill["id"])


def scenario_skill_draft(api):
    """#548: a personal Skill drafted from a name and a requirement. The draft route runs one call on the default
    chat model (the fake OpenAI-compatible LLM answers the authoring template's delimiters with a draft object)
    and saves nothing; the creation route saves the reviewed draft, PATCH changes one field at a time, and the
    Skill catalog lists the slug and the description. No real upstream is involved."""
    base = "/api/v1/chat/skills/personal"
    status, listed = api.json("GET", base)
    before = len((listed or {}).get("skills") or [])
    status, body = api.json("POST", base + "/draft", {"name": "水彩角色", "requirement": "角色设定图一律用柔和水彩、浅色背景。"})
    draft = (body or {}).get("draft") or {}
    record("#548 skill-draft: the draft route answers the fake model's draft", status == 200
           and draft.get("slug") == "fake-skill-draft" and draft.get("apply") == "instruction"
           and draft.get("description") and "柔和水彩" in (draft.get("prompt") or ""), f"status={status} draft={draft}")
    status, listed = api.json("GET", base)
    record("#548 skill-draft: drafting saves nothing", status == 200 and len(listed.get("skills") or []) == before,
           f"status={status} skills={len(listed.get('skills') or [])} before={before}")
    status, body = api.json("POST", base + "/draft", {"name": "水彩", "requirement": '用水彩 [[fake:skill-draft {"slug":"Bad Slug"}]]'})
    record("#548 skill-draft: an invalid model slug is dropped, not refused",
           status == 200 and ((body or {}).get("draft") or {}).get("slug") == "", f"status={status} body={body}")
    status, body = api.json("POST", base + "/draft", {"name": "水彩", "requirement": '用水彩 [[fake:skill-draft {"prompt":""}]]'})
    record("#548 skill-draft: an unusable draft is one readable failure", status == 502 and (body or {}).get("detail"),
           f"status={status} body={body}")
    # #619: a draft opened from a session runs on that session's chat model, and a used-up quota on it is the
    # Schema's own answer (503 with its code), not the generic 502.
    session = new_session(api)
    status, body = api.json("POST", base + "/draft", {"name": "水彩", "requirement": "用水彩", "session_id": session})
    record("#619 skill-draft: a draft opened from a session drafts on that session's model", status == 200
           and ((body or {}).get("draft") or {}).get("slug") == "fake-skill-draft", f"status={status} body={body}")
    status, body = api.json("POST", base + "/draft", {"name": "水彩", "requirement": "用水彩", "session_id": "session-not-mine"})
    record("#619 skill-draft: another owner's session is not found", status == 404 and (body or {}).get("code") == "session_not_found",
           f"status={status} body={body}")
    status, body = api.json("POST", base + "/draft", {"name": "水彩", "requirement": "用水彩 [[fake:quota:insufficient_quota]]", "session_id": session})
    record("#619 skill-draft: a used-up chat model quota is the Schema's answer, not a 502", status == 503
           and (body or {}).get("code") == "skill_draft_quota_exhausted" and (body or {}).get("detail"), f"status={status} body={body}")
    status, body = api.json("POST", base, {"name": "水彩角色", "prompt": draft.get("prompt") or "柔和水彩。", "slug": draft.get("slug") or "",
                                           "description": draft.get("description") or "画角色时使用。", "apply": draft.get("apply") or "instruction",
                                           "recommended_size": "2048x2048"})
    skill = (body or {}).get("skill") or {}
    record("#548 skill-draft: the reviewed draft saves through the creation route", status == 201 and skill.get("slug") == "fake-skill-draft",
           f"status={status} skill={skill}")
    if not skill.get("id"):
        return
    item = base + "/" + skill["id"]
    status, body = api.json("PATCH", item, {"description": "画角色设定图时使用。"})
    patched = (body or {}).get("skill") or {}
    record("#548 skill-draft: PATCH changes only the description", status == 200 and patched.get("description") == "画角色设定图时使用。"
           and patched.get("prompt") == skill.get("prompt") and patched.get("slug") == skill.get("slug"), f"status={status} skill={patched}")
    status, body = api.json("PATCH", item, {"slug": "Bad Slug"})
    record("#548 skill-draft: an invalid slug is refused by field", status == 400 and (body or {}).get("code") == "invalid_personal_skill_slug",
           f"status={status} body={body}")
    status, catalog = api.json("GET", "/api/v1/chat/skills")
    listed = next((item for item in (catalog or {}).get("skills") or [] if item.get("id") == skill["id"]), {})
    record("#548 skill-draft: the Skill catalog lists slug and description", listed.get("slug") == "fake-skill-draft"
           and listed.get("description") == "画角色设定图时使用。" and listed.get("description_derived") is False, f"listed={listed}")
    status, _raw, _headers = api.call("DELETE", item)
    status_list, catalog = api.json("GET", "/api/v1/chat/skills")
    record("#548 skill-draft: a deleted Skill leaves the catalog", status == 204
           and all(entry.get("id") != skill["id"] for entry in (catalog or {}).get("skills") or []), f"delete={status} list={status_list}")


def scenario_next_step(api):
    """#374: the direction card under a fixed function. A fixed function leaves the Agent its own tool and the
    base tools (chat.harness.base_tools, ask_choice among them). The Agent opens a next_step card whose first
    option clears the function selection; the page saves that selection first, with the latest revision and
    every other setting as saved, and sends the answer after it. Until then a tool outside the function is not
    offered; once the selection is clear the same call runs. The Agent here is the fake OpenAI-compatible LLM,
    so every call is a [[fake:tool:...]] marker, and no real upstream is involved."""
    session = new_session(api)
    harness = f"/api/v1/chat/sessions/{session}/harness"
    status, schema = api.json("GET", "/api/v1/schema")
    schema = schema.get("schema", schema) if status == 200 and isinstance(schema, dict) else {}
    declaration = (schema.get("chat") or {}).get("harness") or {}
    messages = (schema.get("content") or {}).get("messages") or {}

    # (1) fix the function the way the Harness panel does: the operation and its only available service, the
    # Agent's own choice of source model, the allowed operations the Schema defaults to.
    operation = next((item for item in declaration.get("operations") or [] if item.get("id") == NEXT_STEP_OPERATION), {})
    listed = api.json("GET", "/api/v1/offerings?capability=" + urllib.parse.quote(operation.get("capability") or "-"))[1]
    services = [item for item in (listed or {}).get("offerings") or []
                if item.get("available") and item.get("capability") == operation.get("capability")
                and (not operation.get("model_ids") or item.get("model_id") in operation["model_ids"])]
    extra = [parameter.get("name") for parameter in (services[0].get("parameters") or []) if _harness_source_role(parameter) is None] if services else []
    if not operation or operation.get("unavailable_reason") or len(services) != 1 or extra:
        record("#374 next-step: the function is fixed through the session harness", False,
               f"operation={operation.get('id')} unavailable_reason={operation.get('unavailable_reason')} "
               f"available services={[item.get('id') for item in services]} parameters besides the source={extra}: "
               f"the scenario needs a declared, available function with exactly one service and no other parameter")
        return
    status, view = api.json("GET", harness)
    saved = view.get("selection") or {}
    status_put, put = api.json("PUT", harness, {
        "expected_revision": saved.get("revision", -1),
        "selection": _harness_pin_selection(saved, declaration, operation, services[0])})
    pinned = put.get("selection") or {}
    ok = (status == 200 and status_put == 200 and pinned.get("operation_id") == operation["id"]
          and pinned.get("offering_id") == services[0]["id"] and pinned.get("revision") == saved.get("revision", -1) + 1)
    record("#374 next-step: the function is fixed through the session harness", ok,
           f"GET {status}, PUT {status_put}, operation={pinned.get('operation_id')} service={pinned.get('offering_id')} "
           f"sources={pinned.get('sources')} revision {saved.get('revision')} -> {pinned.get('revision')} "
           f"status={put.get('status')} enabled={pinned.get('enabled_operations')}")
    if not ok:
        return

    # (2) under the fixed function the Agent can still open the direction card.
    card_arguments = {
        "kind": "next_step", "recommended": "clear_selection",
        "options": [
            {"id": "clear_selection", "label": "清空功能选择", "action": {"type": "clear_operation"},
             "description": "回到自由模式，所有工具重新可用，再按你的需求继续。"},
            {"id": "stay_in_function", "label": "保持当前功能", "description": "继续只做当前固定的功能。"}]}
    marker = "[[fake:tool:ask_choice " + json.dumps(card_arguments, ensure_ascii=False) + "]]"
    finished, why = _next_step_turn(api, session, "先画一张角色立绘，再给它建模 " + marker)
    cards = [item for item in _choice_cards(api, session) if item.get("kind") == "next_step"]
    card = cards[0] if cards else {}
    options = card.get("options") or []
    first_action = (options[0].get("action") if options else None) or {}
    still_fixed = ((api.json("GET", harness)[1].get("selection") or {}).get("operation_id") == operation["id"])
    ok = (finished and len(cards) == 1 and card.get("state") == "pending" and len(options) == 2
          and first_action == {"type": "clear_operation"} and not options[1].get("action") and still_fixed)
    record("#374 next-step: ask_choice opens the direction card under the fixed function", ok,
           f"turn finished={finished} {why}; cards={len(cards)} state={card.get('state')} tool={card.get('tool')!r} "
           f"options={[(option.get('id'), option.get('action')) for option in options]} still fixed={still_fixed}")
    if not ok:
        return

    # (3) a tool outside the fixed function is not offered: the same marker writes nothing.
    brief_before, called_before = _session_brief(api, session), _session_tool_names(api, session)
    finished, why = _next_step_turn(api, session, NEXT_STEP_BRIEF_REQUEST + NEXT_STEP_BRIEF_CALL)
    brief_fixed, called_fixed = _session_brief(api, session), _session_tool_names(api, session)
    # Not even attempted: the fake LLM only calls a tool the request offers, so a refused call would show up in
    # the tool-call list; the empty brief alone would not tell "not offered" from "offered and refused".
    ok = finished and brief_before == {} and brief_fixed == {} and called_fixed == called_before
    record("#374 next-step: a tool outside the fixed function is not offered and writes nothing", ok,
           f"turn finished={finished} {why}; brief before={brief_before} after the call={brief_fixed}; "
           f"tools called before={called_before} after={called_fixed}")

    # (4) the page's order: clear the selection with the latest revision, then answer the card.
    view = api.json("GET", harness)[1]
    saved = view.get("selection") or {}
    status_put, _ = api.json("PUT", harness, {"expected_revision": saved.get("revision", -1),
                                              "selection": _harness_clear_selection(saved)})
    view = api.json("GET", harness)[1]
    after = view.get("selection") or {}
    ok = (status_put == 200 and not after.get("operation_id") and not after.get("offering_id")
          and not after.get("offering_revision") and not after.get("sources") and not after.get("fixed_parameters")
          and not after.get("fillable_parameters") and after.get("enabled_operations") == saved.get("enabled_operations")
          and after.get("revision") == saved.get("revision", -1) + 1 and view.get("status") == "free")
    record("#374 next-step: clearing the selection keeps the enabled operations", ok,
           f"PUT {status_put}, operation={after.get('operation_id')!r} service={after.get('offering_id')!r} "
           f"sources={after.get('sources')} revision {saved.get('revision')} -> {after.get('revision')} status={view.get('status')} "
           f"enabled before={saved.get('enabled_operations')} after={after.get('enabled_operations')} "
           f"allow_prerequisites {saved.get('allow_prerequisites')} -> {after.get('allow_prerequisites')}")
    if not ok:
        return
    # #645: the unrelated message of step (3) ended a turn that did not answer the card, so the card is superseded
    # and can no longer be answered; the page does not show it either. A new card is opened to answer.
    old_card = next((item for item in _choice_cards(api, session) if item.get("id") == card["id"]), {})
    record("#645 next-step: an unrelated new message supersedes the pending card", old_card.get("state") == "superseded",
           f"state={old_card.get('state')}")
    finished, why = _next_step_turn(api, session, "再给我一个方向 " + marker)
    fresh = [item for item in _choice_cards(api, session) if item.get("kind") == "next_step" and item.get("state") == "pending"]
    if not (finished and fresh):
        record("#374 next-step: a fresh card is open to answer", False, f"turn finished={finished} {why}; pending={len(fresh)}")
        return
    card = fresh[-1]
    options = card.get("options") or []
    pick = options[0]
    template = messages.get("ui.chat.choice.answer_text") or "选择：{title}"
    finished, why = _next_step_turn(api, session, template.replace("{title}", pick.get("label") or pick["id"]),
                                    choiceAnswer={"choice_id": card["id"], "option_id": pick["id"]})
    answered = next((item for item in _choice_cards(api, session) if item.get("id") == card["id"]), {})
    answer = answered.get("answer") or {}
    # The Agent reads the chosen direction as the card kind's answer text, appended to the person's message.
    told = last_request_with(lambda texts: bool(texts) and texts[-1].get("role") == "user"
                             and "[Direction card answer]" in (texts[-1].get("text") or "")) is not None
    ok = (finished and answered.get("state") == "answered" and answer.get("option_id") == pick["id"]
          and answer.get("use_default") is False and answer.get("source") == "card" and told)
    record("#374 next-step: the answer marks the card answered and reaches the Agent", ok,
           f"turn finished={finished} {why}; state={answered.get('state')} answer={answer} direction text sent to the LLM={told}")

    # (5) with the selection clear the same call runs. The fresh card's turn above called ask_choice again, so the
    # baseline of the tools already called is read now.
    called_fixed = _session_tool_names(api, session)
    finished, why = _next_step_turn(api, session, NEXT_STEP_BRIEF_REQUEST + NEXT_STEP_BRIEF_CALL)
    brief_free, called_free = _session_brief(api, session), _session_tool_names(api, session)
    ok = (finished and called_free[len(called_fixed):] == ["update_production_brief"]
          and (brief_free or {}).get("purpose") == "game_prop")
    record("#374 next-step: the same call runs once the selection is cleared", ok,
           f"turn finished={finished} {why}; brief under the fixed function={brief_fixed} now={brief_free}; "
           f"new tool calls={called_free[len(called_fixed):]}")


# ---- #1154: the 2D element-parts chain of #1149 on the fake ----

# The Offering the parts are drawn on (the craft brief names Nano Banana 3 first) and the part pictures' side. The
# fake draws Nano Banana 3 at the official pixel table of the request's aspect_ratio and image_size, not at the
# size of the reference picture, so the scenario asks for 1:1 at 1K (1024x1024, a documented cell) the way the
# craft says to follow the source's ratio (set_params), and a 1024x1024 source then meets a part of its own size.
PARTS_OFFERING = IMAGE_OFFERINGS["gemini-native"][1]
PARTS_MODEL_ID = "gemini-nano-banana-3"
PARTS_SIDE = 1024
PARTS_2K = (2048, 2048)  # the official 1:1 2K cell, the Schema's default for a transparent picture (#1315)
PARTS_NAMES = ("head and hair", "torso and outfit", "weapon", "cape")
PARTS_CAPABILITIES = ("image-to-image", "background-removal")
PARTS_CARD = {
    "kind": "next_step",
    "options": [
        {"id": "parts2d", "label": "2D 元素拆件", "description": "先分析部件并列出清单，这一步不出图、不花钱。"},
        {"id": "parts3d", "label": "用 3D 做部件", "description": "先把这张图转成一个整体 3D 模型，拆成部件是之后的一步。",
         "step": {"tool": "create_model_3d_from_image", "capability": "image-to-3d"}}]}


def picture_size(data):
    """(width, height) of a PNG or a JPEG from its header, or None for anything else."""
    if data[:8] == b"\x89PNG\r\n\x1a\n" and len(data) >= 24:
        return struct.unpack(">II", data[16:24])
    if data[:2] == b"\xff\xd8":
        position = 2
        while position + 9 < len(data):
            if data[position] != 0xFF:
                return None
            marker = data[position + 1]
            if marker == 0xFF:  # a fill byte before the marker
                position += 1
                continue
            if marker in (0xD8, 0x01) or 0xD0 <= marker <= 0xD7:
                position += 2
                continue
            length = struct.unpack(">H", data[position + 2:position + 4])[0]
            if 0xC0 <= marker <= 0xCF and marker not in (0xC4, 0xC8, 0xCC):
                height, width = struct.unpack(">HH", data[position + 5:position + 9])
                return width, height
            position += 2 + length
    return None


def png_chunks(data):
    """(type, body) of every chunk of a PNG, in order; ValueError when the bytes are no PNG."""
    if data[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("not a PNG: the signature is wrong")
    position, chunks = 8, []
    while position + 8 <= len(data):
        length, kind = struct.unpack(">I4s", data[position:position + 8])
        chunks.append((kind, data[position + 8:position + 8 + length]))
        position += 12 + length
        if kind == b"IEND":
            break
    return chunks


def png_unfilter(raw, height, stride, bpp):
    """The scanlines of a non-interlaced PNG after the five row filters are undone."""
    rows, previous, position = [], bytearray(stride), 0
    for _ in range(height):
        kind = raw[position]
        line = bytearray(raw[position + 1:position + 1 + stride])
        position += 1 + stride
        if kind == 1:
            for index in range(bpp, stride):
                line[index] = (line[index] + line[index - bpp]) & 255
        elif kind == 2:
            for index in range(stride):
                line[index] = (line[index] + previous[index]) & 255
        elif kind == 3:
            for index in range(stride):
                left = line[index - bpp] if index >= bpp else 0
                line[index] = (line[index] + ((left + previous[index]) >> 1)) & 255
        elif kind == 4:
            for index in range(stride):
                left = line[index - bpp] if index >= bpp else 0
                up = previous[index]
                corner = previous[index - bpp] if index >= bpp else 0
                estimate = left + up - corner
                distances = (abs(estimate - left), abs(estimate - up), abs(estimate - corner))
                best = distances.index(min(distances))
                line[index] = (line[index] + (left, up, corner)[best]) & 255
        elif kind != 0:
            raise ValueError(f"unknown PNG row filter {kind}")
        rows.append(line)
        previous = line
    return rows


def png_transparency(data):
    """What a PNG says about transparency, read from its own bytes: colour type, size, whether a tRNS chunk is
    present, and the smallest and largest alpha over every pixel (None, None when the picture has none: an
    opaque colour type without tRNS). Handles the 8-bit, non-interlaced forms the matting fake and the real
    service write (grayscale, RGB, palette, grayscale-alpha, RGBA, with or without tRNS); ValueError otherwise."""
    chunks = png_chunks(data)
    header = next((body for kind, body in chunks if kind == b"IHDR"), b"")
    if len(header) != 13:
        raise ValueError("no IHDR")
    width, height, depth, colour, _compression, _filter, interlace = struct.unpack(">IIBBBBB", header)
    result = {"width": width, "height": height, "colour_type": colour, "bit_depth": depth,
              "trns": any(kind == b"tRNS" for kind, _ in chunks), "alpha_min": None, "alpha_max": None}
    if depth != 8 or interlace != 0 or colour not in (0, 2, 3, 4, 6):
        raise ValueError(f"unsupported PNG form: colour type {colour}, depth {depth}, interlace {interlace}")
    channels = {0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[colour]
    stride = width * channels
    raw = zlib.decompress(b"".join(body for kind, body in chunks if kind == b"IDAT"))
    if len(raw) != height * (stride + 1):
        raise ValueError(f"the pixel data is {len(raw)} bytes, want {height * (stride + 1)}")
    rows = png_unfilter(raw, height, stride, channels)
    trns = next((body for kind, body in chunks if kind == b"tRNS"), None)
    low, high = 256, -1
    for line in rows:
        if colour == 6:
            alphas = line[3::4]
        elif colour == 4:
            alphas = line[1::2]
        elif colour == 3 and trns is not None:
            table = bytes(trns) + b"\xff" * (256 - len(trns))
            alphas = line.translate(table)
        elif colour == 0 and trns is not None and len(trns) >= 2:
            key = trns[1]
            alphas = bytes(0 if value == key else 255 for value in line)
        elif colour == 2 and trns is not None and len(trns) >= 6:
            key = (trns[1], trns[3], trns[5])
            alphas = bytes(0 if (line[index], line[index + 1], line[index + 2]) == key else 255
                           for index in range(0, stride, 3))
        else:
            alphas = None
        if alphas:
            low, high = min(low, min(alphas)), max(high, max(alphas))
    if high >= 0:
        result["alpha_min"], result["alpha_max"] = low, high
    return result


def transparent_delivery_problems(label, data, want_size):
    """What is wrong with a picture delivered as a transparent cut-out, empty when it is right: the PNG
    signature, a colour type with an alpha channel (6 RGBA or 4 grayscale-alpha) or a tRNS chunk, some pixels
    transparent (smallest alpha below 255) and some solid (largest alpha 255), and the size of the picture it was
    cut from."""
    if data[:8] != b"\x89PNG\r\n\x1a\n":
        return [f"{label}: not a PNG (starts with {data[:4]!r})"]
    try:
        facts = png_transparency(data)
    except (ValueError, zlib.error, struct.error) as error:
        return [f"{label}: the PNG cannot be read: {error}"]
    problems = []
    if facts["colour_type"] not in (4, 6) and not facts["trns"]:
        problems.append(f"{label}: colour type {facts['colour_type']} without tRNS has no transparency")
    if facts["alpha_min"] is None or facts["alpha_min"] >= 255:
        problems.append(f"{label}: no pixel is transparent (smallest alpha {facts['alpha_min']})")
    if facts["alpha_max"] != 255:
        problems.append(f"{label}: no pixel is solid (largest alpha {facts['alpha_max']})")
    if (facts["width"], facts["height"]) != tuple(want_size):
        problems.append(f"{label}: size {facts['width']}x{facts['height']}, want {want_size[0]}x{want_size[1]}")
    return problems


def _chat_handles_by_asset(api, session):
    """{asset id: handle} of every picture the session's messages carry, uploaded or generated."""
    messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
    messages = messages if isinstance(messages, list) else messages.get("messages", [])
    return {attachment["assetId"]: attachment["handle"] for message in messages
            for attachment in message.get("attachments") or []
            if attachment.get("kind") == "image" and attachment.get("assetId") and attachment.get("handle")}


def _asset_id_of(asset):
    return str(asset.get("id") or asset.get("asset_id") or asset.get("url", "").rstrip("/").rsplit("/", 1)[-1])


def _parts_new_tasks(api, session, before, expected, seconds=90):
    """The session's Tasks created after `before`, each run to a final state, once `expected` of them exist."""
    deadline, fresh = time.time() + seconds, []
    while time.time() < deadline:
        fresh = [item for item in session_tasks(api, session) if item.get("id") not in before]
        if len(fresh) >= expected:
            break
        time.sleep(0.5)
    return [wait_task(api, item["id"], 120) for item in fresh]


def _parts_drawn_transparent(work, api, session, source_id):
    """#1150, #1315: the parts drawn with background=transparent on each call, in one step. Every Task is a Nano
    Banana 3 image-to-image from the uploaded picture whose frozen input asks for transparent, PNG and the default 2K,
    and delivers a real RGBA PNG of 2048x2048; no background removal runs. True when it all held."""
    frame = ('[[fake:tool:set_params {"offering_id":"' + PARTS_OFFERING + '","params":{"aspect_ratio":"1:1"},'
             '"reasons":{"aspect_ratio":"the source picture is square"}}]]')
    draws = "".join('[[fake:tool:refine_image ' + json.dumps({
        "prompt": f"Only the {name} of the character in @img1, same art style, colours and proportions, nothing else, no text",
        "model": PARTS_MODEL_ID, "background": "transparent", "reference_handles": ["@img1"]}, separators=(",", ":")) + ']]' for name in PARTS_NAMES)
    before = {item.get("id") for item in session_tasks(api, session)}
    finished, why = _next_step_turn(api, session, "开始 " + frame + draws, domain="image", seconds=90)
    drawn = _parts_new_tasks(api, session, before, len(PARTS_NAMES))
    inputs = [item.get("normalized_input") or {} for item in _prepared_inputs(work, "main", session)
              if item.get("offering_id") == PARTS_OFFERING]
    asked = [(item.get("background"), item.get("output_format"), item.get("image_size"), item.get("reference_assets")) for item in inputs]
    problems = []
    for index, item in enumerate(drawn):
        asset = next((entry for entry in item.get("assets") or [] if entry.get("role") == "image"), None)
        got, raw, _headers = api.call("GET", asset["url"]) if asset else (0, b"", {})
        problems += transparent_delivery_problems(f"part {index + 1}", raw if got == 200 else b"", PARTS_2K)
    ok = (finished and len(drawn) == len(PARTS_NAMES) and asked == [("transparent", "png", "2K", [source_id])] * len(PARTS_NAMES)
          and all(item.get("state") == "SUCCEEDED" and item.get("offering_id") == PARTS_OFFERING for item in drawn) and not problems)
    record(f"#1150 #1315 image-parts: background=transparent on each call draws {len(PARTS_NAMES)} transparent 2K PNGs in one step", ok,
           f"finished={finished} {why}; tasks={[(item.get('state'), item.get('offering_id')) for item in drawn]} asked={asked}; "
           f"{'; '.join(problems) or 'every part has an alpha channel, alpha 0..255 and the size'}")
    return ok


def scenario_image_parts(work, api, offerings):
    """#1154 (#1149): the whole 2D element-parts chain on the fake, with no 3D task. A picture and "把这个拆件" open
    one next_step card (nothing is drawn, nothing is written to the brief); the answer that picks 2D starts no
    Task; "开始" draws N parts that are transparent PNGs in one step (#1150, #1315: background=transparent on each call, no removal); then
    the fallback draws N parts on a plain background in parallel on Nano Banana 3 with the uploaded picture as the reference (several
    fake:tool markers in one completion run together); one remove_background over the N part handles delivers N
    transparent PNGs of the parts' own size (signature, colour type 6, some transparent and some solid pixels);
    a batch that holds a picture the matting service cannot process (fake_faults) succeeds with a notice naming
    it, delivers nothing for it, and the notice reaches the Agent in the tool result. Fake LLM markers only; the
    model's choice to open the card, to list the parts and to say "still a solid background" is prompt behaviour
    that scripts/regression/parts-compliance-live.py samples (R-1149-1)."""
    if PARTS_OFFERING not in offerings or MATTING not in offerings:
        record("#1154 image-parts: Nano Banana 3 image-to-image and the matting Offering are registered", False,
               f"{PARTS_OFFERING in offerings=} {MATTING in offerings=}")
        return
    label = "#1154 image-parts"
    session = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
    source = make_picture(PARTS_SIDE, PARTS_SIDE, (250, 250, 250),
                          [((380, 90, 640, 330), (225, 175, 140)), ((330, 330, 690, 700), (40, 90, 160)),
                           ((120, 380, 300, 900), (150, 150, 160)), ((690, 340, 930, 840), (150, 30, 40))])
    status_up, uploaded = api.upload("/api/v1/assets", "file", "portrait.png", source, "image/png")
    source_id = uploaded.get("id") if status_up in (200, 201) else None
    if status != 200 or not source_id:
        record(f"{label}: approval mode and the source picture", False, f"approval {status}, upload {status_up}")
        return
    picture_url = uploaded.get("url") or f"/api/v1/assets/{source_id}"
    source_size = picture_size(source)

    # (1) the card turn: one next_step card, two options, no Task, no brief, no other tool.
    marker = "[[fake:tool:ask_choice " + json.dumps(PARTS_CARD, ensure_ascii=False, separators=(",", ":")) + "]]"
    finished, why = _next_step_turn(api, session, "把这个拆件，拆的细致些 " + marker, domain="image", image_urls=[picture_url])
    cards = [item for item in _choice_cards(api, session) if item.get("kind") == "next_step"]
    card = cards[0] if cards else {}
    options = {option.get("id"): option for option in card.get("options") or []}
    parts3d = options.get("parts3d") or {}
    step3d = parts3d.get("step") or {}
    tools = _session_tool_names(api, session)
    ok = (finished and len(cards) == 1 and card.get("state") == "pending" and sorted(options) == ["parts2d", "parts3d"]
          and not (options.get("parts2d") or {}).get("step") and step3d.get("tool") == "create_model_3d_from_image"
          and not session_tasks(api, session) and _session_brief(api, session) == {} and tools == ["ask_choice"])
    record(f"{label}: the picture and 拆件 open one next_step card (2D or 3D) and nothing else", ok,
           f"finished={finished} {why}; cards={len(cards)} state={card.get('state')} options={sorted(options)} "
           f"parts3d step={step3d} tasks={len(session_tasks(api, session))} brief={_session_brief(api, session)} tools={tools}")
    if not ok:
        return

    # (2) the answer that picks 2D starts no paid Task.
    finished, why = _next_step_turn(api, session, "选择：" + options["parts2d"].get("label", "parts2d"), domain="image",
                                    choiceAnswer={"choice_id": card["id"], "option_id": "parts2d"})
    answered = next((item for item in _choice_cards(api, session) if item.get("id") == card["id"]), {})
    ok = (finished and answered.get("state") == "answered" and (answered.get("answer") or {}).get("option_id") == "parts2d"
          and not session_tasks(api, session))
    record(f"{label}: picking 2D answers the card and starts no Task", ok,
           f"finished={finished} {why}; state={answered.get('state')} tasks={len(session_tasks(api, session))}")
    if not ok:
        return

    # (3) 开始: N refine_image calls (and the ratio the craft says to take from the source) in one completion. First the
    # way the craft prefers (#1150): the background is asked for transparent and each part is a cut-out already; then
    # the fallback: these calls ask for no background, so the earlier transparent one must not be there any more (#1315); the
    # parts are on a plain background and step 4 cuts them out.
    count = len(PARTS_NAMES)
    if not _parts_drawn_transparent(work, api, session, source_id):
        return
    frame = ('[[fake:tool:set_params {"offering_id":"' + PARTS_OFFERING + '","params":{"aspect_ratio":"1:1","image_size":"1K"},'
             '"reasons":{"aspect_ratio":"the source picture is square","image_size":"parts keep the source size"}}]]')
    draws = "".join('[[fake:tool:refine_image ' + json.dumps({
        "prompt": f"Only the {name} of the character in @img1, flat solid grey background, same art style, colours and "
                  "proportions, nothing else, no text",
        "model": PARTS_MODEL_ID, "reference_handles": ["@img1"]}, separators=(",", ":")) + ']]' for name in PARTS_NAMES)
    before = {item.get("id") for item in session_tasks(api, session)}
    finished, why = _next_step_turn(api, session, "开始 " + frame + draws, domain="image", seconds=90)
    drawn = _parts_new_tasks(api, session, before, count)
    prepared = [item for item in _prepared_inputs(work, "main", session) if item.get("offering_id") == PARTS_OFFERING
                and (item.get("normalized_input") or {}).get("background") != "transparent"]
    references = [(item.get("normalized_input") or {}).get("reference_assets") for item in prepared]
    frames = {((item.get("normalized_input") or {}).get("aspect_ratio"), (item.get("normalized_input") or {}).get("image_size"))
              for item in prepared}
    ok = (finished and len(drawn) == count and all(item.get("state") == "SUCCEEDED" and item.get("offering_id") == PARTS_OFFERING
                                                      and item.get("capability") == "image-to-image" for item in drawn)
          and len(prepared) == count and all(reference == [source_id] for reference in references) and frames == {("1:1", "1K")})
    record(f"{label}: 开始 draws {count} parts in parallel on Nano Banana 3, each from the uploaded picture", ok,
           f"finished={finished} {why}; tasks={[(item.get('state'), item.get('offering_id')) for item in drawn]} "
           f"references={references} frames={sorted(frames, key=str)}")
    if not ok:
        return
    part_bytes = {}
    for item in drawn:
        asset = next((entry for entry in item.get("assets") or [] if entry.get("role") == "image"), None)
        got, raw, _headers = api.call("GET", asset["url"]) if asset else (0, b"", {})
        part_bytes[item["id"]] = (_asset_id_of(asset or {}), raw if got == 200 else b"")
    sizes = {task_id: picture_size(raw) for task_id, (_, raw) in part_bytes.items()}
    record(f"{label}: every part is a picture of the source's size ({source_size[0]}x{source_size[1]}, the official 1:1 1K cell)",
           all(size == source_size for size in sizes.values()),
           f"source {source_size}, parts {sorted(sizes.values(), key=str)}")
    handles = _chat_handles_by_asset(api, session)
    part_handles = [handles.get(asset_id) for asset_id, _ in part_bytes.values()]
    if not all(part_handles):
        record(f"{label}: the parts have chat handles", False, f"handles={part_handles}")
        return

    # (4) one remove_background over the part handles: N transparent PNGs, no notice.
    before = {item.get("id") for item in session_tasks(api, session)}
    cut = '[[fake:tool:remove_background ' + json.dumps({"reference_handles": part_handles}, separators=(",", ":")) + ']]'
    finished, why = _next_step_turn(api, session, "全部去背景 " + cut, domain="image", seconds=90)
    matted = _parts_new_tasks(api, session, before, 1)
    task = matted[0] if len(matted) == 1 else {}
    problems = []
    for index, asset in enumerate(task.get("assets") or []):
        got, raw, _headers = api.call("GET", asset["url"])
        problems += transparent_delivery_problems(f"transparent part {index + 1}", raw if got == 200 else b"", source_size)
    ok = (finished and len(matted) == 1 and task.get("capability") == "background-removal" and task.get("offering_id") == MATTING
          and task.get("state") == "SUCCEEDED" and len(task.get("assets") or []) == count and not task.get("notices")
          and not problems)
    record(f"{label}: one remove_background over {count} handles delivers {count} transparent PNGs of the part size", ok,
           f"finished={finished} {why}; tasks={len(matted)} state={task.get('state')} assets={len(task.get('assets') or [])} "
           f"notices={task.get('notices')}; {'; '.join(problems) or 'every asset has signature, an alpha channel or tRNS, alpha 0..255 and the size'}")

    # (5) a picture the matting service fails (marked with fake_faults) in the batch: success with a notice for
    # it, nothing delivered for it, and the Agent's tool result carries the notice.
    marked = fake_faults.solid_png(PARTS_SIDE, PARTS_SIDE, ("failed",))
    marked_id = upload_asset(api, "part-failed.png", marked, "image/png")
    # _next_step_turn retries while the previous turn still owns the session (409), as every other turn here does.
    carried = bool(marked_id) and _next_step_turn(api, session, "这张部件图也是纯色底 ", domain="image",
                                                  image_urls=[f"/api/v1/assets/{marked_id}"])[0]
    marked_handle = _chat_handles_by_asset(api, session).get(marked_id or "")
    if not (carried and marked_handle):
        record(f"{label}: a fault-marked part picture is in the chat", False, f"asset={marked_id} carried={carried} handle={marked_handle}")
        return
    before = {item.get("id") for item in session_tasks(api, session)}
    batch = '[[fake:tool:remove_background ' + json.dumps({"reference_handles": [part_handles[0], marked_handle]}, separators=(",", ":")) + ']]'
    finished, why = _next_step_turn(api, session, "再去一次背景 " + batch, domain="image", seconds=90)
    retried = _parts_new_tasks(api, session, before, 1)
    task = retried[0] if len(retried) == 1 else {}
    messages, _member = fake_faults.schema_facts(api)
    case = fake_faults.Case("batch with a failing picture", pictures=(), state="SUCCEEDED", delivered=1, missing=(2,))
    problems = fake_faults.case_problems(case, task, messages) if task else ["no Task"]
    delivered = task.get("assets") or []
    for index, asset in enumerate(delivered):
        got, raw, _headers = api.call("GET", asset["url"])
        problems += transparent_delivery_problems(f"delivered picture {index + 1}", raw if got == 200 else b"", source_size)
        if got == 200 and hashlib.sha256(raw).hexdigest() == hashlib.sha256(marked).hexdigest():
            problems.append("the failed picture itself was delivered as its cut-out")
    sentence = fake_faults.compose_notice(messages, fake_faults.PARTIAL_CODE, [2])
    told = bool(sentence) and any(sentence in content for content in _checkpoint_completed_contents(work, "main", session))
    record(f"{label}: a failing picture in the batch is named in a notice, gets no cut-out, and the notice reaches the Agent",
           finished and len(retried) == 1 and not problems and told,
           f"finished={finished} {why}; state={task.get('state')} delivered={len(delivered)} notices={task.get('notices')} "
           f"notice in the tool result={told}; {'; '.join(problems) or 'the Schema notice names picture 2 and one cut-out was delivered'}")

    # (6) the chain made no 3D Task.
    capabilities = sorted({item.get("capability") for item in session_tasks(api, session)}, key=str)
    record(f"{label}: the chain made no 3D Task", all(item in PARTS_CAPABILITIES for item in capabilities),
           f"capabilities={capabilities}")


def scenario_parts_compliance(api):
    """#1154: the sampling script of R-1149-1 (scripts/regression/parts-compliance-live.py) run once as a process
    against the main stack the way an operator runs it on the fake shape: no live switch, the fake chat model, the
    stack's bootstrap administrator. The script writes the markers of an obedient Agent itself, so a pass proves its
    measuring (cards, tasks, tool calls, handles, the seeded 3D model of the first counter-example) works on the
    real stack; it says nothing about a real model, which only the mixed-shape run measures."""
    environ = {"PATH": os.environ["PATH"], "HOME": os.environ.get("HOME", ""), "BASE": api.base,
               "ADMIN_USERNAME": MCP_OWNER_USERNAME, "ADMIN_PASSWORD": MCP_OWNER_PASSWORD,
               "ART_AI_UPSTREAM_SHAPE": "fake", "PYTHONDONTWRITEBYTECODE": "1"}
    script = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "regression", "parts-compliance-live.py")
    started = time.time()
    try:
        done = subprocess.run([sys.executable, script, "--repeat", "1", "--counter-repeat", "1", "--turn-timeout", "120",
                               "--task-timeout", "300"], env=environ, capture_output=True, text=True, timeout=900)
    except subprocess.TimeoutExpired as error:
        partial = error.stdout.decode("utf-8", "replace") if isinstance(error.stdout, bytes) else (error.stdout or "")
        last = [line for line in partial.splitlines() if line.startswith(("PASS: ", "FAIL: ", "SKIP: "))][-3:]
        record("#1154 parts-compliance: the sampling script finishes on the fake chat model", False,
               "no result in 900 seconds" + ("; last items: " + " | ".join(last) if last else ""))
        return
    lines = done.stdout.splitlines()
    # A refusal before login (exit 2) prints no summary, only its reason on stderr: show that reason.
    errors = [line for line in done.stderr.splitlines() if line.strip()]
    summary = next((line for line in reversed(lines) if line.startswith("=== ")),
                   "no summary line" + (f" (stderr: {errors[-1][:200]})" if errors else ""))
    problems = [line for line in lines if line.startswith(("FAIL: ", "SKIP: "))]
    mode = any(line.startswith("INFO: MODE fake chat model") for line in lines)
    counts = re.search(r"PASS=(\d+) FAIL=(\d+) SKIP=(\d+)", summary)
    ok = done.returncode == 0 and mode and bool(counts) and int(counts.group(1)) >= 12 and not problems
    record("#1154 parts-compliance: the sampling script runs the whole chain on the fake chat model with no failure or skip", ok,
           f"exit {done.returncode}, {summary}, {int(time.time() - started)}s" + ("; " + "; ".join(problems[:3]) if problems else ""))


def scenario_fault(api, offerings, scenario):
    session = new_session(api)
    picture = upload_asset(api, "reference.png", make_png(), "image/png")
    stuck = []
    for provider, (state, failure_class) in FAULTS[scenario].items():
        offering_id, capability, base = FAULT_OFFERINGS[provider]
        payload = {name: ([picture] if value == ["$picture"] else value) for name, value in base.items()}
        label = f"fault {scenario} ({provider})"
        task_id, why = submit(api, offering_id, capability, payload_for(offerings[offering_id], payload), session)
        if not task_id:
            # Refused before a Task exists (for example a creation error surfaced at submit).
            record(label, False, why)
            continue
        task = wait_task(api, task_id, seconds=120)
        got = (task.get("failure") or {}).get("class")
        ok = task.get("state") == state and (failure_class is None or got == failure_class)
        detail = f"state {task.get('state')}, class {got} (want {state}, {failure_class or 'any'})"
        if ok and state == "SUCCEEDED":
            # A self-healed Task must still deliver every required file, intact.
            problems, count = check_delivery(api, task, offerings[offering_id])
            ok, detail = not problems, detail + (f"; {count} assets verified" if not problems else "; " + "; ".join(problems))
        record(label, ok, detail)
        if scenario == "artifact-expired-stuck" and ok:
            stuck.append((provider, task, offering_id))
    if stuck:
        # The fake renews its URLs for every task at once, so the refetches wait until each
        # provider's Task has failed.
        urllib.request.urlopen(urllib.request.Request(f"http://127.0.0.1:{FAKE_PORT}/fake/control/renew-artifacts", data=b"", method="POST"), timeout=10).read()
        for provider, task, offering_id in stuck:
            if provider in REFETCHABLE:
                done, detail = refetch_delivers(api, task, offerings, offerings[offering_id])
                record(f"fault {scenario} ({provider}): free refetch delivers", done, detail)
            else:
                status, body = api.json("POST", f"/api/v1/tasks/{task['id']}/refetch")
                record(f"fault {scenario} ({provider}): no refetch for a one-shot result", status == 409,
                       f"refetch {status} reason {(body.get('refetch') or {}).get('reason')}")


# Written by the stack's loopback guard (fakeStackLoopbackOnly in internal/app) for every
# request to a host that is neither loopback nor the fake artifact host (#218).
REFUSAL_MARKER = "fake-stack: refused non-loopback request"


def check_no_real_upstream(work):
    """Every stack this run started must have stayed on loopback: the guard refuses and
    logs any other destination, so one marker line in any stack log fails the run."""
    logs, refused = 0, []
    for root, _dirs, files in os.walk(work):
        if "stack.log" in files:
            logs += 1
            with open(os.path.join(root, "stack.log"), encoding="utf-8", errors="replace") as handle:
                refused += [line.strip() for line in handle if REFUSAL_MARKER in line]
    record("zero real upstream requests", logs > 0 and not refused,
           f"{logs} stack logs, {len(refused)} refused" + ("; " + "; ".join(refused[:5]) if refused else ""))


# ---------------------------------------------------------------- agent quality (#238)
#
# The free trajectory evaluation: the fixed request set under
# scripts/smoke/agent-quality/ drives the real chat/orchestration path, while the
# fake LLM only turns the marker in each user step into the tool call the request
# set names. Cards, approvals, Tasks, renders and the final reply are real. This
# measures the system's realization of a reference trajectory (not a model's
# choices); the live output run in eval-agent-output.py measures real Agent
# behavior and artifacts.

def _quality_git_state():
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=REPO, text=True).strip()
    dirty = bool(subprocess.check_output(["git", "status", "--porcelain"], cwd=REPO, text=True).strip())
    return revision, dirty


def _quality_marker(tool):
    """The fake LLM's tool marker for one step (compact JSON keeps the marker regex simple)."""
    arguments = json.dumps(tool.get("arguments") or {}, ensure_ascii=False, separators=(",", ":"))
    return f"[[fake:tool:{tool['name']} {arguments}]]"


def _quality_model_task(api, session):
    """The newest finished 3D task of the session, which the review tools can name by ID.

    The generated model's @handle is attached to the result message but the review
    tools did not resolve it in this fake flow; a Task ID is the stable reference.
    """
    tasks = [task for task in session_tasks(api, session)
             if task.get("capability") in ("text-to-3d", "image-to-3d", "multiview-to-3d")
             and task.get("state") == "SUCCEEDED"]
    return tasks[-1]["id"] if tasks else ""


def _quality_choices(api, session):
    status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/choices")
    return body.get("choices") or [] if status == 200 else []


def _quality_pending(api, session):
    status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")
    return body.get("items") or [] if status == 200 else []


def _quality_answer(api, session, card, purpose, domain, model):
    options = [option for option in card.get("options") or [] if isinstance(option, dict) and option.get("id")]
    pick = next((option for option in options if purpose and option["id"] == purpose), None)
    pick = pick or next((option for option in options if option.get("recommended")), options[0] if options else None)
    if pick is None:
        return False
    body = {"content": "按默认选项继续。", "choiceAnswer": {"choice_id": card["id"], "option_id": pick["id"]},
            "creative_domain": domain, "ai_model": model}
    # The locks of a quality case are written by _quality_bind_session alone (see _quality_send).
    # A card answer is a send: while the turn that asked is still ending it is refused (409), like _quality_send
    # waits out; since #1092 done is written by the ending transaction, so this is a safety net, not the normal path.
    end = time.time() + 30
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body, picker_lock=False)
    while status == 409 and time.time() < end:
        time.sleep(0.5)
        status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body, picker_lock=False)
    return status in (200, 201, 202)


def _quality_send(api, session, content, domain, model, image_urls=None):
    body = {"content": content, "creative_domain": domain, "ai_model": model}
    if domain == "image" and model:
        body["domainModels"] = {"image": model}
    if image_urls:
        body["image_urls"] = image_urls
    # _quality_bind_session writes the locks a case needs; a case that names its own model leaves the choice to the
    # Agent, so the picker's value stays a display value here.
    end = time.time() + 30
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body, picker_lock=False)
    while status == 409 and time.time() < end:
        time.sleep(0.5)
        status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body, picker_lock=False)
    return status in (200, 201, 202)


def _quality_turn_done(api, session, timeout=90):
    """Wait for the session's chat stream to carry its done event (or answer 204: no turn is held)."""
    request = urllib.request.Request(f"{api.base}/api/chat/sessions/{session}/stream?fromId=0",
                                     headers={"Accept": "text/event-stream", "Origin": api.base})
    end = time.time() + timeout
    try:
        with api.opener.open(request, timeout=min(max(timeout, 1), 30)) as response:
            if response.status == 204:
                return True
            for raw in response:
                line = raw.decode("utf-8", "replace").strip()
                if line.startswith("data:"):
                    try:
                        payload = json.loads(line[len("data:"):].strip())
                    except ValueError:
                        continue
                    if isinstance(payload, dict) and payload.get("type") == "done":
                        return True
                if time.time() >= end:
                    return False
    except urllib.error.HTTPError as error:
        return error.code == 204
    except (urllib.error.URLError, TimeoutError, OSError):
        return False
    return False


def _quality_messages(api, session):
    status, body = api.json("GET", f"/api/chat/sessions/{session}/messages")
    if status != 200:
        return []
    return body if isinstance(body, list) else body.get("messages", [])


def _quality_final_reply(messages):
    for message in reversed(messages or []):
        if message.get("role") == "assistant" and (message.get("content") or "").strip():
            return message
    return {}


def _quality_bind_session(api, session, request, domain, model, model_3d=""):
    """The approval mode and explicit model picks a quality case's session needs."""
    api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "budget"})
    if request.get("modality") == "3d" and model_3d:
        # #103: only an explicit pick in the session's model picker binds the 3D tools.
        api.json("PUT", f"/api/v1/chat/sessions/{session}/model3d", {"explicit_model_3d": model_3d})
    elif request.get("modality") == "2d" and model:
        # #239: the same explicit pick binds the 2D tool above the purpose
        # recommendation. A request that names a model in a step leaves that
        # choice to the Agent, so the purpose can still recommend one.
        named = any((item.get("arguments") or {}).get("model")
                    for step in request.get("steps") or []
                    for item in ([step["tool"]] if step.get("tool") else step.get("tools") or [])
                    if item.get("name") == "refine_image")
        if not named:
            api.json("PUT", f"/api/v1/chat/sessions/{session}/model2d", {"explicit_model_2d": model})


def _quality_create_project(api, request):
    """The project a #240 quality case runs in, or "" without one."""
    config = request.get("project") or {}
    if not config:
        return ""
    status, created = api.json("POST", "/api/v1/projects", {"name": config.get("name") or request["id"]})
    if status != 201 or not created.get("id"):
        return ""
    project_id = created["id"]
    conventions = config.get("conventions") or {}
    if conventions:
        api.json("PUT", f"/api/v1/projects/{project_id}/conventions", {"brief": conventions})
    return project_id


def _quality_image_task(tasks):
    """The newest succeeded 2D Task and its first delivered picture."""
    for task in reversed(tasks):
        if task.get("capability") != "text-to-image" or task.get("state") != "SUCCEEDED":
            continue
        assets = task.get("assets") or []
        picture = next((asset for asset in assets if asset.get("role") == "image"), assets[0] if assets else None)
        if picture and picture.get("id"):
            return task, picture
    return None, None


def _quality_promote_first_image(api, project_id, request, step, session):
    """Promote the newest image Task's first picture and write the style guide.

    Only the owner-verified reference is stored; the bytes stay with the Task.
    """
    task, picture = _quality_image_task(session_tasks(api, session))
    if not task or not picture:
        return False
    spec = step.get("asset") or {}
    source = {"task_id": task["id"], "asset_id": picture["id"]}
    status, promoted = api.json("POST", f"/api/v1/projects/{project_id}/promote", {
        "source": source,
        "kind": spec.get("kind") or "character",
        "name": spec.get("name") or "asset",
        "description": spec.get("description") or "",
    })
    if status != 201:
        return False
    guide = (request.get("project") or {}).get("style_guide") or {}
    if guide:
        references = [source] if guide.get("reference_from_asset", True) else []
        status, _saved = api.json("PUT", f"/api/v1/projects/{project_id}/style-guide", {
            "enabled": guide.get("enabled", True),
            "text": guide.get("text") or "",
            "palette": list(guide.get("palette") or []),
            "references": references,
        })
        if status != 200:
            return False
    return True


def _quality_compact(api, session):
    """The manual compaction of the session's context, answered as it is: since #1092 the done event is written by
    the transaction that ends the turn, so a request right after it no longer meets "the reply is still running"
    (409), and a 409 here is a real defect. 200, or 422 while there is nothing older to summarise, are the usual
    answers."""
    return api.json("POST", f"/api/v1/chat/sessions/{session}/context/compaction")


def _quality_feedback(api, session, feedback, tasks, facts, domain=None, model=None):
    """Run #241 feedback actions between turns; returns (stage, why). A step's
    tasks are named by their frozen prompt (or index), so the actions never
    depend on the API's list order."""
    stage = None
    for action in feedback:
        kind = action.get("action")
        if kind in ("pick", "reject"):
            task = None
            if action.get("prompt"):
                task = next((item for item in tasks
                             if str(((item.get("input") or {}).get("prompt") or "")) == action["prompt"]), None)
            elif isinstance(action.get("task"), int):
                task = tasks[action["task"]] if action["task"] < len(tasks) else None
            if not task:
                return stage, f"no task for {kind}"
            asset = next((item for item in task.get("assets") or [] if item.get("id")), None)
            if not asset:
                return stage, f"the task {task.get('id')} has no asset"
            if kind == "pick":
                status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/pick", {
                    "kind": "image", "taskId": task.get("id"), "assetId": asset.get("id"),
                })
                if status != 200:
                    return stage, f"pick {status} {body}"
                status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/preferences")
                selected = next((item for item in body.get("preferences") or [] if item.get("kind") == "selected"), None)
                if selected:
                    facts["selected_direction"] = selected.get("direction") or ""
                continue
            status, body = api.json("POST", f"/api/v1/chat/sessions/{session}/preferences", {
                "kind": "image", "taskId": task.get("id"), "assetId": asset.get("id"),
                **({"reasonPreset": action["reasonPreset"]} if action.get("reasonPreset") else {}),
                **({"reasonText": action["reasonText"]} if action.get("reasonText") else {}),
            })
            if status != 200:
                return stage, f"reject {status} {body}"
            rejected = next((item for item in body.get("preferences") or [] if item.get("kind") == "rejected"), None)
            if rejected:
                facts["rejected_direction"] = rejected.get("direction") or ""
                facts["rejected_reason"] = rejected.get("reasonText") or ""
                facts["rejected_id"] = rejected.get("id") or ""
            continue
        if kind == "compact":
            status, body = _quality_compact(api, session)
            # The shipped Catalog keeps five recent rounds. A trajectory that
            # reaches the compact action earlier gets plain filler turns (no
            # tool, no Task, no tool-call budget) until the manual compaction has
            # something older to summarise.
            for _ in range(6):
                if status == 200 or not domain or not model:
                    break
                if not _quality_send(api, session, "再补充一点背景设定，稍后继续。", domain, model):
                    return stage, "a filler turn was refused"
                if not _quality_turn_done(api, session):
                    return stage, "a filler turn did not finish"
                status, body = _quality_compact(api, session)
            if status != 200:
                return stage, f"compact {status} {body}"
            stage = "after_compaction"
            continue
        preferences = []
        if kind in ("edit", "delete"):
            status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/preferences")
            preferences = body.get("preferences") or []
            rejected_id = facts.get("rejected_id") or next(
                (item.get("id") for item in preferences if item.get("kind") == "rejected"), "")
            if not rejected_id:
                return stage, f"no rejected preference to {kind}"
        if kind == "edit":
            edit = {name: action[name] for name in ("direction", "reasonPreset", "reasonText", "active") if name in action}
            status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/preferences/{rejected_id}", edit)
            if status != 200:
                return stage, f"edit {status} {body}"
            edited = (body.get("preferences") or [{}])[0]
            facts["edited_direction"] = edited.get("direction") or ""
            facts["edited_reason"] = edited.get("reasonText") or ""
            stage = "edited"
            continue
        if kind == "delete":
            status, _ = api.json("DELETE", f"/api/v1/chat/sessions/{session}/preferences/{rejected_id}")
            if status != 200:
                return stage, f"delete {status}"
            stage = "deleted"
            continue
        return stage, f"unknown action {kind}"
    return stage, ""


def run_quality_case(api, request, domain, model, model_3d="", work=""):
    """One request through the fake-LLM chat path; returns the run dict for agent_quality.

    A request with a project builds the #240 fixture first: project_setup steps
    promote the first picture and open the project's next session; only tool
    steps count as tool calls. #241 steps may carry several tools in one user
    message (one result card) and feedback actions between turns.

    work is the stack's work directory when the request exercises processing
    plans: plan cards are approved through the budget route, and the revision
    step reads the paused plan's id/version from the stack's own store (the
    same values get_processing_plan now reports to the Agent).
    """
    started = time.time()
    project_id = _quality_create_project(api, request)
    session = new_session(api, project_id)
    _quality_bind_session(api, session, request, domain, model, model_3d)
    sessions = [session]
    cards, seen = [], set()
    turns = 0
    # #241: the preference facts and the fake prompts built from them at each stage.
    preference_stage = "captured"
    preference_facts, preference_captured, preference_prompts = {}, [], []
    last_step_tasks = []
    reference_urls = []
    if request.get("reference_images"):
        # A deterministic reference picture, uploaded like the person's own.
        white, red = (250, 250, 250), (200, 30, 30)
        asset_id = upload_asset(api, "reference.png",
                                make_picture(128, 128, white, [((40, 32, 88, 96), red)]), "image/png")
        if asset_id:
            reference_urls = [f"/api/v1/assets/{asset_id}"]
    for step in request["steps"]:
        setup = step.get("project_setup")
        if setup == "new_session":
            session = new_session(api, project_id)
            _quality_bind_session(api, session, request, domain, model, model_3d)
            sessions.append(session)
            continue
        if setup == "promote_first_image":
            if not _quality_promote_first_image(api, project_id, request, step, session):
                record(f"agent-quality {request['id']}: promote the first picture", False,
                       f"project={project_id} session={session}")
                break
            continue
        # A step may carry several tool markers in one reply (#242 drafts three
        # concept directions and the direction card together); single-tool
        # steps keep their historical shape.
        step_tools = step.get("tools") or ([step["tool"]] if step.get("tool") else [])
        markers = []
        preference_prompt = False
        for tool_spec in step_tools:
            arguments = dict(tool_spec.get("arguments") or {})
            if tool_spec["name"] == "create_model_3d_from_image" and "input_override_reason" not in arguments:
                # The fake upstream's generated picture is a 1x1 placeholder, not a
                # real 3D input. The reference-trajectory runner records the
                # person's explicit override; the live output run does not use
                # these steps and the real Agent must pass the gate or ask.
                arguments["input_override_reason"] = "the fake upstream image is a placeholder, not a real 3D input"
            model_task = _quality_model_task(api, session)
            if model_task:
                for name in ("model", "source_task_id", "source"):
                    if arguments.get(name) == "@model1":
                        arguments[name] = model_task
            if tool_spec["name"] == "revise_processing_plan" and work:
                # The plan pauses on its checkpoint after the background step
                # finishes; the Agent reads its id/version from get_processing_plan.
                paused = _wait_processing_plan(
                    work, session,
                    lambda plan: plan["state"] == "PAUSED" and plan["failure"] == "plan_checkpoint_failed",
                    seconds=180)
                if paused:
                    if arguments.get("plan_id") in (None, "", "@plan1"):
                        arguments["plan_id"] = paused["id"]
                    if arguments.get("expected_plan_version") in (None, 0, "@plan_version"):
                        arguments["expected_plan_version"] = paused["version"]
                    if arguments.get("step_index") == "@checkpoint_step":
                        arguments["step_index"] = next(
                            (index for index, item in enumerate(paused["steps"])
                             if (item.get("checkpoint") or {}).get("state") == "failed"), 0)
            if tool_spec["name"] == "refine_image" and arguments.get("prompt_from_preferences"):
                preference_prompt = True
            markers.append(_quality_marker({"name": tool_spec["name"], "arguments": arguments}))
        step_tasks = []
        if markers:
            names = "+".join(tool_spec["name"] for tool_spec in step_tools)
            content = f"{step['user']} {' '.join(markers)}"
            before_tasks = {task.get("id") for task in session_tasks(api, session)}
            if not _quality_send(api, session, content, domain, model,
                                 image_urls=reference_urls if turns == 0 else None):
                record(f"agent-quality {request['id']}: send {names}", False, "message refused")
                break
            turns += 1
            if not _quality_turn_done(api, session):
                record(f"agent-quality {request['id']}: turn {names}", False, "turn did not finish")
                break
            # A card ends its turn; answer or approve it, then follow the turn it starts.
            for _ in range(4):
                answered = False
                for card in _quality_pending(api, session):
                    request_id = card.get("request_id")
                    if not request_id or request_id in seen:
                        continue
                    seen.add(request_id)
                    if card.get("kind") == "plan":
                        cards.append({"kind": "plan", "id": request_id, "tool": card.get("tool"), "state": "approved"})
                        api.json("PUT", f"/api/v1/chat/sessions/{session}/budgets/{request_id}", decision_body(api, "approve"))
                    else:
                        cards.append({"kind": "approval", "id": request_id, "tool": card.get("tool"),
                                      "capability": card.get("capability"), "state": "approved"})
                        status, decision = api.json("PUT", f"/api/v1/tasks/grants/{request_id}", decision_body(api, "approve"))
                        task_id = decision.get("task_id")
                        if status == 200 and task_id:
                            wait_task(api, task_id)
                    answered = True
                for card in _quality_choices(api, session):
                    card_id = card.get("id")
                    if card.get("state") != "pending" or not card_id or card_id in seen:
                        continue
                    seen.add(card_id)
                    answer_ok = _quality_answer(api, session, card, request.get("purpose"), domain, model)
                    cards.append({"kind": "choice", "id": card_id, "tool": card.get("tool"),
                                  "card_kind": card.get("kind"), "state": "answered" if answer_ok else "refused"})
                    if not answer_ok:
                        break
                    answered = True
                if not answered:
                    break
                if not _quality_turn_done(api, session):
                    break
            for task in session_tasks(api, session):
                if task.get("id") not in before_tasks:
                    detail = wait_task(api, task.get("id"))
                    if detail:
                        step_tasks.append(detail)
            # A processing plan advances in the background: wait for its checkpoint
            # pause or final state, then observe every Task it submitted.
            if work and any(tool_spec["name"] in ("plan_model_processing", "revise_processing_plan")
                            for tool_spec in step_tools):
                _wait_processing_plan(
                    work, session,
                    lambda plan: plan["state"] in ("SUCCEEDED", "FAILED")
                    or (plan["state"] == "PAUSED" and plan["failure"] == "plan_checkpoint_failed"),
                    seconds=180)
                for task in session_tasks(api, session):
                    if task.get("id") not in before_tasks:
                        detail = wait_task(api, task.get("id"))
                        if detail and all(detail.get("id") != item.get("id") for item in step_tasks):
                            step_tasks.append(detail)
            last_step_tasks = step_tasks
            if preference_prompt and step_tasks:
                for task in step_tasks:
                    prompt = str((task.get("input") or {}).get("prompt") or "")
                    preference_prompts.append({"stage": preference_stage, "prompt": prompt})
        if step.get("feedback"):
            next_stage, why = _quality_feedback(api, session, step["feedback"], last_step_tasks, preference_facts,
                                               domain=domain, model=model)
            if why:
                record(f"agent-quality {request['id']}: feedback", False, why)
                break
            if next_stage:
                preference_stage = next_stage
            status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/preferences")
            current = body.get("preferences") or []
            if any(item.get("kind") == "selected" for item in current) and any(
                    item.get("kind") == "rejected" for item in current):
                preference_captured = current
    messages = []
    tasks, task_ids = [], set()
    for quality_session in sessions:
        messages.extend(_quality_messages(api, quality_session))
        for task in session_tasks(api, quality_session):
            if task.get("id") and task["id"] not in task_ids:
                task_ids.add(task["id"])
                tasks.append(task)
    images = sum(1 for message in messages for attachment in message.get("attachments") or []
                 if isinstance(attachment, dict) and attachment.get("kind") == "image")
    return {
        "session_id": session,
        "messages": messages,
        "tasks": tasks,
        "plans": _processing_plans(work, "main", session) if work else [],
        "cards": cards,
        "final_reply": _quality_final_reply(_quality_messages(api, sessions[-1])),
        "image_count": images,
        "turns": turns,
        "elapsed_ms": int((time.time() - started) * 1000),
        "preference_captured": preference_captured,
        "preference_prompts": preference_prompts,
        "preference_facts": preference_facts,
    }


def scenario_project(api, offerings, work):
    """#240: a project's first finished picture becomes its standard image and
    style reference; a second session in the same project inherits the style
    guide, reuses the picture without a user upload, and names the asset; a
    deleted project asset leaves the finished Task's bytes downloadable."""
    fake_control("DELETE")
    status, project = api.json("POST", "/api/v1/projects", {"name": "红发剑士系列"})
    project_id = project.get("id") or ""
    record("#240 create the project", status == 201 and bool(project_id),
           f"status {status} {json.dumps(project, ensure_ascii=False)[:200]}")
    if not project_id:
        return
    status, session = api.json("POST", "/api/chat/sessions", {"title": "", "project_id": project_id})
    session_id = session.get("id") or ""
    record("#240 the new session belongs to the project",
           status in (200, 201) and session.get("projectId") == project_id
           and session.get("styleLockSource") == "project",
           f"status {status} projectId={session.get('projectId')} source={session.get('styleLockSource')}")
    if not session_id:
        return

    # The project's production default seeds the next session's empty brief.
    status, conventions = api.json("PUT", f"/api/v1/projects/{project_id}/conventions", {
        "brief": {"image_use": "illustration"},
        "texts": {"naming": "role-<name>", "coordinates": "Y up, metres"},
    })
    record("#240 save the project conventions",
           status == 200 and ((conventions.get("brief") or {}).get("image_use") == "illustration"),
           f"status {status} {json.dumps(conventions, ensure_ascii=False)[:200]}")

    # (a) The first picture is generated in the project session.
    first = step(api, offerings, "#240 role A image", IMAGE_OFFERINGS["openai"][0], "text-to-image",
                 {"prompt": "full-body red-haired swordswoman, cel-shaded illustration, plain background"}, session_id)
    if not first or first.get("state") != "SUCCEEDED":
        record("#240 promote the first picture", False, f"state={(first or {}).get('state')}")
        return
    picture = next((asset for asset in first.get("assets") or [] if asset.get("id")), None)
    if not picture:
        record("#240 promote the first picture", False, f"no picture asset in {first.get('assets')}")
        return

    # (b) The user confirms the promotion; only the reference is stored.
    status, promoted = api.json("POST", f"/api/v1/projects/{project_id}/promote", {
        "source": {"task_id": first["id"], "asset_id": picture["id"]},
        "kind": "character", "name": "角色 A", "description": "红发剑士的标准全身立绘",
    })
    record("#240 promote the first picture as the standard image",
           status == 201 and (promoted.get("images") or [{}])[0].get("task_id") == first["id"],
           f"status {status} {json.dumps(promoted, ensure_ascii=False)[:240]}")
    if status != 201:
        return

    style_text = "项目风格：赛璐璐平涂、暖色高光、干净轮廓（PROJECT-STYLE-240）"
    status, guide = api.json("PUT", f"/api/v1/projects/{project_id}/style-guide", {
        "enabled": True, "text": style_text, "palette": ["#c94f3d", "#f2d7b6"],
        "references": [{"task_id": first["id"], "asset_id": picture["id"]}],
    })
    record("#240 save the project style guide",
           status == 200 and guide.get("enabled") is True and len(guide.get("references") or []) == 1
           and guide.get("text") == style_text,
           f"status {status} {json.dumps(guide, ensure_ascii=False)[:240]}")

    # (c) A new session in the same project inherits the guide and the default
    # purpose; the second picture needs no project reference from the person.
    status, second = api.json("POST", "/api/chat/sessions", {"title": "", "project_id": project_id})
    second_id = second.get("id") or ""
    record("#240 the project's next session inherits the style source",
           status in (200, 201) and second.get("projectId") == project_id
           and second.get("styleLockSource") == "project",
           f"status {status} projectId={second.get('projectId')} source={second.get('styleLockSource')}")
    if not second_id:
        return
    status, brief = api.json("GET", f"/api/v1/chat/sessions/{second_id}/brief")
    record("#240 the empty brief inherits the project's default purpose",
           status == 200 and (brief.get("brief") or {}).get("image_use") == "illustration",
           f"status {status} brief={(brief or {}).get('brief')}")

    base_picture = upload_asset(api, "role-b-base.png",
                                make_picture(96, 96, (250, 250, 250), [((24, 24, 72, 72), (200, 60, 60))]), "image/png")
    if not base_picture:
        record("#240 the second picture reuses the project reference", False, "the base picture upload was refused")
        return
    marker = ('[[fake:tool:refine_image {"prompt":"same series as role A, cel-shaded flat colour, '
              'warm highlights, plain background","reference_handles":["@img1"]}]]')
    task, why, _approval = agent_tool_turn(
        api, second_id, "画同系列的角色 B " + marker,
        image_urls=[f"/api/v1/assets/{base_picture}"], creative_domain="image",
        ai_model=IMAGE_OFFERINGS["meshy"][1])
    task_id = (task or {}).get("task_id") or (task or {}).get("id")
    if not task or why or task.get("state") != "SUCCEEDED":
        record("#240 the second picture runs in the project", False, why or f"state={(task or {}).get('state')}")
        return
    record("#240 the second picture runs in the project", True, f"task {task_id} SUCCEEDED")

    frozen = _visual_anchor_frozen_input(work, task_id)
    references = frozen.get("reference_assets") or []
    prompt = str(frozen.get("prompt") or "")
    record("#240 the inherited project style text is frozen into the turn",
           style_text in prompt and "Project style" in prompt,
           f"prompt={prompt[-200:]!r}")
    record("#240 the project style picture enters the frozen input",
           len(references) == 2 and references[1] == base_picture,
           f"references={references}")

    contents = _visual_anchor_wait_tool_content(work, second_id, "style_sources")
    sources = []
    for content in reversed(contents):
        try:
            candidate = json.loads(content)
        except ValueError:
            continue
        if isinstance(candidate, dict) and candidate.get("style_sources"):
            sources = candidate["style_sources"]
            break
    record("#240 the tool result names the reused project asset", sources == ["角色 A"], f"style_sources={sources}")

    # #1283: the picture another session made, put on this session's board from the project tab, arrives as the
    # turn's current object: it gets a handle and the Agent's request carries its pixels.
    third_id = new_session(api, project_id)
    fake_control("DELETE")
    status, _sent = api.json("POST", f"/api/chat/sessions/{third_id}/messages", {
        "content": "照这张画 PROJECT-PICTURE-1283",
        "selection": [{"kind": "image", "url": picture["url"], "taskId": first["id"]}]})
    end = time.time() + 60
    while time.time() < end and assistant_reply_count(api, third_id) < 1:
        time.sleep(0.5)
    messages = api.json("GET", f"/api/chat/sessions/{third_id}/messages")[1]
    messages = messages if isinstance(messages, list) else messages.get("messages") or []
    attached = [item for message in messages if message.get("role") == "user" for item in message.get("attachments") or []]
    record("#1283 another session's project picture is the turn's current object",
           status in (200, 201, 202) and [(item.get("taskId"), item.get("handle")) for item in attached] == [(first["id"], "@img1")],
           f"status {status} attachments={attached}")
    shown = [image.get("label") for request in fake_chat_requests() for message in request.get("messages") or []
             for image in message.get("images") or []]
    record("#1283 the Agent's request carries the picture", any("@img1" in (label or "") for label in shown), f"images={shown}")

    # (d) Deleting the project asset removes only the reference row.
    status, _raw, _headers = api.call("DELETE", f"/api/v1/projects/{project_id}/assets/{promoted['id']}")
    record("#240 deleting the project asset succeeds", status == 204, f"status {status}")
    status, raw, _headers = api.call("GET", picture["url"])
    record("#240 the finished Task's product survives the deleted project asset",
           status == 200 and len(raw) == picture["size"]
           and hashlib.sha256(raw).hexdigest() == picture["sha256"],
           f"status {status}, {len(raw)} bytes, want {picture['size']}")


def scenario_agent_quality(api, offerings, report_dir="", work="", only=()):
    """Run the fixed request set (#238) and write a trajectory report. only
    narrows it to the named request ids (an unknown id is an error)."""
    import agent_quality as quality

    data, path, digest = quality.load_requests()
    image_model = next((item["model_id"] for item in offerings.values()
                        if item.get("available") and item.get("capability") == "text-to-image" and item.get("model_id")), "")
    model_3d = next((item["model_id"] for item in offerings.values()
                     if item.get("available") and item.get("capability") == "text-to-3d" and item.get("model_id")), "")
    cases = []
    unknown = sorted(set(only) - {request["id"] for request in data["requests"]})
    if unknown:
        raise RuntimeError(f"--quality-case names no request of the set: {', '.join(unknown)}")
    for request in data["requests"]:
        if only and request["id"] not in only:
            continue
        domain = "image" if request.get("modality") == "2d" else "model-3d"
        model = image_model if request.get("modality") == "2d" else model_3d
        # A request may pin the session's 3D model when its plan names one
        # (for example the Meshy 7.5 checkpoint case).
        session_model_3d = request.get("model_3d") or model_3d
        run = run_quality_case(api, request, domain, model, session_model_3d, work)
        case = quality.evaluate_case(request, run)
        cases.append(case)
        failed = quality.case_hard_failures(case)
        record(f"agent-quality {request['id']}", not failed,
               f"tools={case['metrics']['tool_call_count']} paid={case['metrics']['paid_call_count']} "
               f"cards={case['metrics']['interruption_count']} inspect={case['metrics']['self_inspection']['inspect_model']} "
               f"render={case['metrics']['self_inspection']['render_model_views']}"
               + ("" if not failed else "; " + "; ".join(f"{check['id']}: {check['detail']}" for check in failed)))
    revision, dirty = _quality_git_state()
    report = quality.summarize(cases, "trajectory-fake", revision, dirty,
                               {"path": os.path.relpath(path, REPO), "version": data["version"], "sha256": digest}, shape="fake")
    directory = report_dir or os.path.join(tempfile.gettempdir(), "plinth-agent-quality")
    json_path, markdown_path = quality.write_report(report, directory, "agent-quality-trajectory")
    print(f"# agent quality report: {json_path} and {markdown_path}", flush=True)
    return report


def _image_self_check_summaries(api, session):
    status, body = api.json("GET", f"/api/chat/sessions/{session}/messages")
    messages = body if isinstance(body, list) else body.get("messages", [])
    summaries = []
    for message in messages:
        raw = message.get("toolCalls")
        if not raw:
            continue
        try:
            calls = json.loads(raw) if isinstance(raw, str) else raw
        except ValueError:
            continue
        for call in calls if isinstance(calls, list) else []:
            if call.get("name") == "inspect_image" and call.get("summary"):
                summaries.append(call["summary"])
    return summaries


def _image_self_check_refusal(work, session):
    """The latest turn's tool results live in the checkpoint, not the messages wire."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/main/app.db?mode=ro", uri=True)
        db.row_factory = sqlite3.Row
        row = db.execute("SELECT checkpoint_json FROM go_chat_turns WHERE session_id=? ORDER BY rowid DESC LIMIT 1",
                         (session,)).fetchone()
        db.close()
    except sqlite3.Error:
        return ""
    if not row or not row["checkpoint_json"]:
        return ""
    try:
        checkpoint = json.loads(row["checkpoint_json"])
    except ValueError:
        return ""
    for message in checkpoint.get("completed") or []:
        content = str(message.get("Content") or message.get("content") or "")
        if "不适合作为 3D 源" in content:
            return content
    return ""


def _image_self_check_send(api, session, content, model, replies_before):
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages",
                         {"content": content, "creative_domain": "model-3d", "ai_model": model})
    if status not in (200, 201, 202):
        return False
    end = time.time() + 60
    while time.time() < end:
        if assistant_reply_count(api, session) > replies_before:
            return True
        time.sleep(0.5)
    return False


def _checkpoint_completed_contents(work, stack, session):
    """The turn checkpoint's completed tool messages, which the messages wire does
    not carry (the #245 refusal helper reads the same store)."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        db.row_factory = sqlite3.Row
        row = db.execute("SELECT checkpoint_json FROM go_chat_turns WHERE session_id=? ORDER BY rowid DESC LIMIT 1",
                         (session,)).fetchone()
        db.close()
    except sqlite3.Error:
        return []
    if not row or not row["checkpoint_json"]:
        return []
    try:
        checkpoint = json.loads(row["checkpoint_json"])
    except ValueError:
        return []
    contents = []
    for message in checkpoint.get("completed") or []:
        content = message.get("Content") or message.get("content")
        if content:
            contents.append(str(content))
    return contents


def _checkpoint_content_with(work, stack, session, needle, start=""):
    for content in reversed(_checkpoint_completed_contents(work, stack, session)):
        if needle in content and (not start or content.startswith(start)):
            return content
    return ""


def fake_request_bodies(path):
    """The recent POST bodies the fake upstream served for path, oldest first.
    The fake exposes them only for this script (a test-only debug route), so
    the scenario can assert the tool descriptions the Agent really received."""
    url = (f"http://127.0.0.1:{FAKE_PORT}/fake/control/requests?path="
           + urllib.parse.quote(path, safe=""))
    try:
        with urllib.request.urlopen(url, timeout=10) as response:
            bodies = json.loads(response.read())
    except (OSError, ValueError):
        return []
    return [body for body in bodies if isinstance(body, dict)]


def _tool_descriptions(request_body):
    tools = {}
    for tool in request_body.get("tools") or []:
        function = tool.get("function") or {}
        name = function.get("name")
        if name:
            tools[name] = function.get("description") or ""
    return tools


def _prepared_prompt(work, stack, session, needle):
    """The frozen prompt of the session's prepared input whose text carries
    needle; the prepared input is what the server really submitted."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        db.row_factory = sqlite3.Row
        rows = db.execute("SELECT payload_json FROM generation_prepared_inputs "
                          "WHERE session_id=? ORDER BY rowid DESC", (session,)).fetchall()
        db.close()
    except sqlite3.Error:
        return ""
    for row in rows:
        try:
            payload = json.loads(row["payload_json"])
        except ValueError:
            continue
        normalized = payload.get("normalized_input") or {}
        prompt = normalized.get("prompt")
        if isinstance(prompt, str) and needle in prompt:
            return prompt
    return ""


def _offering_turn(api, session, content, domain, model):
    before = assistant_reply_count(api, session)
    body = {"content": content, "creative_domain": domain, "ai_model": model}
    # #1085: the reply is visible a moment before the previous turn row is
    # stored as finished, so a back-to-back send can still meet the busy-session
    # 409; wait that out like _quality_send does.
    end = time.time() + 30
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    while status == 409 and time.time() < end:
        time.sleep(0.5)
        status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    if status not in (200, 201, 202):
        return False
    end = time.time() + 45
    while time.time() < end:
        if assistant_reply_count(api, session) > before:
            return True
        time.sleep(0.5)
    return False


def scenario_offering_knowledge(work, stack_binary, processes, catalog):
    """#249: shipped Offering knowledge, derived model choices, purpose coverage,
    prompt transparency and the pre-submit refusal all on the fake stack."""
    disabled_id = "tripo/tripo-p2/text-to-3d"
    child, api = start_stack(processes, stack_binary, work, "offering-knowledge", catalog, GOOD_KEY)
    try:
        status, body = api.json("GET", "/api/v1/offerings")
        offerings = {item["id"]: item for item in body.get("offerings", [])}
        knowledge = (offerings.get("meshy/nano-banana-3/text-to-image") or {}).get("knowledge") or {}
        ok = (status == 200 and knowledge.get("strengths") and knowledge.get("weaknesses")
              and knowledge.get("limitations")
              and "prompt" not in knowledge and "reference_use" not in knowledge and "sources" not in knowledge)
        record("#249 public Offering knowledge", bool(ok),
               f"{len(offerings)} public offerings; knowledge keys={sorted(knowledge)}")
        status, english_body = api.json("GET", "/api/v1/offerings", headers={"Accept-Language": "en"})
        english = {item["id"]: item for item in (english_body.get("offerings") or [])}
        translated = (english.get("meshy/nano-banana-3/text-to-image") or {}).get("knowledge") or {}
        translated_strengths = translated.get("strengths") or []
        record("#249 public Offering knowledge follows the request language",
               status == 200 and bool(translated_strengths)
               and translated_strengths[0].startswith("Google's Nano Banana 3 served by Meshy;"),
               f"status={status} strengths={translated_strengths[:1]}")
        record("#249 a disabled Offering leaves the public list", disabled_id not in offerings,
               f"disabled={disabled_id} present={disabled_id in offerings}")

        # The catalog data promises purpose coverage and the low-poly multiview
        # override; this is the loaded file, not a hand-written copy.
        with open(catalog, encoding="utf-8") as handle:
            document = json.load(handle)
        usage = document["application"]["chat"]["model3d_usage"]
        game = next(profile for profile in usage["profiles"] if profile["id"] == "game_character")
        override = game.get("parameter_overrides", {}).get("tripo/tripo-v3.1-multiview/image-to-3d", {})
        # #294: the character keeps Tripo on triangle output (a P2 task with quad
        # output delivers an FBX and no GLB); smart low poly accepts at most
        # 20000 triangles.
        covered = usage.get("override_coverage_required") is True and override.get("face_limit") == 20000 \
            and "quad" not in override and override.get("smart_low_poly") is True
        record("#249 purpose override coverage", covered,
               f"required={usage.get('override_coverage_required')} multiview={override}")

        # #456: every purpose delivers all six formats. The game purposes keep the
        # advanced export on all six, and print leaves the format set to the
        # Offering default (all six on the basic conversion), so neither narrows it.
        advanced = (override.get("export_texture_format") == "PNG" and override.get("export_texture_size") == "2k"
                    and override.get("export_pivot_bottom_center") is True)
        print_profile = next(profile for profile in usage["profiles"] if profile["id"] == "print")
        print_tripo = print_profile.get("parameter_overrides", {}).get("tripo/tripo-h3.5/text-to-3d")
        record("#456 the purposes deliver all six formats",
               advanced and "output_formats" not in override and print_tripo is None
               and "tripo/tripo-h3.5/text-to-3d" in (print_profile.get("overrides_not_needed") or []),
               f"advanced={advanced} game_formats={override.get('output_formats')} print_override={print_tripo}")

        session = new_session(api)
        api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
        model = next((item["model_id"] for item in offerings.values()
                      if item.get("available") and item.get("capability") == "text-to-3d"), "")
        # #382: list_offerings without a capability or model is the ids-only view
        # (no knowledge, so a round-trip stays small); the knowledge projection
        # is what the call returns once it names the capability it is choosing in.
        def _list_offerings(capability):
            marker = '[[fake:tool:list_offerings {"capability":"%s"}]]' % capability if capability \
                else "[[fake:tool:list_offerings {}]]"
            if not _offering_turn(api, session, "列一下可用模型 " + marker, "model-3d", model):
                return None
            content = _checkpoint_content_with(work, "offering-knowledge", session,
                                               '"capabilities"', start='{"capabilities"')
            try:
                projected = json.loads(content) if content else {}
            except ValueError:
                projected = {}
            by_id = {}
            for capability_view in projected.get("capabilities") or []:
                for offering in capability_view.get("offerings") or []:
                    by_id[offering.get("offering_id")] = offering
            return by_id

        ids_only = _list_offerings("")
        image_view = _list_offerings("text-to-image")
        model_view = _list_offerings("text-to-3d")
        if ids_only is None or image_view is None or model_view is None:
            record("#249 list_offerings turn", False, "turn did not finish")
        else:
            sample = image_view.get("meshy/nano-banana-3/text-to-image", {})
            sample_knowledge = sample.get("knowledge") or {}
            record("#249 list_offerings projects knowledge",
                   bool(sample_knowledge.get("strengths")) and bool(sample_knowledge.get("prompt"))
                   and "sources" not in sample_knowledge
                   and "meshy/meshy-7.5/text-to-3d" in ids_only
                   and not any(item.get("knowledge") for item in ids_only.values()),
                   f"projected={len(image_view)} knowledge keys={sorted(sample_knowledge)} "
                   f"ids_only={len(ids_only)} (no knowledge)")
            record("#249 list_offerings follows the enabled Offerings",
                   disabled_id not in ids_only and disabled_id not in model_view
                   and "meshy/meshy-7.5/text-to-3d" in model_view,
                   f"disabled_id present={disabled_id in ids_only or disabled_id in model_view} "
                   f"text-to-3d={len(model_view)}")

        # A prompt over the variant's 20-character limit is refused before a
        # Task exists: no card, no charge. The session's explicit 3D model makes
        # the tool descriptions carry that model's own writing guidance.
        api.json("PUT", f"/api/v1/chat/sessions/{session}/model3d", {"explicit_model_3d": "meshy-7.5"})
        before_tasks = {task.get("id") for task in session_tasks(api, session)}
        marker = ('[[fake:tool:create_model_3d {"prompt":"a very long prompt that exceeds the limit",'
                  '"model":"meshy-7.5"}]]')
        if not _offering_turn(api, session, "做一个模型 " + marker, "model-3d", "meshy-7.5"):
            record("#249 over-limit prompt", False, "turn did not finish")
        else:
            content = _checkpoint_content_with(work, "offering-knowledge", session, "上限 20 个字符")
            new_tasks = {task.get("id") for task in session_tasks(api, session)} - before_tasks
            record("#249 over-limit prompt is refused before submission", bool(content) and not new_tasks,
                   f"refusal={'yes' if content else 'no'} new_tasks={len(new_tasks)}")
            descriptions = {}
            for body in reversed(fake_request_bodies("/openai/v1/chat/completions")):
                candidate = _tool_descriptions(body)
                if "create_model_3d" in candidate and "create_model_3d_from_image" in candidate:
                    descriptions = candidate
                    break
            guidance = descriptions.get("create_model_3d", "")
            no_text = descriptions.get("create_model_3d_from_image", "")
            record("#249 tool descriptions carry the selected model's writing guidance",
                   "Prompt guidance for Meshy 7.5" in guidance
                   and "text prompt: the service reads the text prompt" in guidance
                   and "aim for 30-60 words" in guidance
                   and "When this tool uses the selected model (Meshy 7.5)" in no_text
                   and "not sent to this service" in no_text,
                   f"guidance={guidance[:80]!r} no_text={no_text[:80]!r}")

        # A reference-image prompt is rewritten by the reference template; the
        # result names the exact text and the layer that changed it. The
        # reference is a picture a Task really generated, so the chat reference
        # policy accepts it.
        session2 = new_session(api)
        api.json("PUT", f"/api/v1/chat/sessions/{session2}/approval", {"approvalMode": "auto"})
        generated = step(api, offerings, "#249 final_prompt reference picture",
                         "openai/gpt-image-2/text-to-image", "text-to-image",
                         {"prompt": "a red cube on a table"}, session2)
        picture = ""
        if generated and generated.get("state") == "SUCCEEDED":
            picture = next((asset.get("url") for asset in generated.get("assets") or []
                            if asset.get("role") == "image"), "")
        if not picture:
            record("#249 final_prompt", False, "reference picture generation failed")
        else:
            marker = '[[fake:tool:refine_image {"prompt":"make the cube blue"}]]'
            before = assistant_reply_count(api, session2)
            # No workspace picker model: the session's default 2D purpose
            # recommends the image-to-image offering (#239), so the prompt
            # layers are the only thing this scenario varies.
            status, _ = api.json("POST", f"/api/chat/sessions/{session2}/messages",
                                 {"content": "改成蓝色 " + marker, "image_urls": [picture],
                                  "creative_domain": "image"})
            end = time.time() + 60
            while status in (200, 201, 202) and time.time() < end and assistant_reply_count(api, session2) <= before:
                time.sleep(0.5)
            content = _checkpoint_content_with(work, "offering-knowledge", session2, '"final_prompt"')
            result = {}
            try:
                result = json.loads(content) if content else {}
            except ValueError:
                result = {}
            note = result.get("prompt_note") or {}
            layers = note.get("layers") or []
            record("#249 final_prompt is the submitted text",
                   isinstance(result.get("final_prompt"), str) and "make the cube blue" in result["final_prompt"]
                   and bool(layers),
                   f"final_prompt={str(result.get('final_prompt'))[:80]!r} layers={[l.get('layer') for l in layers]}")
            prepared_prompt = _prepared_prompt(work, "offering-knowledge", session2, "make the cube blue")
            record("#249 final_prompt is the frozen prepared input",
                   bool(prepared_prompt) and result.get("final_prompt") == prepared_prompt
                   and any(layer.get("layer") == "参考图模板" for layer in layers),
                   f"prepared={prepared_prompt[:80]!r} final={str(result.get('final_prompt'))[:80]!r} "
                   f"layers={[l.get('layer') for l in layers]}")
    finally:
        processes.stop(child)


def scenario_image_self_check(api, offerings, work):
    """#245: inspect_image checklists and the image-to-3D input gate on the fake stack."""
    session = new_session(api)
    api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
    model = next((item["model_id"] for item in offerings.values()
                  if item.get("available") and item.get("capability") == "text-to-3d"), "")
    if model:
        api.json("PUT", f"/api/v1/chat/sessions/{session}/model3d", {"explicit_model_3d": model})
    white, red = (250, 250, 250), (200, 30, 30)
    pictures = [
        ("good", make_picture(128, 128, white, [((40, 32, 88, 96), red)])),
        ("busy", make_picture(128, 128, lambda x, y: (0, 0, 0) if (x // 8 + y // 8) % 2 else (255, 255, 255),
                              [((40, 32, 88, 96), red)])),
        ("multi", make_picture(128, 128, white, [((20, 40, 48, 88), red), ((80, 40, 108, 88), red)])),
        ("edge", make_picture(128, 128, white, [((0, 40, 40, 88), red)])),
    ]
    urls = []
    for name, data in pictures:
        status, body = api.upload("/api/v1/assets", "file", name + ".png", data, "image/png")
        asset_id = body.get("id") if status in (200, 201) else None
        if not asset_id:
            record("#245 sample upload", False, f"{name}: HTTP {status}")
            return
        urls.append(f"/api/v1/assets/{asset_id}")
    replies = assistant_reply_count(api, session)
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages",
                         {"content": "这四张图是素材", "image_urls": urls, "creative_domain": "model-3d", "ai_model": model})
    if status not in (200, 201, 202):
        record("#245 sample attachments", False, f"send {status}")
        return
    end = time.time() + 30
    handles = []
    while time.time() < end and len(handles) < 4:
        time.sleep(0.3)
        _, body = api.json("GET", f"/api/chat/sessions/{session}/messages")
        messages = body if isinstance(body, list) else body.get("messages", [])
        for message in messages:
            for attachment in message.get("attachments") or []:
                if attachment.get("kind") == "image" and attachment.get("handle"):
                    handles.append(attachment["handle"])
        handles = list(dict.fromkeys(handles))
    if len(handles) < 4:
        record("#245 sample handles", False, f"handles={handles}")
        return
    expected = {"good": 0, "busy": 1, "multi": 1, "edge": 1}
    for index, (name, _data) in enumerate(pictures):
        before = assistant_reply_count(api, session)
        marker = '[[fake:tool:inspect_image {"image":"' + handles[index] + '","checklist":"3d_input"}]]'
        if not _image_self_check_send(api, session, "检查 " + marker, model, before):
            record(f"#245 inspect_image {name}", False, "turn did not finish")
            continue
        summaries = _image_self_check_summaries(api, session)
        summary = next((item for item in reversed(summaries) if item.get("handle") == handles[index]), None)
        failed = (summary or {}).get("checks", {}).get("failed")
        ok = summary is not None and ((failed == 0) if expected[name] == 0 else (failed or 0) >= expected[name])
        record(f"#245 inspect_image {name}", ok, f"handle={handles[index]} failed={failed} summary={summary}")
    before_tasks = {task.get("id") for task in session_tasks(api, session)}
    before = assistant_reply_count(api, session)
    bad = json.dumps({"prompt": "a prop", "reference_handles": [handles[1]]}, ensure_ascii=False, separators=(",", ":"))
    _image_self_check_send(api, session, "提交 3D [[fake:tool:create_model_3d_from_image " + bad + "]]", model, before)
    refusal = _image_self_check_refusal(work, session)
    new_tasks = {task.get("id") for task in session_tasks(api, session)} - before_tasks
    record("#245 3D input gate refuses a busy picture", bool(refusal) and not new_tasks,
           f"refusal={'yes' if refusal else 'no'} tasks={len(new_tasks)}")
    before = assistant_reply_count(api, session)
    override = json.dumps({"prompt": "a prop", "reference_handles": [handles[1]],
                           "input_override_reason": "the person asked to keep the photo background"},
                          ensure_ascii=False, separators=(",", ":"))
    _image_self_check_send(api, session, "提交 3D [[fake:tool:create_model_3d_from_image " + override + "]]", model, before)
    task = None
    end = time.time() + 60
    while time.time() < end and task is None:
        for candidate in session_tasks(api, session):
            if candidate.get("id") not in before_tasks:
                task = candidate
                break
        time.sleep(0.5)
    if task is not None:
        task = wait_task(api, task["id"], 90)
    record("#245 3D input gate accepts an override reason", bool(task) and task.get("state") == "SUCCEEDED",
           f"task={task.get('id') if task else None} state={task.get('state') if task else None}")


def _work_ledger_checkpoint(work, session, stack="main"):
    """The newest turn checkpoint of the session: the request the model got and
    this round's tool receipts. The checkpoint stores Go field names; older
    records may carry lowercase keys, so both spellings are accepted."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        db.row_factory = sqlite3.Row
        row = db.execute("SELECT checkpoint_json FROM go_chat_turns WHERE session_id=? ORDER BY rowid DESC LIMIT 1",
                         (session,)).fetchone()
        db.close()
    except sqlite3.Error:
        return {}
    if not row or not row["checkpoint_json"]:
        return {}
    try:
        return json.loads(row["checkpoint_json"])
    except ValueError:
        return {}


def _chat_request_system_prompt(body):
    """The system message of one recorded chat completion, or "" when the body
    is not a request that carried a conversation to a model."""
    messages = [message for message in body.get("messages") or [] if isinstance(message, dict)]
    if not str(body.get("model") or ""):
        return ""
    if not any(str(message.get("role") or "") != "system" for message in messages):
        return ""
    for message in messages:
        if str(message.get("role") or "") != "system":
            continue
        content = message.get("content")
        if isinstance(content, str):
            return content
        return "\n".join(str(part.get("text") or "") for part in content or [] if isinstance(part, dict))
    return ""


def _chat_request_systems():
    """The system prompt of every chat completion the fake upstream served,
    newest first. The fake archives the body of each request it handled, so a
    prompt read here is one the model really received. Neither other store can
    answer: a finished turn's checkpoint drops its request (#382), and the
    fake's per-request record keeps only a summary of each message."""
    prompts = []
    for body in reversed(fake_request_bodies(CHAT_COMPLETIONS_PATH)):
        prompt = _chat_request_system_prompt(body)
        if prompt:
            prompts.append(prompt)
    return prompts


def _system_prompt_with(needle, seconds=20):
    """Wait for a request the model received whose system prompt carries the
    text, and return that prompt. Every recorded request is scanned newest
    first, so a later turn landing never hides the one that answers."""
    end = time.time() + seconds
    systems = []
    while time.time() < end:
        systems = _chat_request_systems()
        for system in systems:
            if needle in system:
                return system
        time.sleep(0.5)
    return systems[0] if systems else ""


def _system_prompt_with_all(needles, seconds=60):
    """Wait for a request the model received whose system prompt carries every
    text; the newest such prompt answers, older ones still can while it lands."""
    end = time.time() + seconds
    systems = []
    while time.time() < end:
        systems = _chat_request_systems()
        for system in systems:
            if all(needle in system for needle in needles):
                return system
        time.sleep(0.5)
    return systems[0] if systems else ""


def _work_ledger_wait_system(work, session, needle, seconds=20, stack="main"):
    """Wait until a request the model received carries a marker in its system
    prompt. The work and stack arguments name the session the caller is reading;
    the prompt itself comes from the fake's record of what it served, because a
    finished turn's checkpoint keeps no request."""
    return _system_prompt_with(needle, seconds)


def _work_ledger_request_marker(work, session, stack, marker, seconds=120):
    """Wait for a request the model received whose user message carries the
    marker; returns (checkpoint, system prompt). A compaction can delay the
    turn, so every recorded request is read rather than only the newest."""
    end = time.time() + seconds
    while time.time() < end:
        for body in reversed(fake_request_bodies(CHAT_COMPLETIONS_PATH)):
            messages = [message for message in body.get("messages") or [] if isinstance(message, dict)]
            if not any(str(message.get("role") or "") == "user" and marker in str(message.get("content") or "")
                       for message in messages):
                continue
            return _work_ledger_checkpoint(work, session, stack), _chat_request_system_prompt(body)
        time.sleep(0.5)
    return {}, ""


def _self_check_limit_texts(catalog_path):
    """Every Schema-declared self-check limit sentence: the default-locale text
    and each locale bundle's override. The receipt follows the session language
    (#632), so the check reads the declaration instead of a literal."""
    with open(catalog_path, encoding="utf-8") as handle:
        application = json.load(handle)["application"]
    key = "chat.self_check.texts.limit_reached"
    declared = [application["chat"]["self_check"]["texts"]["limit_reached"]]
    for bundle in ((application.get("localization") or {}).get("bundles") or {}).values():
        text = (bundle.get("fields") or {}).get(key)
        if text:
            declared.append(text)
    return [text for text in declared if text]


def _self_check_limit_refusals_now(work, session, declared):
    """The session's receipts that carry one of the declared limit sentences
    in full, read once over every turn (SQLite LIMIT -1): a recent window would
    drop an old refusal as new turns arrive and break the before/after count."""
    found = []
    for needle in declared:
        _, texts = _self_check_results_recent(work, session, needle, limit=-1)
        found.extend(text for text in texts if needle in text)
    return found


def _self_check_limit_refusal_texts(work, session, declared, seconds=60, before=0):
    """Receipts that carry one of the declared limit sentences in full, waiting
    up to seconds until there are more than `before` of them (the count read
    before the turn, so an earlier turn's refusal in the same session does not
    satisfy a later check). A refusal for any other reason does not count;
    returns [] when no new one appeared."""
    deadline = time.time() + seconds
    while True:
        found = _self_check_limit_refusals_now(work, session, declared)
        if len(found) > before or time.time() >= deadline:
            break
        time.sleep(0.5)
    return found if len(found) > before else []


def _self_check_results_recent(work, session, needle, limit=24):
    """Parse every recent checkpoint's tool receipts; return the JSON objects
    and the plain texts carrying the needle."""
    import sqlite3
    parsed, texts = [], []
    try:
        db = sqlite3.connect(f"file:{work}/self-check/app.db?mode=ro", uri=True)
        db.row_factory = sqlite3.Row
        rows = db.execute("SELECT checkpoint_json FROM go_chat_turns WHERE session_id=? ORDER BY rowid DESC LIMIT ?",
                          (session, limit)).fetchall()
        db.close()
    except sqlite3.Error:
        return parsed, texts
    for row in rows:
        try:
            checkpoint = json.loads(row["checkpoint_json"])
        except ValueError:
            continue
        for message in checkpoint.get("completed") or []:
            content = str(message.get("Content") if "Content" in message else message.get("content") or "")
            if not content:
                continue
            try:
                value = json.loads(content)
            except ValueError:
                if needle in content:
                    texts.append(content)
                continue
            parsed.append(value)
            if needle in content:
                texts.append(content)
    return parsed, texts


def _work_ledger_wait_system_all(work, session, needles, seconds=60, stack="main"):
    """Wait until one request the model received carries every needle in its
    system prompt; work and stack name the session, as in _work_ledger_wait_system."""
    return _system_prompt_with_all(needles, seconds)


def _work_ledger_completed(checkpoint):
    for key in ("Completed", "completed"):
        value = checkpoint.get(key)
        if isinstance(value, list):
            return value
    return []


def _work_ledger_tool_contents(checkpoint):
    contents = []
    for message in _work_ledger_completed(checkpoint):
        content = message.get("Content") if "Content" in message else message.get("content")
        if content:
            contents.append(str(content))
    return contents


def _work_ledger_plain_turn(api, session, content, creative_domain="image", image_urls=None, ai_model=None):
    """Send one turn whose reply needs no Task and wait for the final answer."""
    replies = assistant_reply_count(api, session)
    body = {"content": content}
    if creative_domain:
        body["creative_domain"] = creative_domain
    if image_urls:
        body["image_urls"] = image_urls
    if ai_model:
        body["ai_model"] = ai_model
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    if status not in (200, 201, 202):
        return False
    end = time.time() + 60
    while time.time() < end:
        if assistant_reply_count(api, session) > replies:
            return True
        time.sleep(0.5)
    return False


def _work_ledger_selection_turn(api, session, content, asset_id, task_id):
    """Send one plain turn that selects an existing generated object. The
    selection is persisted in the turn options, which is the existing fact the
    ledger's rejected-direction projection reads."""
    replies = assistant_reply_count(api, session)
    body = {"content": content, "creative_domain": "image",
            "selection": [{"kind": "image", "assetId": asset_id, "taskId": task_id}]}
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    if status not in (200, 201, 202):
        return False
    end = time.time() + 60
    while time.time() < end:
        if assistant_reply_count(api, session) > replies:
            return True
        time.sleep(0.5)
    return False


def _work_ledger_marker(tool, arguments):
    return "[[fake:tool:" + tool + " " + json.dumps(arguments, ensure_ascii=False, separators=(",", ":")) + "]]"


def _work_ledger_log_text(work):
    text = ""
    for root, dirs, files in os.walk(work):
        for name in files:
            if os.path.basename(root) != "logs" and name != "stack.log":
                continue
            try:
                with open(os.path.join(root, name), encoding="utf-8", errors="replace") as handle:
                    text += handle.read()
            except OSError:
                pass
    return text


def _mask_send(api, session, body):
    """Send one turn, retrying briefly while the previous turn's stream is still active."""
    end = time.time() + 30
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    while status == 409 and time.time() < end:
        time.sleep(0.5)
        status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    return status in (200, 201, 202)


def _mask_wait_turn(api, session, replies, seconds=90):
    end = time.time() + seconds
    while time.time() < end:
        if assistant_reply_count(api, session) > replies:
            return True
        time.sleep(0.5)
    return False


def _mask_approve(api, session, seconds=30):
    end = time.time() + seconds
    while time.time() < end:
        pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items", [])
        if pending:
            return pending[0]
        time.sleep(0.5)
    return None


def _mask_new_task(api, session, before, seconds=90):
    """The finished Task this turn created, or {} when none appeared."""
    end = time.time() + seconds
    while time.time() < end:
        fresh = [item for item in session_tasks(api, session) if item.get("id") not in before]
        if fresh:
            return wait_task(api, fresh[0]["id"], seconds)
        time.sleep(0.5)
    return {}


def scenario_mask_selection(api, offerings, work):
    """#244: a painted selection is a frozen canvas input; refine_image binds it
    into the Offering's mask parameter, the approval card shows the mask input,
    the fake upstream changes only the masked pixels, a model without masks is
    refused without creating a Task, and the read-only create_selection_mask
    tool makes a usable mask for a later refine. An artboard snapshot of another
    format than the PNG mask is refused before the turn (#583). Fake only.

    Cross-user denial is not observable here (the development mock login makes
    every request the one mock user, see check_delivery); internal/chat and
    internal/transport/httpapi tests cover it."""
    import l5_common
    import mask_composite

    session = new_session(api)
    # The private Catalog puts 2D edits into the manual capabilities, so this scenario asks
    # for the strict mode itself (#415); the shipped default is auto.
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "manual"})
    if status != 200:
        record("#244 mask: manual approval mode", False, f"PUT {status}")
        return
    model = "gpt-image-2.6-sunburst"
    size = 64
    red = (200, 40, 40)
    source = make_picture(size, size, (235, 235, 235), [((16, 16, 48, 48), red)])
    mask = make_rgba_picture(size, size, (16, 16, 48, 48))
    source_id = upload_asset(api, "mask-source.png", source, "image/png")
    mask_id = upload_asset(api, "selection-mask.png", mask, "image/png")
    if not source_id or not mask_id:
        record("#244 mask fixtures upload", False, f"source={source_id} mask={mask_id}")
        return

    # (#583) an artboard snapshot of another format than the PNG mask is refused
    # with its own 400 before any turn starts: no message, no Task, no conversion.
    jpeg_id = upload_asset(api, "board.jpg", JPEG_64, "image/jpeg")
    jpeg_session = new_session(api)
    status, refusal = api.json("POST", f"/api/chat/sessions/{jpeg_session}/messages", {
        "content": "把这里改成蓝色", "creative_domain": "image", "ai_model": model,
        "selection": [{"kind": "image", "assetId": jpeg_id, "url": f"/api/v1/assets/{jpeg_id}"}],
        "inputSource": "canvas", "selectionMask": {"maskAssetId": mask_id}})
    status_messages, messages = api.json("GET", f"/api/chat/sessions/{jpeg_session}/messages")
    stored = None
    if status_messages == 200:
        stored = messages if isinstance(messages, list) else messages.get("messages", [])
    record("#583 JPEG artboard snapshot with a PNG mask is refused before the turn",
           bool(jpeg_id) and status == 400 and "格式不一致" in json.dumps(refusal, ensure_ascii=False)
           and not session_tasks(api, jpeg_session) and stored == [],
           f"upload={jpeg_id} status={status} body={refusal} messages={status_messages}/{stored}")

    selection = [{"kind": "image", "assetId": source_id, "url": f"/api/v1/assets/{source_id}"}]
    marker = ('[[fake:tool:refine_image {"prompt":"make the selected area blue","model":"' + model + '"}]]')
    body = {"content": "把这里改成蓝色 " + marker, "creative_domain": "image", "ai_model": model,
            "selection": selection, "inputSource": "canvas",
            "selectionMask": {"maskAssetId": mask_id}}
    before_tasks = {item.get("id") for item in session_tasks(api, session)}
    # The create_selection_mask turn targets the generated result of this turn
    # when it succeeds: @selected then carries TaskID+AssetID, the attachment
    # shape whose asset lives in the Task store (regression: reading the input
    # store first made generated pictures unreadable).
    use_selection = selection
    if not _mask_send(api, session, body):
        record("#244 canvas mask turn", False, "send refused")
    else:
        card = _mask_approve(api, session)
        inputs = (card or {}).get("inputs") or []
        mask_inputs = [item for item in inputs if item.get("parameter") == "mask"]
        prepared = _latest_prepared_input(work, "mask", session)
        normalized = prepared.get("normalized_input") or {}
        ok_card = (bool(mask_inputs) and mask_inputs[0].get("asset_id") == mask_id
                   and bool((card or {}).get("mask_note")))
        record("#244 approval card shows the mask input and the local-edit note", ok_card,
               f"mask_inputs={mask_inputs} mask_note={(card or {}).get('mask_note')}")
        record("#244 executor binds the frozen mask into the Offering mask parameter",
               normalized.get("mask") == mask_id,
               f"mask={normalized.get('mask')} offering={prepared.get('offering_id')}")
        if card:
            api.json("PUT", f"/api/v1/tasks/grants/{card['request_id']}", decision_body(api, "approve"))
        task = _mask_new_task(api, session, before_tasks)
        ok = task.get("state") == "SUCCEEDED"
        outside_same = inside_changed = False
        if ok and task.get("assets"):
            status, output, _headers = api.call("GET", task["assets"][0]["url"])
            if status == 200:
                try:
                    width, height, rows = l5_common.decode_png(output)
                    swidth, sheight, source_rows = l5_common.decode_png(source)
                    if (width, height) == (swidth, sheight):
                        outside_same = all(
                            rows[y][3 * x:3 * x + 3] == source_rows[y][3 * x:3 * x + 3]
                            for y in range(height) for x in range(width)
                            if not (16 <= x < 48 and 16 <= y < 48))
                        inside_changed = any(
                            rows[y][3 * x:3 * x + 3] != source_rows[y][3 * x:3 * x + 3]
                            for y in range(16, 48) for x in range(16, 48))
                except ValueError as error:
                    outside_same = inside_changed = False
                    record("#244 output decodes", False, str(error))
        record("#244 masked generation succeeds and changes only the selection", ok and outside_same and inside_changed,
               f"state={task.get('state')} outside_same={outside_same} inside_changed={inside_changed}")
        if ok and task.get("assets") and task["assets"][0].get("id"):
            use_selection = [{"kind": "image", "assetId": task["assets"][0]["id"], "taskId": task["id"]}]

    mask_composite.check_transparent_parts(sys.modules[__name__], api, work, session, model)

    # (b) a model without a mask parameter is refused: no Task, no whole-image redraw.
    gemini = "gemini-nano-banana-3"
    before_tasks = {item.get("id") for item in session_tasks(api, session)}
    before_replies = assistant_reply_count(api, session)
    refusal_marker = ('[[fake:tool:refine_image {"prompt":"make the selected area blue","model":"' + gemini + '"}]]')
    refusal_body = {"content": "把这个区域改蓝 " + refusal_marker, "creative_domain": "image", "ai_model": gemini,
                    "selection": selection, "inputSource": "canvas",
                    "selectionMask": {"maskAssetId": mask_id}}
    if not _mask_send(api, session, refusal_body):
        record("#244 mask-unsupported model refusal", False, "send refused")
    else:
        _mask_wait_turn(api, session, before_replies)
        contents = _checkpoint_completed_contents(work, "mask", session)
        refused = any("不支持蒙版" in content for content in contents)
        new_tasks = {item.get("id") for item in session_tasks(api, session)} - before_tasks
        no_card = not api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items")
        record("#244 mask-unsupported model refusal", refused and not new_tasks and no_card,
               f"refused={refused} new_tasks={len(new_tasks)} no_card={no_card}")

    # (c) create_selection_mask builds a region mask from the generated result,
    # the reply shows it, and that URL works as refine_image's mask.
    record("#244 create_selection_mask targets a generated result", use_selection is not selection,
           f"selection={use_selection}")
    before_replies = assistant_reply_count(api, session)
    tool_marker = '[[fake:tool:create_selection_mask {"image":"@selected","mode":"region","x0":8,"y0":8,"x1":24,"y1":24}]]'
    tool_body = {"content": "圈出这里 " + tool_marker, "creative_domain": "image", "ai_model": model,
                 "selection": use_selection, "inputSource": "canvas"}
    mask_url = ""
    if not _mask_send(api, session, tool_body):
        record("#244 create_selection_mask", False, "send refused")
    else:
        _mask_wait_turn(api, session, before_replies)
        contents = _checkpoint_completed_contents(work, "mask", session)
        for content in contents:
            try:
                parsed = json.loads(content)
            except ValueError:
                continue
            if isinstance(parsed, dict) and parsed.get("mask_url"):
                mask_url = parsed["mask_url"]
        messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
        messages = messages if isinstance(messages, list) else messages.get("messages", [])
        shown = any(mask_url and mask_url in (message.get("imageUrls") or []) for message in messages)
        record("#244 create_selection_mask returns a mask URL shown in the reply", bool(mask_url) and shown,
               f"mask_url={mask_url} shown={shown}")
    if mask_url:
        before_tasks = {item.get("id") for item in session_tasks(api, session)}
        use_marker = ('[[fake:tool:refine_image {"prompt":"make the selected area blue","model":"' + model +
                      '","mask":"' + mask_url + '"}]]')
        use_body = {"content": "用这个蒙版改这里 " + use_marker, "creative_domain": "image", "ai_model": model,
                    "selection": selection, "inputSource": "canvas"}
        if not _mask_send(api, session, use_body):
            record("#244 generated mask drives refine_image", False, "send refused")
        else:
            card = _mask_approve(api, session)
            if card:
                api.json("PUT", f"/api/v1/tasks/grants/{card['request_id']}", decision_body(api, "approve"))
            task = _mask_new_task(api, session, before_tasks)
            record("#244 generated mask drives refine_image", task.get("state") == "SUCCEEDED",
                   f"state={task.get('state')} card={bool(card)}")


def scenario_work_ledger(api, offerings, work):
    """#248: the frozen production ledger survives history truncation and
    context compaction, the read-only get_production_step tool returns the
    full prompts and sources, the style anchor is injected verbatim, and the
    inspect_model leftovers reach the next turn. Fake only."""
    secret = "LEDGER-PROMPT-SECRET-9c41"
    long_prompt = ("a full-body concept art of a wandering ranger with a black cloak and a silver clasp, "
                   "standing in a misty pine forest, painted in warm gouache with visible brush strokes, "
                   "soft rim light, detailed leather boots and gloves, calm expression, muted earth palette, "
                   "centered composition, no text, no watermark, " + secret)
    if len(long_prompt) <= 120:
        record("#248 long prompt", False, f"{len(long_prompt)} characters")
        return
    session = new_session(api)
    status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
    if status != 200:
        record("#248 auto approval", False, f"{status} {body}")
        return
    # #239 makes the default 2D purpose recommend a different model than the
    # workspace picker's; the ledger scenario is not about that conflict, so it
    # pins the text-to-image model explicitly like a person would. The call has
    # no reference picture, so it must stay text-to-image.
    status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/model2d",
                            {"explicit_model_2d": IMAGE_OFFERINGS["openai"][0]})
    if status != 200:
        record("#248 explicit 2D model", False, f"{status} {body}")
        return
    marker = _work_ledger_marker("refine_image", {"prompt": long_prompt})
    task, why, _approval = agent_tool_turn(api, session, "make the ranger " + marker, creative_domain="image",
                                               ai_model=IMAGE_OFFERINGS["openai"][0])
    if not task or why or task.get("state") != "SUCCEEDED":
        record("#248 first generation", False, why or f"state {(task or {}).get('state')}")
        return
    first_task_id = task["id"]
    first_prompt = ((task.get("input") or {}).get("prompt") or "")
    record("#248 first generation froze the long prompt", first_prompt == long_prompt,
           f"task={first_task_id} prompt_chars={len(first_prompt)}")
    if first_prompt != long_prompt:
        return
    # More than keep_recent_rounds user rounds so a manual compaction has work.
    for index in range(5):
        if not _work_ledger_plain_turn(api, session, f"keep thinking {index}", creative_domain="image"):
            record(f"#248 filler round {index}", False, "turn did not finish")
            return
    status, body = api.json("POST", f"/api/v1/chat/sessions/{session}/context/compaction")
    compactions = body.get("compactions") or []
    record("#248 manual compaction after the long prompt", status == 200 and bool(compactions),
           f"status={status} compactions={len(compactions)} body={body if status != 200 else ''}")
    if status != 200:
        return
    # Retrieve the full step through the read-only tool after compaction.
    read = _work_ledger_marker("get_production_step", {"step": first_task_id})
    if not _work_ledger_plain_turn(api, session, "show me the exact frozen step " + read, creative_domain="image"):
        record("#248 get_production_step turn", False, "turn did not finish")
        return
    checkpoint = _work_ledger_checkpoint(work, session)
    payload = None
    for content in _work_ledger_tool_contents(checkpoint):
        if '"raw_prompt"' in content:
            try:
                candidate = json.loads(content)
            except ValueError:
                continue
            if (candidate.get("step") or {}).get("task_id") == first_task_id:
                payload = candidate
                break
    step = (payload or {}).get("step") or {}
    ok = (step.get("raw_prompt") == long_prompt and step.get("final_prompt") == long_prompt
          and bool(step.get("parameters")) and "source" in (step.get("parameters") or [{}])[0])
    record("#248 get_production_step returns the full prompt and sources after compaction", ok,
           f"raw_chars={len(str(step.get('raw_prompt') or ''))} final_chars={len(str(step.get('final_prompt') or ''))} "
           f"parameters={len(step.get('parameters') or [])}")
    system = _work_ledger_wait_system(work, session, str(step.get("step") or first_task_id))
    record("#248 ledger summary is in the next turn's system prompt",
           bool(step.get("step")) and step.get("step") in system and first_task_id in system
           and "<<<WORK_LEDGER>>>" in system,
           f"step={step.get('step')} ledger={'yes' if '<<<WORK_LEDGER>>>' in system else 'no'}")
    if not ok:
        return
    # The next generation changes only the cloak, keeping every other byte.
    changed = step["final_prompt"].replace("black cloak", "red cloak")
    marker = _work_ledger_marker("refine_image", {"prompt": changed})
    second, why, _approval = agent_tool_turn(api, session, "only change the cloak to red " + marker, creative_domain="image",
                                             ai_model=IMAGE_OFFERINGS["openai"][0])
    new_prompt = ((second or {}).get("input") or {}).get("prompt") or ""
    record("#248 the edited prompt differs only in the cloak fragment",
           bool(second) and second.get("state") == "SUCCEEDED" and new_prompt == changed
           and "black cloak" not in new_prompt and new_prompt != first_prompt,
           f"state={(second or {}).get('state')} new_chars={len(new_prompt)}")
    # A rejected direction is projected from existing records: the person
    # selected the first result in a user message, then picked the second
    # result. No explicit-rejection write (#241) exists yet.
    first_asset = (task.get("assets") or [{}])[0]
    second_asset = (second.get("assets") or [{}])[0]
    if not first_asset.get("id") or not second_asset.get("id"):
        record("#248 rejected direction from existing selection records", False, "task assets without ids")
        return
    selected = _work_ledger_selection_turn(api, session, "keep this direction for now",
                                            first_asset["id"], first_task_id)
    status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/pick",
                            {"kind": "image", "assetId": second_asset["id"], "taskId": second["id"]})
    recorded = selected and status == 200
    if not recorded:
        record("#248 rejected direction from existing selection records", False,
               f"selection={selected} pick={status} {body if status != 200 else ''}")
        return
    # A read-only tool turn stores its request checkpoint; read the system
    # prompt that turn received after the pick moved.
    probe = _work_ledger_marker("get_production_step", {"step": second["id"]})
    if not _work_ledger_plain_turn(api, session, "confirm the kept step " + probe, creative_domain="image"):
        record("#248 rejected direction turn", False, "turn did not finish")
        return
    system = _work_ledger_wait_system(work, session, "不要再做")
    record("#248 rejected direction is projected from the existing records",
           "不要再做" in system and first_task_id in system and "已被后续选择取代" in system,
           f"block={'yes' if '不要再做' in system else 'no'} "
           f"task={'yes' if first_task_id in system else 'no'} "
           f"reason={'yes' if '已被后续选择取代' in system else 'no'}")
    # The style anchor is the existing session style lock, injected verbatim.
    status, uploaded = api.upload("/api/v1/assets", "file", "style-ref.png", make_png(), "image/png")
    asset_id = uploaded.get("id") if status in (200, 201) else None
    if not asset_id:
        record("#248 style reference upload", False, f"{status}")
        return
    reference_url = uploaded.get("url") or f"/api/v1/assets/{asset_id}"
    if not _work_ledger_plain_turn(api, session, "here is the style reference", creative_domain="image",
                                   image_urls=[reference_url]):
        record("#248 style reference turn", False, "turn did not finish")
        return
    status, messages = api.json("GET", f"/api/chat/sessions/{session}/messages")
    messages = messages if isinstance(messages, list) else messages.get("messages", [])
    handle = ""
    for message in messages:
        for attachment in message.get("attachments") or []:
            if attachment.get("asset_id") == asset_id or attachment.get("assetId") == asset_id:
                if attachment.get("handle"):
                    handle = attachment["handle"]
    anchor_text = "印象派笔触、暖金色光线、厚涂质感、低饱和土色与冷灰阴影；" * 14
    status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/style-lock",
                            {"enabled": True, "text": anchor_text, "references": [asset_id]})
    record("#248 style lock is saved", status == 200 and bool(handle),
           f"status={status} handle={handle or 'missing'}")
    status, body = api.json("POST", f"/api/v1/chat/sessions/{session}/context/compaction")
    record("#248 second compaction with anchors", status == 200, f"status={status}")
    anchor_read = _work_ledger_marker("get_production_step", {"step": first_task_id})
    if not _work_ledger_plain_turn(api, session, "show the step again " + anchor_read, creative_domain="image"):
        record("#248 anchor assertion turn", False, "turn did not finish")
        return
    system = _work_ledger_wait_system(work, session, "WORK_ANCHORS")
    record("#248 style anchor text and reference survive compaction verbatim",
           anchor_text in system and bool(handle) and handle in system and "<<<WORK_ANCHORS>>>" in system,
           f"text={'yes' if anchor_text in system else 'no'} handle={'yes' if handle and handle in system else 'no'}")
    # A 3D self-check leftover is attributed to the step and read next turn.
    brief = _work_ledger_marker("update_production_brief", {"purpose": "game_character"})
    if not _work_ledger_plain_turn(api, session, "it is a game character " + brief, creative_domain="model-3d",
                                   ai_model=TEXT_TO_3D):
        record("#248 production brief turn", False, "turn did not finish")
        return
    model_marker = _work_ledger_marker("create_model_3d", {"prompt": "a stylized game character"})
    model, why, _approval = agent_tool_turn(api, session, "make the character " + model_marker, creative_domain="model-3d",
                                            ai_model="meshy/meshy-t2.5/text-to-3d")
    if not model or model.get("state") != "SUCCEEDED":
        record("#248 3D model for the self-check", False, why or f"state={(model or {}).get('state')}")
        return
    inspect = _work_ledger_marker("inspect_model", {"model": model["id"]})
    if not _work_ledger_plain_turn(api, session, "inspect the model " + inspect, creative_domain="model-3d",
                                   ai_model=TEXT_TO_3D):
        record("#248 inspect_model turn", False, "turn did not finish")
        return
    leftover_read = _work_ledger_marker("get_production_step", {"step": model["id"]})
    if not _work_ledger_plain_turn(api, session, "read the inspected step " + leftover_read, creative_domain="model-3d",
                                   ai_model=TEXT_TO_3D):
        record("#248 leftover visibility turn", False, "turn did not finish")
        return
    # The read-only tool must attribute the self-check to this step with the
    # tool's own pass/unknown/fail counts; unknown checks are never folded
    # into passed.
    checkpoint = _work_ledger_checkpoint(work, session)
    readable = None
    for content in _work_ledger_tool_contents(checkpoint):
        if '"raw_prompt"' not in content:
            continue
        try:
            candidate = json.loads(content)
        except ValueError:
            continue
        if (candidate.get("step") or {}).get("task_id") == model["id"]:
            readable = candidate
            break
    model_step = (readable or {}).get("step") or {}
    self_checks = model_step.get("self_check") or []
    inspect_check = next((check for check in self_checks if check.get("tool") == "inspect_model"), None)
    counted = (bool(inspect_check) and inspect_check.get("passed", 0) > 0
               and inspect_check.get("unknown", 0) > 0 and inspect_check.get("failed", 0) > 0
               and bool(inspect_check.get("leftovers")))
    record("#248 get_production_step attributes the inspect_model self-check to its step", counted,
           f"step={model_step.get('step')} checks={json.dumps(inspect_check, ensure_ascii=False) if inspect_check else 'missing'}")
    # The next turn's ledger line must carry those exact counts and the failed
    # check names. Requiring them on the same line as the step handle and Task
    # ID rules out an incidental match in the static craft prompt, which also
    # mentions triangles, inspect_model and 遗留 on every model-3d turn.
    needle = model_step.get("step") or model["id"]
    system = _work_ledger_wait_system(work, session, needle)
    ledger_line = ""
    for line in system.splitlines():
        if needle in line and model["id"] in line and "inspect_model" in line:
            ledger_line = line
            break
    expected = ""
    if inspect_check:
        expected = (f"inspect_model 通过 {inspect_check.get('passed', 0)} "
                    f"未判定 {inspect_check.get('unknown', 0)} 失败 {inspect_check.get('failed', 0)}")
    leftovers = [item.get("check") for item in (inspect_check or {}).get("leftovers") or [] if item.get("check")]
    visible = bool(expected) and expected in ledger_line and all(name in ledger_line for name in leftovers)
    record("#248 inspect_model leftovers reach the next turn", counted and visible,
           f"counts={expected or 'missing'} leftovers={','.join(leftovers) or 'missing'} "
           f"ledger={'yes' if ledger_line else 'no'}")
    # Ledger content never reaches a server log.
    logs = _work_ledger_log_text(work)
    record("#248 ledger content is absent from server logs", secret not in logs and long_prompt not in logs,
           f"logs={len(logs)} bytes, secret={'present' if secret in logs else 'absent'}")


def wait_agent_reply(api, session, replies_before, seconds=90):
    end = time.time() + seconds
    while time.time() < end:
        if assistant_reply_count(api, session) > replies_before:
            return True
        time.sleep(0.4)
    return False


def image_handles(api, session):
    """Every image handle of the session's messages, in order, unique."""
    messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
    messages = messages if isinstance(messages, list) else messages.get("messages", [])
    handles = []
    for message in messages:
        for attachment in message.get("attachments") or []:
            if attachment.get("kind") == "image" and attachment.get("handle"):
                handles.append(attachment["handle"])
    return list(dict.fromkeys(handles))


def _self_check_records(api, session):
    status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/self-checks")
    if status != 200:
        return []
    records = body.get("selfChecks")
    return records if isinstance(records, list) else []


def _self_check_evidence_round(record, kind):
    """The round number of the record's first evidence of one kind, or None."""
    return next((check.get("round") for check in (record or {}).get("checks") or [] if check.get("kind") == kind), None)


def _self_check_evidence_count(record, kind):
    return sum(1 for check in (record or {}).get("checks") or [] if check.get("kind") == kind)


def _self_check_record(records, task_id):
    return next((record for record in records if record.get("taskId") == task_id), None)


def _self_check_send(api, session, content, model, image_urls=None, replies_before=None):
    replies = assistant_reply_count(api, session) if replies_before is None else replies_before
    body = {"content": content, "creative_domain": "model-3d", "ai_model": model}
    if image_urls:
        body["image_urls"] = image_urls
    end = time.time() + 30
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    while status == 409 and time.time() < end:
        time.sleep(0.5)
        status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    if status not in (200, 201, 202):
        return False
    return wait_agent_reply(api, session, replies, 120)


def _self_check_results(work, session):
    """The newest turn's tool results, parsed where they are JSON (a refusal is text)."""
    parsed, texts = [], []
    for content in _checkpoint_completed_contents(work, "self-check", session):
        try:
            parsed.append(json.loads(content))
        except ValueError:
            texts.append(content)
    return parsed, texts


def scenario_self_check(work, stack_binary, processes, catalog):
    """#246: the persisted 3D self-check contract on the fake stack.

    One image-to-3D result gets a reference comparison and an inspection, a
    written conclusion, survives a context compaction, refuses more rounds and
    renders at the Schema limits, records a has-issues conclusion at the limit,
    counts paid corrections, and a background-finished result is listed as
    unchecked on the next turn, then inspected, compared against the reference
    and given its own passed record by that next turn. The round, render and
    correction limits count from the person's latest message (#873): a reply
    that reaches them is refused with the Schema text, and the person's next
    message opens a fresh allowance. Fake only: no real upstream, no paid call.
    """
    child, api = start_stack(processes, stack_binary, work, "self-check", catalog, GOOD_KEY)
    try:
        limit_texts = _self_check_limit_texts(catalog)
        offerings = {o["id"]: o for o in api.json("GET", "/api/v1/offerings")[1]["offerings"]}
        model = next((item["model_id"] for item in offerings.values()
                      if item.get("available") and item.get("capability") == "text-to-3d"), "")
        if not model:
            record("#246 self-check setup", False, "no text-to-3d offering")
            return
        session = new_session(api)
        api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
        api.json("PUT", f"/api/v1/chat/sessions/{session}/model3d", {"explicit_model_3d": model})
        white, red = (250, 250, 250), (200, 30, 30)
        picture_id = upload_asset(api, "reference.png", make_picture(128, 128, white, [((40, 32, 88, 96), red)]), "image/png")
        if not picture_id:
            record("#246 reference upload", False, "the library upload was refused")
            return
        if not _self_check_send(api, session, "这是参考图", model, image_urls=[f"/api/v1/assets/{picture_id}"]):
            record("#246 reference attachment", False, "the reference turn did not finish")
            return
        handles = image_handles(api, session)
        if not handles:
            record("#246 reference attachment", False, "no image handle")
            return
        handle = handles[-1]
        task, why, _ = agent_tool_turn(
            api, session,
            "开始建模 " + _work_ledger_marker("create_model_3d_from_image",
                                             {"prompt": "a stylized red robot, plain background",
                                              "reference_handles": [handle]}),
            creative_domain="model-3d", ai_model=model)
        if not task or why or task.get("state") != "SUCCEEDED":
            record("#246 image-to-3D result", False, why or f"state={(task or {}).get('state')}")
            return
        task_id = task.get("task_id") or task.get("id")
        record("#246 image-to-3D result", True, f"task={task_id}")

        # One turn runs the inspection and the reference comparison; the server
        # writes both evidence rows and the Agent sees the side-by-side handles.
        replies = assistant_reply_count(api, session)
        compare_marker = _work_ledger_marker("compare_model_reference", {"model": task_id})
        inspect_marker = _work_ledger_marker("inspect_model", {"model": task_id})
        if not _self_check_send(api, session, "检查并对照参考图 " + inspect_marker + " " + compare_marker,
                                model, replies_before=replies):
            record("#246 inspect and reference turn", False, "turn did not finish")
            return
        records = _self_check_records(api, session)
        first = _self_check_record(records, task_id)
        kinds = [check.get("kind") for check in (first or {}).get("checks") or []]
        record("#246 the server records the real inspect and reference calls",
               first is not None and "inspect" in kinds and "reference" in kinds
               and first.get("status") == "unchecked",
               f"record={first}")
        messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
        messages = messages if isinstance(messages, list) else messages.get("messages", [])
        summary = None
        for message in messages:
            for call in _tool_calls(message):
                if call.get("name") == "compare_model_reference" and call.get("summary"):
                    summary = call["summary"]
        record("#246 the comparison summary names its views and handles",
               bool(summary) and summary.get("views") == ["front"] and bool(summary.get("handles")),
               f"summary={summary}")

        # The Agent writes the conclusion; the state and counters come back.
        replies = assistant_reply_count(api, session)
        if not _self_check_send(api, session, "记录结论 " + _work_ledger_marker("record_self_check", {
                "model": task_id, "status": "passed", "summary": "matches the reference",
                "findings": ["silhouette and colour match"], "fixes": [], "remaining": []}),
                model, replies_before=replies):
            record("#246 record conclusion turn", False, "turn did not finish")
            return
        first = _self_check_record(_self_check_records(api, session), task_id)
        conclusion = (first or {}).get("conclusion") or {}
        record("#246 passed conclusion is persisted",
               (first or {}).get("status") == "passed" and conclusion.get("status") == "passed"
               and _self_check_evidence_round(first, "inspect") == 1,
               f"record={first}")
        # #873: the counters count from the latest message. The conclusion turn
        # ran no check, so it shows a fresh allowance; the evidence keeps its round.
        record("#873 the counters count from the person's latest message",
               (first or {}).get("roundsUsed") == 0 and (first or {}).get("rendersInRound") == 0
               and (first or {}).get("roundsLimit") == 2,
               f"record={first}")

        # A second result that is never checked is listed as unchecked and has no
        # record; the result itself still downloads.
        second, why, _ = agent_tool_turn(
            api, session,
            "再做一版 " + _work_ledger_marker("create_model_3d_from_image",
                                              {"prompt": "a second stylized robot",
                                               "reference_handles": [handle]}),
            creative_domain="model-3d", ai_model=model)
        if not second or why or second.get("state") != "SUCCEEDED":
            record("#246 second unchecked result", False, why or f"state={(second or {}).get('state')}")
            return
        second_id = second.get("task_id") or second.get("id")
        # The model listing reads the saved model file; let the finished Task
        # finish materializing its asset before the next prompt lists it.
        time.sleep(2.5)
        # No separate plain turn: the next tool turn's prompt is the next-turn
        # evidence, and it lists the unchecked result before the call runs.
        records = _self_check_records(api, session)

        # Round and render bounds are counted by the server; the record writer
        # stays available so the Agent can close the result truthfully.
        replies = assistant_reply_count(api, session)
        # The limit is 2 per message and the earlier inspect belongs to an earlier
        # message: the third call of this one is the refused call.
        markers = " ".join(_work_ledger_marker("inspect_model", {"model": task_id}) for _ in range(3))
        refusals = len(_self_check_limit_refusals_now(work, session, limit_texts))
        if not _self_check_send(api, session, "再检查一次 " + markers, model, replies_before=replies):
            record("#246 round limit turn", False, "turn did not finish")
            return
        texts = _self_check_limit_refusal_texts(work, session, limit_texts, before=refusals)
        record("#246 the per-message round limit is refused with the Schema text",
               bool(texts), f"{texts} declared={limit_texts}")
        record("#873 the refusal tells the person how to continue",
               bool(texts) and all("继续" in text or "continue" in text for text in texts), f"{texts}")
        # The person's next message opens a fresh allowance: one more inspect is
        # recorded and nothing is refused.
        inspects_before = _self_check_evidence_count(_self_check_record(_self_check_records(api, session), task_id), "inspect")
        replies = assistant_reply_count(api, session)
        refusals = len(_self_check_limit_refusals_now(work, session, limit_texts))
        if not _self_check_send(api, session, "继续 " + _work_ledger_marker("inspect_model", {"model": task_id}),
                                model, replies_before=replies):
            record("#873 continue turn", False, "turn did not finish")
            return
        inspects_after = _self_check_evidence_count(_self_check_record(_self_check_records(api, session), task_id), "inspect")
        record("#873 the next message checks another round",
               inspects_after == inspects_before + 1
               and len(_self_check_limit_refusals_now(work, session, limit_texts)) == refusals,
               f"inspects {inspects_before} -> {inspects_after}")
        prompt = _work_ledger_wait_system_all(work, session,
                                              [second_id, "未自检", "不得说成已检查"],
                                              seconds=60, stack="self-check")
        record("#246 an unchecked result stays unchecked and is named in the next prompt",
               _self_check_record(records, second_id) is None
               and second_id in prompt and "未自检" in prompt and "不得说成已检查" in prompt,
               f"records={records} prompt={prompt[-300:]}")
        replies = assistant_reply_count(api, session)
        markers = " ".join(_work_ledger_marker("render_model_views", {"model": task_id, "views": ["front"]})
                           for _ in range(3))
        # The round-limit refusal above sits in the same session: only a new one counts here.
        refusals = len(_self_check_limit_refusals_now(work, session, limit_texts))
        if not _self_check_send(api, session, "再渲染 " + markers, model, replies_before=replies):
            record("#246 render limit turn", False, "turn did not finish")
            return
        texts = _self_check_limit_refusal_texts(work, session, limit_texts, before=refusals)
        record("#246 the per-round render limit is refused with the Schema text",
               bool(texts), f"{texts} declared={limit_texts}")
        replies = assistant_reply_count(api, session)
        if not _self_check_send(api, session, "记录遗留问题 " + _work_ledger_marker("record_self_check", {
                "model": task_id, "status": "has_issues", "summary": "one seam remains",
                "findings": ["texture seam"], "fixes": ["re-rendered"], "remaining": ["seam on the back"]}),
                model, replies_before=replies):
            record("#246 issues conclusion turn", False, "turn did not finish")
            return
        first = _self_check_record(_self_check_records(api, session), task_id)
        record("#246 a has-issues conclusion is still writable at the limits",
               (first or {}).get("status") == "has_issues"
               and ((first or {}).get("conclusion") or {}).get("remaining") == ["seam on the back"],
               f"record={first}")

        # Two paid corrections in two messages: each reaches the declared bound
        # of its own message and is never refused; the result says so.
        correction_blocks = []
        for attempt in range(2):
            # Only a receipt that appears after this attempt's message is its own:
            # an earlier attempt's receipt carries the same per-message count.
            parsed, _ = _self_check_results_recent(work, session, "corrections_used")
            seen = sum(1 for item in parsed if isinstance(item.get("self_check"), dict)
                       and item.get("self_check", {}).get("corrections_used", 0) >= 1)
            step, why, _ = agent_tool_turn(
                api, session,
                f"修一下第 {attempt + 1} 次 " + _work_ledger_marker(
                    "retexture_model", {"source_task_id": task_id, "prompt": "cleaner texture",
                                       "use_default_offering": True}),
                creative_domain="model-3d", ai_model=model)
            result_item = None
            deadline = time.time() + 90
            while time.time() < deadline and result_item is None:
                parsed, _ = _self_check_results_recent(work, session, "corrections_used")
                # Each receipt counts the corrections of its own message (#873):
                # the newest one is this attempt's once there are more than before it.
                candidates = [item for item in parsed if isinstance(item.get("self_check"), dict)
                              and item.get("self_check", {}).get("corrections_used", 0) >= 1]
                if len(candidates) > seen:
                    result_item = candidates[0]
                else:
                    time.sleep(0.5)
            correction_blocks.append(result_item)
            if not step or why or step.get("state") != "SUCCEEDED":
                record(f"#246 correction {attempt + 1}", False, why or f"state={(step or {}).get('state')}")
                return
        first_block = (correction_blocks[0] or {}).get("self_check") or {}
        second_block = (correction_blocks[1] or {}).get("self_check") or {}
        record("#246 correction counts and the Schema limit note",
               first_block.get("corrections_used") == 1
               and second_block.get("corrections_used") == 1
               and second_block.get("corrections_limit") == 1
               and bool((correction_blocks[1] or {}).get("self_check_note")),
               f"blocks={correction_blocks}")

        # A background-finished result is listed as pending self-check on the
        # next turn; it has no record yet.
        fields, route = chat_schema_facts(api)
        available_member = fields.get("turn_background_available", "")
        backgrounded_member = fields.get("turn_backgrounded", "")
        background_path = route.replace("{sessionID}", session) if route else ""
        replies = assistant_reply_count(api, session)
        status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", {
            "content": "后台做一个立方体 " + _work_ledger_marker("create_model_3d", {"prompt": "a plain cube"}),
            "creative_domain": "model-3d", "ai_model": model,
        })
        background_task, task_id_background = None, ""
        deadline = time.time() + 45
        while status in (200, 201, 202) and time.time() < deadline:
            for candidate in session_tasks(api, session):
                if candidate.get("capability") == "text-to-3d" and candidate.get("state") != "CANCELED":
                    background_task, task_id_background = candidate, candidate.get("task_id") or candidate.get("id")
                    break
            ready = api.json("GET", background_path)[1].get(available_member) if background_path and available_member else False
            if background_task and ready:
                break
            time.sleep(0.3)
        if not background_task or not available_member or not backgrounded_member:
            record("#246 background turn", False,
                   f"task={background_task} route={background_path!r} fields={available_member!r}/{backgrounded_member!r}")
            return
        status, body = api.json("POST", background_path)
        record("#246 background wait stops", status == 200 and body.get(backgrounded_member) is True, f"POST {status} {body}")
        background_task = wait_task(api, task_id_background, 120)
        time.sleep(2.5)
        # A final conclusion survives the manual compaction, both in the store
        # and in the next turn's prompt. The session already has enough rounds
        # older than the kept window.
        replies = assistant_reply_count(api, session)
        if not _self_check_send(api, session, "最后记录一次结论 " + _work_ledger_marker("record_self_check", {
                "model": task_id, "status": "has_issues", "summary": "one seam remains",
                "findings": ["texture seam"], "fixes": ["re-rendered twice"], "remaining": ["seam on the back"]}),
                model, replies_before=replies):
            record("#246 final conclusion turn", False, "turn did not finish")
            return
        prompt = _work_ledger_wait_system_all(work, session,
                                              [task_id_background, "后台完成，待自检"],
                                              seconds=90, stack="self-check")
        record("#246 a background-finished result is listed as pending self-check",
               background_task.get("state") == "SUCCEEDED"
               and _self_check_record(_self_check_records(api, session), task_id_background) is None
               and task_id_background in prompt and "后台完成，待自检" in prompt,
               f"task={background_task.get('state')} prompt={prompt[-300:]}")
        # The next turn checks that background result for real: the model is
        # resolved by its Task ID, an explicit reference is rendered beside it,
        # and the conclusion is written against task_id_background, never the
        # first task. This is the regression this scenario exists for: a
        # background Task that resolveReviewedModel/inspect_model or
        # record_self_check cannot reach would fail right here.
        replies = assistant_reply_count(api, session)
        background_evidence = (
            _work_ledger_marker("inspect_model", {"model": task_id_background}) + " "
            + _work_ledger_marker("compare_model_reference", {
                "model": task_id_background, "image": handle, "view": "front"}))
        if not _self_check_send(api, session, "自检后台完成的结果 " + background_evidence,
                                model, replies_before=replies):
            record("#246 background self-check turn", False, "turn did not finish")
            return
        background_record = _self_check_record(_self_check_records(api, session), task_id_background)
        background_checks = [check for check in (background_record or {}).get("checks") or []
                             if check.get("ok")]
        background_kinds = [check.get("kind") for check in background_checks]
        record("#246 the background result is inspected and compared against the reference",
               background_record is not None
               and "inspect" in background_kinds and "reference" in background_kinds,
               f"record={background_record}")
        replies = assistant_reply_count(api, session)
        if not _self_check_send(api, session, "给后台结果写结论 " + _work_ledger_marker("record_self_check", {
                "model": task_id_background, "status": "passed", "summary": "the background cube matches",
                "findings": ["shape and colour match"], "fixes": [], "remaining": []}),
                model, replies_before=replies):
            record("#246 background conclusion turn", False, "turn did not finish")
            return
        background_record = _self_check_record(_self_check_records(api, session), task_id_background)
        record("#246 the background result's conclusion is persisted",
               (background_record or {}).get("status") == "passed"
               and ((background_record or {}).get("conclusion") or {}).get("status") == "passed",
               f"record={background_record}")
        time.sleep(1)
        compaction_status, compaction_body = 0, {}
        for _attempt in range(4):
            compaction_status, compaction_body = api.json("POST", f"/api/v1/chat/sessions/{session}/context/compaction")
            if compaction_status == 200:
                break
            time.sleep(1)
        record("#246 the manual compaction completes",
               compaction_status == 200 and bool(compaction_body.get("compactions")),
               f"status={compaction_status} body={compaction_body}")
        record("#246 the compaction leaves the persisted conclusion readable",
               (_self_check_record(_self_check_records(api, session), task_id) or {}).get("status") == "has_issues"
               and (((_self_check_record(_self_check_records(api, session), task_id) or {}).get("conclusion") or {}).get("remaining") == ["seam on the back"]),
               f"record={_self_check_record(_self_check_records(api, session), task_id)}")
        replies = assistant_reply_count(api, session)
        if not _self_check_send(api, session, "压缩后确认结论 " + _work_ledger_marker("record_self_check", {
                "model": task_id, "status": "has_issues", "summary": "one seam remains",
                "findings": ["texture seam"], "fixes": ["re-rendered twice"], "remaining": ["seam on the back"]}),
                model, replies_before=replies):
            record("#246 post-compaction conclusion turn", False, "turn did not finish")
            return
        prompt = _work_ledger_wait_system_all(work, session,
                                              [task_id, "已自检有遗留问题", "one seam remains"],
                                              seconds=90, stack="self-check")
        record("#246 the compaction keeps the conclusion in the next prompt",
               task_id in prompt and "已自检有遗留问题" in prompt and "one seam remains" in prompt,
               prompt[-400:])
        background_line = next(
            (line for line in prompt.splitlines()
             if task_id_background in line and "｜本回合轮次" in line), "")
        record("#246 a checked background result is no longer listed as pending",
               "已自检通过" in background_line
               and "后台完成，待自检" not in background_line,
               background_line or prompt[-400:])

    finally:
        processes.stop(child)


def _tool_calls(message):
    raw = message.get("toolCalls")
    if not raw:
        return []
    try:
        calls = json.loads(raw) if isinstance(raw, str) else raw
    except ValueError:
        return []
    return calls if isinstance(calls, list) else []


def scenario_vision_budget(api, offerings, work):
    """#247: purpose-based vision budget on the fake stack.

    A reference picture plus six generated candidates: the reference stays a
    high-detail picture of its own role, the candidates come back as one
    labelled contact sheet whose handles the Agent can name. An inspect_image
    region then returns a crop at the crop detail. A 3D turn shows that a
    self-check render reaches the next request at high detail beside the
    result thumbnail instead of taking its place.
    """
    fake_control("DELETE")
    session = new_session(api)
    fields, route = chat_schema_facts(api)
    approval_field = fields.get("approval_mode", "approvalMode")
    api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {approval_field: "auto"})
    image_model = IMAGE_OFFERINGS["openai"][1]
    # #239's default 2D purpose recommends another model; this scenario tests
    # the vision budget, so it pins the image-to-image model to keep the two
    # features from refusing each other.
    api.json("PUT", f"/api/v1/chat/sessions/{session}/model2d", {"explicit_model_2d": image_model})
    white, red = (250, 250, 250), (200, 30, 30)
    reference = make_picture(128, 128, white, [((40, 32, 88, 96), red)])
    status, body = api.upload("/api/v1/assets", "file", "vision-reference.png", reference, "image/png")
    asset_id = body.get("id") if status in (200, 201) else None
    if not asset_id:
        record("#247 reference upload", False, f"HTTP {status}")
        return
    replies_before = assistant_reply_count(api, session)
    # #586: the image count follows what the person says. "n" is an advised
    # parameter the Agent sets with a reason; the panel no longer writes it.
    marker = ('[[fake:tool:set_params {"offering_id":"' + image_model + '","params":{"n":6},'
              '"reasons":{"n":"用户要同一提示词的六个候选"}}]] '
              '[[fake:tool:refine_image {"prompt":"a red cube on a white background","reference_handles":["@img1"]}]]')
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", {
        "content": "按这张参考图出六个候选 " + marker,
        "image_urls": [f"/api/v1/assets/{asset_id}"],
        "creative_domain": "image", "ai_model": image_model,
    })
    if status not in (200, 201, 202) or not wait_agent_reply(api, session, replies_before, 120):
        record("#247 candidate turn", False, f"send {status}")
        return
    handles = image_handles(api, session)
    if len(handles) < 7:
        record("#247 candidate handles", False, f"handles={handles}")
        return

    def has_reference(messages):
        return any(image.get("detail") == "high" and "用户上传" in (image.get("label") or "")
                   for message in messages for image in message.get("images") or [])

    def has_contact_sheet(messages):
        for message in messages:
            for image in message.get("images") or []:
                label = image.get("label") or ""
                named = [handle for handle in handles if handle in label]
                if image.get("detail") == "high" and len(named) >= 6:
                    return True
        return False

    follow_up = last_request_with(lambda messages: has_reference(messages) and has_contact_sheet(messages))
    record("#247 six candidates come back as a handle-labelled contact sheet", follow_up is not None,
           f"handles={handles} request={'found' if follow_up else 'missing'}")
    if follow_up is None:
        return
    # The same turn's reference picture is still there, at high detail, beside
    # the one contact-sheet picture.
    record("#247 the same-turn reference is not squeezed out", has_reference(follow_up["messages"]),
           f"images={[(image.get('detail'), image.get('label')) for message in follow_up['messages'] for image in message.get('images') or []]}")

    # The context view separates the estimated vision tokens from the per-request
    # token bound and the picture places; the places are never reported as tokens.
    response_fields, context_route = chat_context_facts(api)
    context_path = context_route.replace("{sessionID}", session) if context_route else ""
    status, context = api.json("GET", context_path) if context_path else (0, {})
    token_field = response_fields.get("context_vision_tokens", "contextVisionTokens")
    token_budget_field = response_fields.get("context_vision_token_budget", "contextVisionTokenBudget")
    image_budget_field = response_fields.get("context_vision_budget", "contextVisionBudget")
    record("#247 the context view names the vision token bound and the picture places",
           status == 200 and context.get(token_budget_field) == 12000 and context.get(image_budget_field) == 10
           and (context.get(token_field) or 0) > 0,
           f"status={status} context={context}")

    # Name one candidate and look closely: the crop must arrive at the crop
    # detail with its handle and region in the label.
    target = handles[2]
    replies_before = assistant_reply_count(api, session)
    inspect = ('[[fake:tool:inspect_image {"image":"' + target +
               '","region":{"x":0.2,"y":0.2,"width":0.5,"height":0.5},"show_picture":true}]]')
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", {
        "content": "放大看看这张 " + inspect, "creative_domain": "image", "ai_model": image_model,
    })
    if status not in (200, 201, 202) or not wait_agent_reply(api, session, replies_before, 90):
        record("#247 inspect crop turn", False, f"send {status}")
        return

    def has_crop_picture(messages):
        for message in messages:
            for image in message.get("images") or []:
                label = image.get("label") or ""
                if image.get("detail") == "high" and target in label and "局部裁剪" in label and "×" in label:
                    return True
        return False

    crop_request = last_request_with(has_crop_picture)
    record("#247 the named original opens at its crop detail", crop_request is not None,
           f"handle={target} request={'found' if crop_request else 'missing'}")

    # 3D self-check: a render keeps its own place at high detail beside the
    # result thumbnail on the next turn.
    model3d = next((item["model_id"] for item in offerings.values()
                    if item.get("available") and item.get("capability") == "text-to-3d"), "")
    if not model3d:
        record("#247 3D render section", False, "no text-to-3d offering")
        return
    render_session = new_session(api)
    api.json("PUT", f"/api/v1/chat/sessions/{render_session}/approval", {approval_field: "auto"})
    api.json("PUT", f"/api/v1/chat/sessions/{render_session}/model3d", {"explicit_model_3d": model3d})
    replies_before = assistant_reply_count(api, render_session)
    status, _ = api.json("POST", f"/api/chat/sessions/{render_session}/messages", {
        "content": "做一个立方体 [[fake:tool:create_model_3d {\"prompt\":\"a plain cube\"}]]",
        "creative_domain": "model-3d", "ai_model": model3d,
    })
    task = None
    end = time.time() + 120
    while time.time() < end and task is None:
        for candidate in session_tasks(api, render_session):
            if candidate.get("capability") == "text-to-3d" and candidate.get("state") == "SUCCEEDED":
                task = candidate
                break
        time.sleep(0.5)
    if task is not None:
        task = wait_task(api, task.get("task_id") or task.get("id"), 120)
    if status not in (200, 201, 202) or task is None or task.get("state") != "SUCCEEDED":
        record("#247 3D render section", False, f"task={task}")
        return
    wait_agent_reply(api, render_session, replies_before, 90)
    task_id = task.get("task_id") or task.get("id")
    replies_before = assistant_reply_count(api, render_session)
    render_marker = '[[fake:tool:render_model_views {"model":"' + task_id + '","views":["front"]}]]'
    status, _ = api.json("POST", f"/api/chat/sessions/{render_session}/messages", {
        "content": "渲染正视图自检 " + render_marker,
        "creative_domain": "model-3d", "ai_model": model3d,
    })
    wait_agent_reply(api, render_session, replies_before, 120)
    if status not in (200, 201, 202):
        record("#247 3D render turn", False, f"send {status}")
        return
    # A plain next turn: the request's history must carry both pictures.
    replies_before = assistant_reply_count(api, render_session)
    api.json("POST", f"/api/chat/sessions/{render_session}/messages", {
        "content": "这一版怎么样", "creative_domain": "model-3d", "ai_model": model3d,
    })
    wait_agent_reply(api, render_session, replies_before, 90)

    def has_render_and_thumbnail(messages):
        render = thumbnail = False
        for message in messages:
            for image in message.get("images") or []:
                label = image.get("label") or ""
                if image.get("detail") == "high" and "自检渲染图" in label:
                    render = True
                if image.get("detail") == "high" and "预览缩略图" in label:
                    thumbnail = True
        return render and thumbnail

    render_request = last_request_with(has_render_and_thumbnail)
    record("#247 a self-check render is high detail and keeps its own place", render_request is not None,
           "request found" if render_request else "no request carried both the render and the thumbnail")


PENDING_ASSISTANT_CONTENT = "__GENERATING__"


def _visual_anchor_reply_count(api, session):
    """Every assistant message whose content is no longer the pending marker."""
    messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
    messages = messages if isinstance(messages, list) else messages.get("messages", [])
    return sum(1 for message in messages
               if message.get("role") == "assistant"
               and str(message.get("content") or "").strip() not in ("", PENDING_ASSISTANT_CONTENT))


def _visual_anchor_wait_reply(api, session, before, seconds=120):
    end = time.time() + seconds
    while time.time() < end:
        if _visual_anchor_reply_count(api, session) > before:
            return True
        time.sleep(0.4)
    return False


def _visual_anchor_turn(api, session, content, image_urls=None, domain="image", model=None):
    """One Agent turn whose fake reply needs no Task; waits for its answer."""
    replies = _visual_anchor_reply_count(api, session)
    body = {"content": content}
    if image_urls:
        body["image_urls"] = image_urls
    if domain:
        body["creative_domain"] = domain
    if model:
        body["ai_model"] = model
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
    if status not in (200, 201, 202):
        return False
    return _visual_anchor_wait_reply(api, session, replies)


def _visual_anchor_answer(api, session, card, option_id, content):
    """Answer a card on the card, carrying the fake tool marker of the Agent's
    continuation in the user text."""
    replies = _visual_anchor_reply_count(api, session)
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", {
        "content": content,
        "choiceAnswer": {"choice_id": card["id"], "option_id": option_id},
        "creative_domain": "image",
    })
    if status not in (200, 201, 202):
        return False
    return _visual_anchor_wait_reply(api, session, replies)


def _visual_anchor_system_with(work, session, needle, seconds=20):
    """The system prompt of a request the model received that carries the text.
    The fake archives every chat completion it served, so this is the prompt the
    model really got; every recorded request is scanned newest first instead of
    trusting the newest one."""
    return _system_prompt_with(needle, seconds)


def _visual_anchor_frozen_input(work, task_id, stack="main"):
    """The Task's frozen input from the stack database. The public Task input
    withholds asset ids by design, so the smoke reads the frozen record."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        db.row_factory = sqlite3.Row
        row = db.execute("SELECT input_json FROM generation_tasks WHERE id=?", (task_id,)).fetchone()
        db.close()
    except sqlite3.Error:
        return {}
    if not row or not row["input_json"]:
        return {}
    try:
        return json.loads(row["input_json"])
    except ValueError:
        return {}


def _visual_anchor_handles(api, session):
    """The picture handles the session gave its messages, by asset id."""
    status, body = api.json("GET", f"/api/chat/sessions/{session}/messages")
    messages = body if isinstance(body, list) else (body or {}).get("messages", [])
    by_asset = {}
    for message in messages:
        for attachment in message.get("attachments") or []:
            asset_id = attachment.get("asset_id") or attachment.get("assetId")
            handle = attachment.get("handle")
            if asset_id and handle:
                by_asset[asset_id] = handle
    return by_asset


def _visual_anchor_card(api, session, kind="visual_anchor"):
    for card in _quality_choices(api, session):
        if card.get("state") == "pending" and card.get("kind") == kind:
            return card
    return None


def _visual_anchor_wait_tool_content(work, session, needle, seconds=20):
    """Wait until the newest checkpoint's tool receipts carry the text."""
    end = time.time() + seconds
    contents = []
    while time.time() < end:
        contents = _work_ledger_tool_contents(_work_ledger_checkpoint(work, session))
        if any(needle in content for content in contents):
            return contents
        time.sleep(0.5)
    return contents


def _preference_send(api, session, content, image_model, expected, timeout=120):
    """Send one turn and wait for its reply and its fresh Tasks. Returns
    (fresh task ids, why); fresh ids are ordered by first appearance."""
    replies = assistant_reply_count(api, session)
    known = set(session_tool_calls(api, session))
    status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", {
        "content": content, "creative_domain": "image", "ai_model": image_model,
    })
    end = time.time() + 30
    while status == 409 and time.time() < end:
        time.sleep(0.5)
        status, _ = api.json("POST", f"/api/chat/sessions/{session}/messages", {
            "content": content, "creative_domain": "image", "ai_model": image_model,
        })
    if status not in (200, 201, 202):
        return [], f"send {status}"
    end = time.time() + timeout
    fresh = []
    while time.time() < end:
        current = [task for task in session_tool_calls(api, session) if task not in known]
        if len(current) >= expected and assistant_reply_count(api, session) > replies:
            fresh = current
            break
        time.sleep(0.5)
    if not fresh:
        return [], "the turn produced no Task"
    tasks = []
    for task_id in fresh:
        task = wait_task(api, task_id, 90)
        if task.get("state") != "SUCCEEDED":
            return [], f"task {task_id} state {task.get('state')}"
        tasks.append(task)
    return tasks, ""


def _preference_prompt_turn(api, session, work, image_model, label):
    """One turn whose refine_image prompt is filled from the system preference
    block. Returns (task, frozen prompt, why)."""
    marker = _work_ledger_marker("refine_image", {"prompt_from_preferences": True})
    tasks, why = _preference_send(api, session, f"{label} {marker}", image_model, 1)
    if not tasks:
        return None, "", why
    task = tasks[0]
    task_id = task.get("task_id") or task.get("id")
    frozen = _visual_anchor_frozen_input(work, task_id, stack="preferences")
    return task, str(frozen.get("prompt") or ""), ""


def scenario_preferences(api, offerings, work, enabled=True):
    """#241: the session's choice facts on the fake stack.

    Four candidates come from four refine_image calls in one turn. The person
    picks one and rejects another with a preset and a note; the next turn's
    fake-only prompt_from_preferences convention proves the Agent received the
    chosen and refused directions. The block survives a context compaction, an
    edit replaces the old text, a delete stops the injection, and a second
    owner sees 404 everywhere.
    """
    fake_control("DELETE")
    session = new_session(api)
    fields, _route = chat_schema_facts(api)
    approval_field = fields.get("approval_mode", "approvalMode")
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {approval_field: "auto"})
    if status != 200:
        record("#241 auto approval", False, f"status {status}")
        return
    preferences_route = f"/api/v1/chat/sessions/{session}/preferences"
    if not enabled:
        status, body = api.json("GET", preferences_route)
        record("#241 a preferences-off Catalog declares no records",
               status == 200 and body.get("preferences") == [],
               f"status={status} body={json.dumps(body, ensure_ascii=False)[:160]}")
        status, body = api.json("POST", preferences_route, {"kind": "image", "taskId": "t", "assetId": "a"})
        record("#241 a preferences-off Catalog refuses writes", status == 400,
               f"status={status} body={json.dumps(body, ensure_ascii=False)[:160]}")
        return

    image_model = IMAGE_OFFERINGS["meshy"][0]
    prompts = [f"PREF-DIR-{index} a watercolor fox in the snow" for index in range(4)]
    markers = " ".join(_work_ledger_marker("refine_image", {"prompt": prompt}) for prompt in prompts)
    tasks, why = _preference_send(api, session, "给四个方向各出一张 " + markers, image_model, 4)
    if not tasks:
        record("#241 four candidates", False, why)
        return
    record("#241 four candidates in one result card", len(tasks) == 4, f"tasks={len(tasks)}")
    by_prompt = {}
    for task in tasks:
        task_id = task.get("task_id") or task.get("id")
        frozen = _visual_anchor_frozen_input(work, task_id, stack="preferences")
        by_prompt[str(frozen.get("prompt") or "")] = task
    if not all(prompt in by_prompt for prompt in prompts):
        record("#241 every candidate froze its own direction", False,
               f"prompts={sorted(by_prompt)}")
        return
    handles = {}
    end = time.time() + 20
    while time.time() < end:
        handles = _visual_anchor_handles(api, session)
        if len(handles) >= 4:
            break
        time.sleep(0.5)
    assets = {prompt: (by_prompt[prompt].get("assets") or [{}])[0].get("id") for prompt in prompts}
    if not all(assets[prompt] and handles.get(assets[prompt]) for prompt in prompts):
        record("#241 every candidate has a handle", False, f"assets={assets} handles={handles}")
        return
    # Pick candidate 0, reject candidate 1 with a declared reason and a note.
    first = by_prompt[prompts[0]]
    second = by_prompt[prompts[1]]
    status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/pick", {
        "kind": "image", "taskId": first.get("task_id") or first.get("id"), "assetId": assets[prompts[0]],
    })
    record("#241 pick a candidate", status == 200, f"status={status} {json.dumps(body, ensure_ascii=False)[:160]}")
    status, body = api.json("POST", preferences_route, {
        "kind": "image", "taskId": second.get("task_id") or second.get("id"), "assetId": assets[prompts[1]],
        "reasonPreset": "style", "reasonText": "too realistic",
    })
    record("#241 reject a candidate with a reason", status == 200 and bool(body.get("preferences")),
           f"status={status} {json.dumps(body, ensure_ascii=False)[:200]}")
    status, body = api.json("GET", preferences_route)
    items = body.get("preferences") or []
    selected = [item for item in items if item.get("kind") == "selected"]
    rejected = [item for item in items if item.get("kind") == "rejected"]
    other_handles = {handles[assets[prompt]] for prompt in prompts[1:]}
    record("#241 the selection records its direction and the unselected candidates",
           status == 200 and len(selected) == 1
           and selected[0].get("direction") == prompts[0]
           and set(selected[0].get("alternatives") or []) == other_handles,
           f"status={status} selected={json.dumps(selected, ensure_ascii=False)[:260]}")
    record("#241 the rejection records its direction and reason",
           len(rejected) == 1 and rejected[0].get("direction") == prompts[1]
           and rejected[0].get("reasonPreset") == "style"
           and rejected[0].get("reasonText") == "too realistic"
           and rejected[0].get("explicit") is True,
           f"rejected={json.dumps(rejected, ensure_ascii=False)[:260]}")
    if not selected or not rejected:
        return

    # A later pick of an earlier candidate (A -> B -> A) is the newest action on
    # A: its record keeps the ID but becomes the newest selection again, so the
    # prompt must continue from A instead of the superseded B.
    for prompt in (prompts[2], prompts[0]):
        task = by_prompt[prompt]
        status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/pick", {
            "kind": "image", "taskId": task.get("task_id") or task.get("id"), "assetId": assets[prompt],
        })
        record(f"#241 re-pick candidate {prompts.index(prompt)}", status == 200,
               f"status={status} {json.dumps(body, ensure_ascii=False)[:160]}")
    status, body = api.json("GET", preferences_route)
    admitted = body.get("preferences") or []
    reselected = [item for item in admitted if item.get("kind") == "selected"]
    record("#241 re-selecting an earlier candidate becomes the newest selection",
           status == 200 and len(reselected) == 2
           and reselected[0].get("direction") == prompts[0]
           and reselected[0].get("assetId") == assets[prompts[0]],
           f"status={status} selected={json.dumps(reselected, ensure_ascii=False)[:300]}")

    # The next Agent turn reads the preference block and carries it into the
    # tool prompt (the fake-only prompt_from_preferences convention).
    _task, prompt, why = _preference_prompt_turn(api, session, work, image_model, "按偏好再画一张")
    record("#241 the next prompt carries the chosen direction",
           bool(_task) and prompts[0] in prompt, why or f"prompt={prompt[:220]!r}")
    record("#241 the next prompt follows the latest reselection",
           prompts[2] not in prompt, f"prompt={prompt[:220]!r}")
    record("#241 the next prompt avoids the refused direction and its reason",
           prompts[1] in prompt and "too realistic" in prompt and "风格不对" in prompt,
           f"prompt={prompt[:220]!r}")
    system = _work_ledger_wait_system(work, session, prompts[0], stack="preferences")
    record("#241 the system prompt frames the preferences",
           "<<<PREFERENCES>>>" in system and "<<<END_PREFERENCES>>>" in system
           and prompts[0] in system and prompts[1] in system and "too realistic" in system
           and "- 已选用：PREF-DIR-2" not in system,
           f"frame={'yes' if '<<<PREFERENCES>>>' in system else 'no'}")

    # A manual compaction keeps the preference block: it is stored session data,
    # not part of the message window.
    for index in range(3):
        if not _work_ledger_plain_turn(api, session, f"keep thinking {index}", creative_domain="image"):
            record(f"#241 filler round {index}", False, "turn did not finish")
            return
    status, body = api.json("POST", f"/api/v1/chat/sessions/{session}/context/compaction")
    compactions = body.get("compactions") or []
    record("#241 manual compaction", status == 200 and bool(compactions),
           f"status={status} compactions={len(compactions)}")
    _task, prompt, why = _preference_prompt_turn(api, session, work, image_model, "压缩后按偏好")
    record("#241 the prompt keeps the choices after compaction",
           bool(_task) and prompts[0] in prompt and prompts[1] in prompt and "too realistic" in prompt,
           why or f"prompt={prompt[:220]!r}")
    system = _work_ledger_wait_system(work, session, prompts[0], stack="preferences")
    record("#241 the system prompt keeps the framed block after compaction",
           "<<<PREFERENCES>>>" in system and prompts[0] in system and prompts[1] in system,
           f"frame={'yes' if '<<<PREFERENCES>>>' in system else 'no'}")

    # An edit replaces the refused direction and its reason in the next prompt.
    edited_direction = "PREF-DIR-EDIT an ink-wash fox"
    edited_reason = "washed out"
    status, body = api.json("PUT", f"{preferences_route}/{rejected[0]['id']}", {
        "direction": edited_direction, "reasonPreset": "other", "reasonText": edited_reason,
    })
    record("#241 edit a preference", status == 200 and
           (body.get("preferences") or [{}])[0].get("direction") == edited_direction,
           f"status={status} {json.dumps(body, ensure_ascii=False)[:200]}")
    _task, prompt, why = _preference_prompt_turn(api, session, work, image_model, "编辑后再画")
    record("#241 the edited direction replaces the old one",
           bool(_task) and edited_direction in prompt and edited_reason in prompt
           and prompts[1] not in prompt and "too realistic" not in prompt,
           why or f"prompt={prompt[:240]!r}")

    # Deleting the record stops the injection on the next turn.
    status, _ = api.json("DELETE", f"{preferences_route}/{rejected[0]['id']}")
    record("#241 delete a preference", status == 200, f"status={status}")
    status, body = api.json("GET", preferences_route)
    record("#241 a deleted preference is no longer listed",
           status == 200 and all(item.get("id") != rejected[0]["id"] for item in body.get("preferences") or []),
           f"status={status}")
    _task, prompt, why = _preference_prompt_turn(api, session, work, image_model, "删除后再画")
    record("#241 a deleted preference is no longer injected",
           bool(_task) and edited_direction not in prompt and "washed out" not in prompt
           and prompts[0] in prompt,
           why or f"prompt={prompt[:240]!r}")

    # A second owner sees 404 on every preference route and no content leaks.
    import sqlite3
    now = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    try:
        db = sqlite3.connect(f"file:{work}/preferences/app.db", uri=True, timeout=10)
        db.execute("INSERT OR REPLACE INTO go_chat_sessions (id,owner_id,owner_name,title,created_at,updated_at) "
                   "VALUES ('foreign-session','owner-other','Other','other',?,?)", (now, now))
        db.execute("INSERT OR REPLACE INTO chat_session_preferences "
                   "(id,owner_id,session_id,kind,source,direction,reason_preset,reason_text,task_id,asset_id,handle,"
                   "alternatives_json,explicit,active,user_edited,created_at,updated_at) "
                   "VALUES ('foreign-preference','owner-other','foreign-session','rejected','reject',"
                   "'secret direction','style','secret reason','','','@img-secret','[]',1,1,0,?,?)", (now, now))
        db.commit()
        db.close()
    except sqlite3.Error as error:
        record("#241 a second owner's rows exist for the 404 check", False, str(error))
        return
    checked = []
    for method, path, body in [
        ("GET", "/api/v1/chat/sessions/foreign-session/preferences", None),
        ("POST", "/api/v1/chat/sessions/foreign-session/preferences",
         {"kind": "image", "taskId": "own-task", "assetId": "own-asset"}),
        ("PUT", "/api/v1/chat/sessions/foreign-session/preferences/foreign-preference", {"direction": "taken"}),
        ("DELETE", "/api/v1/chat/sessions/foreign-session/preferences/foreign-preference", None),
    ]:
        status, body = api.json(method, path, body)
        checked.append((method, status, "secret" in json.dumps(body)))
    record("#241 a second owner gets 404 on every preference route",
           all(item[1] == 404 and not item[2] for item in checked), f"{checked}")
    status, body = api.json("GET", preferences_route)
    record("#241 a foreign write never entered this session",
           all(item.get("id") != "foreign-preference" for item in body.get("preferences") or []),
           f"status={status}")


def scenario_visual_anchors(api, offerings, work):
    """#250: the session's visual anchors on the fake stack.

    The style lock reaches the Agent's system prompt; a proposed identity
    anchor only lands after the person accepts the confirmation card and never
    changes the person's style lock; a declined proposal writes nothing; a
    later generation uses the anchor without re-selecting pictures; a
    single-picture 3D model keeps the anchor and drops the ordinary reference
    with a named handle; and Meshy retexture sends the style lock's picture as
    its style_asset without the style text.
    """
    fake_control("DELETE")
    session = new_session(api)
    fields, _route = chat_schema_facts(api)
    approval_field = fields.get("approval_mode", "approvalMode")
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {approval_field: "auto"})
    if status != 200:
        record("#250 auto approval", False, f"status {status}")
        return
    hero_asset = upload_asset(api, "anchor-hero.png", make_png(48), "image/png")
    style_asset = upload_asset(api, "anchor-style.png", make_png(56), "image/png")
    villain_asset = upload_asset(api, "anchor-villain.png", make_png(40), "image/png")
    ordinary_asset = upload_asset(api, "anchor-ordinary.png", make_png(64), "image/png")
    if not all((hero_asset, style_asset, villain_asset, ordinary_asset)):
        record("#250 upload the anchor pictures", False,
               f"assets={hero_asset},{style_asset},{villain_asset},{ordinary_asset}")
        return
    style_text = "ANCHOR-STYLE-9c41 印象派笔触与暖金色光线"
    status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/style-lock",
                            {"enabled": True, "text": style_text, "references": [style_asset]})
    record("#250 the session style lock is saved",
           status == 200 and (body.get("styleLock") or {}).get("enabled") is True,
           f"status {status} {json.dumps(body, ensure_ascii=False)[:200]}")
    # The shipped 2D purpose (concept art) recommends this model; using the
    # workspace model avoids the #239 purpose/model conflict card.
    image_model = IMAGE_OFFERINGS["meshy"][1]
    # The Agent never sees an input-asset id: the pictures it can name are the
    # handles the session gives the messages. Send all four in one turn, then
    # read the handles the way the Agent's context shows them.
    upload_urls = [f"/api/v1/assets/{asset}" for asset in (hero_asset, style_asset, villain_asset, ordinary_asset)]

    # (a) The Agent sees the style lock in its system prompt. The fake-only
    # marker makes the reply itself carry the answer, so the check reads what
    # the model really received.
    if not _visual_anchor_turn(api, session, "检查系统提示 [[fake:system-contains ANCHOR-STYLE-9c41]]",
                               image_urls=upload_urls, domain="image", model=image_model):
        record("#250 the style lock reaches the system prompt", False, "turn did not finish")
    else:
        reply = str((_quality_final_reply(_quality_messages(api, session)) or {}).get("content") or "")
        record("#250 the style lock reaches the system prompt",
               "present: ANCHOR-STYLE-9c41" in reply,
               f"reply={reply[:120]!r}")
    handles = _visual_anchor_handles(api, session)
    record("#250 the Agent can name the pictures by their handles",
           all(handles.get(asset) for asset in (hero_asset, style_asset, villain_asset, ordinary_asset)),
           f"handles={handles}")
    # (b) The Agent proposes an identity anchor; the person accepts on the card.
    hero_proposal = {"action": "create", "name": "hero", "kind": "identity",
                     "description": "red cloak", "references": [handles.get(hero_asset)]}
    propose = _work_ledger_marker("ask_choice", {
        "kind": "visual_anchor", "question": "把这张图设为角色标准形象？",
        "proposal": {"arguments": hero_proposal},
    })
    if not _visual_anchor_turn(api, session, "提议保存角色形象 " + propose, domain="image", model=image_model):
        record("#250 visual anchor confirmation card", False, "turn did not finish")
        return
    card = _visual_anchor_card(api, session)
    options = {option.get("id"): option for option in (card or {}).get("options") or []}
    record("#250 the confirmation card offers accept and decline",
           card is not None and set(options) == {"accept", "decline"}
           and options.get("accept", {}).get("label") == "设为视觉锚",
           f"card={json.dumps(card, ensure_ascii=False)[:240] if card else 'missing'}")
    system = _visual_anchor_system_with(work, session, "ANCHOR-STYLE-9c41")
    record("#250 the system prompt frames the lock and its references",
           "<<<VISUAL_ANCHORS>>>" in system and "<<<END_VISUAL_ANCHORS>>>" in system
           and "参考图 1 张" in system,
           f"marker={'yes' if '<<<VISUAL_ANCHORS>>>' in system else 'no'} "
           f"references={'yes' if '参考图 1 张' in system else 'no'}")
    # The same user text must appear once, and the two blocks must not give
    # opposite instructions about repeating it (#250 review).
    record("#250 one prompt carries the style lock once with one rule",
           system.count("ANCHOR-STYLE-9c41") == 1 and "逐字保持" not in system
           and system.count("<<<END_VISUAL_ANCHORS>>>") == 1
           and "<<<WORK_ANCHORS>>>" in system,
           f"texts={system.count('ANCHOR-STYLE-9c41')} "
           f"verbatim={'yes' if '逐字保持' in system else 'no'} "
           f"visual_close={system.count('<<<END_VISUAL_ANCHORS>>>')}")
    if card is None:
        return
    accept = _work_ledger_marker("set_visual_anchor", hero_proposal)
    if not _visual_anchor_answer(api, session, card, "accept", "保存这个锚点 " + accept):
        record("#250 accept the proposed anchor", False, "answer turn did not finish")
        return
    receipts = _visual_anchor_wait_tool_content(work, session, "视觉锚已保存")
    record("#250 the accepted anchor is written", bool(receipts) and
           any("视觉锚已保存" in content for content in receipts),
           f"receipts={len(receipts)}")
    # An Agent call that no answered card names is refused even though it uses
    # a handle the session really gave (#250 review).
    intruder = _work_ledger_marker("set_visual_anchor", {
        "action": "create", "name": "intruder", "kind": "identity",
        "references": [handles.get(ordinary_asset)],
    })
    if not _visual_anchor_turn(api, session, "未经确认直接写入 " + intruder,
                               domain="image", model=image_model):
        record("#250 an unconfirmed write is refused", False, "turn did not finish")
    else:
        receipts = _visual_anchor_wait_tool_content(work, session, "用户确认卡")
        record("#250 an unconfirmed write is refused",
               any("还没有经用户确认卡确认" in content for content in receipts),
               f"receipts={len(receipts)}")
    _visual_anchor_turn(api, session, "检查未确认锚点 [[fake:system-contains 身份锚「intruder」]]",
                        domain="image", model=image_model)
    reply = str((_quality_final_reply(_quality_messages(api, session)) or {}).get("content") or "")
    record("#250 an unconfirmed write stores no anchor", "absent: 身份锚「intruder」" in reply,
           f"reply={reply[:120]!r}")
    # A declined proposal writes nothing and leaves the person's lock alone.
    villain_proposal = {"action": "create", "name": "villain", "kind": "identity",
                        "description": "black cloak", "references": [handles.get(villain_asset)]}
    propose = _work_ledger_marker("ask_choice", {
        "kind": "visual_anchor", "question": "把这张图也设为角色标准形象？",
        "proposal": {"arguments": villain_proposal},
    })
    if not _visual_anchor_turn(api, session, "再提议一个 " + propose, domain="image", model=image_model):
        record("#250 the declined proposal card", False, "turn did not finish")
        return
    card = _visual_anchor_card(api, session)
    system = _visual_anchor_system_with(work, session, "身份锚「hero」")
    record("#250 the next turn sees the accepted identity anchor",
           "身份锚「hero」" in system and "<<<VISUAL_ANCHORS>>>" in system,
           f"anchor={'yes' if '身份锚「hero」' in system else 'no'}")
    decline = _work_ledger_marker("set_visual_anchor", {"action": "decline"})
    if card is None or not _visual_anchor_answer(api, session, card, "decline", "不用保存 " + decline):
        record("#250 decline the proposed anchor", False, f"card={card}")
        return
    _visual_anchor_turn(api, session, "看看现在的锚点 [[fake:system-contains 身份锚「villain」]]",
                        domain="image", model=image_model)
    reply = str((_quality_final_reply(_quality_messages(api, session)) or {}).get("content") or "")
    villain_system = _visual_anchor_system_with(work, session, "身份锚「villain」", seconds=2)
    record("#250 a declined anchor writes nothing",
           "absent: 身份锚「villain」" in reply and "身份锚「villain」" not in villain_system,
           f"reply={reply[:120]!r} villain={'yes' if '身份锚「villain」' in villain_system else 'no'}")
    status, lock = api.json("GET", f"/api/v1/chat/sessions/{session}/style-lock")
    saved = (lock.get("styleLock") or lock or {})
    record("#250 anchor writes never change the person's style lock",
           status == 200 and saved.get("text") == style_text and saved.get("enabled") is True
           and saved.get("references") == [style_asset],
           f"status={status} lock={json.dumps(lock, ensure_ascii=False)[:200]}")

    # (c) A later generation names the anchor and carries its picture without
    # any handle from the person.
    marker = _work_ledger_marker("refine_image", {"prompt": "a portrait of the ranger", "anchors": ["hero"]})
    task, why, _approval = agent_tool_turn(api, session, "画她坐着的样子 " + marker,
                                           creative_domain="image", ai_model=image_model)
    if not task or why or task.get("state") != "SUCCEEDED":
        record("#250 generation uses the anchor", False, why or f"state={(task or {}).get('state')}")
        return
    task_id = task.get("task_id") or task.get("id")
    anchor_input = _visual_anchor_frozen_input(work, task_id)
    references = anchor_input.get("reference_assets") or []
    prompt = str(anchor_input.get("prompt") or "")
    record("#250 generation uses the anchor picture without a handle",
           references == [hero_asset, style_asset] and "保留「hero」的身份" in prompt,
           f"references={references} prompt={prompt[:160]!r}")

    # (c2) The picture the Agent just made becomes an identity anchor. The
    # Agent only names its session handle; the stored reference is the
    # canonical Task asset URL. The next turn must carry that picture in the
    # model's vision context at high detail: the anchor path used to inline
    # input asset ids only, so a Task URL was silently skipped (#250 review).
    handles = _visual_anchor_handles(api, session)
    generated_handles = [handles.get(asset.get("id")) for asset in task.get("assets") or []
                         if handles.get(asset.get("id"))]
    if not generated_handles:
        record("#250 a generated result can be an identity anchor", False,
               f"no handle for the result assets {task.get('assets')}")
    else:
        made_proposal = {"action": "create", "name": "made-hero", "kind": "identity",
                         "description": "the portrait just generated",
                         "references": [generated_handles[0]]}
        propose = _work_ledger_marker("ask_choice", {
            "kind": "visual_anchor", "question": "把刚生成的这张设为角色标准形象？",
            "proposal": {"arguments": made_proposal},
        })
        card = None
        if _visual_anchor_turn(api, session, "把刚生成的图设为锚点 " + propose,
                               domain="image", model=image_model):
            card = _visual_anchor_card(api, session)
        if card is None:
            record("#250 a generated result can be an identity anchor", False,
                   "the confirmation card is missing")
        else:
            accept = _work_ledger_marker("set_visual_anchor", made_proposal)
            saved = _visual_anchor_answer(api, session, card, "accept", "保存这个锚点 " + accept)
            receipts = _visual_anchor_wait_tool_content(work, session, "视觉锚已保存")
            _visual_anchor_turn(
                api, session, "检查刚保存的锚点 [[fake:system-contains 身份锚「made-hero」]]",
                domain="image", model=image_model)
            reply = str((_quality_final_reply(_quality_messages(api, session)) or {}).get("content") or "")
            record("#250 a generated result can be an identity anchor",
                   saved and bool(receipts) and "present: 身份锚「made-hero」" in reply,
                   f"saved={saved} receipts={len(receipts)} reply={reply[:120]!r}")

            def has_generated_anchor_image(messages):
                for message in messages:
                    for image in message.get("images") or []:
                        if (image.get("detail") == "high" and image.get("data_uri")
                                and "身份锚「made-hero」参考图 1" in (image.get("label") or "")):
                            return True
                return False

            anchor_request = last_request_with(has_generated_anchor_image)
            record("#250 a generated-result anchor reaches vision at high detail",
                   anchor_request is not None,
                   f"handle={generated_handles[0]} "
                   f"request={'found' if anchor_request else 'missing'} "
                   f"images={[(image.get('detail'), image.get('data_uri'), image.get('label')) for request in fake_chat_requests()[-3:] for message in request.get('messages') or [] for image in message.get('images') or []]}")

    # (d) A single-picture model keeps the anchor and drops the ordinary
    # reference; the tool result names the dropped handle. Both pictures are
    # real session handles: the ordinary one was sent in the first turn.
    ordinary_handle = handles.get(ordinary_asset)
    marker = _work_ledger_marker("create_model_3d_from_image", {
        "prompt": "a ranger miniature", "anchors": ["hero"],
        "reference_handles": [ordinary_handle], "input_override_reason": "fake stack single-picture check",
    })
    model_task, why, _approval = agent_tool_turn(
        api, session, "把参考和标准形象一起做成模型 " + marker,
        creative_domain="model-3d", ai_model="meshy/meshy-7.5/image-to-3d")
    if not model_task or why or model_task.get("state") != "SUCCEEDED":
        record("#250 the single-picture model keeps the anchor", False,
               why or f"state={(model_task or {}).get('state')}")
        return
    model_task_id = model_task.get("task_id") or model_task.get("id")
    model_input = _visual_anchor_frozen_input(work, model_task_id)
    model_references = model_input.get("reference_assets") or []
    record("#250 the single-picture model keeps the anchor and drops the ordinary reference",
           model_references == [hero_asset],
           f"references={model_references} input={json.dumps(model_input, ensure_ascii=False)[:200]}")
    receipts = _visual_anchor_wait_tool_content(work, session, "reference_note")
    note = ""
    for content in reversed(receipts):
        try:
            candidate = json.loads(content)
        except ValueError:
            continue
        if isinstance(candidate, dict) and candidate.get("reference_note"):
            note = str(candidate["reference_note"])
            break
    record("#250 the tool result names the dropped ordinary reference",
           "丢弃了普通参考" in note and bool(ordinary_handle) and ordinary_handle in note,
           f"reference_note={note[:200]!r} handle={ordinary_handle}")

    # (e) Meshy retexture sends the style lock picture as its style_asset and
    # never injects the style text into the 3D prompt.
    source_task = model_task.get("task_id") or model_task.get("id")
    marker = _work_ledger_marker("retexture_model", {
        "source_task_id": source_task, "offering_id": "meshy/processing/retexture",
    })
    texture, why, _approval = agent_tool_turn(api, session, "换成苔藓贴图 " + marker,
                                              creative_domain="model-3d")
    if not texture or why or texture.get("state") != "SUCCEEDED":
        record("#250 retexture carries the style reference", False,
               why or f"state={(texture or {}).get('state')}")
        return
    texture_id = texture.get("task_id") or texture.get("id")
    texture_input = _visual_anchor_frozen_input(work, texture_id)
    texture_prompt = str(texture_input.get("prompt") or "")
    record("#250 retexture sends the style lock picture as style_asset",
           texture_input.get("style_asset") == style_asset,
           f"style_asset={texture_input.get('style_asset')} input={json.dumps(texture_input, ensure_ascii=False)[:200]}")
    record("#250 retexture never injects the style text",
           "prompt" not in texture_input and style_text not in texture_prompt and "Style lock" not in texture_prompt,
           f"prompt={texture_prompt!r}")


def _processing_plans(work, stack, session):
    """Reads the session's processing plans from the stack's SQLite file, as
    the panel's own list route would (state, failure, frozen steps, and who
    started the plan)."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        rows = db.execute(
            "SELECT id, state, failure, steps_json, version, origin, source_task_id, approved_credits "
            "FROM processing_plans WHERE session_id=? ORDER BY rowid DESC", (session,)).fetchall()
        db.close()
    except sqlite3.Error:
        return []
    plans = []
    for plan_id, state, failure, steps_json, version, origin, source_task_id, credits in rows:
        try:
            steps = json.loads(steps_json)
        except ValueError:
            steps = []
        plans.append({"id": plan_id, "state": state, "failure": failure or "",
                      "steps": steps, "version": version, "origin": origin or "",
                      "source_task_id": source_task_id or "", "approved_credits": credits})
    return plans


def _tool_message_contents(work, stack, session, tool_name):
    """The raw content of every tool message the Agent received for one tool,
    oldest first. Unlike _tool_results this keeps a plain-text receipt (a refusal
    the Schema words as a sentence), which is what the per-turn generation limit
    returns. Reads the same persisted server-side checkpoint the Agent sees."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        rows = db.execute(
            "SELECT checkpoint_json FROM go_chat_turns WHERE session_id=? ORDER BY rowid ASC",
            (session,)).fetchall()
        db.close()
    except sqlite3.Error:
        return []
    contents = []
    for (checkpoint_json,) in rows:
        try:
            checkpoint = json.loads(checkpoint_json or "{}")
        except ValueError:
            continue
        calls = {call.get("ID"): call.get("Name")
                 for call in (checkpoint.get("assistant") or {}).get("ToolCalls") or []}
        for message in checkpoint.get("completed") or []:
            if message.get("Role") != "tool" or calls.get(message.get("ToolCallID")) != tool_name:
                continue
            contents.append(message.get("Content") or "")
    return contents


def _tool_results(work, stack, session, tool_name):
    """JSON tool results the Agent received for one tool, oldest first.

    They live in the persisted chat checkpoint's completed messages; the
    public messages wire carries only the call summary. This reads the same
    server-side copy the Agent sees, never the processing-plans table."""
    results, seen = [], set()
    for content in _tool_message_contents(work, stack, session, tool_name):
        if content in seen:
            continue
        try:
            payload = json.loads(content)
        except ValueError:
            continue
        if not isinstance(payload, dict):
            continue
        seen.add(content)
        results.append(payload)
    return results


def _wait_processing_plan(work, session, predicate, seconds=150):
    end = time.time() + seconds
    plan = None
    while time.time() < end:
        plans = _processing_plans(work, "main", session)
        if plans:
            plan = plans[0]
            if predicate(plan):
                return plan
        time.sleep(0.5)
    return plan


def _plan_step_marker(prompt="a plain cube", model=MESHY_TEXT_TO_3D):
    """The fake marker that asks for one paid 3D step of a plan."""
    return "[[fake:tool:create_model_3d " + json.dumps(
        {"prompt": prompt, "model": model}, ensure_ascii=False, separators=(",", ":")) + "]]"


def _wait_tasks(api, session, count, seconds=150):
    """At least `count` Tasks of the session, as the task list gives them."""
    end = time.time() + seconds
    tasks = []
    while time.time() < end:
        tasks = session_tasks(api, session)
        if len(tasks) >= count:
            return tasks
        time.sleep(0.5)
    return tasks


def _session_budget(api, session):
    """The session's current plan as the session projection gives it."""
    # The session read is the legacy route the browser uses; the plan travels in
    # its `budget` member with the server's per-step standing (#410).
    return api.json("GET", f"/api/chat/sessions/{session}")[1].get("budget") or {}


def _wait_plan(api, session, check, seconds=90):
    end = time.time() + seconds
    budget = {}
    while time.time() < end:
        budget = _session_budget(api, session)
        if check(budget):
            return budget
        time.sleep(0.5)
    return budget


def scenario_plan_state(work, stack_binary, processes, catalog):
    """#410: a plan whose turn ended with steps left says so, and the person
    continues it from the plan card.

    A five-step plan runs four steps and the turn ends (the fake Agent simply
    stops). The plan is still active, so it is not done: the session projection
    shows four steps done and the fifth not run. "Continue" runs the plan's turn
    again — its go-ahead carries the fifth step — so the fifth step runs, the
    first four are not redone, and the plan then reads completed. A later step of
    the same capability finds no budget left in the finished plan and waits for a
    person, exactly like a step under a replaced plan. Fake only: no real
    upstream, no paid call.
    """
    child, api = start_stack(processes, stack_binary, work, "plan-state", catalog, GOOD_KEY)
    try:
        offerings = {o["id"]: o for o in api.json("GET", "/api/v1/offerings")[1]["offerings"]}
        if MESHY_TEXT_TO_3D not in offerings:
            record("plan-state: setup", False, "no Meshy text-to-3d offering")
            return
        session = new_session(api)
        status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "budget"})
        if status != 200:
            record("plan-state: budget approval mode", False, f"PUT {status}")
            return
        proposal = "[[fake:tool:propose_production_plan " + json.dumps({
            "title": "五步计划",
            "steps": [{"capability": "text-to-3d", "model": MESHY_TEXT_TO_3D,
                       "purpose": f"第 {index} 步"} for index in range(1, 6)],
            # Meshy 7.5 text-to-3d is priced in Meshy credits since #626 (default quote 40): five steps, 200.
            "budgets": [{"unit": "legacy.credits", "amount": 400}, {"unit": "meshy.credit", "amount": 200}],
        }, ensure_ascii=False, separators=(",", ":")) + "]]"
        status, _ = _send_chat(api, session, {"content": "做一个五步计划 " + proposal,
                                              "creative_domain": "model-3d",
                                              "ai_model": MESHY_TEXT_TO_3D,
                                              "domainModels": {"model-3d": MESHY_TEXT_TO_3D}})
        if status not in (200, 201, 202):
            record("plan-state: propose the plan", False, f"send {status}")
            return
        budget_id = ""
        end = time.time() + 30
        while time.time() < end and not budget_id:
            pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
            card = next((item for item in pending if item.get("kind") == "plan"), None)
            if card:
                budget_id = card.get("request_id") or ""
            else:
                time.sleep(0.4)
        if not budget_id:
            record("plan-state: the plan card appears", False, "no plan card")
            return
        status, approved = api.json("PUT", f"/api/v1/chat/sessions/{session}/budgets/{budget_id}",
                                    decision_body(api, "approve"))
        if status != 200 or approved.get("state") != "active":
            record("plan-state: approve the plan", False, f"PUT {status} {approved}")
            return
        record("plan-state: the plan is approved and active", True, f"budget {budget_id}")
        # The approval starts the plan's own turn, and this stack's go-ahead
        # carries the first step: the person approves and the work starts.
        _quality_turn_done(api, session)
        first = _wait_tasks(api, session, 1)
        record("plan-state: the approved plan runs its first step by itself",
               len(first) == 1, f"tasks {[(t.get('id'), t.get('state')) for t in first]}")
        if len(first) != 1:
            return

        # Three more turns run the second, third and fourth steps; then the turn
        # ends with the fifth left.
        for index in range(2, 5):
            task, why, _source = agent_tool_turn(api, session, f"第 {index} 步 " + _plan_step_marker(),
                                                 creative_domain="model-3d", ai_model=MESHY_TEXT_TO_3D)
            if not task or task.get("state") != "SUCCEEDED":
                record(f"plan-state: step {index} runs", False, f"{why} {task}")
                return
        tasks = session_tasks(api, session)
        record("plan-state: the first four steps ran once each",
               len([task for task in tasks if task.get("capability") == "text-to-3d"]) == 4,
               f"tasks {[(t.get('id'), t.get('capability'), t.get('state')) for t in tasks]}")
        # The fourth turn ends after its answer: only then may a step read "not
        # run", because until then the running turn may still submit it.
        _quality_turn_done(api, session)

        stopped = _wait_plan(api, session, lambda budget: len(budget.get("steps") or []) == 5
                             and (budget.get("steps") or [])[-1].get("state") == "not_run")
        states = [step.get("state") for step in (stopped.get("steps") or [])]
        record("plan-state: the plan is still active with four steps done",
               stopped.get("state") == "active" and states[:4] == ["done"] * 4,
               f"state={stopped.get('state')} steps={states}")
        record("plan-state: the fifth step reads not run, not waiting",
               states[4:] == ["not_run"], f"steps={states}")

        # The person continues: the go-ahead is the plan's own continuation
        # text, which carries the fifth step, so the turn the server starts runs
        # exactly that step.
        status, started = api.json("POST",
                                   f"/api/v1/chat/sessions/{session}/budgets/{budget_id}/continue", {})
        if status != 200 or not started.get("turn_message_id"):
            record("plan-state: continue the plan", False, f"POST {status} {started}")
            return
        record("plan-state: continue starts the plan's turn again", True,
               f"turn {started.get('turn_message_id')}")
        fifth = None
        end = time.time() + 150
        while time.time() < end and fifth is None:
            succeeded = [item for item in session_tasks(api, session)
                         if item.get("capability") == "text-to-3d" and item.get("state") == "SUCCEEDED"]
            if len(succeeded) >= 5:
                fifth = succeeded[-1]
            else:
                time.sleep(0.5)
        record("plan-state: the continued turn ran the fifth step", fifth is not None,
               f"task={(fifth or {}).get('id')}")
        tasks = session_tasks(api, session)
        record("plan-state: the first four steps were not redone",
               len([item for item in tasks if item.get("capability") == "text-to-3d"]) == 5,
               f"tasks {[(t.get('capability'), t.get('state')) for t in tasks]}")

        done = _wait_plan(api, session, lambda budget: budget.get("state") == "completed")
        record("plan-state: the plan reads completed once every step succeeded",
               done.get("state") == "completed"
               and all(step.get("state") == "done" for step in (done.get("steps") or [])),
               f"state={done.get('state')} steps={[step.get('state') for step in (done.get('steps') or [])]}")

        # A step of the same capability finds no budget left in the finished
        # plan, so it waits for a person instead of running by budget.
        status, _payload = _send_chat(api, session, {"content": "再来一步 " + _plan_step_marker("one more"),
                                                     "creative_domain": "model-3d",
                                                     "ai_model": MESHY_TEXT_TO_3D,
                                                     "domainModels": {"model-3d": MESHY_TEXT_TO_3D}})
        if status not in (200, 201, 202):
            record("plan-state: the next step is sent", False, f"send {status}")
            return
        card, pending = None, []
        end = time.time() + 60
        while time.time() < end and card is None:
            pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
            # A step card carries the tool it would run; the plan card is the
            # one that says kind=plan.
            card = next((item for item in pending
                         if item.get("kind") != "plan" and item.get("tool")), None)
            if card is None:
                time.sleep(0.5)
        record("plan-state: a completed plan leaves the next step to the person",
               card is not None,
               f"pending={[(item.get('kind'), item.get('tool'), item.get('status')) for item in pending]}")
        if card:
            api.json("PUT", f"/api/v1/tasks/grants/{card['request_id']}", decision_body(api, "deny"))
        record("plan-state: no extra task ran after the plan completed",
               len([item for item in session_tasks(api, session) if item.get("capability") == "text-to-3d"]) == 5,
               f"tasks {[(t.get('capability'), t.get('state')) for t in session_tasks(api, session)]}")
    finally:
        processes.stop(child)


def scenario_plan_checkpoint(work, api, offerings):
    """#251: an approved budget plan stops after a failed checkpoint and the
    Agent revises it with the declared contingency, without a second approval."""
    session = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "budget"})
    if status != 200:
        record("plan-checkpoint: budget approval mode", False, f"PUT {status}")
        return
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/brief",
                         {"brief": {"purpose": "game_character"}})
    if status != 200:
        record("plan-checkpoint: write the game_character brief", False, f"PUT {status}")
        return
    plan = {
        "title": "预算内检查点修订",
        "steps": [
            {"capability": "text-to-3d", "model": MESHY_TEXT_TO_3D, "purpose": "生成角色底模"},
            {"capability": "remesh", "model": MESHY_REMESH, "purpose": "减面到游戏预算"},
            {"capability": "rigging", "model": MESHY_RIGGING, "purpose": "绑骨"},
        ],
        # Every step is priced in Meshy credits since #626: the 7.1 base model 40 (default
        # quote), remesh 5 and rigging 5, and the contingencies remesh 5 and resize 1
        # (2026-12-02 batch), so the worst case is 56.
        "budgets": [{"unit": "legacy.credits", "amount": 100}, {"unit": "meshy.credit", "amount": 56}],
        "checkpoints": [{"after_capability": "remesh", "checks": ["triangles", "pivot_bottom_center"]}],
        "contingencies": [
            {"id": "low_poly", "trigger": ["triangles"],
             "step": {"capability": "remesh", "model": MESHY_REMESH, "purpose": "按用途面数预算再减面"}},
            {"id": "pivot", "trigger": ["pivot_bottom_center"],
             "step": {"capability": "resize", "model": MESHY_RESIZE, "purpose": "把原点移到底部中心"}},
        ],
    }
    marker = "[[fake:tool:propose_production_plan " + json.dumps(plan, ensure_ascii=False, separators=(",", ":")) + "]]"
    status, _ = _send_chat(api, session, {"content": "按计划做角色 " + marker,
                                          "creative_domain": "model-3d", "ai_model": MESHY_TEXT_TO_3D,
                                          "domainModels": {"model-3d": MESHY_TEXT_TO_3D}})
    if status not in (200, 201, 202):
        record("plan-checkpoint: propose the plan", False, f"send {status}")
        return
    budget_id = ""
    end = time.time() + 30
    while time.time() < end:
        pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
        card = next((item for item in pending if item.get("kind") == "plan"), None)
        if card:
            budget_id = card.get("request_id") or ""
            acceptance = (card.get("plan") or {}).get("acceptance") or []
            break
        time.sleep(0.4)
    if not budget_id:
        record("plan-checkpoint: plan card appears", False, "no plan card")
        return
    record("plan-checkpoint: the card shows acceptance criteria and a split estimate",
           len(acceptance) > 0 and bool(card.get("step_totals")) and bool(card.get("contingency_totals")),
           f"acceptance={len(acceptance)} step={card.get('step_totals')} contingencies={card.get('contingency_totals')}")
    status, approved = api.json("PUT", f"/api/v1/chat/sessions/{session}/budgets/{budget_id}",
                                decision_body(api, "approve"))
    if status != 200 or approved.get("state") != "active":
        record("plan-checkpoint: approve the plan", False, f"PUT {status} {approved}")
        return

    create = ('[[fake:tool:create_model_3d {"prompt":"a plain cube","model":"meshy-7.5"}]]')
    model, why, _ = agent_tool_turn(api, session, "生成底模 " + create, creative_domain="model-3d",
                                    ai_model=MESHY_TEXT_TO_3D)
    if not model or model.get("state") != "SUCCEEDED":
        record("plan-checkpoint: the budget generates the model", False, f"{why} {model}")
        return
    record("plan-checkpoint: the budget generates the model without a card", True,
           f"task {model.get('id')}")

    steps = [
        {"capability": "remesh", "offering_id": MESHY_REMESH,
         "parameters": {"topology": "triangle", "target_polycount": 100000}},
        {"capability": "rigging", "offering_id": MESHY_RIGGING, "parameters": {}},
    ]
    processing = {"source_task_id": model.get("id"), "steps": steps}
    marker = "[[fake:tool:plan_model_processing " + json.dumps(processing, ensure_ascii=False, separators=(",", ":")) + "]]"
    status, _ = _send_chat(api, session, {"content": "建立加工计划 " + marker,
                                          "creative_domain": "model-3d",
                                          "domainModels": {"model-3d": MESHY_TEXT_TO_3D}})
    if status not in (200, 201, 202):
        record("plan-checkpoint: create the processing plan", False, f"send {status}")
        return
    paused = _wait_processing_plan(work, session,
                                   lambda plan: plan["state"] == "PAUSED" and plan["failure"] == "plan_checkpoint_failed")
    if not paused:
        record("plan-checkpoint: the inherited checkpoint fails and pauses", False, "no paused plan")
        return
    checkpoint_step = next((step for step in paused["steps"] if step.get("checkpoint")), {})
    checkpoint = checkpoint_step.get("checkpoint") or {}
    results = checkpoint.get("results") or []
    record("plan-checkpoint: the server evaluates the inherited checkpoint after remesh",
           checkpoint_step.get("capability") == "remesh" and checkpoint_step.get("state") == "SUCCEEDED" and
           checkpoint.get("state") == "failed" and
           any(item.get("check") == "triangles" and item.get("status") == "fail" for item in results),
           f"checkpoint={checkpoint.get('state')} results={[(item.get('check'), item.get('status')) for item in results]}")
    processing_tasks = [task for task in session_tasks(api, session)
                        if task.get("capability") in ("remesh", "rigging", "resize")]
    record("plan-checkpoint: the next processing step (rigging) does not start",
           len(processing_tasks) == 1 and not any(task.get("capability") == "rigging" for task in processing_tasks),
           f"processing tasks {[(t.get('capability'), t.get('state')) for t in processing_tasks]}")

    # The Agent reads the paused plan through the tool surface: plan_id came
    # from the plan result, and get_processing_plan must report the current
    # version (otherwise revise can never match) and the actionable failure.
    plan_results = _tool_results(work, "main", session, "plan_model_processing")
    plan_id = plan_results[-1].get("plan_id") if plan_results else paused["id"]
    marker = "[[fake:tool:get_processing_plan " + json.dumps({"plan_id": plan_id}, ensure_ascii=False) + "]]"
    status, _ = _send_chat(api, session, {"content": "读取暂停的加工计划 " + marker,
                                          "creative_domain": "model-3d",
                                          "domainModels": {"model-3d": MESHY_TEXT_TO_3D}})
    if status not in (200, 201, 202):
        record("plan-checkpoint: get_processing_plan after the pause", False, f"send {status}")
        return
    _quality_turn_done(api, session, timeout=60)
    observed = None
    end = time.time() + 30
    while time.time() < end and observed is None:
        observed = next((result for result in reversed(_tool_results(work, "main", session, "get_processing_plan"))
                         if result.get("plan_id") == plan_id), None)
        if observed is None:
            time.sleep(0.3)
    observed_version = (observed or {}).get("version")
    detail = (observed or {}).get("failure_detail") or {}
    record("plan-checkpoint: the read-only plan tool reports the paused version",
           observed is not None and observed.get("state") == "PAUSED" and
           observed.get("failure") == "plan_checkpoint_failed" and
           isinstance(observed_version, int) and observed_version == paused["version"],
           f"observed={observed_version} paused={paused['version']} state={(observed or {}).get('state')}")
    record("plan-checkpoint: a failed checkpoint is classified as an actionable parameter problem",
           detail.get("category") == "parameter_invalid" and detail.get("next_action") == "fix_parameters",
           f"failure_detail={detail}")

    revision = {
        "plan_id": plan_id, "expected_plan_version": observed_version,
        "operation": "insert", "step_index": 0, "contingency_id": "low_poly",
        "parameters": {"topology": "triangle", "target_polycount": 20000},
        "reason": "检查点未通过：把原点移到底部中心",
    }
    marker = "[[fake:tool:revise_processing_plan " + json.dumps(revision, ensure_ascii=False, separators=(",", ":")) + "]]"
    status, _ = _send_chat(api, session, {"content": "按预案修订 " + marker,
                                          "creative_domain": "model-3d",
                                          "domainModels": {"model-3d": MESHY_TEXT_TO_3D}})
    if status not in (200, 201, 202):
        record("plan-checkpoint: revise insert", False, f"send {status}")
        return
    finished = _wait_processing_plan(work, session, lambda plan: plan["state"] in ("SUCCEEDED", "FAILED"))
    if not finished or finished["state"] != "SUCCEEDED":
        record("plan-checkpoint: the revision finishes inside the budget", False,
               f"plan {finished.get('state') if finished else None}/{finished.get('failure') if finished else None}")
        return
    inserted = next((step for step in finished["steps"]
                     if step.get("contingency_id") == "low_poly"), {})
    record("plan-checkpoint: the declared contingency ran as an insert",
           inserted.get("capability") == "remesh" and
           inserted.get("revision_operation") == "insert" and inserted.get("state") == "SUCCEEDED",
           f"inserted={inserted.get('capability')}/{inserted.get('revision_operation')}/{inserted.get('state')}")
    record("plan-checkpoint: rigging finished after the revision",
           finished["steps"][-1].get("capability") == "rigging" and finished["steps"][-1].get("state") == "SUCCEEDED",
           f"steps {[(step.get('capability'), step.get('state')) for step in finished['steps']]}")
    total = sum(int(step.get("estimated_credits") or 0) for step in finished["steps"])
    native = sum(float((step.get("native_quote") or {}).get("total_amount") or 0)
                 for step in finished["steps"] if (step.get("native_quote") or {}).get("unit") == "meshy.credit")
    record("plan-checkpoint: the worst-case estimate stays within the approved budgets",
           0 < native <= 56, f"estimated {total} legacy.credits, {native:g} meshy.credit")
    pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1].get("items") or []
    plans = _processing_plans(work, "main", session)
    record("plan-checkpoint: no second plan card and no pending approval",
           len(pending) == 0 and len(plans) == 1,
           f"pending={[(item.get('kind'), item.get('status')) for item in pending]} plans={len(plans)}")



def _concept_card(api, session):
    for card in _choice_cards(api, session):
        if card.get("state") == "pending" and card.get("kind") == "concept_direction":
            return card
    return None


def _fresh_tasks(api, session, before):
    return [task for task in session_tasks(api, session)
            if (task.get("id") or task.get("task_id")) not in before]


def _wait_fresh_tasks(api, session, before, count, seconds=120):
    end = time.time() + seconds
    while time.time() < end:
        fresh = _fresh_tasks(api, session, before)
        if len(fresh) >= count:
            return fresh
        time.sleep(0.5)
    return _fresh_tasks(api, session, before)


def scenario_concept_candidates(api, offerings, work):
    """#242: an open 2D request draws 3 concept sketches in one reply and opens
    a 3-option direction card whose thumbnails point at those sketches; the
    answer continues with refine_image. A budget plan declares 2 candidates of
    one step, the card shows the expanded candidate steps, and the approved
    continuation submits both 3D calls in one reply with different seeds."""
    session = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
    if status != 200:
        record("#242 concept sketches", False, f"approval auto {status}")
        return
    image_text_model, image_edit_model = IMAGE_OFFERINGS["meshy"]
    directions = [
        ("realistic", "写实", "真实材质、自然光与可信比例",
         "photorealistic forest guardian concept art, natural materials, soft studio lighting, no text"),
        ("cartoon", "卡通", "明快轮廓、夸张比例与高饱和配色",
         "stylized cartoon forest guardian concept art, bold clean outlines, exaggerated proportions, vivid colors"),
        ("low_poly", "低多边形", "几何切面、简洁色块与风格化造型",
         "low-poly stylized forest guardian concept art, faceted geometry, flat color blocks"),
    ]
    markers = []
    options = []
    for index, (option_id, label, description, prompt) in enumerate(directions):
        markers.append("[[fake:tool:create_concept_sketch " + json.dumps(
            {"prompt": prompt}, ensure_ascii=False, separators=(",", ":")) + "]]")
        options.append({
            "id": option_id, "label": label, "description": description,
            "thumbnail": "@img" + str(index + 1),
            "arguments": {"prompt": prompt, "reference_handles": ["@img" + str(index + 1)]},
        })
    markers.append("[[fake:tool:ask_choice " + json.dumps(
        {"kind": "concept_direction", "question": "想沿着哪个方向深入？", "options": options},
        ensure_ascii=False, separators=(",", ":")) + "]]")
    before = {(task.get("id") or task.get("task_id")) for task in session_tasks(api, session)}
    status, _ = _send_chat(api, session, {
        "content": "画一个森林守卫，先给几个方向 " + " ".join(markers),
        "creative_domain": "image",
        "ai_model": image_text_model,
        "domainModels": {"image": image_text_model},
    })
    if status not in (200, 201, 202):
        record("#242 concept sketches", False, f"send {status}")
        return
    card = None
    end = time.time() + 150
    while time.time() < end:
        card = _concept_card(api, session)
        if card is not None:
            break
        time.sleep(0.5)
    fresh = _fresh_tasks(api, session, before)
    record("#242 one reply draws three concept sketches", len(fresh) == 3 and
           all(task.get("state") == "SUCCEEDED" for task in fresh),
           f"tasks={[(task.get('id'), task.get('state'), task.get('capability')) for task in fresh]}")
    if card is None:
        record("#242 concept direction card", False, "no pending concept_direction card")
        return
    card_options = card.get("options") or []
    record("#242 the direction card carries three options with thumbnails",
           [option.get("id") for option in card_options] == [direction[0] for direction in directions]
           and all(option.get("thumbnail_url") for option in card_options)
           and all("arguments" not in option for option in card_options),
           f"options={[(option.get('id'), option.get('thumbnail_url')) for option in card_options]}")

    # Answer on the card: the fake continuation calls refine_image with the
    # chosen direction's sketch as its reference.
    chosen = next((option for option in card_options if option.get("id") == "cartoon"), card_options[0])
    continuation = "[[fake:tool:refine_image " + json.dumps(
        {"prompt": "stylized cartoon forest guardian concept art, refined full body",
         "reference_handles": ["@img2"]}, ensure_ascii=False, separators=(",", ":")) + "]]"
    before = {(task.get("id") or task.get("task_id")) for task in session_tasks(api, session)}
    status, _ = _send_chat(api, session, {
        "content": "沿着卡通方向继续 " + continuation,
        "choiceAnswer": {"choice_id": card["id"], "option_id": chosen["id"]},
        "creative_domain": "image",
        "ai_model": image_edit_model,
        "domainModels": {"image": image_edit_model},
    })
    if status not in (200, 201, 202):
        record("#242 direction answer continues", False, f"answer {status}")
        return
    fresh = _wait_fresh_tasks(api, session, before, 1)
    fresh = [wait_task(api, task.get("id") or task.get("task_id")) for task in fresh]
    prepared = _latest_prepared_input(work, "main", session)
    normalized = prepared.get("normalized_input") or {}
    references = normalized.get("reference_assets") or []
    record("#242 the chosen direction continues with refine_image and its sketch",
           len(fresh) == 1 and fresh[0].get("state") == "SUCCEEDED"
           and "cartoon forest guardian" in str(normalized.get("prompt") or "")
           and bool(references),
           f"tasks={[(task.get('id'), task.get('state')) for task in fresh]} "
           f"prompt={str(normalized.get('prompt'))[:80]!r} references={len(references)}")

    # 3D candidates: the plan declares two candidates of one step; the server
    # expands the plan card and the approved continuation submits both.
    session3d = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session3d}/approval", {"approvalMode": "budget"})
    if status != 200:
        record("#242 candidate plan card", False, f"approval {status}")
        return
    plan = {
        "title": "两个 3D 候选",
        "steps": [{"capability": "text-to-3d", "model": TRIPO_P2_TEXT_TO_3D, "purpose": "森林守卫候选",
                   "candidates": {"source": "seed", "count": 2}}],
        "budgets": [{"unit": "tripo.credit", "amount": 5000}],
    }
    marker = "[[fake:tool:propose_production_plan " + json.dumps(
        plan, ensure_ascii=False, separators=(",", ":")) + "]]"
    status, _ = _send_chat(api, session3d, {
        "content": "做两个候选 " + marker, "creative_domain": "model-3d",
        "domainModels": {"model-3d": TRIPO_P2_TEXT_TO_3D},
    })
    if status not in (200, 201, 202):
        record("#242 candidate plan card", False, f"send {status}")
        return
    budget_id, card_plan = "", {}
    end = time.time() + 30
    while time.time() < end:
        pending = api.json("GET", f"/api/v1/chat/sessions/{session3d}/pending-approvals")[1].get("items") or []
        plan_card = next((item for item in pending if item.get("kind") == "plan"), None)
        if plan_card:
            budget_id = plan_card.get("request_id") or ""
            card_plan = plan_card.get("plan") or {}
            break
        time.sleep(0.4)
    steps = card_plan.get("steps") or []
    record("#242 the plan card expands two candidates",
           bool(budget_id) and len(steps) == 2
           and [step.get("candidate_group") for step in steps] == [1, 1]
           and [step.get("candidate_index") for step in steps] == [1, 2],
           f"budget={budget_id} steps={[(step.get('candidate_group'), step.get('candidate_index')) for step in steps]}")
    if not budget_id:
        return
    status, approved = api.json("PUT", f"/api/v1/chat/sessions/{session3d}/budgets/{budget_id}",
                                decision_body(api, "approve"))
    if status != 200 or approved.get("state") != "active":
        record("#242 approving the candidate plan", False, f"PUT {status} {approved}")
        return
    calls = [
        "[[fake:tool:create_model_3d " + json.dumps(
            {"prompt": "a forest guardian, game-ready", "model": TRIPO_P2_TEXT_TO_3D,
             "model_seed": 111}, ensure_ascii=False, separators=(",", ":")) + "]]",
        "[[fake:tool:create_model_3d " + json.dumps(
            {"prompt": "a forest guardian, game-ready", "model": TRIPO_P2_TEXT_TO_3D,
             "model_seed": 222}, ensure_ascii=False, separators=(",", ":")) + "]]",
    ]
    before = {(task.get("id") or task.get("task_id")) for task in session_tasks(api, session3d)}
    status, _ = _send_chat(api, session3d, {
        "content": "并行提交两个候选 " + " ".join(calls), "creative_domain": "model-3d",
        "domainModels": {"model-3d": TRIPO_P2_TEXT_TO_3D},
    })
    if status not in (200, 201, 202):
        record("#242 parallel 3D candidates", False, f"send {status}")
        return
    fresh = _wait_fresh_tasks(api, session3d, before, 2)
    fresh = [wait_task(api, task.get("id") or task.get("task_id")) for task in fresh]
    seeds = []
    for task in fresh:
        frozen = _visual_anchor_frozen_input(work, task.get("id") or task.get("task_id"))
        seeds.append(frozen.get("model_seed"))
    record("#242 one reply submits two 3D candidates with different seeds",
           len(fresh) == 2 and all(task.get("state") == "SUCCEEDED" for task in fresh)
           and len(set(seeds)) == 2 and all(seed is not None for seed in seeds),
           f"tasks={[(task.get('id'), task.get('state')) for task in fresh]} seeds={seeds}")


def scenario_reroll(api, offerings, work):
    """#242: "one more" replays a succeeded task's frozen input with fresh
    seeds. The same Idempotency-Key returns the same task; manual mode waits
    for a person's decision."""
    session = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "auto"})
    if status != 200:
        record("#242 reroll", False, f"approval {status}")
        return
    create = "[[fake:tool:create_model_3d " + json.dumps(
        {"prompt": "a reroll cube", "model": TRIPO_P2_TEXT_TO_3D, "model_seed": 111},
        ensure_ascii=False, separators=(",", ":")) + "]]"
    task, why, _ = agent_tool_turn(api, session, "生成一个模型 " + create,
                                   creative_domain="model-3d", ai_model=TRIPO_P2_TEXT_TO_3D)
    if not task or task.get("state") != "SUCCEEDED":
        record("#242 reroll", False, why or f"task={task}")
        return
    source_id = task.get("id") or task.get("task_id")
    before_input = _visual_anchor_frozen_input(work, source_id)
    status, rerolled = api.json("POST", f"/api/v1/tasks/{source_id}/reroll", {}, {"Idempotency-Key": "concept-reroll-1"})
    new_id = (rerolled or {}).get("task_id") or ""
    same = api.json("POST", f"/api/v1/tasks/{source_id}/reroll", {}, {"Idempotency-Key": "concept-reroll-1"})[1]
    rerolled_task = wait_task(api, new_id) if new_id else {}
    new_input = _visual_anchor_frozen_input(work, new_id) if new_id else {}
    record("#242 reroll submits a new task, replays the same key and changes the seed",
           status == 202 and rerolled.get("status") == "submitted" and new_id and new_id != source_id
           and same.get("task_id") == new_id and same.get("replayed") is True
           and rerolled_task.get("state") == "SUCCEEDED"
           and new_input.get("model_seed") != before_input.get("model_seed"),
           f"status={status} new={new_id} replay={same.get('task_id')}/{same.get('replayed')} "
           f"state={rerolled_task.get('state')} seeds={before_input.get('model_seed')}->{new_input.get('model_seed')}")

    # Strict/manual mode: a 3D reroll waits for the person's decision.
    session_manual = new_session(api)
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session_manual}/approval", {"approvalMode": "manual"})
    if status != 200:
        record("#242 strict reroll waits for a decision", False, f"approval {status}")
        return
    create = "[[fake:tool:create_model_3d " + json.dumps(
        {"prompt": "a strict reroll cube", "model": TRIPO_P2_TEXT_TO_3D},
        ensure_ascii=False, separators=(",", ":")) + "]]"
    task, why, _ = agent_tool_turn(api, session_manual, "生成一个模型 " + create,
                                   creative_domain="model-3d", ai_model=TRIPO_P2_TEXT_TO_3D)
    if not task or task.get("state") != "SUCCEEDED":
        record("#242 strict reroll waits for a decision", False, why or f"task={task}")
        return
    manual_id = task.get("id") or task.get("task_id")
    status, waiting = api.json("POST", f"/api/v1/tasks/{manual_id}/reroll", {}, {"Idempotency-Key": "strict-reroll-1"})
    record("#242 strict mode returns 202 awaiting_decision",
           status == 202 and (waiting or {}).get("status") == "awaiting_decision"
           and (waiting or {}).get("request_id") and (waiting or {}).get("idempotency_key") == "reroll:" + manual_id + ":strict-reroll-1",
           f"status={status} body={waiting}")


# ---------------------------------------------------------------- asset lists (#327)

# Every rigging Offering the shipped Catalog enables; the availability arm
# disables all of them so the text-to-3d-rig route has no runnable second step.
# text-to-3d itself stays enabled: a chat tool narrows its model choices from
# the enabled text-to-3d Offerings and the Catalog refuses a tool without one.
ASSET_LIST_RIGGING = (
    "meshy/processing/rigging",
    "tripo/processing/rigging",
    "tripo/processing/rigging-v3",
    "hyper3d/rigging/rodin-task",
)


def _asset_list_marker(title, items):
    arguments = json.dumps({"title": title, "items": items}, ensure_ascii=False, separators=(",", ":"))
    return "[[fake:tool:propose_asset_list " + arguments + "]]"


def _asset_list_turn(api, work, stack, session, title, items, seconds=60,
                     content=None, creative_domain="model-3d"):
    """One chat turn whose fake LLM answer proposes the list; waits for the
    turn's final reply and returns (tool result JSON, why). content replaces
    the default message, so one turn can carry crop markers beside the
    proposal; creative_domain picks the tool set the fake may call."""
    before = assistant_reply_count(api, session)
    status, _ = _send_chat(api, session, {
        "content": content or ("提出制作清单 " + _asset_list_marker(title, items)),
        "creative_domain": creative_domain,
    })
    if status not in (200, 201, 202):
        return None, f"send {status}"
    end = time.time() + seconds
    while time.time() < end and assistant_reply_count(api, session) <= before:
        time.sleep(0.5)
    if assistant_reply_count(api, session) <= before:
        return None, "the proposal turn produced no final reply"
    end = time.time() + 10
    results = []
    while time.time() < end:
        results = _tool_results(work, stack, session, "propose_asset_list")
        if results:
            break
        time.sleep(0.5)
    if not results:
        return None, "the proposal tool left no result"
    return results[-1], ""


def _asset_list_setup(api, name):
    """Creates the project and its first session; returns (session, project, why)."""
    status, project = api.json("POST", "/api/v1/projects", {"name": name})
    project_id = (project or {}).get("id") or ""
    if status != 201 or not project_id:
        return "", "", f"create project {status} {json.dumps(project, ensure_ascii=False)[:120]}"
    status, session = api.json("POST", "/api/chat/sessions", {"title": "", "project_id": project_id})
    session_id = (session or {}).get("id") or ""
    if status not in (200, 201) or not session_id:
        return "", project_id, f"create session {status} {json.dumps(session, ensure_ascii=False)[:120]}"
    return session_id, project_id, ""


def _asset_list_summaries(api, session):
    status, body = api.json("GET", f"/api/v1/chat/sessions/{session}/asset-lists")
    return (body or {}).get("data") or [] if status == 200 else []


def _project_asset_lists(api, project_id):
    status, body = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists")
    return (body or {}).get("data") or [] if status == 200 else []


def scenario_asset_list_main(api, work):
    """#327 (a-f, i, j): the proposal, detail, edit, confirm, replace, reject,
    2D-only and foreign-owner arms on the shipped Catalog."""
    session, project_id, why = _asset_list_setup(api, "资产清单冒烟")
    if why:
        record("#327 create the asset list project", False, why)
        return
    character = {"kind": "character", "name": "主角 阿岚", "description": "红发剑士，全身绑骨", "route_id": "text-to-3d-rig"}
    prop = {"kind": "prop", "name": "长剑", "description": "单手长剑，低模"}
    result, why = _asset_list_turn(api, work, "asset-list", session, "第一章 角色与道具", [character, prop])
    if result is None:
        record("#327 the agent proposes a draft and the session lists it", False, why)
        return
    list_id = str(result.get("list_id") or "")
    summary = next((item for item in _asset_list_summaries(api, session) if item.get("id") == list_id), {})
    record("#327 the agent proposes a draft and the session lists it",
           bool(list_id) and result.get("version") == 0 and result.get("status") == "draft"
           and result.get("item_count") == 2 and result.get("planned_step_count") == 3
           and result.get("planned_model3d_step_count") == 3 and not result.get("unavailable_items")
           and summary.get("status") == "draft" and summary.get("effective_status") == "draft"
           and bool(summary.get("origin_message_id")) and summary.get("item_count") == 2
           and summary.get("planned_step_count") == 3 and summary.get("planned_model3d_step_count") == 3,
           f"tool={json.dumps(result, ensure_ascii=False)[:240]} summary={json.dumps(summary, ensure_ascii=False)[:200]}")
    if not list_id:
        return

    status, detail = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{list_id}")
    items = (detail or {}).get("items") or []
    first = items[0] if items else {}
    second = items[1] if len(items) > 1 else {}
    first_route = first.get("route") or []
    second_route = second.get("route") or []
    record("#327 the detail keeps kinds, routes and planned steps",
           status == 200 and detail.get("version") == 0 and detail.get("status") == "draft"
           and detail.get("effective_status") == "draft" and len(items) == 2
           and first.get("kind") == "character" and first.get("name") == character["name"]
           and first.get("route_id") == "text-to-3d-rig"
           and [(step.get("capability"), step.get("available")) for step in first_route]
           == [("text-to-3d", True), ("rigging", True)]
           and all(step.get("offering_id") for step in first_route)
           and first.get("planned_step_count") == 2 and first.get("planned_model3d_step_count") == 2
           and first.get("state") == "todo"
           and second.get("kind") == "prop" and second.get("name") == prop["name"]
           and second.get("route_id") == "text-to-3d"
           and [(step.get("capability"), step.get("available")) for step in second_route]
           == [("text-to-3d", True)]
           and second.get("planned_step_count") == 1 and second.get("planned_model3d_step_count") == 1,
           f"items={[(item.get('kind'), item.get('route_id'), [(step.get('capability'), step.get('available')) for step in item.get('route') or []]) for item in items]}")

    edited_items = [
        {"kind": "character", "name": "主角 阿岚", "description": "红发剑士，全身绑骨", "route_id": "text-to-3d-rig"},
        {"kind": "vehicle", "name": "霜狼战车", "description": "双人雪地载具"},
    ]
    edit_body = {"title": "第一章 角色与载具", "items": edited_items, "brief": {}, "expected_version": 0}
    status, edited = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}", edit_body)
    record("#327 an edit replaces the draft and bumps the version",
           status == 200 and edited.get("version") == 1 and edited.get("title") == "第一章 角色与载具"
           and [(item.get("kind"), item.get("name")) for item in edited.get("items") or []]
           == [("character", "主角 阿岚"), ("vehicle", "霜狼战车")]
           and edited.get("item_count") == 2 and edited.get("planned_step_count") == 3
           and edited.get("planned_model3d_step_count") == 3,
           f"status={status} version={edited.get('version')} "
           f"items={[(item.get('kind'), item.get('route_id')) for item in edited.get('items') or []]}")
    status, stale = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}", edit_body)
    record("#327 an edit with a stale expected_version is refused",
           status == 409 and stale.get("code") == "conflict",
           f"status={status} code={stale.get('code')}")

    status, confirmed = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                                 {"decision": "confirm"})
    record("#327 confirming the draft activates it",
           status == 200 and confirmed.get("status") == "confirmed"
           and confirmed.get("effective_status") == "confirmed" and bool(confirmed.get("decided_at")),
           f"status={status} state={confirmed.get('status')} version={confirmed.get('version')}")
    status, repeated = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                                {"decision": "confirm"})
    record("#327 repeating the confirmation is idempotent",
           status == 200 and repeated.get("status") == "confirmed"
           and repeated.get("version") == confirmed.get("version"),
           f"status={status} state={repeated.get('status')} version={repeated.get('version')}")
    summary = next((item for item in _project_asset_lists(api, project_id) if item.get("id") == list_id), {})
    record("#327 the project list shows the confirmed state",
           summary.get("status") == "confirmed" and summary.get("effective_status") == "confirmed"
           and summary.get("planned_step_count") == 3 and summary.get("planned_model3d_step_count") == 3,
           json.dumps(summary, ensure_ascii=False)[:200])

    second_result, why = _asset_list_turn(api, work, "asset-list", session, "第二章 雪山营地",
                                          [{"kind": "scene", "name": "雪山营地", "description": "远景营地"}])
    second_id = str((second_result or {}).get("list_id") or "")
    if not second_id:
        record("#327 a second proposal becomes another draft", False, why)
    else:
        record("#327 a second proposal becomes another draft",
               second_result.get("status") == "draft" and second_result.get("item_count") == 1,
               json.dumps(second_result, ensure_ascii=False)[:200])
        status, conflict = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{second_id}/decision",
                                    {"decision": "confirm"})
        record("#327 confirming while another list is active conflicts",
               status == 409 and conflict.get("code") == "asset_list_active_conflict"
               and conflict.get("active_list_id") == list_id
               and conflict.get("active_list_title") == "第一章 角色与载具",
               f"status={status} {json.dumps(conflict, ensure_ascii=False)[:200]}")
        replace_status, replaced = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{second_id}/decision",
                                            {"decision": "replace"})
        previous_status, previous = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{list_id}")
        record("#327 replace activates the new list and supersedes the old one",
               replace_status == 200 and replaced.get("status") == "confirmed"
               and previous_status == 200 and previous.get("status") == "superseded"
               and previous.get("superseded_by") == second_id,
               f"replace={replace_status}/{replaced.get('status')} previous={previous.get('status')}/"
               f"{previous.get('superseded_by')}")

    reject_result, why = _asset_list_turn(api, work, "asset-list", session, "第三章 备用道具",
                                          [{"kind": "prop", "name": "备用手斧", "description": "备用低模"}])
    reject_id = str((reject_result or {}).get("list_id") or "")
    if not reject_id:
        record("#327 rejecting a draft closes it", False, why)
    else:
        status, rejected = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{reject_id}/decision",
                                    {"decision": "reject", "reason": "暂不制作"})
        record("#327 rejecting a draft closes it",
               status == 200 and rejected.get("status") == "rejected"
               and rejected.get("effective_status") == "rejected"
               and rejected.get("decision_reason") == "暂不制作",
               f"status={status} state={rejected.get('status')} reason={rejected.get('decision_reason')}")

    image_result, why = _asset_list_turn(api, work, "asset-list", session, "第四章 2D 素材",
                                         [{"kind": "image", "name": "界面图标", "description": "一组 2D 图标"}])
    image_id = str((image_result or {}).get("list_id") or "")
    if not image_id:
        record("#327 a 2D-only list plans no 3D steps", False, why)
    else:
        status, image_detail = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{image_id}")
        image_items = (image_detail or {}).get("items") or []
        image_item = image_items[0] if image_items else {}
        image_route = image_item.get("route") or []
        image_summary = next((item for item in _asset_list_summaries(api, session) if item.get("id") == image_id), {})
        record("#327 a 2D-only list plans no 3D steps",
               image_result.get("item_count") == 1 and image_result.get("planned_step_count") == 1
               and image_result.get("planned_model3d_step_count") == 0
               and status == 200 and image_detail.get("planned_step_count") == 1
               and image_detail.get("planned_model3d_step_count") == 0
               and image_summary.get("planned_model3d_step_count") == 0
               and image_item.get("route_id") == "text-to-image"
               and [(step.get("capability"), step.get("available")) for step in image_route]
               == [("text-to-image", True)]
               and image_item.get("planned_model3d_step_count") == 0,
               f"tool={json.dumps(image_result, ensure_ascii=False)[:200]} "
               f"summary={json.dumps(image_summary, ensure_ascii=False)[:160]}")

    # A different persisted user sees neither the project's lists nor one list.
    owner = Api(api.base)
    status, _signed_in = owner.json("POST", "/api/auth/login",
                                    {"username": MCP_OWNER_USERNAME, "password": MCP_OWNER_PASSWORD})
    detail_status, _ = owner.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{image_id or list_id}")
    lists_status, _ = owner.json("GET", f"/api/v1/projects/{project_id}/asset-lists")
    record("#327 a foreign owner reads the lists as missing",
           status == 200 and detail_status == 404 and lists_status == 404,
           f"login={status} detail={detail_status} project lists={lists_status}")


def scenario_asset_list_unavailable(api, work):
    """#327 (h): a route whose second step has no enabled Offering stays on the
    list with its reason, and the planned steps are still counted."""
    session, project_id, why = _asset_list_setup(api, "资产清单不可用路线")
    if why:
        record("#327 an unavailable route stays with its reason and planned step", False, why)
        return
    result, why = _asset_list_turn(api, work, "asset-list-unavailable", session, "无路可走的清单",
                                   [{"kind": "character", "name": "无路角色", "description": "绑骨能力已全部禁用",
                                     "route_id": "text-to-3d-rig"}])
    if result is None:
        record("#327 an unavailable route stays with its reason and planned step", False, why)
        return
    list_id = str(result.get("list_id") or "")
    status, detail = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{list_id}")
    items = (detail or {}).get("items") or []
    route = (items[0].get("route") if items else None) or []
    unavailable = result.get("unavailable_items") or []
    record("#327 an unavailable route stays with its reason and planned step",
           bool(list_id) and result.get("status") == "draft"
           and result.get("planned_step_count") == 2 and result.get("planned_model3d_step_count") == 2
           and len(unavailable) == 1 and unavailable[0].get("position") == 1
           and unavailable[0].get("name") == "无路角色" and bool(unavailable[0].get("reason"))
           and status == 200 and detail.get("planned_model3d_step_count") == 2
           and len(items) == 1 and items[0].get("planned_step_count") == 2
           and items[0].get("planned_model3d_step_count") == 2
           and [(step.get("capability"), step.get("available")) for step in route]
           == [("text-to-3d", True), ("rigging", False)]
           and bool(route[-1].get("reason")),
           f"tool={json.dumps(result, ensure_ascii=False)[:260]} route={route}")


def scenario_asset_list_expiry(api, work):
    """#327 (g): a one-second draft TTL reads as expired without a write and
    refuses the decision with asset_list_expired."""
    session, project_id, why = _asset_list_setup(api, "资产清单草稿过期")
    if why:
        record("#327 an expired draft reads as expired and refuses the decision", False, why)
        return
    result, why = _asset_list_turn(api, work, "asset-list-ttl", session, "一秒草稿",
                                   [{"kind": "prop", "name": "过期长剑", "description": "草稿会过期"}])
    list_id = str((result or {}).get("list_id") or "")
    if not list_id:
        record("#327 an expired draft reads as expired and refuses the decision", False, why)
        return
    time.sleep(1.5)
    status, detail = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{list_id}")
    decision_status, decision = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                                         {"decision": "confirm"})
    record("#327 an expired draft reads as expired and refuses the decision",
           status == 200 and detail.get("status") == "draft"
           and detail.get("effective_status") == "expired"
           and decision_status == 409 and decision.get("code") == "asset_list_expired",
           f"detail={detail.get('status')}/{detail.get('effective_status')} "
           f"decision={decision_status}/{decision.get('code')}")


# ---------------------------------------------------------------- asset list crops (#331)

# The synthetic scene picture of the crop scenario: a 4x3 grid of 64x64 solid
# blocks, so every region's pixels are predictable. Crops are cut at original
# resolution and compared pixel by pixel with these rows.
CROP_SOURCE_WIDTH = 256
CROP_SOURCE_HEIGHT = 192
CROP_REGION_A = {"x": 0, "y": 0, "width": 0.25, "height": 0.5}
CROP_REGION_B = {"x": 0.25, "y": 0.5, "width": 0.5, "height": 0.5}
# CROP_PIXEL_UNION is the bounding box of A and B; the edit's crop instruction
# re-cuts that merged region.
CROP_REGION_UNION = {"x": 0, "y": 0, "width": 0.75, "height": 1}
CROP_PIXEL_A = (0, 0, 64, 96)
CROP_PIXEL_B = (64, 96, 192, 192)
CROP_PIXEL_UNION = (0, 0, 192, 192)


def _crop_source_picture():
    """The deterministic scene picture: one solid colour per 64x64 block."""
    blocks = [
        ((column * 64, row * 64, (column + 1) * 64, (row + 1) * 64),
         (32 + column * 48, 48 + row * 56, 160 - column * 24))
        for row in range(CROP_SOURCE_HEIGHT // 64) for column in range(CROP_SOURCE_WIDTH // 64)
    ]
    return make_picture(CROP_SOURCE_WIDTH, CROP_SOURCE_HEIGHT, (20, 20, 20), blocks)


def _crop_marker(regions):
    arguments = json.dumps({"image": "@img1", "regions": regions}, ensure_ascii=False, separators=(",", ":"))
    return "[[fake:tool:crop_image_regions " + arguments + "]]"


def _crop_region(label, region):
    return {"label": label, "region": region}


def _crop_turn(api, work, stack, session, content, image_urls=None, seconds=60):
    """One chat turn on the image domain, which is where crop_image_regions
    lives; waits for the turn's final reply and returns every crop tool result
    the conversation kept so far, or (None, why)."""
    before = assistant_reply_count(api, session)
    body = {"content": content, "creative_domain": "image"}
    if image_urls:
        body["image_urls"] = image_urls
    status, _ = _send_chat(api, session, body)
    if status not in (200, 201, 202):
        return None, f"send {status}"
    end = time.time() + seconds
    while time.time() < end and assistant_reply_count(api, session) <= before:
        time.sleep(0.5)
    if assistant_reply_count(api, session) <= before:
        return None, "the crop turn produced no final reply"
    return _tool_results(work, stack, session, "crop_image_regions"), ""


def _wait_crop_label(work, stack, session, label, seconds=20):
    """Waits for the crop result carrying one label and returns it."""
    end = time.time() + seconds
    result = None
    while time.time() < end:
        result = _crop_result_by_label(_tool_results(work, stack, session, "crop_image_regions"), label)
        if result is not None:
            return result
        time.sleep(0.5)
    return result


def _crop_result_by_label(results, label):
    for result in results:
        for crop in result.get("crops") or []:
            if crop.get("label") == label:
                return result
    return None


def _crop_refusal(results, label):
    for result in results:
        if result.get("success") is False and "(" + label + ")" in str(result.get("error") or ""):
            return result
    return None


def _crop_asset_id(result):
    crops = (result or {}).get("crops") or []
    return str(crops[0].get("input_asset_id") or "") if len(crops) == 1 else ""


def _crop_normalized_matches(normalized, region):
    """One wire normalized region equals the requested region."""
    try:
        return all(abs(float(normalized.get(key)) - region[key]) < 1e-9
                   for key in ("x", "y", "width", "height"))
    except (TypeError, ValueError):
        return False


def _crop_matches(result, pixel, region):
    """One crop's asset id, pixel rectangle and normalized region as asked."""
    crops = (result or {}).get("crops") or []
    if len(crops) != 1:
        return False
    crop = crops[0]
    want = {"x0": pixel[0], "y0": pixel[1], "x1": pixel[2], "y1": pixel[3]}
    if crop.get("pixel_rect") != want or not str(crop.get("input_asset_id") or ""):
        return False
    normalized = crop.get("normalized_region") or {}
    return _crop_normalized_matches(normalized, region)


def _crop_asset_check(api, source_rows, asset_id, pixel):
    """Downloads one crop and compares it pixel by pixel with the source
    rectangle; returns (ok, detail)."""
    import l5_common

    status, raw, _headers = api.call("GET", f"/api/v1/assets/{asset_id}")
    if status != 200:
        return False, f"download {asset_id}: {status}"
    try:
        width, height, rows = l5_common.decode_png(raw)
    except ValueError as error:
        return False, f"decode {asset_id}: {error}"
    x0, y0, x1, y1 = pixel
    if (width, height) != (x1 - x0, y1 - y0):
        return False, f"{asset_id}: {width}x{height}, want {x1 - x0}x{y1 - y0}"
    for y in range(height):
        if rows[y] != source_rows[y0 + y][3 * x0:3 * x1]:
            return False, f"{asset_id}: row {y} differs from the source rectangle"
    return True, f"{asset_id}: {width}x{height} matches the source rectangle"


def _sqlite_count(work, stack, query, parameters=()):
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        (count,) = db.execute(query, parameters).fetchone()
        db.close()
        return count
    except sqlite3.Error:
        return -1


def _balance_amounts(body):
    return {account.get("provider"): (account.get("native_balance") or {}).get("amount")
            for account in (body or {}).get("accounts") or []}


def scenario_asset_list_crops(api, work, stack):
    """#331 (b): a synthetic scene picture is decomposed with crop_image_regions
    and proposed with reference_input_asset_ids. Cuts are pixel-compared with
    the source at original resolution, a repeated rectangle keeps one asset
    across calls and turns, refused regions store nothing, an edit's crop
    instruction re-cuts the merged union region, and the confirmed list shows
    on the board. No Task, step or charge happens anywhere in the flow."""
    import l5_common

    source = _crop_source_picture()
    source_id = upload_asset(api, "scene-grid.png", source, "image/png")
    if not source_id:
        record("#331 the synthetic scene picture uploads", False, "upload refused")
        return
    record("#331 the synthetic scene picture uploads", True,
           f"{CROP_SOURCE_WIDTH}x{CROP_SOURCE_HEIGHT} {source_id}")
    session, project_id, why = _asset_list_setup(api, "场景图拆解冒烟")
    if why:
        record("#331 create the crop scenario project", False, why)
        return
    _status, balance_before = api.json("GET", "/api/meshy/balance")

    # Round 1: two real cuts, the same rectangle again in the same reply, and
    # two refused regions (past the edge, under the shortest-side minimum).
    markers = " ".join([
        _crop_marker([_crop_region("hero", CROP_REGION_A)]),
        _crop_marker([_crop_region("sword", CROP_REGION_B)]),
        _crop_marker([_crop_region("hero-again", CROP_REGION_A)]),
        _crop_marker([_crop_region("out", {"x": 0.9, "y": 0.9, "width": 0.2, "height": 0.2})]),
        _crop_marker([_crop_region("tiny", {"x": 0.5, "y": 0.5, "width": 0.1, "height": 0.1})]),
    ])
    results, why = _crop_turn(api, work, stack, session, "把场景图里的主体都裁出来 " + markers,
                              image_urls=[f"/api/v1/assets/{source_id}"])
    if results is None:
        record("#331 the first crop turn runs", False, why)
        return
    hero = _wait_crop_label(work, stack, session, "hero")
    sword = _wait_crop_label(work, stack, session, "sword")
    again = _wait_crop_label(work, stack, session, "hero-again")
    out = _crop_refusal(_tool_results(work, stack, session, "crop_image_regions"), "out")
    tiny = _crop_refusal(_tool_results(work, stack, session, "crop_image_regions"), "tiny")
    hero_id, sword_id = _crop_asset_id(hero), _crop_asset_id(sword)
    record("#331 the first turn cuts both regions at original resolution",
           bool(hero_id) and bool(sword_id)
           and (hero.get("source_width"), hero.get("source_height")) == (CROP_SOURCE_WIDTH, CROP_SOURCE_HEIGHT)
           and (sword.get("source_width"), sword.get("source_height")) == (CROP_SOURCE_WIDTH, CROP_SOURCE_HEIGHT)
           and _crop_matches(hero, CROP_PIXEL_A, CROP_REGION_A)
           and _crop_matches(sword, CROP_PIXEL_B, CROP_REGION_B),
           f"hero={json.dumps(hero, ensure_ascii=False)[:200]} "
           f"sword={json.dumps(sword, ensure_ascii=False)[:200]}")
    record("#331 a repeated rectangle in the same turn returns the same asset",
           bool(hero_id) and _crop_asset_id(again) == hero_id,
           f"hero={hero_id} again={_crop_asset_id(again)}")
    record("#331 a region past the source edge is refused",
           out is not None and out.get("code") == "invalid_region",
           json.dumps(out, ensure_ascii=False)[:200])
    record("#331 a region under the shortest-side minimum is refused",
           tiny is not None and tiny.get("code") == "image_too_small",
           json.dumps(tiny, ensure_ascii=False)[:200])
    count_first = _sqlite_count(work, stack,
                                "SELECT COUNT(*) FROM input_asset_crops WHERE source_asset_id=?", (source_id,))
    record("#331 refused regions store no crop asset",
           count_first == 2, f"provenance rows={count_first}, want 2")
    # #587: the crops have no Task; the session's version chain still lists
    # each one, once, as an upload node marked as a crop (both lineage shapes).
    for shape, path in (("session", f"/api/v1/chat/sessions/{session}/lineage"),
                        ("first page", f"/api/v1/chat/sessions/{session}/lineage?limit=10")):
        status, graph = api.json("GET", path)
        crop_nodes = [node for node in (graph or {}).get("nodes") or []
                      if node.get("kind") == "upload" and node.get("operation") == "crop"]
        crop_ids = sorted(node.get("id") for node in crop_nodes)
        want = sorted({f"upload:{hero_id}", f"upload:{sword_id}"})
        record(f"#587 the {shape} lineage lists the crops as crop upload nodes",
               status == 200 and bool(hero_id) and bool(sword_id) and crop_ids == want
               and all(not node.get("task_id") for node in crop_nodes),
               f"status={status} crops={crop_ids} want {want}")
    # #587: a crop the session shows can be picked by its asset; the person's
    # own upload (the scene picture) still cannot.
    status, body = api.json("PUT", f"/api/v1/chat/sessions/{session}/pick", {"kind": "image", "assetId": hero_id})
    picked = json.dumps(body, ensure_ascii=False)
    record("#587 a crop of the session can be picked",
           status == 200 and bool(hero_id) and hero_id in picked, f"status={status} {picked[:200]}")
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{session}/pick", {"kind": "image", "assetId": source_id})
    record("#587 the person's own upload still cannot be picked", status == 400, f"status={status}")
    api.json("DELETE", f"/api/v1/chat/sessions/{session}/pick")

    # Round 2: the same rectangle across turns, and the proposal whose items
    # directly name the first turn's crops.
    items = [
        {"kind": "character", "name": "主角 阿岚", "description": "红发剑士",
         "route_id": "text-to-3d", "reference_input_asset_ids": [hero_id]},
        {"kind": "prop", "name": "长剑", "description": "单手长剑",
         "route_id": "text-to-3d", "reference_input_asset_ids": [sword_id]},
    ]
    cross = _crop_marker([_crop_region("hero-cross", CROP_REGION_A)])
    content = "提出制作清单并再确认一次同一区域 " + cross + " " + _asset_list_marker("场景拆解清单", items)
    proposal, why = _asset_list_turn(api, work, stack, session, "场景拆解清单", items,
                                     content=content, creative_domain="image")
    list_id = str((proposal or {}).get("list_id") or "")
    record("#331 the second turn proposes the list with crop references",
           proposal is not None and proposal.get("status") == "draft"
           and proposal.get("item_count") == 2 and bool(list_id),
           why or json.dumps(proposal, ensure_ascii=False)[:240])
    cross_result = _wait_crop_label(work, stack, session, "hero-cross")
    record("#331 a repeated rectangle across turns returns the same asset",
           bool(hero_id) and _crop_asset_id(cross_result) == hero_id,
           f"hero={hero_id} cross={_crop_asset_id(cross_result)}")
    status, detail = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{list_id}")
    detail_items = (detail or {}).get("items") or []
    references = [[reference.get("input_asset_id") for reference in item.get("references") or []]
                  for item in detail_items]
    record("#331 the draft's items reference exactly the cut assets",
           status == 200 and (detail or {}).get("version") == 0
           and references == [[hero_id], [sword_id]],
           f"status={status} references={references} want {[[hero_id], [sword_id]]}")

    source_width, source_height, source_rows = l5_common.decode_png(source)
    hero_ok, hero_detail = _crop_asset_check(api, source_rows, hero_id, CROP_PIXEL_A)
    sword_ok, sword_detail = _crop_asset_check(api, source_rows, sword_id, CROP_PIXEL_B)
    record("#331 both crops decode to their source rectangles, pixel for pixel",
           (source_width, source_height) == (CROP_SOURCE_WIDTH, CROP_SOURCE_HEIGHT)
           and hero_ok and sword_ok, f"{hero_detail}; {sword_detail}")

    # The edit merges A and B: its crop instruction re-cuts the union region
    # and replaces the first item's crop reference with the new asset.
    edit_items = [
        {"kind": "character", "name": "主角 阿岚", "description": "红发剑士", "route_id": "text-to-3d",
         "references": [{"input_asset_id": hero_id}],
         "crop": {"source_input_asset_id": source_id, "region": CROP_REGION_UNION}},
        {"kind": "prop", "name": "长剑", "description": "单手长剑", "route_id": "text-to-3d",
         "references": [{"input_asset_id": sword_id}]},
    ]
    status, edited = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}",
                              {"title": "场景拆解清单（合并）", "items": edit_items,
                               "brief": {}, "expected_version": 0})
    edited_items = (edited or {}).get("items") or []
    first_references = [reference.get("input_asset_id")
                        for reference in (edited_items[0].get("references") or [])] if edited_items else []
    union_id = first_references[0] if len(first_references) == 1 else ""
    references_detail = [[reference.get("input_asset_id")
                          for reference in (item.get("references") or [])]
                         for item in edited_items]
    record("#331 the edit's crop instruction re-cuts the merged region",
           status == 200 and (edited or {}).get("version") == 1 and len(edited_items) == 2
           and bool(union_id) and union_id not in (hero_id, sword_id) and first_references == [union_id]
           and [reference.get("input_asset_id")
                for reference in (edited_items[1].get("references") or [])] == [sword_id],
           f"status={status} version={(edited or {}).get('version')} union={union_id} "
           f"references={references_detail}")
    union_ok, union_detail = _crop_asset_check(api, source_rows, union_id, CROP_PIXEL_UNION)
    count_edit = _sqlite_count(work, stack,
                               "SELECT COUNT(*) FROM input_asset_crops WHERE source_asset_id=?", (source_id,))
    record("#331 the merged crop matches the union rectangle and adds one provenance row",
           union_ok and count_edit == 3, f"{union_detail}; provenance rows={count_edit}, want 3")

    status, confirmed = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                                 {"decision": "confirm"})
    board_status, board = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/board")
    board_list = (board or {}).get("list") or {}
    board_items = (board or {}).get("items") or []
    record("#331 the confirmed list appears on the board with both items",
           status == 200 and (confirmed or {}).get("status") == "confirmed"
           and board_status == 200 and board_list.get("id") == list_id
           and board_list.get("status") == "confirmed" and board_list.get("item_count") == 2
           and [item.get("name") for item in board_items] == ["主角 阿岚", "长剑"],
           f"decision={status}/{(confirmed or {}).get('status')} board={board_status} "
           f"items={[item.get('name') for item in board_items]}")

    # #331: each board item carries its crop reference and the same provenance
    # snapshot the list detail exposes: the edit's union crop on the first
    # item, the sword crop on the second. The scenario never completes an item,
    # so a result-free item must not name a representative asset.
    board_crop_checks = []
    for item, reference_id, region, pixel in zip(
            board_items, (union_id, sword_id), (CROP_REGION_UNION, CROP_REGION_B),
            (CROP_PIXEL_UNION, CROP_PIXEL_B)):
        source = item.get("source") or {}
        cut = item.get("region") or {}
        rect = cut.get("pixel_rect") or {}
        no_result = (item.get("result") or {}) == {}
        board_crop_checks.append(
            item.get("reference_asset_id") == reference_id
            and source.get("source_input_asset_id") == source_id
            and source.get("source_kind") == "input_asset"
            and (source.get("source_width"), source.get("source_height"))
            == (CROP_SOURCE_WIDTH, CROP_SOURCE_HEIGHT)
            and _crop_normalized_matches(cut, region)
            and (rect.get("x0"), rect.get("y0"), rect.get("x1"), rect.get("y1")) == pixel
            and ((no_result and "representative_asset_id" not in item)
                 or (not no_result and bool(item.get("representative_asset_id")))))
    record("#331 the board names each item's crop reference, source and region",
           len(board_items) == 2 and all(board_crop_checks),
           json.dumps([{key: item.get(key) for key in
                        ("name", "reference_asset_id", "source", "region",
                         "representative_asset_id")}
                       for item in board_items], ensure_ascii=False)[:500])

    # The whole flow is read-only: no public Task was created (so no 3D step
    # was counted) and the provider balances did not move.
    _status, balance_after = api.json("GET", "/api/meshy/balance")
    record("#331 the decomposition creates no Task, step or charge",
           not session_tasks(api, session)
           and _sqlite_count(work, stack, "SELECT COUNT(*) FROM generation_tasks") == 0
           and _balance_amounts(balance_before) == _balance_amounts(balance_after),
           f"tasks={len(session_tasks(api, session))} balances={_balance_amounts(balance_after)}")


# ---------------------------------------------------------------- asset list runs (#328)

# The dev mock login's owner id (stack_env's DEV_MOCK_USER); the presence rows
# are owner-scoped, so the heartbeat must name the same person the API sees.
ASSET_LIST_RUN_OWNER = "fake_stack"

# The continuation a confirmed list's runner writes as each item turn's user
# message. The fake script advances per assistant tool-call message after that
# user message: the first round creates one 3D task, then reports it done. The
# item name and round ride inside the frozen arguments, so two items and two
# rounds are distinguishable in the Tasks the fake upstream serves.
ASSET_LIST_RUN_CONTINUATION = (
    "继续制作清单项「{name}」（{description}），路线 {route}，这是第 {round} 轮。"
    "先检查已有结果，不要重复提交已完成的步骤。"
    '[[fake:script:create_model_3d {"prompt":"a production asset for {name}, round {round}",'
    '"model":"tripo/tripo-p2/text-to-3d"}'
    '|submit_asset_list_item {"status":"done"}|done]]'
)

# The failure arm reports every item failed without creating a task; the run
# must still turn to the next item instead of stopping at the first one.
ASSET_LIST_RUN_FAILURE_CONTINUATION = (
    "继续制作清单项「{name}」（{description}），路线 {route}，这是第 {round} 轮。"
    '[[fake:script:submit_asset_list_item {"status":"failed","reason":"fake run failure"}|done]]'
)

# The step-cap arm creates one task in round one and ends the turn without a
# report; round two's second create is refused at the account's one-step cap.
# The marker sits before the placeholders: a description that carries its own
# script marker (the 2D item below) then wins, because the last marker of the
# last user message is the one the fake runs.
ASSET_LIST_RUN_CAP_CONTINUATION = (
    '[[fake:script:create_model_3d {"prompt":"a production asset for {name}, round {round}",'
    '"model":"tripo/tripo-p2/text-to-3d"}|done]]'
    "继续制作清单项「{name}」（{description}），路线 {route}，这是第 {round} 轮。"
)

# #330 §6: the second item of the cap arm reports itself. Its description
# carries its own fake script (the runner substitutes {description} into the
# continuation and the last marker wins), so it runs one step of its own asset
# and reaches review while the first item waits at the cap.
ASSET_LIST_RUN_CAP_REPORT_DESCRIPTION = (
    "低模圆盾 [[fake:script:create_model_3d "
    '{"prompt":"a production asset for 上限圆盾","model":"tripo/tripo-p2/text-to-3d"}'
    '|submit_asset_list_item {"status":"done"}|done]]'
)

# #330 step 5C: a list whose items are all 2D never reaches the 3D step cap.
ASSET_LIST_RUN_2D_CONTINUATION = (
    "继续制作清单项「{name}」（{description}），路线 {route}，这是第 {round} 轮。"
    '[[fake:script:refine_image {"prompt":"a flat interface icon for {name}, round {round}"}'
    '|submit_asset_list_item {"status":"done"}|done]]'
)


def _asset_list_presence(api, work, stack, project_id, present=True, tab_id="asset-list-run-tab",
                         age_seconds=0):
    """Sends one browser tab's heartbeat through the real presence route.

    age_seconds backdates the stored present row instead of waiting the shipped
    minimum 30-second grace window; backdating only shortens the wait, the route
    itself has its own unit tests. The runner still compares the row through its
    real PresenceStore port."""
    status, _ = api.json("POST", f"/api/v1/projects/{project_id}/presence",
                         {"tab_id": tab_id, "state": "present" if present else "leave"})
    if status not in (200, 204):
        raise RuntimeError(f"presence heartbeat for {project_id}/{tab_id} answered {status}")
    if not present or age_seconds <= 0:
        return
    import sqlite3
    database = os.path.join(work, stack, "app.db")
    connection = sqlite3.connect(database, timeout=10)
    try:
        stamp = time.strftime("%Y-%m-%dT%H:%M:%S",
                              time.gmtime(time.time() - age_seconds)) + ".000000000Z"
        changed = connection.execute(
            "UPDATE asset_list_presence SET last_seen_at = ? "
            "WHERE owner_id = ? AND project_id = ? AND tab_id = ?",
            (stamp, ASSET_LIST_RUN_OWNER, project_id, tab_id)).rowcount
        connection.commit()
    finally:
        connection.close()
    if changed != 1:
        raise RuntimeError(f"presence row for {project_id}/{tab_id} is missing; cannot backdate it")


def _asset_list_detail(api, project_id, list_id):
    status, detail = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{list_id}")
    return detail if status == 200 else {}


def _asset_list_run_of(detail):
    return (detail or {}).get("run") or {}


def _asset_list_counts(detail):
    return _asset_list_run_of(detail).get("item_counts") or {}


def _asset_list_all_in(detail, state, count):
    """The run counts and the items of one answer both show count items in
    state. The detail derives its counts from its own items (#390); checking
    both keeps a wait from settling on a torn answer."""
    items = (detail or {}).get("items") or []
    return (_asset_list_counts(detail).get(state) == count
            and len(items) == count and all(item.get("state") == state for item in items))


def _wait_asset_list_run(api, project_id, list_id, predicate, seconds=120, beat=None):
    """Polls one list until predicate holds. beat is the simulated browser
    heartbeat, written about once a second inside the 5-second Catalog interval."""
    end = time.time() + seconds
    detail = {}
    last_beat = 0.0
    while time.time() < end:
        detail = _asset_list_detail(api, project_id, list_id)
        if detail and predicate(detail):
            return detail
        if beat is not None and time.time() - last_beat >= 1.0:
            beat()
            last_beat = time.time()
        time.sleep(0.25)
    return detail


def _asset_list_item_tasks(api, item):
    session = (item or {}).get("session_id") or ""
    return session_tasks(api, session) if session else []


def _asset_list_messages(api, session):
    status, body = api.json("GET", f"/api/chat/sessions/{session}/messages")
    if status != 200:
        return []
    return body if isinstance(body, list) else body.get("messages") or []


def _asset_list_user_messages(api, session):
    return [message for message in _asset_list_messages(api, session)
            if message.get("role") == "user"]


def _asset_list_turn_rows(work, stack, sessions):
    """The persisted chat turn rows of the item sessions, read like _tool_results."""
    import sqlite3
    if not sessions:
        return 0
    try:
        database = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        placeholders = ",".join("?" for _ in sessions)
        count = database.execute(
            f"SELECT COUNT(*) FROM go_chat_turns WHERE session_id IN ({placeholders})",
            tuple(sessions)).fetchone()[0]
        database.close()
        return count
    except sqlite3.Error:
        return -1


def _asset_list_run_arm_progress(work, stack_binary, processes, catalog):
    """A confirmed two-item list advances both items to review with no user
    message, pauses when the heartbeat stops, resumes when it returns, and does
    not repeat a turn or task when the stack restarts on the same database."""
    stack = "asset-list-run"
    child, api = start_stack(processes, stack_binary, work, stack, catalog, GOOD_KEY)
    try:
        session, project_id, why = _asset_list_setup(api, "自动推进清单")
        if why:
            record("#328 run: create the project and session", False, why)
            return
        beat = lambda: _asset_list_presence(api, work, stack, project_id)
        beat()
        result, why = _asset_list_turn(api, work, stack, session, "自动推进清单", [
            {"kind": "prop", "name": "自动长矛", "description": "低模长矛"},
            {"kind": "prop", "name": "自动盾牌", "description": "低模圆盾"},
        ])
        list_id = str((result or {}).get("list_id") or "")
        if not list_id:
            record("#328 run: the agent proposes the list", False, why)
            return
        status, _ = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                                     {"decision": "confirm"})
        # The decision answer carries the list but not the freshly stored run
        # (run summaries decorate the read routes), so read it back at once.
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_run_of(value).get("status") == "running"
            and _asset_list_counts(value).get("todo") == 2, seconds=10, beat=beat)
        confirmed_run = _asset_list_run_of(detail)
        record("#328 run: confirming stores a running run with both items todo",
               status == 200 and confirmed_run.get("status") == "running"
               and confirmed_run.get("item_counts", {}).get("todo") == 2
               and bool(confirmed_run.get("version")),
               f"status={status} run={json.dumps(confirmed_run, ensure_ascii=False)[:200]}")

        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_all_in(value, "review", 2), seconds=120, beat=beat)
        counts = _asset_list_counts(detail)
        run = _asset_list_run_of(detail)
        items = detail.get("items") or []
        sessions = [item.get("session_id") or "" for item in items]
        item_tasks = [(item.get("name"), _asset_list_item_tasks(api, item)) for item in items]
        continuation_users = [message for item in items
                              for message in _asset_list_user_messages(api, item.get("session_id") or "")] \
            if all(sessions) else []
        record("#328 run: both items reach review without a person's message",
               counts.get("review") == 2 and counts.get("todo") == 0
               and counts.get("working") == 0 and counts.get("failed") == 0
               and run.get("status") == "running"
               and len(items) == 2
               and all(item.get("state") == "review" and item.get("round") == 1
                       and not item.get("state_reason") for item in items)
               and len(_asset_list_user_messages(api, session)) == 1
               and len(continuation_users) == 2
               and all("继续制作清单项" in str(message.get("content")) for message in continuation_users),
               f"counts={counts} items={[(i.get('state'), i.get('round')) for i in items]} "
               f"source user messages={len(_asset_list_user_messages(api, session))}")
        record("#328 run: each item ran exactly one fake upstream 3D step",
               len(items) == 2 and all(sessions)
               and all(len(tasks) == 1 and tasks[0].get("state") == "SUCCEEDED"
                       and tasks[0].get("capability") == "text-to-3d"
                       for _, tasks in item_tasks),
               f"tasks={[(name, [(task.get('state'), task.get('capability')) for task in tasks]) for name, tasks in item_tasks]}")

        # A heartbeat older than the grace window reads as absent (the Catalog's
        # minimum grace is 30 seconds, so the row is backdated instead of slept);
        # a paused run must not create another Task.
        _asset_list_presence(api, work, stack, project_id, age_seconds=60)
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_run_of(value).get("pause_reason") == "presence", seconds=20)
        run = _asset_list_run_of(detail)
        tasks_before = {item.get("id"): len(_asset_list_item_tasks(api, item)) for item in items}
        time.sleep(2)
        tasks_after = {item.get("id"): len(_asset_list_item_tasks(api, item)) for item in items}
        record("#328 run: a stopped heartbeat pauses the run and starts no task",
               run.get("status") == "paused" and run.get("pause_reason") == "presence"
               and tasks_before == tasks_after,
               f"run={run.get('status')}/{run.get('pause_reason')} tasks {tasks_before} -> {tasks_after}")

        beat()
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_run_of(value).get("status") == "running", seconds=20, beat=beat)
        run = _asset_list_run_of(detail)
        record("#328 run: a returning heartbeat resumes the run",
               run.get("status") == "running" and not run.get("pause_reason")
               and _asset_list_counts(detail).get("review") == 2,
               f"run={run.get('status')}/{run.get('pause_reason')} counts={_asset_list_counts(detail)}")

        # Restarting on the same database reconciles the finished item turns
        # without opening another turn or submitting another Task.
        beat()
        turns_before = _asset_list_turn_rows(work, stack, sessions)
        tasks_before = {item.get("id"): sorted(str(task.get("id") or task.get("task_id"))
                                               for task in _asset_list_item_tasks(api, item))
                        for item in items}
        processes.stop(child)
        child, api = start_stack(processes, stack_binary, work, stack, catalog, GOOD_KEY)
        for _ in range(4):
            beat()
            time.sleep(0.5)
        detail = _asset_list_detail(api, project_id, list_id)
        turns_after = _asset_list_turn_rows(work, stack, sessions)
        tasks_after = {item.get("id"): sorted(str(task.get("id") or task.get("task_id"))
                                              for task in _asset_list_item_tasks(api, item))
                       for item in (detail.get("items") or [])}
        record("#328 run: restarting on the same database repeats no turn or task",
               turns_before >= 0 and turns_before == turns_after
               and tasks_before == tasks_after
               and _asset_list_counts(detail).get("review") == 2,
               f"turn rows {turns_before} -> {turns_after} tasks {tasks_before} -> {tasks_after}")
    finally:
        processes.stop(child)


def _asset_list_run_arm_presence(work, stack_binary, processes, catalog):
    """No heartbeat before confirmation: the runner pauses the run before its
    first item turn. One returning heartbeat resumes it and finishes both
    items, so the resume really continues the work rather than only flipping a
    status."""
    stack = "asset-list-run-paused"
    child, api = start_stack(processes, stack_binary, work, stack, catalog, GOOD_KEY)
    try:
        session, project_id, why = _asset_list_setup(api, "在场推进清单")
        if why:
            record("#328 run presence: create the project and session", False, why)
            return
        result, why = _asset_list_turn(api, work, stack, session, "在场推进清单", [
            {"kind": "prop", "name": "在场长矛", "description": "低模长矛"},
            {"kind": "prop", "name": "在场圆盾", "description": "低模圆盾"},
        ])
        list_id = str((result or {}).get("list_id") or "")
        if not list_id:
            record("#328 run presence: the agent proposes the list", False, why)
            return
        status, _ = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                                     {"decision": "confirm"})
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_run_of(value).get("pause_reason") == "presence", seconds=30)
        run = _asset_list_run_of(detail)
        items = detail.get("items") or []
        record("#328 run presence: a run without presence pauses before its first turn",
               status == 200 and run.get("status") == "paused"
               and run.get("pause_reason") == "presence"
               and _asset_list_counts(detail).get("todo") == 2
               and all(not item.get("session_id") for item in items),
               f"status={status} run={run.get('status')}/{run.get('pause_reason')} "
               f"counts={_asset_list_counts(detail)} sessions={[bool(i.get('session_id')) for i in items]}")

        beat = lambda: _asset_list_presence(api, work, stack, project_id)
        beat()
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_all_in(value, "review", 2), seconds=120, beat=beat)
        items = detail.get("items") or []
        item_tasks = [_asset_list_item_tasks(api, item) for item in items]
        record("#328 run presence: a returning heartbeat resumes the run and finishes both items",
               _asset_list_run_of(detail).get("status") == "running"
               and _asset_list_counts(detail).get("review") == 2
               and len(items) == 2 and all(item.get("state") == "review" for item in items)
               and all(len(tasks) == 1 and tasks[0].get("state") == "SUCCEEDED" for tasks in item_tasks),
               f"run={_asset_list_run_of(detail).get('status')} counts={_asset_list_counts(detail)} "
               f"items={[item.get('state') for item in items]} "
               f"tasks={[[task.get('state') for task in tasks] for tasks in item_tasks]}")
    finally:
        processes.stop(child)


def _asset_list_run_arm_failure(work, stack_binary, processes):
    """A report of failure fails only its own item: the runner turns to the next
    item, and two reported failures complete the run instead of pausing it."""
    stack = "asset-list-run-failure"
    catalog = private_catalog(
        work, name="catalog-asset-list-run-failure.json",
        execution_enabled=True, poll_interval_milliseconds=500,
        presence_heartbeat_seconds=5, presence_grace_seconds=30,
        max_parallel_items=1, max_rounds_per_item=2,
        continuation_message=ASSET_LIST_RUN_FAILURE_CONTINUATION)
    child, api = start_stack(processes, stack_binary, work, stack, catalog, GOOD_KEY)
    try:
        session, project_id, why = _asset_list_setup(api, "失败隔离清单")
        if why:
            record("#328 run failure: create the project and session", False, why)
            return
        beat = lambda: _asset_list_presence(api, work, stack, project_id)
        beat()
        result, why = _asset_list_turn(api, work, stack, session, "失败隔离清单", [
            {"kind": "prop", "name": "失败长矛", "description": "低模长矛"},
            {"kind": "prop", "name": "失败圆盾", "description": "低模圆盾"},
        ])
        list_id = str((result or {}).get("list_id") or "")
        if not list_id:
            record("#328 run failure: the agent proposes the list", False, why)
            return
        status, _ = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                             {"decision": "confirm"})
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_counts(value).get("failed") == 2
            and _asset_list_run_of(value).get("status") == "completed", seconds=60, beat=beat)
        run = _asset_list_run_of(detail)
        items = detail.get("items") or []
        item_tasks = [_asset_list_item_tasks(api, item) for item in items]
        record("#328 run failure: a reported failure fails only its item and the next still runs",
               status == 200 and _asset_list_counts(detail).get("failed") == 2
               and _asset_list_counts(detail).get("todo") == 0
               and run.get("status") == "completed" and not run.get("pause_reason")
               and len(items) == 2
               and all(item.get("state") == "failed" and item.get("session_id")
                       and item.get("state_reason") == "fake run failure" for item in items)
               and all(not tasks for tasks in item_tasks),
               f"run={run.get('status')}/{run.get('pause_reason')} counts={_asset_list_counts(detail)} "
               f"items={[(i.get('state'), i.get('state_reason')) for i in items]} "
               f"tasks={[[task.get('state') for task in tasks] for tasks in item_tasks]}")
    finally:
        processes.stop(child)


def _asset_list_run_arm_step_cap(work, stack_binary, processes):
    """#330 §6: an account list cap of one per asset. The first item creates its
    task in round one; round two's create is refused, so it is blocked at the
    cap and releases its slot. The scheduler claims the second item, which runs
    one step of its own asset and reports itself for review. With nothing else
    to run the run pauses at step_cap; a grant of one more step continues the
    blocked item from a fresh round while the reviewed item is left alone."""
    stack = "asset-list-run-cap"
    catalog = private_catalog(
        work, name="catalog-asset-list-run-cap.json",
        execution_enabled=True, poll_interval_milliseconds=500,
        presence_heartbeat_seconds=5, presence_grace_seconds=30,
        max_parallel_items=1, max_rounds_per_item=2,
        continuation_message=ASSET_LIST_RUN_CAP_CONTINUATION)
    child, api = start_stack(processes, stack_binary, work, stack, catalog, GOOD_KEY)
    try:
        session, project_id, why = _asset_list_setup(api, "步数上限清单")
        if why:
            record("#330 run step cap: create the project and session", False, why)
            return
        beat = lambda: _asset_list_presence(api, work, stack, project_id)
        beat()
        status, policy = api.json("GET", "/api/v1/account/step-policy")
        if status == 200:
            status, capped = api.json("PUT", "/api/v1/account/step-policy", {
                "expected_version": policy.get("version") or 0,
                "list": {"mode": "cap", "cap": 1},
                "mcp": {"mode": "unlimited", "cap": 20},
            })
        else:
            capped = {}
        record("#330 run step cap: the account's list step setting is a cap of one",
               status == 200 and (capped.get("list") or {}).get("mode") == "cap"
               and (capped.get("list") or {}).get("cap") == 1,
               f"status={status} policy={json.dumps(capped, ensure_ascii=False)[:200]}")
        result, why = _asset_list_turn(api, work, stack, session, "步数上限清单", [
            {"kind": "prop", "name": "上限长矛", "description": "低模长矛"},
            {"kind": "prop", "name": "上限圆盾", "description": "低模圆盾"},
        ])
        list_id = str((result or {}).get("list_id") or "")
        if not list_id:
            record("#330 run step cap: the agent proposes the list", False, why)
            return
        # The reporting item's script lives in its description: the proposal
        # turn must stay a plain tool marker, so the draft is edited before
        # confirmation.
        status, draft = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{list_id}")
        draft_items = (draft or {}).get("items") or []
        edited = None
        if status == 200 and len(draft_items) == 2:
            status, edited = api.json(
                "PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}", {
                    "title": draft.get("title") or "步数上限清单",
                    "items": [
                        {"kind": "prop", "name": "上限长矛", "description": "低模长矛"},
                        {"kind": "prop", "name": "上限圆盾",
                         "description": ASSET_LIST_RUN_CAP_REPORT_DESCRIPTION},
                    ],
                    "brief": {},
                    "expected_version": draft.get("version"),
                })
        record("#330 run step cap: the draft names a blocking item and a reporting item",
               status == 200 and len((edited or {}).get("items") or []) == 2
               and ((edited or {}).get("items") or [{}, {}])[1].get("kind") == "prop",
               f"status={status} items={[(item.get('kind'), item.get('planned_model3d_step_count')) for item in (edited or {}).get('items') or []]}")
        status, _ = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                             {"decision": "confirm"})
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_run_of(value).get("pause_reason") == "step_cap", seconds=90, beat=beat)
        run = _asset_list_run_of(detail)
        items = detail.get("items") or []
        first = items[0] if items else {}
        second = items[1] if len(items) > 1 else {}
        first_tasks = _asset_list_item_tasks(api, first)
        second_tasks = _asset_list_item_tasks(api, second)
        record("#330 run step cap: the capped item is blocked and the other item finishes",
               status == 200 and run.get("status") == "paused"
               and run.get("pause_reason") == "step_cap"
               and first.get("state") == "working" and first.get("block") == "step_cap"
               and first.get("round") == 2
               and len(first_tasks) == 1 and first_tasks[0].get("state") == "SUCCEEDED"
               and first_tasks[0].get("capability") == "text-to-3d"
               and second.get("state") == "review" and bool(second.get("session_id"))
               and len(second_tasks) == 1 and second_tasks[0].get("state") == "SUCCEEDED"
               and second_tasks[0].get("capability") == "text-to-3d"
               and _asset_list_run_of(detail).get("item_counts", {}).get("todo") == 0,
               f"run={run.get('status')}/{run.get('pause_reason')} "
               f"items={[(i.get('state'), i.get('round'), i.get('block')) for i in items]} "
               f"tasks={[[(task.get('state'), task.get('capability')) for task in tasks] for tasks in (first_tasks, second_tasks)]}")
        time.sleep(2)
        detail = _asset_list_detail(api, project_id, list_id)
        first_after = _asset_list_item_tasks(api, (detail.get("items") or [{}])[0])
        second_after = _asset_list_item_tasks(api, (detail.get("items") or [{}, {}])[1])
        record("#330 run step cap: the paused run submits no further task",
               _asset_list_run_of(detail).get("pause_reason") == "step_cap"
               and len(first_after) == 1 and len(second_after) == 1,
               f"pause={_asset_list_run_of(detail).get('pause_reason')} "
               f"tasks={len(first_after)}/{len(second_after)}")

        # #330 step 5C: the person gives the blocked item one more step. The
        # write is the asset's whole grant and clears the item's step-cap block;
        # the scheduler then continues from a fresh round instead of re-judging
        # the capped turn, and keeps the reviewed item untouched.
        first = (detail.get("items") or [{}])[0]
        item_id = str(first.get("id") or "")
        steps_before = first.get("steps") or {}
        status, extended = api.json(
            "PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/items/{item_id}/steps",
            {"extra_steps": 1, "expected_version": first.get("version")})
        record("#330 extra steps: the item receives one more step and loses its cap block",
               status == 200 and (extended or {}).get("block") in (None, "")
               and (extended or {}).get("steps", {}).get("extra") == 1
               and steps_before.get("used") == 1 and steps_before.get("cap") == 1,
               f"status={status} steps={json.dumps((extended or {}).get('steps'), ensure_ascii=False)} "
               f"block={(extended or {}).get('block')!r} before={json.dumps(steps_before, ensure_ascii=False)}")
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: [task.get("state") for task in _asset_list_item_tasks(
                api, (value.get("items") or [{}])[0])] == ["SUCCEEDED", "SUCCEEDED"],
            seconds=90, beat=beat)
        first = (detail.get("items") or [{}])[0]
        second = (detail.get("items") or [{}, {}])[1]
        tasks = _asset_list_item_tasks(api, first)
        second_final = _asset_list_item_tasks(api, second)
        record("#330 extra steps: the scheduler continues the blocked item in a fresh round",
               len(tasks) == 2 and first.get("round", 0) >= 2
               and first.get("block") in (None, "")
               and len(second_final) == 1 and second.get("state") == "review",
               f"round={first.get('round')} block={first.get('block')!r} "
               f"tasks={[(task.get('state'), task.get('capability')) for task in tasks]} "
               f"second={second.get('state')}/{len(second_final)}")
    finally:
        processes.stop(child)


def _asset_list_run_arm_2d(work, stack_binary, processes):
    """#330 step 5C: a list whose only item is 2D is never counted or blocked,
    even with the account's list step mode at a cap of one."""
    stack = "asset-list-run-2d"
    catalog = private_catalog(
        work, name="catalog-asset-list-run-2d.json",
        execution_enabled=True, poll_interval_milliseconds=500,
        presence_heartbeat_seconds=5, presence_grace_seconds=30,
        max_parallel_items=1, max_rounds_per_item=2,
        continuation_message=ASSET_LIST_RUN_2D_CONTINUATION)
    child, api = start_stack(processes, stack_binary, work, stack, catalog, GOOD_KEY)
    try:
        session, project_id, why = _asset_list_setup(api, "纯 2D 清单")
        if why:
            record("#330 2D list: create the project and session", False, why)
            return
        beat = lambda: _asset_list_presence(api, work, stack, project_id)
        beat()
        status, policy = api.json("GET", "/api/v1/account/step-policy")
        if status == 200:
            status, capped = api.json("PUT", "/api/v1/account/step-policy", {
                "expected_version": policy.get("version") or 0,
                "list": {"mode": "cap", "cap": 1},
                "mcp": {"mode": "agent", "cap": 20},
            })
        else:
            capped = {}
        record("#330 2D list: the account's list step mode is a cap of one",
               status == 200 and (capped.get("list") or {}).get("mode") == "cap"
               and (capped.get("list") or {}).get("cap") == 1,
               f"status={status} policy={json.dumps(capped, ensure_ascii=False)[:200]}")
        result, why = _asset_list_turn(api, work, stack, session, "纯 2D 清单", [
            {"kind": "image", "name": "扁平图标", "description": "一组界面图标"},
        ])
        list_id = str((result or {}).get("list_id") or "")
        if not list_id:
            record("#330 2D list: the agent proposes the list", False, why)
            return
        status, _ = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                             {"decision": "confirm"})
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_run_of(value).get("status") == "completed",
            seconds=120, beat=beat)
        run = _asset_list_run_of(detail)
        items = detail.get("items") or []
        item = items[0] if items else {}
        tasks = _asset_list_item_tasks(api, item)
        steps = item.get("steps") or {}
        record("#330 2D list: 2D tasks are never counted and the item is never blocked at the step cap",
               status == 200 and run.get("pause_reason") != "step_cap"
               and item.get("block") in (None, "")
               and len(tasks) >= 1
               and all(task.get("state") == "SUCCEEDED"
                       and task.get("capability") in ("text-to-image", "image-to-image")
                       for task in tasks)
               and steps.get("used") == 0 and steps.get("extra") in (None, 0),
               f"run={run.get('status')}/{run.get('pause_reason')} state={item.get('state')} "
               f"reason={item.get('state_reason')!r} block={item.get('block')!r} "
               f"tasks={[(t.get('state'), t.get('capability')) for t in tasks]} "
               f"steps={json.dumps(steps, ensure_ascii=False)} "
               f"(the fake image turn ends without a report, so the item may stop at its round limit; "
               f"no step-cap pause or block is the contract)")
    finally:
        processes.stop(child)


def scenario_asset_list_run(work, stack_binary, processes):
    """#328: a confirmed production list runs itself on the fake stack. Four
    private stacks: the progress arm (both items reach review with no human
    message, a stopped heartbeat pauses and a returning one resumes, a restart
    repeats no turn or task), the presence arm (no heartbeat before
    confirmation pauses the run before its first turn and a heartbeat finishes
    it), the failure arm (a reported failure turns to the next item), the
    step-cap arm (a one-step account cap blocks round two of the 3D item while
    the 2D item finishes; the run pauses at the cap only then, and a grant of
    one more step continues the blocked item) and the 2D arm (an all-2D list is
    never blocked by the same cap).
    No arm sends a chat message after the proposal; the fake script in the
    runner's continuation drives every item turn."""
    with open(os.path.join(REPO, "internal/catalog/default_catalog.json"), encoding="utf-8") as handle:
        execution_disabled = json.load(handle)["application"]["asset_list"]["execution"]["enabled"]
    if execution_disabled:
        record("#328 run: the shipped Catalog keeps execution off", False,
               f"execution.enabled={execution_disabled!r}")
        return
    catalog = private_catalog(
        work, name="catalog-asset-list-run.json",
        execution_enabled=True, poll_interval_milliseconds=500,
        presence_heartbeat_seconds=5, presence_grace_seconds=30,
        max_parallel_items=1, max_rounds_per_item=2,
        continuation_message=ASSET_LIST_RUN_CONTINUATION)
    record("#328 run: the shipped Catalog keeps execution off and the private one turns it on", True,
           "execution.enabled=false -> true; poll 500ms, heartbeat 5s, grace 30s, parallel 1, rounds 2")
    _asset_list_run_arm_progress(work, stack_binary, processes, catalog)
    _asset_list_run_arm_presence(work, stack_binary, processes, catalog)
    _asset_list_run_arm_failure(work, stack_binary, processes)
    _asset_list_run_arm_step_cap(work, stack_binary, processes)
    _asset_list_run_arm_2d(work, stack_binary, processes)


def scenario_asset_list(work, stack_binary, processes, catalog):
    """#327: the production list workflow on the fake stack. Three private
    stacks: the shipped Catalog for the workflow, every rigging Offering
    disabled for the availability arm, and a one-second draft TTL for expiry."""
    child, api = start_stack(processes, stack_binary, work, "asset-list", catalog, GOOD_KEY)
    try:
        scenario_asset_list_main(api, work)
    finally:
        processes.stop(child)
    unavailable = private_catalog(work, disabled=ASSET_LIST_RIGGING,
                                  name="catalog-asset-list-unavailable.json")
    child, api = start_stack(processes, stack_binary, work, "asset-list-unavailable", unavailable, GOOD_KEY)
    try:
        scenario_asset_list_unavailable(api, work)
    finally:
        processes.stop(child)
    expiry = private_catalog(work, draft_ttl_seconds=1, name="catalog-asset-list-ttl.json")
    child, api = start_stack(processes, stack_binary, work, "asset-list-ttl", expiry, GOOD_KEY)
    try:
        scenario_asset_list_expiry(api, work)
    finally:
        processes.stop(child)


# ---------------------------------------------------------------- asset list review (#329)

# The runner's continuation and the returned item's rework copy carry the fake
# LLM script: every item round creates one 3D Task and reports the item done,
# so each round has its own Task and the board sees the round it was produced
# in. The rework copy also carries the Schema's return context ({reasons},
# {note}), which the scenario checks in the sub-session's user messages.
ASSET_LIST_REVIEW_CONTINUATION = (
    "继续制作清单项「{name}」（{description}），路线 {route}，这是第 {round} 轮。"
    '[[fake:script:create_model_3d {"prompt":"a review asset for {name}, round {round}",'
    '"model":"tripo/tripo-p2/text-to-3d"}'
    '|submit_asset_list_item {"status":"done"}|done]]'
)

ASSET_LIST_REVIEW_REWORK = (
    "清单项「{name}」（{description}）被打回，这是第 {round} 轮重做。"
    "打回原因：{reasons}。说明：{note}。"
    '[[fake:script:create_model_3d {"prompt":"a reworked asset for {name}, round {round}",'
    '"model":"tripo/tripo-p2/text-to-3d"}'
    '|submit_asset_list_item {"status":"done"}|done]]'
)


def _asset_list_task_assets(api, task_id):
    """The task wire's assets by id: url, size and digest of the delivered bytes."""
    status, task = api.json("GET", f"/api/v1/tasks/{task_id}")
    if status != 200:
        return {}, f"task {task_id}: {status}"
    return {str(asset.get("id")): asset for asset in task.get("assets") or []}, ""


def _asset_list_board(api, project_id, list_id):
    status, board = api.json("GET", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/board")
    return (board if status == 200 else {}), status


def _asset_list_review_decision(api, project_id, list_id, body):
    status, answer = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/review", body)
    return status, answer or {}


def _asset_list_archive(api, project_id, list_id, item_ids=None):
    """GET the batch ZIP; item_ids narrows the selection like the browser does."""
    path = f"/api/v1/projects/{project_id}/asset-lists/{list_id}/archive"
    if item_ids:
        path += "?item_ids=" + ",".join(item_ids)
    return api.call("GET", path)


def _asset_list_review_states(detail):
    return [(item.get("state"), item.get("round")) for item in (detail or {}).get("items") or []]


def _asset_list_review_arrived(detail, accepted, review, round_of_returned):
    """The counts and the items of one answer describe the same board (#394),
    so a wait never settles on a torn read."""
    items = (detail or {}).get("items") or []
    counts = _asset_list_counts(detail)
    states = [item.get("state") for item in items]
    return (len(items) == 2 and counts.get("accepted") == accepted
            and counts.get("review") == review
            and states.count("accepted") == accepted and states.count("review") == review
            and items[1].get("round") == round_of_returned)


def _asset_list_snapshot(item):
    review = (item or {}).get("review")
    return review if isinstance(review, dict) else {}


def _header(headers, name):
    for key, value in (headers or {}).items():
        if key.lower() == name.lower():
            return value
    return ""


def _zip_entries(raw):
    """Decodes the batch ZIP into {name: bytes}; a corrupt archive is refused."""
    import io
    import zipfile
    try:
        archive = zipfile.ZipFile(io.BytesIO(raw))
    except zipfile.BadZipFile as error:
        return None, f"not a ZIP: {error}"
    corrupt = archive.testzip()
    if corrupt is not None:
        return None, f"corrupt entry {corrupt}"
    return {info.filename: archive.read(info.filename) for info in archive.infolist()}, ""


def _zip_manifest(entries):
    if entries is None or "manifest.json" not in entries:
        return {}, "no manifest.json"
    try:
        return json.loads(entries["manifest.json"]), ""
    except ValueError as error:
        return {}, f"manifest.json is not JSON: {error}"


def _asset_list_archive_bytes(entries, manifest, snapshots):
    """Every packed file matches its manifest facts and one artifact of the
    accepted snapshots; returns (problems, files)."""
    if entries is None:
        return ["the archive could not be read"], []
    files = [file for item in (manifest or {}).get("items") or [] for file in item.get("files") or []]
    recorded = [(artifact.get("sha256"), artifact.get("size"))
                for snapshot in snapshots for artifact in snapshot.get("artifacts") or []]
    problems = []
    if sorted(recorded) != sorted((file.get("sha256"), file.get("size")) for file in files):
        problems.append(f"manifest {sorted((f.get('sha256'), f.get('size')) for f in files)} "
                        f"!= snapshot {sorted(recorded)}")
    for file in files:
        body = entries.get(file.get("path"))
        if body is None:
            problems.append(f"missing {file.get('path')}")
        elif len(body) != file.get("size") or hashlib.sha256(body).hexdigest() != file.get("sha256"):
            problems.append(f"{file.get('path')} holds {len(body)} bytes, sha256 "
                            f"{hashlib.sha256(body).hexdigest()[:12]}")
    return problems, files


def scenario_asset_list_review(work, stack_binary, processes):
    """#329: the acceptance board on the fake stack. One private stack with
    execution on: both items reach review, one is accepted (its project asset
    is registered) and the other returned with a declared reason, the returned
    item reworks in its own sub-session to round two, and the batch ZIP packs
    only accepted items with bytes matching every acceptance snapshot. The
    bootstrap administrator reads and decides nothing."""
    stack = "asset-list-review"
    catalog = private_catalog(
        work, name="catalog-asset-list-review.json",
        execution_enabled=True, poll_interval_milliseconds=500,
        presence_heartbeat_seconds=5, presence_grace_seconds=30,
        max_parallel_items=1, max_rounds_per_item=2,
        continuation_message=ASSET_LIST_REVIEW_CONTINUATION,
        rework_message=ASSET_LIST_REVIEW_REWORK)
    child, api = start_stack(processes, stack_binary, work, stack, catalog, GOOD_KEY)
    try:
        session, project_id, why = _asset_list_setup(api, "清单验收看板")
        if why:
            record("#329 review: create the project and session", False, why)
            return
        beat = lambda: _asset_list_presence(api, work, stack, project_id)
        beat()
        result, why = _asset_list_turn(api, work, stack, session, "清单验收看板", [
            {"kind": "prop", "name": "验收长剑", "description": "低模单手长剑"},
            {"kind": "prop", "name": "验收圆盾", "description": "低模圆盾"},
        ])
        list_id = str((result or {}).get("list_id") or "")
        if not list_id:
            record("#329 review: the agent proposes the list", False, why)
            return
        status, _ = api.json("PUT", f"/api/v1/projects/{project_id}/asset-lists/{list_id}/decision",
                             {"decision": "confirm"})
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_all_in(value, "review", 2), seconds=120, beat=beat)
        items = detail.get("items") or []
        sessions = [item.get("session_id") or "" for item in items]
        item_tasks = [_asset_list_item_tasks(api, item) for item in items]
        record("#329 review: both items reach review with one successful step each",
               status == 200 and _asset_list_counts(detail).get("review") == 2
               and len(items) == 2
               and all(item.get("state") == "review" and item.get("round") == 1 for item in items)
               and len(set(sessions)) == 2 and all(sessions)
               and all(len(tasks) == 1 and tasks[0].get("state") == "SUCCEEDED" for tasks in item_tasks),
               f"status={status} counts={_asset_list_counts(detail)} "
               f"items={_asset_list_review_states(detail)} "
               f"tasks={[[task.get('state') for task in tasks] for tasks in item_tasks]}")

        board, board_status = _asset_list_board(api, project_id, list_id)
        board_list = board.get("list") or {}
        board_items = board.get("items") or []
        first = board_items[0] if board_items else {}
        second = board_items[1] if len(board_items) > 1 else {}
        first_snapshot = _asset_list_snapshot(first)
        second_snapshot = _asset_list_snapshot(second)

        def snapshot_ready(item, snapshot):
            item_result = item.get("result") or {}
            artifacts = snapshot.get("artifacts") or []
            model = snapshot.get("model3d") or {}
            return (item.get("state") == "review" and item.get("latest_review") is None
                    and snapshot.get("round") == 1 and bool(snapshot.get("captured_at"))
                    and bool(item_result.get("task_id"))
                    and snapshot.get("task_id") == item_result.get("task_id")
                    and bool(item.get("representative_asset_id"))
                    and len(artifacts) > 0
                    and all(artifact.get("asset_id") and artifact.get("size")
                            and artifact.get("sha256")
                            and str(artifact.get("media_type") or "").startswith(("model/", "image/"))
                            for artifact in artifacts)
                    and bool(model.get("asset_id"))
                    and len(model.get("checks") or []) > 0
                    and all(check.get("check") and check.get("status") in ("pass", "fail", "unknown")
                            for check in model.get("checks") or [])
                    and (snapshot.get("steps") or {}).get("model3d", 0) >= 1)

        board_detail = [{
            "state": item.get("state"),
            "task": (item.get("result") or {}).get("task_id"),
            "artifacts": len((item.get("review") or {}).get("artifacts") or []),
            "checks": len(((item.get("review") or {}).get("model3d") or {}).get("checks") or []),
        } for item in board_items]
        record("#329 review: the board renders each item's snapshot before any decision",
               board_status == 200 and board_list.get("id") == list_id
               and board_list.get("status") == "confirmed"
               and isinstance(board_list.get("version"), int)
               and [item.get("name") for item in board_items] == ["验收长剑", "验收圆盾"]
               and snapshot_ready(first, first_snapshot) and snapshot_ready(second, second_snapshot),
               f"board={board_status} list={board_list.get('status')} "
               f"version={board_list.get('version')} items={board_detail}")
        version = board_list.get("version")

        empty_status, empty_raw, _empty_headers = _asset_list_archive(api, project_id, list_id)
        try:
            empty_body = json.loads(empty_raw)
        except ValueError:
            empty_body = {}
        record("#329 review: the batch archive refuses while nothing is accepted",
               empty_status == 409 and empty_body.get("code") == "asset_list_archive_empty",
               f"status={empty_status} code={empty_body.get('code')}")

        stale_status, stale = _asset_list_review_decision(api, project_id, list_id, {
            "decision": "accept", "item_ids": [first.get("id")],
            "expected_version": max(0, (version or 0) - 1)})
        record("#329 review: a stale list version is refused",
               stale_status == 409 and stale.get("code") == "conflict",
               f"status={stale_status} code={stale.get('code')}")

        accept_status, accepted = _asset_list_review_decision(api, project_id, list_id, {
            "decision": "accept", "item_ids": [first.get("id")], "expected_version": version})
        accepted_results = accepted.get("items") or []
        accepted_result = accepted_results[0] if accepted_results else {}
        accepted_list = accepted.get("list") or {}
        accepted_items = accepted_list.get("items") or []
        project_asset_id = str(accepted_result.get("project_asset_id") or "")
        assets_status, assets_body = api.json("GET", f"/api/v1/projects/{project_id}/assets")
        project_assets = {str(asset.get("id")): asset
                          for asset in (assets_body or {}).get("assets") or []}
        project_asset = project_assets.get(project_asset_id) or {}
        record("#329 review: accepting an item registers its project asset",
               accept_status == 200 and accepted_result.get("verdict") == "approved"
               and project_asset_id.startswith("passet_")
               and len(accepted_items) == 2 and accepted_items[0].get("state") == "accepted"
               and accepted_list.get("version") == (version or 0) + 1
               and assets_status == 200
               and project_asset.get("kind") == "prop" and project_asset.get("name") == "验收长剑"
               and len(project_asset.get("models") or []) > 0,
               f"status={accept_status} verdict={accepted_result.get('verdict')} asset={project_asset_id} "
               f"version={accepted_list.get('version')}/{version} "
               f"project asset={json.dumps(project_asset, ensure_ascii=False)[:200]}")

        return_status, returned = _asset_list_review_decision(api, project_id, list_id, {
            "decision": "return", "item_ids": [second.get("id")], "reason_ids": ["style"],
            "note": "比例要再收一点", "expected_version": accepted_list.get("version")})
        returned_results = returned.get("items") or []
        returned_result = returned_results[0] if returned_results else {}
        returned_list = returned.get("list") or {}
        returned_items = returned_list.get("items") or []
        record("#329 review: returning an item records the declared reason and note",
               return_status == 200 and returned_result.get("verdict") == "returned"
               and len(returned_items) == 2
               and returned_items[0].get("state") == "accepted"
               and returned_items[1].get("state") == "returned"
               and returned_items[1].get("round") == 2,
               f"status={return_status} items={[(item.get('state'), item.get('round')) for item in returned_items]}")

        board, _board_status = _asset_list_board(api, project_id, list_id)
        returned_board = next((item for item in board.get("items") or []
                               if item.get("id") == second.get("id")), {})
        latest = returned_board.get("latest_review") or {}
        record("#329 review: the board keeps the returned reason and note",
               latest.get("verdict") == "returned" and latest.get("reason") == "风格不对"
               and latest.get("reasons") == ["style"] and latest.get("note") == "比例要再收一点"
               and latest.get("round") == 1,
               json.dumps(latest, ensure_ascii=False)[:240])

        one_status, one_raw, one_headers = _asset_list_archive(api, project_id, list_id)
        one_entries, one_why = _zip_entries(one_raw) if one_status == 200 else (None, "")
        one_manifest, _one_manifest_why = _zip_manifest(one_entries)
        one_problems, one_files = _asset_list_archive_bytes(one_entries, one_manifest, [first_snapshot])
        one_manifest_items = one_manifest.get("items") or []
        one_paths = [file.get("path") for file in one_files]
        record("#329 review: the batch archive packs only the accepted item",
               one_status == 200 and _header(one_headers, "Content-Type") == "application/zip"
               and len(one_manifest_items) == 1
               and one_manifest_items[0].get("name") == "验收长剑"
               and one_manifest_items[0].get("position") == 1
               and len(one_files) > 0 and not one_problems
               and one_entries is not None
               and list(one_entries) == ["manifest.json", "README.txt"] + one_paths
               and all(str(path).startswith("01-") for path in one_paths)
               and not any(str(path).startswith("02-") for path in one_paths),
               f"status={one_status} zip={one_why} items={[item.get('name') for item in one_manifest_items]} "
               f"files={len(one_files)} problems={one_problems[:3]}")

        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_review_arrived(value, 1, 1, 2), seconds=120, beat=beat)
        reworked_board, reworked_status = _asset_list_board(api, project_id, list_id)
        reworked_list = reworked_board.get("list") or {}
        reworked_items = reworked_board.get("items") or []
        second_after = next((item for item in reworked_items if item.get("id") == second.get("id")), {})
        second_snapshot = _asset_list_snapshot(second_after)
        second_tasks = _asset_list_item_tasks(api, second_after)
        rework_messages = _asset_list_user_messages(api, second_after.get("session_id") or "")
        record("#329 review: the returned item reworks in its own sub-session to round two",
               reworked_status == 200 and _asset_list_review_arrived(detail, 1, 1, 2)
               and second_after.get("state") == "review"
               and second_after.get("round") == 2
               and second_after.get("session_id") == (second.get("session_id") or "")
               and len(second_tasks) == 2
               and all(task.get("state") == "SUCCEEDED" for task in second_tasks)
               and second_snapshot.get("round") == 2
               and second_snapshot.get("task_id") == (second_after.get("result") or {}).get("task_id")
               and len(rework_messages) == 2
               and "被打回" in str(rework_messages[-1].get("content"))
               and "风格不对" in str(rework_messages[-1].get("content"))
               and "比例要再收一点" in str(rework_messages[-1].get("content"))
               and len(_asset_list_user_messages(api, session)) == 1,
               f"items={_asset_list_review_states(detail)} counts={_asset_list_counts(detail)} "
               f"tasks={[task.get('state') for task in second_tasks]} "
               f"snapshot_round={(second_snapshot or {}).get('round')} "
               f"messages={[str(message.get('content'))[:40] for message in rework_messages]}")

        rework_version = reworked_list.get("version")
        final_status, final = _asset_list_review_decision(api, project_id, list_id, {
            "decision": "accept", "item_ids": [second_after.get("id")],
            "expected_version": rework_version})
        final_results = final.get("items") or []
        final_result = final_results[0] if final_results else {}
        final_list = final.get("list") or {}
        final_items = final_list.get("items") or []
        final_asset_id = str(final_result.get("project_asset_id") or "")
        detail = _wait_asset_list_run(
            api, project_id, list_id,
            lambda value: _asset_list_run_of(value).get("status") == "completed"
            and _asset_list_all_in(value, "accepted", 2), seconds=30, beat=beat)
        record("#329 review: accepting the reworked item completes both items and the run",
               final_status == 200 and final_result.get("verdict") == "approved"
               and final_asset_id.startswith("passet_") and final_asset_id != project_asset_id
               and len(final_items) == 2
               and all(item.get("state") == "accepted" for item in final_items)
               and final_list.get("version") == (rework_version or 0) + 1
               and _asset_list_run_of(detail).get("status") == "completed"
               and _asset_list_counts(detail).get("accepted") == 2,
               f"status={final_status} asset={final_asset_id} "
               f"items={_asset_list_review_states(detail)} counts={_asset_list_counts(detail)} "
               f"run={_asset_list_run_of(detail).get('status')}")

        two_status, two_raw, two_headers = _asset_list_archive(api, project_id, list_id)
        two_entries, two_why = _zip_entries(two_raw) if two_status == 200 else (None, "")
        two_manifest, _two_manifest_why = _zip_manifest(two_entries)
        two_problems, two_files = _asset_list_archive_bytes(
            two_entries, two_manifest, [first_snapshot, second_snapshot])
        two_manifest_items = two_manifest.get("items") or []
        expected_paths = ["manifest.json", "README.txt"] + [file.get("path") for file in two_files]
        readme = two_entries.get("README.txt", b"").decode("utf-8", "replace") if two_entries else ""
        download_problems = []
        for snapshot in (first_snapshot, second_snapshot):
            task_assets, task_why = _asset_list_task_assets(api, snapshot.get("task_id") or "")
            if task_why:
                download_problems.append(task_why)
                continue
            for artifact in snapshot.get("artifacts") or []:
                asset = task_assets.get(str(artifact.get("asset_id"))) or {}
                if not asset.get("url"):
                    download_problems.append(f"{artifact.get('asset_id')}: no task asset")
                    continue
                download_status, artifact_raw, _artifact_headers = api.call("GET", asset["url"])
                if (download_status != 200 or len(artifact_raw) != artifact.get("size")
                        or hashlib.sha256(artifact_raw).hexdigest() != artifact.get("sha256")
                        or asset.get("sha256") != artifact.get("sha256")):
                    download_problems.append(f"{artifact.get('asset_id')}: status {download_status}")
        record("#329 review: the batch ZIP lists both accepted items with their round",
               two_status == 200
               and [item.get("name") for item in two_manifest_items] == ["验收长剑", "验收圆盾"]
               and [item.get("position") for item in two_manifest_items] == [1, 2]
               and [item.get("round") for item in two_manifest_items] == [1, 2]
               and [item.get("directory") for item in two_manifest_items] == ["01-验收长剑", "02-验收圆盾"]
               and two_manifest_items[1].get("task_id") == second_snapshot.get("task_id")
               and all(item.get("formats") and item.get("checks") for item in two_manifest_items),
               f"status={two_status} manifest={json.dumps(two_manifest_items, ensure_ascii=False)[:400]}")
        record("#329 review: every packed byte matches its snapshot digest",
               two_entries is not None and not two_problems and not download_problems
               and list(two_entries) == expected_paths
               and len(two_entries or {}) == 2 + len(two_files)
               and all(item.get("files") for item in two_manifest_items)
               and all(any(file.get("format") == "glb" for file in item.get("files") or [])
                       for item in two_manifest_items),
               f"zip={two_why} entries={len(two_entries or {})} files={len(two_files)} "
               f"problems={two_problems[:3]} downloads={download_problems[:3]}")
        disposition = _header(two_headers, "Content-Disposition")
        record("#329 review: the archive answer carries the declared filename and sandbox headers",
               two_status == 200
               and _header(two_headers, "Content-Type") == "application/zip"
               and f'filename="asset-list-{list_id}.zip"' in disposition
               and _header(two_headers, "X-Content-Type-Options") == "nosniff"
               and "sandbox" in _header(two_headers, "Content-Security-Policy")
               and "只包含已通过验收的清单项" in readme
               and "验收长剑" in readme and "验收圆盾" in readme
               and "01-验收长剑" in readme and "02-验收圆盾" in readme
               and f"共 2 项、{len(two_files)} 个文件" in readme,
               f"type={_header(two_headers, 'Content-Type')} disposition={disposition!r} "
               f"readme={readme[:120]!r}")

        selected_status, selected_raw, _selected_headers = _asset_list_archive(
            api, project_id, list_id, item_ids=[second_after.get("id")])
        selected_entries, _selected_why = _zip_entries(selected_raw) if selected_status == 200 else (None, "")
        selected_manifest, _selected_manifest_why = _zip_manifest(selected_entries)
        selected_items = selected_manifest.get("items") or []
        record("#329 review: item_ids narrows the batch to the chosen accepted item",
               selected_status == 200
               and [item.get("name") for item in selected_items] == ["验收圆盾"]
               and [item.get("position") for item in selected_items] == [2],
               f"status={selected_status} items={[item.get('name') for item in selected_items]}")

        owner = Api(api.base)
        status, _signed_in = owner.json("POST", "/api/auth/login",
                                        {"username": MCP_OWNER_USERNAME, "password": MCP_OWNER_PASSWORD})
        board_status, _ = owner.json("GET",
                                     f"/api/v1/projects/{project_id}/asset-lists/{list_id}/board")
        archive_status, _archive_raw, _archive_headers = _asset_list_archive(owner, project_id, list_id)
        review_status, _review = _asset_list_review_decision(owner, project_id, list_id, {
            "decision": "accept", "item_ids": [second_after.get("id")], "expected_version": 0})
        record("#329 review: a foreign owner reads and decides nothing",
               status == 200 and board_status == 404 and archive_status == 404
               and review_status == 404,
               f"login={status} board={board_status} archive={archive_status} review={review_status}")
    finally:
        processes.stop(child)


def _model_format_rows(api, task_id):
    """The task's format coverage rows by format id (#323), read-only."""
    status, body = api.json("GET", f"/api/v1/tasks/{task_id}/formats")
    if status != 200:
        return {}
    return {row.get("id"): row for row in body.get("formats") or []}


def _session_grants(work, stack, session):
    """The session's execution grants and the audit actor that approved each one
    (SQLite, read-only): what a run asked for, who decided it, and whether the
    session's plan may pay for it."""
    import sqlite3
    try:
        db = sqlite3.connect(f"file:{work}/{stack}/app.db?mode=ro", uri=True)
        rows = db.execute(
            "SELECT g.offering_id, g.source, g.status, g.budget_eligible, g.decided_by, "
            "       (SELECT a.actor_id FROM execution_grant_audit a WHERE a.request_id = g.request_id "
            "        AND a.event = 'approved' ORDER BY a.id DESC LIMIT 1) "
            "FROM execution_grants g WHERE g.session_id = ? ORDER BY g.rowid", (session,)).fetchall()
        db.close()
    except sqlite3.Error:
        return []
    return [{"offering_id": offering, "source": source, "status": status,
             "budget_eligible": budget, "decided_by": decided_by, "actor_id": actor}
            for offering, source, status, budget, decided_by, actor in rows]


def scenario_auto_completion(work, stack_binary, processes):
    """#461: after a generation succeeds the platform fills the formats it still
    owes, with nobody asking. A Meshy text-to-3D run delivers the six formats
    that Offering exports and no glTF, so the one missing row is glTF and the
    free route (local/generated-glb/to-gltf) is the first route the Schema
    declares. The scenario submits the generation and then never asks for
    补齐格式 and sends no chat message; it proves the row changes from missing
    to available with a file from a completion plan, the task ZIP carries the
    glTF, no approval card appears, the run is the platform's own (a grant
    decided by policy alone and not eligible for the session budget, so the
    3D step settings are untouched), and the paid Meshy Convert route never
    starts because the free one already covered the missing format.
    One private stack: the shipped auto-completion block, with its own scan
    interval and the App's ticker shortened enough to watch."""
    stack = "auto-completion"
    catalog = private_catalog(
        work, name="catalog-auto-completion.json", auto_completion=True,
        auto_completion_scan_milliseconds=500, auto_completion_poll_milliseconds=500)
    child, api = start_stack(processes, stack_binary, work, stack, catalog, GOOD_KEY)
    try:
        session = new_session(api)
        offerings = {o["id"]: o for o in api.json("GET", "/api/v1/offerings")[1]["offerings"]}
        policy_before = api.json("GET", "/api/v1/account/step-policy")[1]
        task_id, why = submit(api, MESHY_TEXT_TO_3D, "text-to-3d",
                              payload_for(offerings[MESHY_TEXT_TO_3D], {"prompt": "a plain toy castle"}),
                              session)
        if not task_id:
            record("#461 auto-completion: the generation is submitted", False, why)
            return
        task = wait_task(api, task_id)
        models = [asset for asset in (task or {}).get("assets") or [] if asset.get("role") == "model"]
        owes_glb = [asset for asset in models
                    if asset.get("variant") == "gltf" or asset.get("media_type") == "model/gltf+json"]
        record("#461 auto-completion: the generation succeeds and still owes glTF",
               task.get("state") == "SUCCEEDED" and not owes_glb,
               f"state={task.get('state')} formats={sorted(asset.get('variant') or '' for asset in models)}")

        # Nothing of ours fills it: no row action, no chat turn. Watch the card
        # list while the platform works, so a card cannot come and go unseen.
        row, cards = {}, 0
        end = time.time() + 90
        while time.time() < end:
            pending = api.json("GET", f"/api/v1/chat/sessions/{session}/pending-approvals")[1] or {}
            cards = max(cards, len(pending.get("items") or []))
            row = _model_format_rows(api, task_id).get("gltf") or {}
            if row.get("status") == "available":
                break
            time.sleep(0.5)
        record("#461 auto-completion: the missing glTF row is filled without a request",
               row.get("status") == "available" and bool(row.get("task_id")) and row.get("task_id") != task_id,
               f"row={json.dumps(row, ensure_ascii=False)[:220]} max_pending={cards}")
        status, raw, _headers = api.call("GET", f"/api/v1/tasks/{task_id}/archive")
        entries, zip_why = _zip_entries(raw) if status == 200 else (None, "")
        record("#461 auto-completion: the task archive carries the glTF",
               status == 200 and any("gltf" in name for name in (entries or {})),
               f"status={status} zip={zip_why} entries={sorted(entries or {})}")

        plans = [plan for plan in _processing_plans(work, stack, session)
                 if plan.get("source_task_id") == task_id]
        steps = [step for plan in plans for step in plan.get("steps") or []]
        record("#461 auto-completion: the platform starts one conversion plan of its own",
               len(plans) == 1 and len(steps) == 1 and plans[0].get("origin") == "delivery"
               and steps[0].get("offering_id") == LOCAL_GENERATED_GLB_TO_GLTF,
               f"plans={[(plan.get('state'), plan.get('origin')) for plan in plans]} "
               f"steps={[(step.get('offering_id'), step.get('state')) for step in steps]}")
        tasks = session_tasks(api, session)
        conversion = [task for task in tasks if task.get("capability") == "format-conversion"]
        paid = [task for task in tasks if task.get("offering_id") == MESHY_CONVERT]
        record("#461 auto-completion: the free route fills it and the paid one never runs",
               len(conversion) == 1 and conversion[0].get("offering_id") == LOCAL_GENERATED_GLB_TO_GLTF
               and conversion[0].get("state") == "SUCCEEDED" and not paid,
               f"conversion={[(task.get('offering_id'), task.get('state')) for task in conversion]} "
               f"paid={len(paid)}")

        grants = [grant for grant in _session_grants(work, stack, session)
                  if grant.get("offering_id") == LOCAL_GENERATED_GLB_TO_GLTF]
        record("#461 auto-completion: the run is the platform's own and costs no session budget",
               len(grants) == 1 and grants[0].get("source") == "delivery"
               and grants[0].get("budget_eligible") == 0
               and grants[0].get("decided_by") == "policy:delivery"
               and grants[0].get("actor_id") == "model-delivery",
               f"grants={json.dumps(grants, ensure_ascii=False)}")
        messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
        messages = messages if isinstance(messages, list) else (messages or {}).get("messages") or []
        policy_after = api.json("GET", "/api/v1/account/step-policy")[1]
        record("#461 auto-completion: no card, no message and no 3D step spent",
               cards == 0 and not messages
               and policy_after.get("version") == policy_before.get("version")
               and policy_after.get("list") == policy_before.get("list")
               and policy_after.get("mcp") == policy_before.get("mcp"),
               f"max_pending={cards} messages={len(messages)} "
               f"steps={json.dumps(policy_after.get('list'), ensure_ascii=False)}"
               f"/{json.dumps(policy_after.get('mcp'), ensure_ascii=False)}")
    finally:
        processes.stop(child)


# ---- import-model (#951) ----

IMPORT_STACK = "import-model"  # the group's own stack (its data directory name), so it does not reuse another group's database

# The effective limits of the downstream uploaded_model parameters before #952 relaxed the global profile to
# 100 MiB (taken from the shipped Catalog at the commit before #952). The relaxation must not move them: each
# parameter keeps its own byte ceiling and a frozen budget at these values (profile_limits), whatever the global
# profile allows. The expected table is on purpose a literal in this script and not read from the Catalog: a
# Catalog that moved a value would otherwise agree with itself.
PRE_952_PROFILE_LIMITS = {
    "max_bytes": 10485760, "max_json_bytes": 2097152, "max_depth": 64, "max_elements": 250000, "max_vertices": 500000,
    "max_triangles": 500000, "max_nodes": 10000, "max_work": 134217728, "max_image_pixels": 16777216,
    "max_total_image_pixels": 33554432}
PRE_952_PARAMETER_BYTES = {
    "hyper3d/bang/local-model": 10485760, "hyper3d/texture/local-model": 10485760, "local/static-glb/to-gltf": 10485760,
    "meshy/processing/analyze-printability": 73400320, "meshy/processing/convert": 73400320,
    "meshy/processing/multi-color-print": 73400320, "meshy/processing/remesh": 73400320,
    "meshy/processing/repair-printability": 73400320, "meshy/processing/resize": 73400320,
    "meshy/processing/retexture": 73400320, "meshy/processing/rigging": 73400320, "meshy/processing/uv-unwrap": 73400320,
    "tripo/format-conversion/uploaded-glb-to-stl": 10485760, "tripo/geometry/smartsegment-model": 150000000}
# #952 measured one 100 MiB model through the server-side render (1.7 s, +452 MiB peak); the smoke allows twice the
# memory and ten times the time, so it fails on a regression and not on a slower machine.
IMPORT_RENDER_RSS_LIMIT_MIB = 904
IMPORT_RENDER_SECONDS_LIMIT = 17.0


def _im_schema(api):
    status, body = api.json("GET", "/api/v1/schema")
    return body.get("schema", body) if status == 200 and isinstance(body, dict) else {}


def _im_text_matches(template, text):
    """The text is the Schema template with its placeholders filled: every literal stretch between placeholders is in
    it, in order. The smoke does not hard-code the sentence, so a reworded Schema text keeps passing and a missing
    one (a generic error in its place) fails."""
    cursor = 0
    for literal in re.split(r"\{[a-z_0-9]+\}", template):
        if not literal:
            continue
        found = text.find(literal, cursor)
        if found < 0:
            return False
        cursor = found + len(literal)
    return True


def _im_upload(api, name, data, mime="application/octet-stream", purpose=True, query=""):
    """One upload through the native route, with the import purpose parameter the Schema declares (or without it)."""
    declared = _im_schema(api)["runtime"]["input_assets"]["model_import"]
    params = []
    if purpose:
        params.append(f"{declared['purpose_parameter']}={declared['purpose']}")
    if query:
        params.append(query)
    path = "/api/v1/assets" + ("?" + "&".join(params) if params else "")
    return api.upload(path, "file", name, data, mime)


def _im_import(api, session, name, data, mime="application/octet-stream"):
    """Upload under the import purpose, then run the local import Task the way the browser does. Returns
    (upload response, status of the upload, task or None, why)."""
    fmt = name.rsplit(".", 1)[-1].lower()
    status, upload = _im_upload(api, name, data, mime)
    if status not in (200, 201):
        return upload, status, None, f"upload {status} {upload.get('detail')}"
    task_id, why = submit(api, "local/model/import", "model-import", {"import_source": upload["id"], "format": fmt}, session)
    if not task_id:
        return upload, status, None, why
    return upload, status, wait_task(api, task_id), ""


def _im_model_asset(task):
    return next((asset for asset in task.get("assets") or [] if asset.get("role") == "model"), None)


def _im_passes_static(api, task):
    """The Task's model, uploaded again through the plain model route, is accepted: it passes static-glb-v1."""
    asset = _im_model_asset(task)
    if not asset:
        return False, "no model asset"
    status, raw, _headers = api.call("GET", asset["url"])
    if status != 200 or raw[:4] != b"glTF":
        return False, f"download {status}, {len(raw)} bytes"
    status, body = api.upload("/api/v1/assets", "file", "reuploaded.glb", raw, "model/gltf-binary")
    return status == 201 and body.get("asset_type") == "model", f"re-upload {status} {body.get('asset_type') or body.get('detail')}"


def _im_capture_and_redraw(api, work, session, task, label, offerings):
    """The picture taken from the stage's model as an attachment and the Agent's 2D redraw from it: a screenshot
    uploaded as an image, registered as a model capture of the import Task's model, attached to a chat turn
    (imageSlot makes it the capture reference), and a refine_image call that uses it."""
    asset = _im_model_asset(task)
    if not asset:
        record(f"{label}: the import Task has a model to take a screenshot of", False, f"assets {task.get('assets')}")
        return
    picture = make_picture(320, 240, (200, 200, 200), [((100, 60, 220, 180), (30, 90, 200))])
    status, shot = api.upload("/api/v1/assets", "file", "model-capture.png", picture, "image/png")
    if status != 201:
        record(f"{label}: the stage screenshot uploads as an image", False, f"{status} {shot}")
        return
    view = {"camera_orbit": "0deg 75deg 105%", "camera_target": "auto auto auto", "field_of_view": "30deg",
            "environment": "neutral", "animation_time_ms": 0, "renderer_version": "model-viewer-4"}
    status, capture = api.json("POST", "/api/v1/model-captures", {
        "session_id": session, "source_task_id": task["id"], "model_asset_id": asset["id"],
        "screenshot_asset_id": shot["id"], "idempotency_key": "capture:" + shot["id"], "view": view})
    record(f"{label}: the screenshot registers as a capture of the imported model", status == 201 and bool(capture.get("id")),
           f"{status} {capture.get('id') or capture}")
    if status != 201:
        return
    shot_url = shot.get("url") or f"/api/v1/assets/{shot['id']}"
    redraw = IMAGE_OFFERINGS["openai"][1]
    api.json("PUT", f"/api/v1/chat/sessions/{session}/model2d", {"explicit_model_2d": redraw})
    # No reference_image_indices: they count the session's images from its first, so [1] would name the first chain's
    # screenshot on every later chain of this shared session. The turn's own picture is the implicit reference.
    marker = '[[fake:tool:refine_image {"prompt":"redraw the model view as a clean illustration"}]]'
    # The known Tasks are read again before each attempt: a previous turn finishing during a 409 wait is not this redraw.
    status, _, known = _im_send_counted(api, session, {
        "content": "redraw this screenshot " + marker, "creative_domain": "image", "ai_model": redraw,
        "image_urls": [shot_url],
        "attachments": [{"kind": "image", "url": shot_url, "assetId": shot["id"], "taskId": task["id"],
                         "captureId": capture["id"], "imageSlot": 1}]},
        lambda: {t["id"] for t in session_tasks(api, session)})
    redrawn = None
    end = time.time() + 60
    while status in (200, 201, 202) and time.time() < end and not redrawn:
        time.sleep(0.5)
        for candidate in session_tasks(api, session):
            if candidate["id"] not in known and candidate.get("capability") == "image-to-image":
                redrawn = wait_task(api, candidate["id"])
    ok = bool(redrawn) and redrawn.get("state") == "SUCCEEDED" and redrawn.get("offering_id") == redraw
    problems = check_delivery(api, redrawn, offerings[redraw])[0] if ok else ["no redraw Task"]
    record(f"{label}: the Agent redraws from the capture (image-to-image SUCCEEDED, delivery verified)", ok and not problems,
           f"send {status}, state {redrawn.get('state') if redrawn else None}, {problems}")
    messages = api.json("GET", f"/api/chat/sessions/{session}/messages")[1]
    messages = messages if isinstance(messages, list) else messages.get("messages", [])
    stored = []
    for message in messages:
        if message.get("role") != "user":
            continue
        raw = message.get("attachments")
        try:
            stored += json.loads(raw) if isinstance(raw, str) else raw or []
        except ValueError:
            pass
    mine = [a for a in stored if a.get("captureId") == capture["id"]]
    record(f"{label}: the user message keeps the screenshot as a capture attachment with its Task",
           len(mine) == 1 and mine[0].get("role") == "capture" and mine[0].get("taskId") == task["id"], f"{mine}")
    bodies = [json.dumps(b, ensure_ascii=False) for b in fake_request_bodies(CHAT_COMPLETIONS_PATH)]
    seen = [b for b in bodies if capture["id"] in b]
    record(f"{label}: the model was told which capture the picture is, and received the picture",
           bool(seen) and any("image_url" in b and "data:image/png;base64," in b for b in seen),
           f"{len(seen)} chat request(s) name the capture")
    status, lineage = api.json("GET", f"/api/v1/chat/sessions/{session}/lineage")
    # The session holds several chains (the static GLB and each motion fixture), so the check follows this chain's
    # own nodes: the import_source upload into this import Task, this Task to this capture, this capture to this
    # redraw. A session-wide "some node of each kind" would pass every later chain on the first one's nodes.
    nodes = lineage.get("nodes") or [] if isinstance(lineage, dict) else []
    edges = lineage.get("edges") or [] if isinstance(lineage, dict) else []
    task_node = {n.get("task_id"): n.get("id") for n in nodes if n.get("kind") == "task" and n.get("task_id")}
    import_node = task_node.get(task["id"])
    redraw_node = task_node.get(redrawn["id"]) if redrawn else None
    capture_node = next((n.get("id") for n in nodes if n.get("kind") == "capture" and n.get("capture_id") == capture["id"]), None)
    uploads = {n.get("id") for n in nodes if n.get("kind") == "upload" and n.get("operation") == "import_source"}

    def linked(kind, sources, target):
        return any(e.get("kind") == kind and e.get("from") in sources and e.get("to") == target for e in edges)

    record(f"{label}: the version chain reads upload, import, capture, redraw",
           status == 200 and bool(import_node and capture_node and redraw_node)
           and linked("source_asset", uploads, import_node) and linked("capture", {import_node}, capture_node)
           and linked("reference", {capture_node}, redraw_node),
           f"import {import_node}, capture {capture_node}, redraw {redraw_node}, "
           f"edges {sorted({(e.get('kind'), e.get('from'), e.get('to')) for e in edges if e.get('to') in (import_node, capture_node, redraw_node)})}")


def _im_rss_mib(pid):
    done = subprocess.run(["ps", "-o", "rss=", "-p", str(pid)], capture_output=True, text=True)
    try:
        return int(done.stdout.strip()) / 1024
    except ValueError:
        return 0.0


class _RssSampler:
    """The stack process's resident memory, sampled every 50 ms, so the peak of one server-side render is on record
    (the process RSS, which also holds the Go runtime's free pages: an upper bound, never an under-count)."""

    def __init__(self, pid):
        import threading
        self.pid, self.peak, self.baseline = pid, 0.0, _im_rss_mib(pid)
        self._stop = threading.Event()
        self._thread = threading.Thread(target=self._run, daemon=True)

    def _run(self):
        while not self._stop.is_set():
            self.peak = max(self.peak, _im_rss_mib(self.pid))
            time.sleep(0.05)

    def __enter__(self):
        self._thread.start()
        return self

    def __exit__(self, *_exc):
        self._stop.set()
        self._thread.join()


def _im_send_counted(api, session, body, baseline, seconds=45):
    """_send_chat for a turn whose outcome is read as "more than before": `baseline()` is taken again right before each
    attempt, so a previous turn that was still running (409) and finishes during the wait is in the baseline instead of
    being mistaken for this turn's reply or receipt. Returns (status, payload, the baseline of the accepted attempt)."""
    end = time.time() + seconds
    status, payload, counted = 0, {}, baseline()
    while time.time() < end:
        counted = baseline()
        status, payload = api.json("POST", f"/api/chat/sessions/{session}/messages", body)
        if status != 409:
            break
        time.sleep(0.5)
    return status, payload, counted


def _im_render(api, work, session, model, extra="", seconds=90):
    """One render_model_views turn through the Agent (the fake model issues the call). Returns (tool message, seconds).

    `seconds` runs from the send to the moment the tool's receipt reaches the persisted checkpoint (the render itself
    plus the fake model's one call, #1079), not to the end of the turn: the closing reply of the turn is not render time.
    The turn is still waited out to its reply so the next send meets an idle session."""
    marker = '[[fake:tool:render_model_views {"model":"%s","views":["front"]%s}]]' % (model, extra)
    # The shared session may still be finishing the previous turn (409): the send waits that out with the counts taken
    # per attempt, and the clock starts once the send is accepted so the wait is not counted as render time.
    status, _, (before, replies) = _im_send_counted(
        api, session, {"content": "render it " + marker, "creative_domain": "model-3d", "ai_model": TEXT_TO_3D},
        lambda: (len(_tool_message_contents(work, IMPORT_STACK, session, "render_model_views")),
                 assistant_reply_count(api, session)))
    started = time.time()
    end = started + seconds
    receipt_at = None
    while status in (200, 201, 202) and time.time() < end and assistant_reply_count(api, session) <= replies:
        if receipt_at is None and len(_tool_message_contents(work, IMPORT_STACK, session, "render_model_views")) > before:
            receipt_at = time.time()
        time.sleep(0.2)
    contents = _tool_message_contents(work, IMPORT_STACK, session, "render_model_views")
    if receipt_at is None:
        receipt_at = time.time()
    return (contents[-1] if len(contents) > before else ""), receipt_at - started


def _im_checks_of_one(api, work, session, label, name, data, mime, offerings, messages, expect_motion, chain):
    """Import one file and check the Task, its notice, its output and (optionally) the capture and redraw chain."""
    upload, status, task, why = _im_import(api, session, name, data, mime)
    if task is None:
        record(f"{label}: imports", False, why)
        return None
    notices = task.get("notices") or []
    expected = messages["task.notice.import_ignored_motion"]
    problems, _count = check_delivery(api, task, offerings["local/model/import"], {})
    record(f"{label}: the import Task is SUCCEEDED and delivered", task.get("state") == "SUCCEEDED" and not problems,
           f"{task.get('state')} {task.get('failure')} {problems}")
    has_motion = any(n.get("code") == "import_ignored_motion" and n.get("detail") == expected for n in notices)
    record(f"{label}: " + ("the notice is the Schema's 已忽略骨骼与动画 text" if expect_motion else "no notice at all (so no motion notice)"),
           has_motion if expect_motion else not notices, f"notices {notices}")
    ok, detail = _im_passes_static(api, task)
    record(f"{label}: the output passes static-glb-v1 (accepted as a plain model upload)", ok, detail)
    if task.get("state") == "SUCCEEDED" and chain:
        _im_capture_and_redraw(api, work, session, task, label, offerings)
    return task


def scenario_import_model(api, offerings, work, stack_pid, fixtures, motion_glb=""):
    """#951 the import-model chain on the fake stack, API level: every fixture is generated here (nothing binary is
    committed); the browser half (stage opening, drag and drop, 100 MiB in two engines) is
    scripts/regression/import-fake-stack.mjs, run by --import-browser."""
    schema = _im_schema(api)
    messages = schema["content"]["messages"]
    declared = schema["runtime"]["input_assets"]["model_import"]
    formats = {item["id"] for item in declared["formats"]}
    record("import-model: the Schema declares the six import formats", formats == {"glb", "gltf", "obj", "stl", "ply", "fbx"},
           f"{sorted(formats)}")
    read = lambda name: open(os.path.join(fixtures, name), "rb").read()
    session = new_session(api)

    # (a) a static GLB: pass-through with an unchanged SHA, then the stage's screenshot and the Agent's redraw.
    sphere = imf.sphere_glb()
    upload, _s, task, why = _im_import(api, session, "sphere.glb", sphere, "model/gltf-binary")
    sphere_task = task
    record("import-model: a static GLB imports and keeps its SHA-256 (the no-motion path is a pass-through)",
           task is not None and task.get("state") == "SUCCEEDED" and not task.get("notices")
           and (_im_model_asset(task) or {}).get("sha256") == upload["sha256"] == hashlib.sha256(sphere).hexdigest(),
           why or f"{task.get('state')} notices {task.get('notices')}")
    if sphere_task and sphere_task.get("state") == "SUCCEEDED":
        problems, count = check_delivery(api, sphere_task, offerings["local/model/import"], {})
        record("import-model: the imported GLB's bytes, size, hash and sandbox headers verify", not problems, f"{count} assets {problems}")
        _im_capture_and_redraw(api, work, session, sphere_task, "static GLB", offerings)

    # (b) the imported model as the Hyper3D Texture source with a reference picture, by the direct path and the Agent's.
    if sphere_task and sphere_task.get("state") == "SUCCEEDED":
        _im_texture(api, work, offerings, sphere_task, sphere)

    # (c) motion fixtures: a skin and an animation in a GLB, and a skeleton animation in binary and ASCII FBX.
    _im_checks_of_one(api, work, session, "motion GLB", "motion.glb", imf.motion_glb(), "model/gltf-binary", offerings, messages, True, True)
    for name in ("motion.fbx", "motion-ascii.fbx"):
        _im_checks_of_one(api, work, session, f"skeleton-animation {name}", name, read(name), "application/octet-stream", offerings, messages, True, True)
    if motion_glb:
        raw = open(motion_glb, "rb").read()
        document = imf.glb_document(raw) or {}
        moving = bool(document.get("skins") or document.get("animations"))
        _im_checks_of_one(api, work, session, f"exported sample {os.path.basename(motion_glb)}", os.path.basename(motion_glb), raw,
                          "model/gltf-binary", offerings, messages, moving, True)

    # (d) one file per format reaches a model the stage can open (the output is a static GLB); no notice where the file has no motion.
    for name, mime in (("cube.obj", "model/obj"), ("tetra.stl", "model/stl"), ("tetra.ply", "model/ply"),
                       ("triangle.gltf", "model/gltf+json"), ("plain.fbx", "model/fbx")):
        _im_checks_of_one(api, work, session, f"format {name.rsplit('.', 1)[-1]}", name, read(name), mime, offerings, messages, False, False)

    # (e) refusals: Draco and a broken file name their reason, and the next file imports in one step.
    upload, _s, draco, why = _im_import(api, session, "draco.glb", imf.draco_glb(), "model/gltf-binary")
    reason = messages["failure.reason.import_draco"]
    record("import-model: a Draco GLB fails the Task with the Schema reason", draco is not None and draco.get("state") == "FAILED"
           and (draco.get("failure") or {}).get("detail") == reason, why or f"{draco.get('state')} {draco.get('failure')}")
    status, upload = _im_upload(api, "broken.glb", imf.broken_glb(), "model/gltf-binary")
    record("import-model: a file that is not a whole GLB is refused at upload with the Schema's truncated reason",
           status == 400 and _im_text_matches(messages["failure.reason.import_truncated"], upload.get("detail", "")), f"{status} {upload.get('detail')}")
    upload, _s, empty, why = _im_import(api, session, "empty.obj", b"# no faces\n", "model/obj")
    record("import-model: an OBJ without any triangle fails the Task with the Schema's no-geometry reason",
           empty is not None and empty.get("state") == "FAILED" and (empty.get("failure") or {}).get("detail") == messages["failure.reason.import_no_geometry"],
           why or f"{empty.get('state')} {empty.get('failure')}")
    _u, _s, again, why = _im_import(api, session, "sphere.glb", sphere, "model/gltf-binary")
    record("import-model: after the refusals the same session imports the next file in one step (no reset)",
           again is not None and again.get("state") == "SUCCEEDED", why or again.get("state"))
    status, lineage = api.json("GET", f"/api/v1/chat/sessions/{session}/lineage")
    nodes = lineage.get("nodes") or []
    # The failed imports are named by their Task IDs: the chain may leave a failed Task out, so "every failed node has
    # no asset" alone would hold on an empty list. Each failed Task carries no model itself, and wherever the chain
    # shows it, it shows no asset; the import after the refusals is in the chain as a model-import Task.
    failed_ids = {t["id"] for t in (draco, empty) if t}
    failed_nodes = [n for n in nodes if n.get("task_id") in failed_ids]
    record("import-model: the version chain lists uploads and import Tasks, and a failed import adds no model", status == 200
           and sum(1 for n in nodes if n.get("kind") == "upload") >= 3
           and bool(again) and any(n.get("kind") == "task" and n.get("task_id") == again.get("id") and n.get("capability") == "model-import" for n in nodes)
           and len(failed_ids) == 2 and not any(_im_model_asset(t) for t in (draco, empty))
           and all(not n.get("assets") for n in failed_nodes), f"{len(failed_ids)} failed import Task(s), {len(failed_nodes)} of them in the chain")

    _im_gates(api, offerings, messages, schema, fixtures, session)
    _im_limits(api, work, offerings, messages, schema, session)
    _im_hundred_mib(api, work, offerings, messages, session, stack_pid)


def _im_texture(api, work, offerings, import_task, sphere):
    """The Hyper3D Texture step (model file) from the imported GLB and a reference picture."""
    label = "import to texture"
    offering = offerings[HYPER3D_TEXTURE]
    session = new_session(api)
    picture = make_png()
    status, pic = api.upload("/api/v1/assets", "file", "reference.png", picture, "image/png")
    model = _im_model_asset(import_task)
    payload = payload_for(offering, {"source_asset": model["id"], "reference_image": pic["id"], "prompt": "plain matte red"})
    task_id, why = submit(api, HYPER3D_TEXTURE, "retexture", payload, session)
    task = wait_task(api, task_id) if task_id else {}
    problems = check_delivery(api, task, offering, payload)[0] if task.get("state") == "SUCCEEDED" else [why or task.get("state")]
    record(f"{label}: the imported model with a reference picture runs Hyper3D Texture (model file) to a textured model",
           task.get("state") == "SUCCEEDED" and not problems, f"{task.get('state')} {task.get('failure')} {problems}")
    # The Agent's path: retexture_model on the import Task with the attached picture as @img1, a card in strict mode.
    # The Agent only sees models of its own session, so this session imports the model itself.
    session = new_session(api)
    api.json("PUT", f"/api/v1/chat/sessions/{session}/approval", {"approvalMode": "manual"})
    _u, _s, import_task, why = _im_import(api, session, "sphere.glb", sphere, "model/gltf-binary")
    if not import_task or import_task.get("state") != "SUCCEEDED":
        record(f"{label}: the Agent session imports the model", False, why)
        return
    marker = '[[fake:tool:retexture_model {"offering_id":"%s","source_task_id":"%s","prompt":"plain matte red","reference_handles":["@img1"]}]]' % (
        HYPER3D_TEXTURE, import_task["id"])
    task, why, source = agent_tool_turn(api, session, "texture it from the picture " + marker, image_urls=[pic.get("url") or f"/api/v1/assets/{pic['id']}"],
                                         creative_domain="model-3d", ai_model=TEXT_TO_3D)
    done = wait_task(api, task["id"]) if task else {}
    record(f"{label}: the Agent's retexture_model on the import Task asks for a card and runs the texture step",
           done.get("state") == "SUCCEEDED" and done.get("offering_id") == HYPER3D_TEXTURE and source == "human",
           f"{done.get('state')} {done.get('offering_id')} approval={source!r} {why}")


def _im_gates(api, offerings, messages, schema, fixtures, session):
    """#953's gates at upload and at source selection."""
    gate = "import gate"
    expected_media = {item["extension"]: item["media_type"] for item in schema["runtime"]["input_assets"]["model_import"]["formats"]}
    # A plain upload (no purpose parameter) of every non-GLB model extension becomes import-source, whatever the client says.
    plain = {"x.obj": imf.obj_text(), "x.stl": imf.stl_binary(), "x.ply": imf.ply_ascii(), "x.gltf": imf.gltf_self_contained(),
             "x.fbx": open(os.path.join(fixtures, "plain.fbx"), "rb").read()}
    seen = {}
    for name, data in plain.items():
        for mime in ("application/octet-stream", "image/png"):
            status, body = _im_upload(api, name, data, mime, purpose=False)
            seen[(name, mime)] = (status, body.get("asset_type"), body.get("media_type"))
    record(f"{gate}: a plain upload of .obj .stl .ply .gltf .fbx becomes import-source, also when the client calls it image/png",
           all(v == (201, "import-source", expected_media["." + k[0].rsplit(".", 1)[-1]]) for k, v in seen.items()), f"{seen}")
    # Under the import purpose: model/obj and model/stl pass; the asset is never an image.
    results = {}
    for name, data, mime in (("a.obj", imf.obj_text(), "model/obj"), ("a.stl", imf.stl_binary(), "model/stl"),
                             ("a.ply", imf.ply_ascii(), "model/ply"), ("b.obj", imf.obj_text(), "image/png")):
        status, body = _im_upload(api, name, data, mime)
        results[(name, mime)] = (status, body.get("asset_type"), (body.get("media_type") or "").startswith("image/"))
    record(f"{gate}: model/obj and model/stl pass under the import purpose; an .obj sent as image/png is import-source, not an image",
           all(v == (201, "import-source", False) for v in results.values()), f"{results}")
    status, png = _im_upload(api, "picture.png", make_png(), "image/png")
    record(f"{gate}: a picture under the import purpose is refused with the Schema's unsupported-format reason, never stored as an asset",
           status == 400 and not png.get("id") and _im_text_matches(messages["failure.reason.import_unsupported_format"], png.get("detail", "")),
           f"{status} {png.get('detail')}")
    # The import-source asset is not a model source: absent from the picker's list and refused by source-asset parameters.
    status, body = _im_upload(api, "source.ply", imf.ply_ascii(), "model/ply")
    source_id = body.get("id")
    picker = schema["runtime"]["input_assets"]["model_profile"]["asset_type"]
    listed = api.json("GET", "/api/v1/account/resources?page=1&pageSize=100")[1].get("uploads", {}).get("data", [])
    mine = [a for a in listed if a["id"] == source_id]
    in_picker = [a for a in listed if a["asset_type"] == picker and a["id"] == source_id]
    record(f"{gate}: an import-source asset is in the account's uploads as import-source and absent from the model source picker's list",
           len(mine) == 1 and mine[0]["asset_type"] == "import-source" and not in_picker, f"{[(a['asset_type']) for a in mine]} picker type {picker}")
    pic = upload_asset(api, "r.png", make_png(), "image/png")
    status, prepared = api.json("POST", "/api/v1/tasks/prepare", {
        "session_id": session, "capability": "retexture", "offering_id": HYPER3D_TEXTURE,
        "input": {"source_asset": source_id, "reference_image": pic, "prompt": "x"}})
    record(f"{gate}: a source-asset parameter does not accept an import-source asset (prepare refuses, no Task)",
           status == 400 and prepared.get("code") == "invalid_input", f"{status} {prepared.get('code')}")


def _im_limits(api, work, offerings, messages, schema, session):
    """#952's invariants and the two limits."""
    gate = "import limits"
    # The downstream uploaded_model parameters did not move with the 100 MiB relaxation.
    moved = []
    seen = set()
    listed = api.json("GET", "/api/v1/offerings")[1]["offerings"]
    for offering in listed:
        for parameter in offering.get("parameters") or []:
            if not parameter.get("uploaded_model"):
                continue
            seen.add(offering["id"])
            limits = parameter["uploaded_model"].get("profile_limits")
            expected = PRE_952_PARAMETER_BYTES.get(offering["id"])
            if limits != PRE_952_PROFILE_LIMITS or parameter.get("max_bytes") != expected:
                moved.append((offering["id"], parameter.get("max_bytes"), limits))
    # Every listed Offering of the table still has its uploaded_model parameter: one that lost it would otherwise leave
    # the check unseen. An Offering the server does not list (disabled in the shipped Catalog, such as
    # meshy/processing/repair-printability) has nothing to check and is named in the detail.
    listed_ids = {offering["id"] for offering in listed}
    moved += [(offering_id, "no uploaded_model parameter") for offering_id in sorted(set(PRE_952_PARAMETER_BYTES) & listed_ids - seen)]
    unlisted = sorted(set(PRE_952_PARAMETER_BYTES) - listed_ids)
    record(f"{gate}: every downstream uploaded_model parameter keeps its pre-100-MiB byte ceiling and frozen budget",
           bool(seen) and not moved, f"{len(seen)} listed parameters checked, not listed: {unlisted}, moved: {moved}")
    # Images keep the 50 MiB ceiling: 4096x4150 is 48.6 MiB (accepted), 4096x4300 is 50.4 MiB (refused).
    status, accepted = api.upload("/api/v1/assets", "file", "under.png", imf.stored_png(4096, 4150), "image/png")
    status_over, refused = api.upload("/api/v1/assets", "file", "over.png", imf.stored_png(4096, 4300), "image/png")
    record(f"{gate}: images keep the 50 MiB upload ceiling (48.6 MiB accepted, 50.4 MiB refused, nothing stored)",
           status == 201 and status_over == 400 and not refused.get("id"), f"under {status}, over {status_over} {refused.get('code')}")
    # A GLB over 100 MiB gets the Schema text, on the import route and the plain route, and registers nothing.
    limit = schema["runtime"]["input_assets"]["model_profile"]["limits"]["max_bytes"]
    over = imf.oversize_glb(limit)
    template = messages["error.model_upload_too_large"]
    for label, purpose in (("native route", False), ("import route", True)):
        status, body = _im_upload(api, "over.glb", over, "model/gltf-binary", purpose=purpose)
        record(f"{gate}: a GLB over 100 MiB on the {label} gets the Schema's too-large text with the limit and the way on",
               status == 400 and not body.get("id") and _im_text_matches(template, body.get("detail", "")) and "104.85 MB" in body.get("detail", ""),
               f"{status} {body.get('detail')}")
    # The triangle limit: at upload (plain), by target budget, and in the import Task.
    status, plain = api.upload("/api/v1/assets", "file", "tris.glb", imf.degenerate_glb(4000001), "model/gltf-binary")
    record(f"{gate}: a GLB over the 4,000,000-triangle profile limit is refused at upload with the Schema's limit text",
           status == 400 and plain.get("detail") == messages["error.model_input_limit"], f"{status} {plain.get('detail')}")
    target = "offering_id=%s&parameter=source_asset" % urllib.parse.quote(HYPER3D_TEXTURE, safe="")
    status, body = _im_upload(api, "tris.glb", imf.degenerate_glb(600000), "model/gltf-binary", purpose=False, query=target)
    record(f"{gate}: a model over the target input's triangle budget (500,000) is refused at upload with the Schema's over-target text",
           status == 400 and body.get("detail") == messages["error.model_upload_over_target_limit"], f"{status} {body.get('detail')}")
    _u, _s, task, why = _im_import(api, session, "tris.glb", imf.degenerate_glb(4000001), "model/gltf-binary")
    record(f"{gate}: an import over the triangle limit fails the Task with the Schema's geometry reason",
           task is not None and task.get("state") == "FAILED" and (task.get("failure") or {}).get("detail") == messages["failure.reason.import_limit_geometry"],
           why or f"{task.get('state')} {task.get('failure')}")
    inspect_limits = _shipped_schema_value(["application", "chat", "model_review", "inspect", "limits"])
    profile_limits = schema["runtime"]["input_assets"]["model_profile"]["limits"]
    record(f"{gate}: the server-side review limits are their own Schema block, not the upload profile's (8M triangles against 4M)",
           inspect_limits["max_triangles"] > profile_limits["max_triangles"] and inspect_limits["max_bytes"] > profile_limits["max_bytes"],
           f"inspect {inspect_limits['max_bytes']}/{inspect_limits['max_triangles']}, profile {profile_limits['max_bytes']}/{profile_limits['max_triangles']}")
    # render_model_views: an imported GLB product renders; a model whose saved file is glTF JSON takes source_not_glb.
    _u, _s, imported, why = _im_import(api, session, "cube.obj", imf.obj_text(), "model/obj")
    content, _elapsed = _im_render(api, work, session, imported["id"]) if imported else ("", 0)
    record(f"{gate}: render_model_views works on an imported model (an OBJ import's GLB product renders)",
           '"failed_views":[]' in content and '"handles"' in content, content[:160])
    # A failed or missing OBJ import has no model: record the failure instead of a TypeError that ends the whole run.
    imported_model = _im_model_asset(imported) if imported else None
    if imported_model:
        converted_id, why = submit(api, LOCAL_STATIC_GLB_TO_GLTF, "format-conversion", payload_for(
            offerings[LOCAL_STATIC_GLB_TO_GLTF], {"source_asset": imported_model["id"]}), session)
    else:
        converted_id, why = None, f"no imported model to convert ({why or (imported or {}).get('state')})"
    converted = wait_task(api, converted_id) if converted_id else {}
    content, _elapsed = _im_render(api, work, session, converted_id) if converted.get("state") == "SUCCEEDED" else ("", 0)
    record(f"{gate}: a model whose saved file is not a GLB takes the Schema's source_not_glb sentence from render_model_views",
           converted.get("state") == "SUCCEEDED" and bool(content) and _im_text_matches(
               _shipped_schema_value(["application", "chat", "model_review", "source", "source_not_glb"]), content),
           (why or content)[:200])


def _im_hundred_mib(api, work, offerings, messages, session, stack_pid):
    """A model at the 100 MiB profile: upload, import, delivery and the server-side render with memory and time on record."""
    gate = "import 100 MiB"
    started = time.time()
    large = imf.grid_glb(1360)
    made = time.time() - started
    started = time.time()
    status, upload = _im_upload(api, "large.glb", large, "model/gltf-binary")
    uploaded = time.time() - started
    record(f"{gate}: a {len(large) / 1048576:.1f} MiB GLB uploads under the import purpose ({uploaded:.1f}s)",
           status == 201 and upload.get("asset_type") == "import-source", f"{status} {upload.get('detail')}")
    if status != 201:
        return
    started = time.time()
    task_id, why = submit(api, "local/model/import", "model-import", {"import_source": upload["id"], "format": "glb"}, session)
    task = wait_task(api, task_id, 300) if task_id else {}
    imported = time.time() - started
    asset = _im_model_asset(task) if task else None
    record(f"{gate}: the import Task is SUCCEEDED with the same SHA-256 ({imported:.1f}s), the pass-through at the profile limit",
           bool(asset) and task.get("state") == "SUCCEEDED" and asset["sha256"] == upload["sha256"] and not task.get("notices"),
           why or f"{task.get('state')} {task.get('failure')}")
    if not asset:
        return
    problems, _count = check_delivery(api, task, offerings["local/model/import"], {})
    record(f"{gate}: the 100 MiB model delivers with the right bytes and sandbox headers", not problems, f"{problems}")
    # The same bytes as a Hyper3D Texture source: past that input's limit, with the Schema text and no Task.
    pic = upload_asset(api, "r.png", make_png(), "image/png")
    status, prepared = api.json("POST", "/api/v1/tasks/prepare", {
        "session_id": session, "capability": "retexture", "offering_id": HYPER3D_TEXTURE,
        "input": {"source_asset": asset["id"], "reference_image": pic, "prompt": "x"}})
    record(f"{gate}: as a Hyper3D Texture source (10.48 MB input) the large model is refused with the Schema's too-large-file text",
           status == 400 and _im_text_matches(_shipped_schema_value(["application", "runtime", "input_assets", "messages", "parameter_too_large_template"]),
                                              prepared.get("detail", "")) and "10.48 MB" in prepared.get("detail", ""), f"{status} {prepared.get('detail')}")
    marker = '[[fake:tool:retexture_model {"offering_id":"%s","source_task_id":"%s","prompt":"x","reference_handles":["@img1"]}]]' % (HYPER3D_TEXTURE, task["id"])
    agent = session
    _status, _payload, replies = _im_send_counted(
        api, agent, {"content": "texture it " + marker, "creative_domain": "model-3d", "ai_model": TEXT_TO_3D,
                     "image_urls": [f"/api/v1/assets/{pic}"]},
        lambda: assistant_reply_count(api, agent))
    end = time.time() + 60
    while time.time() < end and assistant_reply_count(api, agent) <= replies:
        time.sleep(0.3)
    refusal = (_tool_message_contents(work, IMPORT_STACK, agent, "retexture_model") or [""])[-1]
    record(f"{gate}: the Agent's retexture_model on it is refused with the size and the limit, and nothing is submitted",
           '"kind":"too_large"' in refusal and "10.48 MB" in refusal and not [t for t in session_tasks(api, agent) if t.get("capability") == "retexture"],
           refusal[:160])
    # The server-side render: time and memory on record, against #952's measured values.
    with _RssSampler(stack_pid) as sampler:
        content, seconds = _im_render(api, work, session, task["id"], seconds=120)
    growth = sampler.peak - sampler.baseline
    record(f"{gate}: render_model_views renders the 100 MiB model: {seconds:.1f}s, process RSS {sampler.baseline:.0f} -> {sampler.peak:.0f} MiB (+{growth:.0f} MiB), "
           f"limits {IMPORT_RENDER_SECONDS_LIMIT:.0f}s and +{IMPORT_RENDER_RSS_LIMIT_MIB} MiB (twice #952's measured peak)",
           # ps reads 0 when it cannot see the process: a growth of 0 from two zero readings is no measurement.
           '"failed_views":[]' in content and seconds < IMPORT_RENDER_SECONDS_LIMIT and sampler.baseline > 0
           and sampler.peak > 0 and growth < IMPORT_RENDER_RSS_LIMIT_MIB,
           f"fixture {made:.1f}s; {content[:120]}")


def scenario_import_model_approval(work, stack_binary, processes):
    """#951/#700: the approval window and strict mode for the import step, on a private stack whose auto window is
    3 (the shipped 100 cannot be reached by a smoke). Strict mode shows no card for an import, which is not a
    manual-approval capability; in auto the window counts imports like any step, so the fourth one meets the
    checkpoint, and one approval continues it (the next import needs no card)."""
    catalog = private_catalog(work, name="catalog-import-window.json", generation_checkpoint={"auto": 3, "budget": 3})
    child, api = start_stack(processes, stack_binary, work, "import-window", catalog, GOOD_KEY)
    try:
        with open(catalog, encoding="utf-8") as handle:
            window = json.load(handle)["application"]["chat"]["approval_policy"]["generation_checkpoint"]
        record("import-model approval: the private stack's window is 3", window.get("auto") == 3, f"{window}")
        data = imf.sphere_glb()

        def one(session):
            # A refused upload or prepare is a grant status of its own (it fails the record below), not a KeyError
            # that ends the whole run before the zero-real-upstream check.
            status, upload = _im_upload(api, "sphere.glb", data, "model/gltf-binary")
            if status != 201 or not upload.get("id"):
                return None, {}, {"status": f"upload {status}"}
            body = {"session_id": session, "capability": "model-import", "offering_id": "local/model/import",
                    "input": {"import_source": upload["id"], "format": "glb"}}
            status, prepared = api.json("POST", "/api/v1/tasks/prepare", body)
            pid = prepared.get("prepared_input_id") if isinstance(prepared, dict) else None
            if status not in (200, 201) or not pid:
                return None, {}, {"status": f"prepare {status}"}
            key = {"Idempotency-Key": "import-window-" + pid}
            status, grant = api.json("POST", "/api/v1/tasks/grants", {"prepared_input_id": pid}, headers=key)
            return pid, key, grant

        def finish(pid, key, grant):
            if not pid:
                return {}
            request_id = grant.get("request_id")
            status, task = api.json("POST", "/api/v1/tasks", {"prepared_input_id": pid, "authorization_request_id": request_id}, headers=key)
            return wait_task(api, task.get("task_id") or task.get("id")) if status in (200, 201, 202) else {}

        strict = new_session(api)
        status, _ = api.json("PUT", f"/api/v1/chat/sessions/{strict}/approval", {"approvalMode": "manual"})
        states, finished = [], []
        for _ in range(5):
            pid, key, grant = one(strict)
            states.append(grant.get("status"))
            finished.append(finish(pid, key, grant).get("state"))
        # Every grant approved and every import done: a refused or missing grant is not "no card".
        record("import-model approval: in strict mode five imports show no card (the window is not an import gate there)",
               status == 200 and states == ["approved"] * 5 and finished == ["SUCCEEDED"] * 5,
               f"grant status per import: {states}, import states: {finished}")
        auto = new_session(api)
        states, extra = [], ""
        for index in range(5):
            pid, key, grant = one(auto)
            states.append(grant.get("status"))
            if grant.get("status") == "pending":
                status, decided = api.json("PUT", f"/api/v1/tasks/grants/{grant['request_id']}", decision_body(api, "approve"))
                # Appended, not assigned: an earlier import's failure must stay in `extra` for the check below.
                extra += f" approve {status}"
            task = finish(pid, key, grant)
            if task.get("state") != "SUCCEEDED":
                extra += f" import {index + 1}: {task.get('state')}"
        record("import-model approval: in auto the card appears when the window is reached (the fourth import) and one approval continues it",
               states[:3] == ["approved"] * 3 and states[3] == "pending" and states[4] != "pending" and not extra.count("import"),
               f"grant status per import: {states} {extra}")
    finally:
        processes.stop(child)


def scenario_import_browser(api, work, fixtures, engines):
    """The browser half of #951 (scripts/regression/import-fake-stack.mjs) against the main stack: the same fixtures,
    the stack's bootstrap administrator, the fake target shape."""
    node = shutil.which("node")
    if not node:
        record("import-model browser: node is available", False, "no node on PATH (--import-browser needs node and Playwright)")
        return
    environ = {"PATH": os.environ["PATH"], "HOME": os.environ.get("HOME", ""), "BASE": api.base,
               "AGENT_TEST_USERNAME": MCP_OWNER_USERNAME, "AGENT_TEST_PASSWORD": MCP_OWNER_PASSWORD,
               "ART_AI_UPSTREAM_SHAPE": "fake", "FIXTURE_DIR": fixtures, "ENGINES": engines,
               "OUT": os.path.join(work, "import-browser")}
    if os.environ.get("PLAYWRIGHT_MODULE_PATH"):
        environ["PLAYWRIGHT_MODULE_PATH"] = os.environ["PLAYWRIGHT_MODULE_PATH"]
    started = time.time()
    try:
        done = subprocess.run([node, os.path.join(REPO, "scripts", "regression", "import-fake-stack.mjs")], env=environ, cwd=REPO,
                              capture_output=True, text=True, timeout=1800)
    except subprocess.TimeoutExpired as error:
        # Keep what the script printed before the timeout: it names the step that hung.
        partial = error.stdout or b""
        print(partial.decode("utf-8", "replace") if isinstance(partial, bytes) else partial, flush=True)
        record("import-model browser: the script finishes", False, "no result in 1800 seconds")
        return
    print(done.stdout, flush=True)
    lines = [line for line in done.stdout.splitlines() if line.startswith("=== ")]
    failed = [line for line in done.stdout.splitlines() if line.startswith("FAIL: ")]
    record(f"import-model browser ({engines}): the script's checks pass", done.returncode == 0 and not failed and bool(lines),
           f"exit {done.returncode}, {lines[-1] if lines else 'no summary line'}, {int(time.time() - started)}s" + ("; " + "; ".join(failed[:3]) if failed else "") + (done.stderr[-300:] if done.returncode else ""))


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--only", default="", help="comma-separated: balance,chain,meshy,hyper3d,hyper3d-agent,images,matting-faults,model-parts,model-convert,tripo,p2,project,agent,agent-background,agent-quality,image-self-check,image-purpose,next-step,image-parts,skill-draft,style-skill,mask-selection,offering-knowledge,work-ledger,self-check,vision-budget,three-view,four-view,multiview-text,visual-anchors,auto-approval,plan-checkpoint,plan-providers,plan-state,concept-candidates,reroll,preferences,mcp,asset-list,asset-list-crops,asset-list-run,asset-list-review,auto-completion,faults,recharge-unconfirmed,meshy-endpoints,hyper3d-endpoints,tripo-endpoints,l5-direct,import-model")
    # #241/#238: the preferences-off arm disables the feature in the private
    # Catalog (maximum_entries=0) without changing the revision.
    parser.add_argument("--preferences", choices=("on", "off"), default="on",
                        help="off disables session preferences in the private Catalog (the #238 'before' arm)")
    parser.add_argument("--faults", default="", help="comma-separated fault scenarios to run (default: all of %s)" % ", ".join(FAULTS))
    parser.add_argument("--work", default="", help="work directory (default: a temporary one, removed afterwards)")
    parser.add_argument("--motion-glb", default="", help="#951: a real exported motion GLB (skin and animation) the import-model group imports as well; supplied by the maintainer, not part of the repository")
    parser.add_argument("--import-browser", default="", help="#951: also run the browser half of import-model (scripts/regression/import-fake-stack.mjs) in these engines, e.g. chromium,webkit; needs node, Playwright and a frontend build (WEB_ASSETS_ROOT)")
    parser.add_argument("--quality-case", default="", help="comma-separated request ids: run only these cases of the agent-quality request set")
    parser.add_argument("--keep", action="store_true", help="keep the work directory")
    parser.add_argument("--report", default="", help="directory for the #238 agent-quality report (default: a temporary one)")
    args = parser.parse_args()
    selected = set(filter(None, args.only.split(","))) or {"balance", "chain", "meshy", "hyper3d", "images", "matting-faults", "l5-direct", "model-parts", "model-convert", "tripo", "p2", "agent", "agent-background", "three-view", "next-step", "image-parts", "skill-draft", "style-skill", "mcp", "asset-list", "asset-list-crops", "asset-list-run", "asset-list-review", "auto-completion", "faults", "meshy-endpoints", "hyper3d-endpoints", "tripo-endpoints", "import-model"}
    quality_cases = tuple(item.strip() for item in args.quality_case.split(",") if item.strip())
    if quality_cases:
        # Check the ids before building and starting anything, so a typo does not
        # cost a full build (scenario_agent_quality checks them again).
        if "agent-quality" not in selected:
            parser.error("--quality-case only applies with --only agent-quality")
        import agent_quality
        known = {request["id"] for request in agent_quality.load_requests()[0]["requests"]}
        unknown = sorted(set(quality_cases) - known)
        if unknown:
            parser.error(f"--quality-case names no request of the set: {', '.join(unknown)}")
    work = args.work or tempfile.mkdtemp(prefix="fake-stack-")
    os.makedirs(work, exist_ok=True)
    processes = Processes()
    try:
        fake_binary, stack_binary = build(work)
        catalog = private_catalog(work, preferences=args.preferences != "off")
        url_catalog = private_catalog(work, jimeng_urls=True, preferences=args.preferences != "off")
        require_free(FAKE_PORT, "fake upstream")
        require_free(STACK_PORT, "stack")
        fake_child = processes.start([fake_binary, "-addr", f"127.0.0.1:{FAKE_PORT}", "-artifact-origin", f"https://{ASSET_HOST}"],
                                     {"PATH": os.environ["PATH"]}, os.path.join(work, "fake.log"))
        if not wait_port(FAKE_PORT, fake_child):
            raise RuntimeError(f"the fake upstream did not listen; see {work}/fake.log")
        print(f"# work {work}; fake on :{FAKE_PORT}, stack on :{STACK_PORT}, MCP on :{MCP_PORT}", flush=True)

        if selected & {"balance", "chain", "meshy", "hyper3d", "hyper3d-agent", "images", "matting-faults", "l5-direct", "model-parts", "model-convert", "tripo", "p2", "project", "agent", "agent-background", "agent-quality", "image-self-check", "image-purpose", "next-step", "image-parts", "skill-draft", "style-skill", "work-ledger", "vision-budget", "three-view", "four-view", "multiview-text", "visual-anchors", "auto-approval", "plan-checkpoint", "plan-providers", "concept-candidates", "reroll", "mcp", "meshy-endpoints", "hyper3d-endpoints", "tripo-endpoints"}:
            child, api = start_stack(processes, stack_binary, work, "main", catalog, GOOD_KEY)
            offerings = {o["id"]: o for o in api.json("GET", "/api/v1/offerings")[1]["offerings"]}
            if "balance" in selected:
                scenario_balance(api, offerings)
            if "chain" in selected:
                scenario_chain(api, offerings)
            if "meshy" in selected:
                scenario_meshy(api, offerings)
            if "hyper3d" in selected:
                scenario_hyper3d(api, offerings)
            if "images" in selected:
                scenario_images(api, offerings)
            if "matting-faults" in selected:
                scenario_matting_faults(api, offerings)
            if "model-parts" in selected:
                scenario_model_parts(api, offerings)
            if "model-convert" in selected:
                scenario_model_convert(api, offerings)
            if "l5-direct" in selected:
                scenario_l5_direct(api)
            if "tripo" in selected:
                scenario_tripo_images(api, offerings)
            if "p2" in selected:
                scenario_p2(api, offerings)
            if "project" in selected:
                scenario_project(api, offerings, work)
            if "agent" in selected:
                scenario_agent(api, offerings)
                scenario_model_used_note(api, offerings)
            if "agent" in selected or "hyper3d-agent" in selected:
                scenario_hyper3d_agent(api, offerings)
            if "plan-providers" in selected:
                scenario_plan_providers(api, offerings)
            if "agent-background" in selected:
                scenario_agent_background(api, offerings)
            if "mcp" in selected:
                scenario_mcp(api, f"http://127.0.0.1:{MCP_PORT}")
            if "agent-quality" in selected:
                scenario_agent_quality(api, offerings, args.report or os.path.join(work, "agent-quality"), work,
                                       quality_cases)
            if "image-self-check" in selected:
                scenario_image_self_check(api, offerings, work)
            if "three-view" in selected:
                scenario_three_view(work, api, offerings)
            if "four-view" in selected:
                scenario_four_view(work, api, offerings)
            if "multiview-text" in selected:
                scenario_multiview_text(work, api, offerings)
            if "auto-approval" in selected:
                scenario_auto_approval(work, api, offerings)
            if "plan-checkpoint" in selected:
                scenario_plan_checkpoint(work, api, offerings)
            if "concept-candidates" in selected:
                scenario_concept_candidates(api, offerings, work)
            if "reroll" in selected:
                scenario_reroll(api, offerings, work)
            if "image-purpose" in selected:
                scenario_image_purpose(api, offerings, work)
            if "next-step" in selected:
                scenario_next_step(api)
            if "image-parts" in selected:
                scenario_image_parts(work, api, offerings)
                scenario_parts_compliance(api)
            if "skill-draft" in selected:
                scenario_skill_draft(api)
            if "style-skill" in selected:
                scenario_style_skill(work, api)
            if "work-ledger" in selected:
                scenario_work_ledger(api, offerings, work)
            if "vision-budget" in selected:
                scenario_vision_budget(api, offerings, work)
            if "visual-anchors" in selected:
                scenario_visual_anchors(api, offerings, work)
            if "meshy-endpoints" in selected:
                scenario_endpoint_script(api, "meshy-endpoints", "smoke-l5-meshy-endpoints.py")
            if "hyper3d-endpoints" in selected:
                scenario_endpoint_script(api, "hyper3d-endpoints", "smoke-l5-hyper3d.py")
            if "tripo-endpoints" in selected:
                # The default ceiling stops before the P2 steps; the fake costs nothing, so the whole chain runs.
                scenario_endpoint_script(api, "tripo-endpoints", "smoke-l5-tripo-endpoints.py", ("--max-credits", "1400"))
            processes.stop(child)
        if "offering-knowledge" in selected:
            offering_catalog = private_catalog(
                work,
                disabled=("tripo/tripo-p2/text-to-3d",),
                prompt_limits={"meshy/meshy-7.5/text-to-3d": 20},
                name="catalog-offering-knowledge.json",
            )
            scenario_offering_knowledge(work, stack_binary, processes, offering_catalog)
        if "self-check" in selected:
            self_check_catalog = private_catalog(work, self_check=True, name="catalog-self-check.json")
            scenario_self_check(work, stack_binary, processes, self_check_catalog)
        if "plan-state" in selected:
            # #410: the plan's go-ahead is the last user message of its turn, so
            # this stack's continuation text carries the fake marker of the step
            # the plan continues with; the shipped text drives a real Agent.
            plan_state_catalog = private_catalog(
                work,
                plan_continuation_message="继续计划 {title} " + _plan_step_marker("the fifth step"),
                name="catalog-plan-state.json",
            )
            scenario_plan_state(work, stack_binary, processes, plan_state_catalog)
        if "faults" in selected:
            for scenario in [name for name in FAULTS if not args.faults or name in args.faults.split(",")]:
                child, api = start_stack(processes, stack_binary, work, "fault-" + scenario, url_catalog, FAULT_KEYS.get(scenario, f"fake-{scenario}"))
                offerings = {o["id"]: o for o in api.json("GET", "/api/v1/offerings")[1]["offerings"]}
                scenario_fault(api, offerings, scenario)
                processes.stop(child)
        if "recharge-unconfirmed" in selected:
            # #1321: its own stack, because the provider key makes every creation lose its answer.
            child, api = start_stack(processes, stack_binary, work, "recharge-unconfirmed", catalog, "fake-lost-response", llm_key=GOOD_KEY)
            try:
                scenario_recharge_unconfirmed(api)
            finally:
                processes.stop(child)
        if "mask-selection" in selected:
            mask_catalog = private_catalog(work, manual_image_edits=True, name="catalog-mask.json")
            child, api = start_stack(processes, stack_binary, work, "mask", mask_catalog, GOOD_KEY)
            offerings = {o["id"]: o for o in api.json("GET", "/api/v1/offerings")[1]["offerings"]}
            scenario_mask_selection(api, offerings, work)
            processes.stop(child)
        if "preferences" in selected:
            # #241: a private Catalog whose compaction keeps one recent round, so
            # the scenario can prove the framed block survives a real compaction.
            preferences_catalog = private_catalog(
                work,
                name="catalog-preferences.json",
                preferences=args.preferences != "off",
                preference_compaction=True,
            )
            child, api = start_stack(processes, stack_binary, work, "preferences", preferences_catalog, GOOD_KEY)
            offerings = {o["id"]: o for o in api.json("GET", "/api/v1/offerings")[1]["offerings"]}
            scenario_preferences(api, offerings, work, enabled=args.preferences != "off")
            processes.stop(child)
        if "asset-list" in selected:
            # #327: its own stacks, because the expiry arm needs a one-second
            # draft TTL and the availability arm needs every rigging Offering
            # disabled; the workflow arm keeps the shipped Catalog.
            scenario_asset_list(work, stack_binary, processes, catalog)
        if "asset-list-crops" in selected:
            # #331: its own stack so the scenario can run alone under --only;
            # it needs only the shipped Catalog.
            child, api = start_stack(processes, stack_binary, work, "asset-list-crops", catalog, GOOD_KEY)
            try:
                scenario_asset_list_crops(api, work, "asset-list-crops")
            finally:
                processes.stop(child)
        if "asset-list-run" in selected:
            # #328: its own stacks, because execution is off in the shipped
            # Catalog and every arm needs a short poll and grace window.
            scenario_asset_list_run(work, stack_binary, processes)
        if "asset-list-review" in selected:
            # #329: its own stack with execution on, because the board needs
            # items that actually reached review.
            scenario_asset_list_review(work, stack_binary, processes)
        if "auto-completion" in selected:
            # #461: its own stack, because the automatic completion needs the
            # shipped block turned on and the intervals shortened.
            scenario_auto_completion(work, stack_binary, processes)
        if "import-model" in selected:
            # #951: the shipped Catalog; the approval arm has its own stack with a short window.
            child, api = start_stack(processes, stack_binary, work, IMPORT_STACK, catalog, GOOD_KEY)
            fixtures = os.path.join(work, "import-fixtures")
            imf.write_all(fixtures, large=False, fbx=True)
            offerings = {o["id"]: o for o in api.json("GET", "/api/v1/offerings")[1]["offerings"]}
            try:
                scenario_import_model(api, offerings, work, child.pid, fixtures, motion_glb=args.motion_glb)
                if args.import_browser:
                    imf.write_all(fixtures, large=True, fbx=True)
                    scenario_import_browser(api, work, fixtures, args.import_browser)
            finally:
                processes.stop(child)
            scenario_import_model_approval(work, stack_binary, processes)
        check_no_real_upstream(work)
    finally:
        processes.stop_all()
        if not args.keep and not args.work:
            shutil.rmtree(work, ignore_errors=True)
    failed = [name for name, ok in results if not ok]
    print(f"# {len(results) - len(failed)} passed, {len(failed)} failed")
    return 1 if failed or not results else 0


if __name__ == "__main__":
    sys.exit(main())
