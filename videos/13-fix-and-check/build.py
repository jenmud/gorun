#!/usr/bin/env python3
"""Builds video 13, "Fix and check": real screenshots of gorun web, the doctor's output, slides and a
Chatterbox voiceover -> MP4, captions and chapters.

    PW=/path/with/playwright-core ./record.sh     # captures the pages and the doctor (needs Go, unshare, chromium, node)
    ./build.py                                    # voice needs a CUDA GPU; see ../common.py

Output goes to ./build/ (gitignored). Shared code is in ../common.py.
"""

import base64
import html
import json
import os
import sys
import textwrap
from pathlib import Path

# same pace as the other videos (~196 words/min)
os.environ.setdefault("TEMPO", "1.22")

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
import common  # noqa: E402
from common import code, page, shell, slide, text_file  # noqa: E402
from narration import NARRATION  # noqa: E402

common.init(HERE)
CAP = common.CAP
BADGE = "Demo run: stand-in servers"
AFTER = (HERE / "steps" / "after" / "Gorunfile").read_text()


def title_slide():
    return page(
        '<div class="wrap" style="display:flex;flex-direction:column;justify-content:center">'
        '<div class="mono acc" style="font-size:40px;margin-bottom:20px">look · fix · try again · keep watch</div>'
        "<h1>Fix and <span class=acc>check</span></h1>"
        '<div class="sub">See what will change first, fix a step that fails, and know when a server has changed.</div>'
        '<div class="sub" style="margin-top:70px;font-size:30px">Tutorial 13 of the series</div></div>'
    )


def shot(name, caption, badge=True):
    b64 = base64.b64encode((CAP / f"{name}.png").read_bytes()).decode()
    tag = f'<div class="badge">{BADGE}</div>' if badge else ""
    return page(
        '<div class="wrap" style="display:flex;flex-direction:column;align-items:center;justify-content:center;padding:30px">'
        '<img style="max-height:930px;max-width:1700px;border-radius:14px;border:1px solid var(--line)" '
        f'src="data:image/png;base64,{b64}">'
        f'<div class="sub" style="margin-top:18px;font-size:28px">{caption}</div></div>{tag}'
    )


def doctor(name):
    """gorun doctor's captured output, without its suggestions."""
    rows = [("cmd", "gorun doctor --no-ssh")]
    for ln in text_file(name):
        if not ln.startswith("info"):
            rows += [("out", w) for w in (textwrap.wrap(ln, 76, subsequent_indent="    ") or [""])]
    return shell(rows)


def message():
    """The regular check's post, as a chat would show it."""
    text = html.escape(json.loads((CAP / "outdated.json").read_text())["text"])
    return page(
        '<div class="wrap" style="display:flex;flex-direction:column;justify-content:center">'
        "<h2>A message, only when something is new</h2>"
        '<div class="chrome" style="padding:44px 52px;display:flex;gap:32px;align-items:flex-start">'
        '<div style="width:88px;height:88px;border-radius:20px;background:#0071e3;flex:none;display:flex;align-items:center;'
        'justify-content:center;font-size:44px;color:#fff">▷</div>'
        f'<div><div style="font-size:34px;font-weight:700;margin-bottom:12px">gorun</div><div style="font-size:42px;line-height:1.4">{text}</div></div></div>'
        '<div class="sub" style="margin-top:44px;font-size:34px">To Slack, Discord or any URL you added on the Webhooks page</div></div>'
    )


def lines_of(start, count):
    i = AFTER.split("\n").index(start)
    return i, i + count


n0, n1 = lines_of("[tasks.nginx]", 6)
b0, b1 = lines_of("[tasks.backup]", 5)

SCENES = [
    ("intro", None, [
        (4, title_slide()),
        (3, slide("Two ideas", [
            ("", "A task", "one job, like installing nginx"),
            ("", "Steps", "a server's tasks, in the order they run"),
        ])),
    ]),
    ("look", None, [
        (4, shot("run-where", "Run: tick the servers")),
        (4, shot("run-steps", "What will run: a line for each server, a dot for each step")),
        (6, shot("run-check", "Check only: a dry run, which changes nothing")),
    ]),
    ("dry", None, [
        (4, shot("dry", "Live: 5 of 14 steps will change, on 2 servers")),
        (6, shot("dry-steps", "Already done, or Will change")),
        (6, shot("dry", "Run 5 changes: only the servers that need it")),
    ]),
    ("fail", None, [
        (5, shot("fail", "A server that fails opens by itself")),
        (6, shot("fail-step", "What went wrong, and the likely fix")),
    ]),
    ("retry", None, [
        (4, shot("fail-step", "Fix the cause, then Try again from here")),
        (4, shot("retry", "It carries on from the step that failed")),
        (6, shot("retried", "Every step is done")),
    ]),
    ("why", None, [
        (6, slide("Two small questions", [
            ("", "check", "before the task: is this done already? If so, skip it"),
            ("", "verify", "after the task: did it work? If not, it failed"),
        ])),
        (4, slide("Without them", [
            ("warn", "The task runs every time", "even when there is nothing to do"),
            ("warn", "A dry run can't tell", "if the task is needed"),
            ("warn", "Nothing confirms it worked", "only that the command didn't fail"),
        ])),
        (4, shot("lint", "Check, Your Gorunfile: the same as gorun doctor --no-ssh", badge=False)),
    ]),
    ("add", None, [
        (4, code(AFTER, n0, n1, "Gorunfile", window_lines=6, font=36)),
        (6, code(AFTER, b0, b1, "Gorunfile", window_lines=12, font=36)),
        (2, doctor("doctor-after")),
    ]),
    ("watch", None, [
        (9, shot("watch-on", "Set up, Bundles, Edit: check it regularly, and when")),
        (5, code('[bundles.shop-site]\ndescription = "What every web server needs"\ntasks = ["packages", "nginx", "site", "enable"]\nwatch = true                     # every day at 07:00\nwatch_cron = "0 */6 * * *"       # or when you say: every 6 hours', 3, 5, "Gorunfile", window_lines=5, font=36)),
        (8, shot("watch-good", "Live: one line about the bundles you watch")),
    ]),
    ("drift", None, [
        (8, shot("watch-open", "The next check finds what is missing")),
        (8, message()),
    ]),
    ("outro", None, [(1, slide("Recap", [
        ("", "Check only", "see what will change, before anything does"),
        ("", "Try again from here", "fix the cause, then carry on from the failed step"),
        ("", "A check and a verify", "on every task; gorun doctor names the ones without"),
        ("", "Check regularly", "on the bundles you care about"),
    ]))]),
]

CHAPTERS = {
    "intro": "Welcome",
    "look": "Look before you change",
    "dry": "Read a dry run",
    "fail": "A step fails",
    "retry": "Try again from here",
    "why": "Why tasks need a check and a verify",
    "add": "Adding them",
    "watch": "Check regularly",
    "drift": "When a server has changed",
    "outro": "Wrap up",
}

if __name__ == "__main__":
    common.build(SCENES, NARRATION, CHAPTERS, "13-fix-and-check")
