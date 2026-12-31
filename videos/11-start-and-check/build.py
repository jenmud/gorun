#!/usr/bin/env python3
"""Builds video 11, "Start and check": gorun -init, the task library, one task for several
distributions, lint and doctor, from real runs and the web UI, with slides and a Chatterbox
voiceover -> MP4, captions and chapters.

    PW=/path/with/playwright-core ./record.sh     # captures the runs and pages (needs Go, unshare, chromium, node)
    ./build.py                                    # voice needs a CUDA GPU; see ../common.py

Output goes to ./build/ (gitignored). Shared code is in ../common.py.
"""

import base64
import os
import sys
import textwrap
from pathlib import Path

# same pace as the other videos (~196 words/min)
os.environ.setdefault("TEMPO", "1.22")

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
import common  # noqa: E402
import html  # noqa: E402
from common import code, page, slide, text_file, window  # noqa: E402
from narration import NARRATION  # noqa: E402

common.init(HERE)
CAP = common.CAP
DEMO = (HERE / "demo" / "Gorunfile").read_text()
DEMO_BADGE = "Demo run: stand-in servers"


def rc(name):
    return (CAP / f"{name}.rc").read_text().strip()


def term(rows, font=32):
    """A terminal: rows of (kind, text), kind "cmd" (typed, after a prompt), "more" (its next line) or "out"."""
    out = []
    for kind, text in rows:
        t = html.escape(text)
        if kind == "cmd":
            out.append(f'<span style="color:#5eead4">❯</span> <span style="color:#fafafa">{t}</span>')
        elif kind == "more":
            out.append(f'<span style="color:#fafafa">    {t}</span>')
        else:
            out.append(f'<span style="color:#9aa3b5">{t}</span>')
    return window("bash", "\n".join(out), font=font, lh=1.45)


def out(cmd, name, exit_code=True, keep=None, first=None, last=None, font=32):
    """A command (wrapped with \\), its captured output (lines first:last, those keep allows) and,
    like `echo $?`, its exit code."""
    width = int(76 * 32 / font)
    parts = textwrap.wrap(cmd, width - 6, break_long_words=False, break_on_hyphens=False)
    rows = [("cmd" if i == 0 else "more", p + (" \\" if i < len(parts) - 1 else "")) for i, p in enumerate(parts)]
    for ln in text_file(name)[first:last]:
        if keep and not keep(ln):
            continue
        rows += [("out", w) for w in (textwrap.wrap(ln, width, subsequent_indent="    ", break_long_words=False) or [""])]
    if exit_code:
        rows += [("cmd", "echo $?"), ("out", rc(name))]
    return term(rows, font)


def shot(name, caption="", badge="", width=""):
    b64 = base64.b64encode((CAP / f"{name}.png").read_bytes()).decode()
    size = f"width:{width}px;" if width else ""
    tag = f'<div class="badge">{badge}</div>' if badge else ""
    return page(
        '<div class="wrap" style="display:flex;flex-direction:column;align-items:center;justify-content:center;padding:30px">'
        f'<img style="{size}max-height:930px;max-width:1860px;border-radius:14px;border:1px solid var(--line)" src="data:image/png;base64,{b64}">'
        + (f'<div class="sub" style="margin-top:18px;font-size:28px">{caption}</div>' if caption else "")
        + f"</div>{tag}"
    )


def title_slide():
    return page(
        '<div class="wrap" style="display:flex;flex-direction:column;justify-content:center">'
        '<div class="mono acc" style="font-size:40px;margin-bottom:20px">gorun init · add · doctor · why</div>'
        "<h1>Start and <span class=acc>check</span></h1>"
        '<div class="sub">A new Gorunfile, the task library, one task for every distribution, and checks before you run.</div>'
        '<div class="sub" style="margin-top:70px;font-size:30px">Tutorial 11 of the series</div></div>'
    )


def lines_of(text, start, count):
    """Line range [i, i+count) from the line that starts with `start`."""
    rows = text.split("\n")
    i = next(n for n, ln in enumerate(rows) if ln.startswith(start))
    return i, min(len(rows), i + count)


INIT = (CAP / "init-Gorunfile.toml").read_text()
i0, i1 = lines_of(INIT, "[servers]", 22)
n0, n1 = lines_of(INIT, "[tasks.nginx-install]", 22)
a0, a1 = lines_of(DEMO, "# One task, a part per distribution", 15)
s0, s1 = lines_of(DEMO, "[servers.hosts.web-1]", 11)
INIT_CMD = "gorun init prod/Gorunfile --hosts 'web1=10.0.0.5,app1=10.0.0.6,cache1=10.0.0.7' --user deploy --add service:pkg=nginx,svc=nginx,name=nginx --add fail2ban --add facts"

SCENES = [
    ("intro", None, [(1, title_slide())]),
    ("init", None, [
        (12, out("gorun init wizard/Gorunfile", "wizard", exit_code=False, font=24,
                 keep=lambda t: not t[:5].strip().rstrip(".").isdigit())),
        (6, out(INIT_CMD, "init")),
        (5, code(INIT, i0, i1, "prod/Gorunfile", window_lines=22, font=28)),
        (8, code(INIT, n0, n1, "prod/Gorunfile", window_lines=22, font=28)),
        (4, shot("web-init", "Gorunfiles: New Gorunfile, a guided form", width=1500)),
    ]),
    ("setup", None, [
        (6, shot("web-setup-add", "Get started: the address and a name are usually enough", width=1500)),
        (6, shot("web-setup-check", "Check it over SSH, as doctor does", DEMO_BADGE, width=1500)),
        (5, shot("web-setup-run", "Run a sample task, and see what it printed", DEMO_BADGE, width=1500)),
    ]),
    ("library", None, [
        (8, out("gorun add", "library", exit_code=False, font=32, keep=lambda t: " — " in t)),
        (4, out("gorun add firewall-port:port=443 -f prod/Gorunfile", "add", exit_code=False, font=26, last=-5)),
        (5, shot("web-library-facts", "Library: each entry with its values, for every distribution")),
    ]),
    ("parts", None, [
        (5, code(DEMO, s0, s1, "Gorunfile", window_lines=20, font=30)),
        (6, code(DEMO, a0, a1, "Gorunfile", window_lines=20, font=30)),
        (8, out("gorun run --plain -v", "run", exit_code=False, first=0, last=12)),
        (3, slide("Old Gorunfiles don't change", [
            ("", "A task without parts", "runs its own command everywhere"),
            ("", "Nothing extra is read", "os-release only for tasks that need it"),
            ("", "Or name it", 'distro = "rocky" on a server or group'),
        ])),
        (6, shot("web-parts", "Tasks: edit each distribution's part", DEMO_BADGE)),
        (5, shot("web-run", "Live: which distribution, and which part", DEMO_BADGE)),
    ]),
    ("lint", None, [
        (9, out("gorun doctor --no-ssh -f prod/Gorunfile", "lint", keep=lambda t: not t.startswith("info"), font=30)),
        (5, shot("web-lint", "Check, Your Gorunfile: why, and the line it is about")),
    ]),
    ("doctor", None, [
        (9, out("gorun doctor -s web-1", "doctor", exit_code=False, font=26, keep=lambda t: "du -xh" not in t)),
        (5, shot("web-doctor", "Check, Your servers: the same, from the browser", DEMO_BADGE)),
    ]),
    ("why", None, [
        (5, out("gorun run -f why/Gorunfile --plain", "why-run", first=-5, font=28)),
        (12, out("gorun why -f why/Gorunfile", "why", exit_code=False, font=26)),
    ]),
    ("outro", None, [(1, slide("Recap", [
        ("", "gorun init", "a new Gorunfile, with tasks from the library"),
        ("", "Get started", "your first server, checked and run, in the browser"),
        ("", "gorun add", "tested tasks for every distribution"),
        ("", "A part per distribution", "each server runs its own"),
        ("", "gorun doctor", "check the file and the servers first"),
        ("", "gorun why", "what failed, and the likely fix"),
    ]))]),
]

CHAPTERS = {
    "intro": "Welcome",
    "init": "gorun init",
    "setup": "Get started in the browser",
    "library": "The task library",
    "parts": "One task, every distribution",
    "lint": "Lint",
    "doctor": "Doctor",
    "why": "When a run fails",
    "outro": "Wrap up",
}

if __name__ == "__main__":
    common.build(SCENES, NARRATION, CHAPTERS, "11-start-and-check")
