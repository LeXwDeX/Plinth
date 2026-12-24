"""What a failed sample of the real-chat sampling scripts did, printed in full so that the cause can be read from the log.

Used by parts-compliance-live.py, prompt-behavior-live.py, style-transfer-live.py and board-agent.py. Nothing is cut short:
the choice cards with their question and every option, each tool call with its whole arguments, and the reply texts. URL
queries (signed parameters), the hosts of URLs, private network addresses, bearer tokens and the values of credential-like
fields are never printed.
"""
import json
import os
import re
import sys

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "smoke"))
import l5_common as common  # noqa: E402

# "<credential-like key>": "<value>", also inside a JSON string, where every quote carries the same backslashes (group 2).
CREDENTIAL = re.compile(r'((\\*)"[^"\\]*(?:password|passwd|secret|authorization|cookies?|credentials?|signature|token'
                        r'|(?:api|access|secret|private)[_-]?key)\2"\s*:\s*\2")(?:(?!(?<!\\)\2").)*', re.I)

BEARER = re.compile(r"\b(bearer\s+)[\w.~+/=-]{8,}", re.I)
# The host, with any user name and port: a log is quoted in public records, and an address may be an internal one.
URL_HOST = re.compile(r"\b((?:https?|wss?)://)[\w.~%:@\[\]-]+", re.I | re.A)
PRIVATE_ADDRESS = re.compile(r"(?<![\d.])(?:(?:10|127)\.\d{1,3}|192\.168|172\.(?:1[6-9]|2\d|3[01]))(?:\.\d{1,3}){2}(?!\.?\d)(?::\d+)?")


def clean(value):
    """One line of text or JSON in full, without URL queries and hosts, private addresses and credential values."""
    text = value if isinstance(value, str) else json.dumps(value, ensure_ascii=False)
    text = BEARER.sub(r"\1<redacted>", CREDENTIAL.sub(r"\1<redacted>", common.one_line(text, None)))
    return PRIVATE_ADDRESS.sub("<address>", URL_HOST.sub(r"\1<host>", text))


def evidence_lines(messages, cards=()):
    """The pending `cards`, then the tool calls and reply texts of `messages`, in order."""
    for card in cards:
        yield f"pending card kind={card.get('kind')} question={clean(card.get('question') or '')} message={clean(card.get('message') or '')}"
        for option in card.get("options") or []:
            yield f"pending card option {clean(option)}"
    for message in messages:
        if message.get("role") != "assistant":
            continue
        for call in common.parse_tool_calls(message):
            # Arguments that are no JSON object are shown as they came: they may be the cause.
            yield f"call {call.get('name')} {clean(common.tool_arguments(call) or call.get('arguments') or {})}"
        if message.get("content"):
            yield f"reply {clean(message['content'])}"


def print_evidence(tag, messages, cards=()):
    for line in evidence_lines(messages, cards):
        print(f"EVIDENCE: [{tag}] {line}", flush=True)


def check_all(report, tag, items, messages, cards=()):
    """Record every (item, ok, detail) and, when one fails, print what the sample did. Returns whether all passed."""
    passed = all([bool(report.check(f"[{tag}] {item}", ok, detail)) for item, ok, detail in items])
    if not passed:
        print_evidence(tag, messages, cards)
    return passed
