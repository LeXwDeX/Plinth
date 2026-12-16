#!/usr/bin/env python3
"""Chat model probe (#734): which model of a test route answers on the gateway right now.

  CHAT_PROBE_BASE_URL=<gateway>/v1 CHAT_PROBE_API_KEY=... \\
    python3 scripts/smoke/chat_probe.py --current <model> [--route 2d-regression] [--output FILE]
        [--exclude MODEL ...] [--max-probes N] [--deadline SECONDS] [--routes FILE] [--live]

A test-flow tool, not a product feature: before the second (real 2D) round of a release, when the
chat model of the test stack does not answer, it finds the first model of the route that does. It
never changes Plinth's chat connection and is not called by any smoke script or gate.

  * The route (scripts/smoke/chat-probe-routes.json) lists model families (name prefixes) in order;
    the gateway's current GET /models list is matched against them at run time, so no model name is
    written down. The current model is always probed first. A route holds no price or cost field:
    unknown keys are a configuration error.
  * The list is an optimisation, not a precondition: when it cannot be read (other than 401) the
    current model and each family prefix (gateways often serve the bare family name as an alias) are
    probed directly, and model_not_found sorts them out. With a list, a model it does not name is
    marked not_listed and gets no request.
  * One probe is a non-streaming chat completion of max_tokens tokens. Results, by HTTP status first
    and the error code second: ok; timeout and upstream_5xx are transient (tried up to attempts
    times, then the next model); quota, rate_limited, model_not_found, forbidden, rejected, other go
    to the next model without a retry; auth (401) stops at once (status aborted, exit 11) because a
    credential problem is not fixed by another model; unreachable ends the run as none with reason
    gateway_unreachable. Only the 429 quota and the 401 bodies have real samples; the 404, 503 and 403
    bodies come from the official documents (constructed in the fake, docs/fake-register.md).
  * Generous limits (the route file's "limits"; --max-probes, --deadline override them) protect the
    regression from a half-dead gateway that would hold the probe forever, not a budget. This is a
    deliberate exception to "do not limit users" (#700), whose subject is the product at run time.
    Hitting one gives none with reason limit_reached and lists the models not probed.
  * The gateway address and key come only from CHAT_PROBE_BASE_URL and CHAT_PROBE_API_KEY. No local
    environment file is read and neither value is written or printed. A base URL that is not a
    loopback address (the fake) needs --live and ART_AI_LIVE_ACK=1 (docs/fake-upstream-policy.md「脚本默认 fake」).
  * The report (printed, and written to --output) may be pasted into a public Issue: status,
    selected, reason, candidates (id, result, http_status, code, elapsed_ms, attempts), unprobed and
    elapsed_seconds; no address, key, request or response body. code is cut to 64 safe characters.

A passing probe is not proof that the Agent works with the model: the Agent sends the Schema
profile's reasoning parameters, its tool list and pictures (and gpt-astra speaks Responses). A family
entry may carry "extra" (merged into the request) and "vision" (send a small picture); add them only
once a real run shows they are needed.

Exit 0 = a model was selected, 10 = none, 11 = aborted on 401, 2 = usage or configuration error.
"""
import argparse
import base64
import json
import os
from pathlib import Path
import re
import socket
import struct
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import zlib

ROUTES_PATH = Path(__file__).with_name("chat-probe-routes.json")
SCHEMA = "plinth.chat-probe-report"
LIMIT_KEYS = ("max_probes", "per_call_timeout_seconds", "total_deadline_seconds", "attempts", "max_tokens")
TRANSIENT = ("timeout", "upstream_5xx")
EXIT_SELECTED, EXIT_NONE, EXIT_ABORTED, EXIT_USAGE = 0, 10, 11, 2
LOOPBACK = ("127.0.0.1", "localhost", "::1")
SAFE_CODE = re.compile(r"[^A-Za-z0-9_.:-]")


class ConfigError(Exception):
    pass


def load_routes(text):
    """The route file, validated; ConfigError names the first problem."""
    try:
        config = json.loads(text)
    except ValueError as error:
        raise ConfigError(f"not JSON: {error}") from None
    if not isinstance(config, dict):
        raise ConfigError("not a JSON object")
    unknown = sorted(set(config) - {"version", "description", "limits", "routes"})
    if unknown:
        raise ConfigError(f"unknown key {unknown[0]}")
    if config.get("version") != 1:
        raise ConfigError("version must be 1")
    limits = config.get("limits")
    if not isinstance(limits, dict) or sorted(limits) != sorted(LIMIT_KEYS):
        raise ConfigError("limits must have exactly " + ", ".join(LIMIT_KEYS))
    for key in LIMIT_KEYS:
        value = limits[key]
        whole = key in ("max_probes", "attempts", "max_tokens")
        if isinstance(value, bool) or not isinstance(value, int if whole else (int, float)) or value <= 0:
            raise ConfigError(f"limits.{key} must be a positive {'integer' if whole else 'number'}")
    routes = config.get("routes")
    if not isinstance(routes, dict) or not routes:
        raise ConfigError("routes must be a non-empty object")
    for name, route in routes.items():
        if not isinstance(route, dict) or set(route) - {"description", "families"}:
            raise ConfigError(f"route {name}: only description and families are allowed")
        families = route.get("families")
        if not isinstance(families, list) or not families:
            raise ConfigError(f"route {name}: families must be a non-empty list")
        for family in families:
            if not isinstance(family, dict) or set(family) - {"prefix", "extra", "vision"}:
                raise ConfigError(f"route {name}: a family has only prefix, extra and vision")
            if not isinstance(family.get("prefix"), str) or not family["prefix"].strip():
                raise ConfigError(f"route {name}: a family needs a prefix")
            if not isinstance(family.get("extra", {}), dict) or not isinstance(family.get("vision", False), bool):
                raise ConfigError(f"route {name}: extra is an object and vision a boolean")
    return config


def tiny_png(side=64):
    """A solid grey PNG, large enough for the vendors' minimum picture size."""
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)
    rows = b"".join(b"\x00" + b"\x80\x80\x80" * side for _ in range(side))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", side, side, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b""))


def error_code(raw):
    """error.code (or error.type) of an error body, cut to 64 safe characters; None when there is none."""
    try:
        body = json.loads(raw.decode("utf-8", "replace"))
    except ValueError:
        return None
    error = body.get("error") if isinstance(body, dict) else None
    value = (error.get("code") or error.get("type")) if isinstance(error, dict) else None
    if value is None:
        return None
    return SAFE_CODE.sub("", str(value))[:64] or None


def classify(status, code):
    """The result word of one answer (HTTP status first, error code second)."""
    words = (code or "").lower()
    if status == 200:
        return "ok"
    if status == 401:
        return "auth"
    if status == 403:
        return "forbidden"
    if status == 404 or "model_not_found" in words:
        return "model_not_found"
    if status == 429:
        return "quota" if "quota" in words or "insufficient" in words else "rate_limited"
    if status in (408, 504):
        return "timeout"
    if 500 <= status <= 599:
        return "upstream_5xx"
    if status in (400, 422):
        return "rejected"
    return "other"


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    """A 3xx is an answer, not a hop: following it would send the key to whatever host the answer names."""

    def redirect_request(self, *_):
        return None


_OPENER = urllib.request.build_opener(_NoRedirect)


def request(base, key, path, timeout, body=None):
    """(status, raw body) of one call, or (None, word) when it never got an HTTP answer."""
    headers = {"Authorization": f"Bearer {key}", "Accept": "application/json"}
    data = None
    if body is not None:
        data, headers["Content-Type"] = json.dumps(body).encode("utf-8"), "application/json"
    call = urllib.request.Request(base.rstrip("/") + path, data=data, headers=headers,
                                  method="POST" if body is not None else "GET")
    try:
        with _OPENER.open(call, timeout=timeout) as answer:
            return answer.status, answer.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()
    except (socket.timeout, TimeoutError):
        return None, "timeout"
    except urllib.error.URLError as error:
        return None, "timeout" if isinstance(error.reason, (socket.timeout, TimeoutError)) else "unreachable"
    except (OSError, ValueError):
        return None, "unreachable"


def list_models(base, key, timeout):
    """(ids or None, aborted): the gateway's model ids, None when the list cannot be read."""
    status, raw = request(base, key, "/models", timeout)
    if status == 401:
        return None, True
    if status != 200:
        return None, False
    try:
        data = json.loads(raw.decode("utf-8")).get("data")
        return [item["id"] for item in data if isinstance(item, dict) and isinstance(item.get("id"), str)], False
    except (ValueError, AttributeError, TypeError):
        return None, False


def candidates(route, current, listed, exclude):
    """[(id, family, listed?)]: the current model first, then each family's models in the gateway's order."""
    families = route["families"]

    def family_of(model):
        return next((f for f in families if model.lower().startswith(f["prefix"].lower())), {})
    found = [(current, family_of(current), listed is None or current in listed)]
    for family in families:
        if listed is None:
            names = [family["prefix"]]
        else:
            names = [m for m in listed if m.lower().startswith(family["prefix"].lower())]
        found.extend((name, family, True) for name in names)
    seen, result = set(), []
    for name, family, present in found:
        if name not in seen and name not in exclude:
            seen.add(name)
            result.append((name, family, present))
    return result


def probe(base, key, route, limits, current, exclude=(), clock=time.monotonic):
    """The report of one run (see the module documentation)."""
    start = clock()
    deadline = start + limits["total_deadline_seconds"]
    report = {"schema": SCHEMA, "version": 1, "status": "none", "selected": None, "reason": None,
              "current": current, "excluded": sorted(set(exclude)), "list": "read", "candidates": [], "unprobed": []}
    listed, aborted = list_models(base, key, min(limits["per_call_timeout_seconds"], limits["total_deadline_seconds"]))
    if aborted:
        report.update(status="aborted", reason="auth", list="auth")
        return finish(report, start, clock)
    if listed is None:
        report["list"] = "unavailable"
    queue = candidates(route, current, listed, set(exclude))
    probes = 0
    for index, (name, family, present) in enumerate(queue):
        if not present:
            report["candidates"].append({"id": name, "result": "not_listed", "http_status": None, "code": None,
                                         "elapsed_ms": 0, "attempts": 0})
            continue
        body = {"model": name, "max_tokens": limits["max_tokens"], "stream": False,
                "messages": [{"role": "user", "content": "ping"}]}
        if family.get("vision"):
            picture = "data:image/png;base64," + base64.b64encode(tiny_png()).decode("ascii")
            body["messages"][0]["content"] = [{"type": "text", "text": "ping"},
                                              {"type": "image_url", "image_url": {"url": picture}}]
        body.update(family.get("extra", {}))
        entry = {"id": name, "result": None, "http_status": None, "code": None, "elapsed_ms": 0, "attempts": 0}
        while entry["attempts"] < limits["attempts"]:
            remaining = deadline - clock()
            if probes >= limits["max_probes"] or remaining <= 0:
                break
            probes += 1
            entry["attempts"] += 1
            began = clock()
            status, raw = request(base, key, "/chat/completions", min(limits["per_call_timeout_seconds"], remaining), body)
            entry["elapsed_ms"] += int((clock() - began) * 1000)
            entry["http_status"] = status
            entry["code"] = error_code(raw) if status is not None and status != 200 else None
            entry["result"] = raw if status is None else classify(status, entry["code"])
            if entry["result"] == "ok":
                try:
                    if not json.loads(raw.decode("utf-8")).get("choices"):
                        entry["result"] = "other"
                except (ValueError, AttributeError):
                    entry["result"] = "other"
            if entry["result"] not in TRANSIENT:
                break
        if entry["attempts"] == 0:
            report["unprobed"] = [item[0] for item in queue[index:] if item[2]]
            report["reason"] = "limit_reached"
            break
        report["candidates"].append(entry)
        if entry["result"] == "ok":
            report["selected"] = name
            report["status"] = "selected_current" if name == current else "selected_substitute"
            report["reason"] = "current_ok" if name == current else "current_unavailable"
            break
        if entry["result"] == "auth":
            report.update(status="aborted", reason="auth")
            break
        if entry["result"] == "unreachable":
            report["reason"] = "gateway_unreachable"
            report["unprobed"] = [item[0] for item in queue[index + 1:] if item[2]]
            break
    if report["status"] == "none" and report["reason"] is None:
        report["reason"] = "all_failed" if report["candidates"] else "no_candidates"
    return finish(report, start, clock)


def finish(report, start, clock):
    report["elapsed_seconds"] = round(clock() - start, 3)
    return report


def scrub(text, *secrets):
    """The report text with any secret (address, host, key) replaced, as a last guard."""
    for secret in sorted({s for s in secrets if s and len(s) >= 4}, key=len, reverse=True):
        text = text.replace(secret, "<redacted>")
    return text


def main(argv=None, env=None):
    env = os.environ if env is None else env
    parser = argparse.ArgumentParser(description="Probe which chat model of a test route answers (#734).")
    parser.add_argument("--current", required=True, help="the chat model the test stack uses now (probed first)")
    parser.add_argument("--route", default="2d-regression", help="the route in the route file (default: 2d-regression)")
    parser.add_argument("--routes", default=str(ROUTES_PATH), help="the route file (default: chat-probe-routes.json)")
    parser.add_argument("--exclude", action="append", default=[], help="a model not to probe (repeatable)")
    parser.add_argument("--max-probes", type=int, help="override limits.max_probes")
    parser.add_argument("--deadline", type=float, help="override limits.total_deadline_seconds")
    parser.add_argument("--output", help="also write the JSON report to this file")
    parser.add_argument("--live", action="store_true", help="allow a non-loopback gateway (also needs ART_AI_LIVE_ACK=1)")
    args = parser.parse_args(argv)
    base, key = env.get("CHAT_PROBE_BASE_URL", "").strip(), env.get("CHAT_PROBE_API_KEY", "").strip()
    if not base or not key:
        print("[chat_probe] CHAT_PROBE_BASE_URL and CHAT_PROBE_API_KEY must be set", file=sys.stderr)
        return EXIT_USAGE
    parsed = urllib.parse.urlsplit(base)
    host = parsed.hostname or ""
    if parsed.scheme not in ("http", "https") or not host:
        print("[chat_probe] CHAT_PROBE_BASE_URL is not an http(s) URL", file=sys.stderr)
        return EXIT_USAGE
    if host not in LOOPBACK and not host.endswith(".localhost") and not (args.live and env.get("ART_AI_LIVE_ACK") == "1"):
        print("[chat_probe] a gateway that is not a loopback fake needs --live and ART_AI_LIVE_ACK=1", file=sys.stderr)
        return EXIT_USAGE
    try:
        config = load_routes(Path(args.routes).read_text(encoding="utf-8"))
    except (OSError, ConfigError) as error:
        print(f"[chat_probe] route file {Path(args.routes).name}: {error}", file=sys.stderr)
        return EXIT_USAGE
    route = config["routes"].get(args.route)
    if route is None:
        print(f"[chat_probe] no route {args.route!r}; known: {', '.join(sorted(config['routes']))}", file=sys.stderr)
        return EXIT_USAGE
    limits = dict(config["limits"])
    if args.max_probes is not None:
        limits["max_probes"] = args.max_probes
    if args.deadline is not None:
        limits["total_deadline_seconds"] = args.deadline
    if limits["max_probes"] <= 0 or limits["total_deadline_seconds"] <= 0:
        print("[chat_probe] --max-probes and --deadline must be positive", file=sys.stderr)
        return EXIT_USAGE
    report = probe(base, key, route, limits, args.current, args.exclude)
    report["route"] = args.route
    text = scrub(json.dumps(report, ensure_ascii=False, indent=2), base, parsed.netloc, host, key)
    if args.output:
        Path(args.output).write_text(text + "\n", encoding="utf-8")
    print(text)
    return {"aborted": EXIT_ABORTED, "none": EXIT_NONE}.get(report["status"], EXIT_SELECTED)


if __name__ == "__main__":
    sys.exit(main())
