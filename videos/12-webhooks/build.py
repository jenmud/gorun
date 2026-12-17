#!/usr/bin/env python3
"""Builds video 12, "Webhooks": real screenshots of gorun web, slides and a Chatterbox voiceover
-> MP4, captions and chapters.

    PW=/path/with/playwright-core ./record.sh     # captures the web UI (needs Go, unshare, chromium, node)
    ./build.py                                    # voice needs a CUDA GPU; see ../common.py

Output goes to ./build/ (gitignored). Shared code is in ../common.py.
"""

import base64
import json
import os
import re
import sys
from pathlib import Path

# same pace as the other videos (~196 words/min)
os.environ.setdefault("TEMPO", "1.22")

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
import common  # noqa: E402
from common import code, page, shell, slide  # noqa: E402
from narration import NARRATION  # noqa: E402

common.init(HERE)
CAP = common.CAP
BADGE = "Demo run: stand-in servers"
HOST = "https://gorun.example.com"


def dumps(v):
    """JSON with short lists on one line, so a payload fits a slide."""
    text = json.dumps(v, indent=2)
    return re.sub(r"\[\s*((?:\"[^\"]*\",?\s*)+)\]", lambda m: "[" + ", ".join(x.strip().rstrip(",") for x in m.group(1).split("\n") if x.strip()) + "]", text)


def public(text):
    """The demo's local address and temp folder, as a reader would see them."""
    text = re.sub(r"http://127\.0\.0\.1:\d+", HOST, text)
    return text.replace("/tmp/gorun-demo-12/Gorunfile", "/srv/fleet/Gorunfile")


TOKEN = (CAP / "token.txt").read_text().strip()
SHORT = TOKEN[:14] + "…"


def title_slide():
    return page(
        '<div class="wrap" style="display:flex;flex-direction:column;justify-content:center">'
        '<div class="mono acc" style="font-size:40px;margin-bottom:20px">$ curl -X POST …/hooks/&lt;token&gt;</div>'
        "<h1><span class=acc>Webhooks</span></h1>"
        '<div class="sub">Start runs from anywhere. Hear how they went.</div>'
        '<div class="sub" style="margin-top:70px;font-size:30px">Tutorial 12 of the series</div></div>'
    )


def shot(name, caption="", badge=True):
    b64 = base64.b64encode((CAP / f"{name}.png").read_bytes()).decode()
    tag = f'<div class="badge">{BADGE}</div>' if badge else ""
    return page(
        '<div class="wrap" style="display:flex;flex-direction:column;align-items:center;justify-content:center;padding:30px">'
        f'<img style="max-height:930px;max-width:1860px;border-radius:14px;border:1px solid var(--line)" src="data:image/png;base64,{b64}">'
        + (f'<div class="sub" style="margin-top:18px;font-size:28px">{caption}</div>' if caption else "")
        + f"</div>{tag}"
    )


def answer(name):
    """A token call's captured answer: its status line and JSON body."""
    c = json.loads((CAP / name).read_text())
    status = {202: "202 Accepted", 403: "403 Forbidden"}.get(c["status"], str(c["status"]))
    body = public(dumps(c["body"])).replace(TOKEN, SHORT)
    return [("out", "HTTP/1.1 " + status)] + [("out", ln) for ln in body.split("\n")]


def call(cmd, name):
    return shell([("cmd", cmd)] + answer(name), "ci@build: ~/app")


PAYLOAD = public(dumps(json.loads((CAP / "payload.json").read_text()))) if (CAP / "payload.json").exists() else "{}"

VERIFY = """import hmac, hashlib

def from_gorun(secret: str, body: bytes, header: str) -> bool:
    # header is X-Gorun-Signature-256: "sha256=<hex>"
    want = "sha256=" + hmac.new(secret.encode(), body,
                                hashlib.sha256).hexdigest()
    return hmac.compare_digest(want, header)"""

GITHUB = f"""# GitHub: Settings > Webhooks > Add webhook
Payload URL   {HOST}/hooks/gorun_xxxxxxxx
Content type  application/json
Events        Just the push event

# CI: the token in the pipeline's secrets
curl -fsS -X POST "{HOST}/hooks/$GORUN_TOKEN"

# a dry run before merging: nothing changes
curl -fsS -X POST "{HOST}/hooks/$GORUN_TOKEN?check=1\""""

U = f"{HOST}/hooks/{SHORT}"

SCENES = [
    ("intro", None, [
        (3, title_slide()),
        (5, slide("Two directions", [
            ("", "Tokens start runs", "a git push, a CI job or an alert calls POST /hooks/&lt;token&gt;"),
            ("", "Webhooks report runs", "to Slack, Discord or any URL: started, failed, changed, finished"),
        ])),
    ]),
    ("page", None, [(1, shot("page-empty", "Webhooks, in the header: tokens above, webhooks below"))]),
    ("token", None, [
        (8, shot("token-form", "A name, the servers it may use, and what it runs")),
        (7, shot("token-made", "Shown once: gorun keeps only its SHA-256 hash")),
        (4, slide("What a token may do", [
            ("", "Servers", "only these; empty means any"),
            ("", "Runs", "tasks, a bundle or a schedule, or what the call asks for"),
            ("", "Gorunfiles", "with stored Gorunfiles, only the ones ticked"),
            ("warn", "Revoke", "stops it at once"),
        ])),
    ]),
    ("call", None, [
        (8, call(f"curl -X POST {U}", "call-default.json")),
        (5, slide("A call can pick", [
            ("", "tasks, bundle or schedule", "?task=pull&amp;task=migrate, ?bundle=deploy, ?schedule=nightly"),
            ("", "servers", "?server=web-1&amp;server=web-2"),
            ("", "check, force", "?check=1 changes nothing; ?force=1 runs every task"),
            ("", "or a JSON body", '{"servers": ["web-1"], "check": true}'),
        ])),
        (6, call(f'curl -X POST "{U}?server=staging-1"', "call-refused.json")),
    ]),
    ("calls", None, [
        (5, shot("calls", "Recent calls: refused ones too, with the reason")),
        (5, shot("hook-run", "The run: started by webhook, labelled with the token")),
        (3, shot("history", "In History and Stats like any other run")),
    ]),
    ("github", None, [(1, code(GITHUB, 0, GITHUB.count("\n") + 1, "From GitHub and CI", lang="text", window_lines=14, font=30))]),
    ("outbound", None, [
        (8, shot("hook-form", "Add a webhook: a URL, a format and the events")),
        (6, slide("Events", [
            ("", "started", "a run started"),
            ("warn", "failed", "a run failed"),
            ("", "changed", "its tasks changed something"),
            ("", "finished", "any run ended"),
        ], sub="A finished run is posted once, as the most specific: failed, changed, then finished")),
        (4, shot("hook-made", "The signing secret, shown once")),
    ]),
    ("test", None, [
        (5, shot("hook-tested", "Send a test: the last answer shows on the list")),
        (7, shot("receiver", "An example receiver: the test, then a deploy's posts, signed", badge=False)),
    ]),
    ("payload", None, [(1, code(PAYLOAD, 0, PAYLOAD.count("\n") + 1, "POST /gorun · X-Gorun-Event: changed", lang="json", window_lines=30, font=24))]),
    ("verify", None, [(1, code(VERIFY, 0, VERIFY.count("\n") + 1, "Check X-Gorun-Signature-256", lang="python", window_lines=10, font=32))]),
    ("anywhere", None, [(1, slide("Every run, wherever it started", [
        ("", "The web UI", "the Run page"),
        ("", "A token", "a push, a pipeline or an alert"),
        ("", "A schedule", "fired by gorun web"),
        ("", "A terminal", "gorun run, with events over NATS"),
    ]))]),
    ("outro", None, [(1, slide("Recap", [
        ("", "Tokens", "POST /hooks/&lt;token&gt;, scoped to servers and a target"),
        ("", "Webhooks", "JSON, Slack or Discord, on started, failed, changed, finished"),
        ("", "Signed", "X-Gorun-Signature-256, HMAC-SHA256, as GitHub signs"),
        ("warn", "Keep tokens secret", "in CI secrets; revoke any that leak"),
    ]))]),
]

CHAPTERS = {
    "intro": "Welcome",
    "page": "The Webhooks page",
    "token": "Making a token",
    "call": "Calling it",
    "calls": "Recent calls and the run",
    "github": "From GitHub and CI",
    "outbound": "Posting to Slack, Discord or any URL",
    "test": "Send a test, and a run's posts",
    "payload": "What a post carries",
    "verify": "Checking the signature",
    "anywhere": "Every run, wherever it started",
    "outro": "Wrap up",
}

if __name__ == "__main__":
    common.build(SCENES, NARRATION, CHAPTERS, "12-webhooks")
