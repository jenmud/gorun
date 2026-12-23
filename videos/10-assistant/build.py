#!/usr/bin/env python3
"""Builds video 10, "The built-in assistant": real screenshots of gorun -serve's Assistant tab and
Generate form, answered by the built-in model, plus slides and a Chatterbox voiceover -> MP4,
captions and chapters.

    PW=/path/with/playwright-core ./record.sh     # captures the web UI (needs Go, unshare, chromium, node)
    ./build.py                                    # voice needs a CUDA GPU; see ../common.py

Output goes to ./build/ (gitignored). Shared code is in ../common.py.
"""

import base64
import os
import sys
from pathlib import Path

# same pace as the other videos (~196 words/min)
os.environ.setdefault("TEMPO", "1.22")

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
import common  # noqa: E402
from common import page, shell, slide  # noqa: E402
from narration import NARRATION  # noqa: E402

common.init(HERE)
CAP = common.CAP
BADGE = "Demo run: stand-in servers, real model answers"


def title_slide():
    return page(
        '<div class="wrap" style="display:flex;flex-direction:column;justify-content:center">'
        '<div class="mono acc" style="font-size:40px;margin-bottom:20px">$ gorun web</div>'
        "<h1>The built-in <span class=acc>assistant</span></h1>"
        '<div class="sub">Explain failures, summarise runs and write tasks, on your own machine.</div>'
        '<div class="sub" style="margin-top:30px;color:var(--warn)">Experimental: a first version that needs much more training.</div>'
        '<div class="sub" style="margin-top:70px;font-size:30px">Tutorial 10 of the series</div></div>'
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


def first_use():
    # what -serve prints on the first question, with the defaults a reader would see
    lines = [
        "gorun is serving on http://localhost:8080 (listening on :8080, all interfaces)",
        "Press ctrl+c to stop.",
        "downloading llama-b12359-bin-ubuntu-vulkan-x64.tar.gz  36 MB",
        "downloading gorun-qwen3-4b-v10-q4_k_m.gguf  2.5 GB",
        "  kept in ~/.cache/gorun/llm",
    ]
    return shell([("cmd", "gorun web")] + [("out", ln) for ln in lines], "bash")


SCENES = [
    ("intro", None, [(1, title_slide())]),
    ("start", None, [
        (5, shot("assistant", "The Assistant tab, in gorun web")),
        (9, first_use()),
        (6, shot("assistant-stats", "Assistant settings: where it runs, and how fast")),
        (7, slide("Private by default", [
            ("", "The model runs on this machine", "your Gorunfile and run history don't leave it"),
            ("", "It reads", "your tasks, bundles and servers, and the recent runs"),
            ("warn", "It never sees", "env vars or template variables"),
        ])),
    ]),
    ("diagnose", None, [
        (4, shot("live-done", "Live: Ask the assistant")),
        (4, shot("run-page", "History: Ask the assistant")),
        (3, shot("diagnose-thinking", "Why did this run fail?")),
        (8, shot("diagnose", "Port 80 is already in use on web-3")),
    ]),
    ("summary", None, [
        (8, shot("summary", "Summarise the recent runs: newest first")),
        (6, shot("servers", "Which tasks run on which servers?")),
    ]),
    ("write", None, [
        (12, shot("write", "Small tasks, each with a check and a verify")),
        (14, shot("complex", "A bigger job: read it first, its check would skip later backups")),
        (5, shot("complex-saved", "Save these tasks: saved straight away")),
        (6, shot("tasks-saved", "Ready on the Tasks page")),
    ]),
    ("distro", None, [
        (8, shot("distro", "A part for each distribution: db-1 runs Rocky, so it uses dnf")),
        (6, shot("try-checks", "Try their checks on: only the checks run, nothing changes")),
        (6, slide("Tested before you see them", [
            ("", "Every command is parsed", "sh -n: one that doesn't parse goes back to the model"),
            ("", "Try their checks on a server", "a check it can't run goes back to be fixed"),
            ("warn", "Still broken after that?", "offered in amber, for you to fix"),
        ])),
    ]),
    ("schedules", None, [
        (8, shot("sched", "Move nightly-disk to 4:30am, Sydney time")),
        (6, shot("sched-saved", "Saved: it replaces the schedule in place")),
        (10, shot("schedules", "Asked for 1am nightly: 0 1 * * *, right")),
    ]),
    ("sysadmin", None, [
        (6, shot("offtopic", "Not about servers: it declines")),
        (9, shot("vague", "Too vague: it asks first")),
    ]),
    ("generate", None, [
        (6, shot("generate-form", "Tasks: Generate tasks")),
        (6, shot("generate-done", "Review, edit what's wrong, then save")),
    ]),
    ("experimental", None, [(1, slide("Experimental", [
        ("", "Model v10: 103 of 120 test questions", "version 8 got 99 on the same set"),
        ("", "Tasks asked for in the chat: 20 of 20", "a quoting slip goes back to the model to fix"),
        ("warn", "Weak on general questions about gorun", "it can make up options: check go-run.dev"),
        ("warn", "Needs much more training", "review every task before you run it"),
    ]))]),
    ("models", None, [
        (8, shot("provider", "Provider: built in, Claude, or an OpenAI-compatible API")),
        (8, shot("models-panel", "Models: open, close and switch")),
        (6, shot("models-search", "Search Hugging Face for GGUF models")),
        (7, shot("models-files", "Pick a size, and download it: checked before it opens")),
        (8, slide("Other models", [
        ("", "Another model file", "GORUN_LLM_MODEL=/path/to/model.gguf (or an https link)"),
        ("", "A model server", "GORUN_LLM_URL=http://localhost:11434/v1 (Ollama, LM Studio, hosted)"),
        ("warn", "Not on your machine?", "the page warns you, in amber"),
        ("", "One model for everyone", "questions wait in a queue: no extra memory"),
    ])),
    ]),
    ("training", None, [
        (6, shot("training-chat", "With capture on, rate each answer")),
        (8, shot("training-page", "Training data: what was kept, and how it went")),
        (6, slide("Help train it", [
            ("", "Off until an admin turns it on", "and the page tells everyone it's on"),
            ("", "Kept in your history database", "the prompt, the reply, saved or not, how it ran"),
            ("", "Export JSONL", "addresses and keys replaced; nothing is sent anywhere"),
        ])),
    ]),
    ("outro", None, [(1, slide("Recap", [
        ("", "Explain and summarise", "failures, runs and your Gorunfile"),
        ("", "Write small tasks", "each with a check and a verify, chained with depends_on"),
        ("", "Set up schedules", "new ones, or changes to the ones you have"),
        ("warn", "Experimental", "private, never runs anything itself: review every task"),
    ]))]),
]

CHAPTERS = {
    "intro": "Welcome",
    "start": "Starting the assistant",
    "diagnose": "Why did it fail?",
    "summary": "Summaries and questions",
    "write": "Writing tasks",
    "distro": "Distributions, and checks tried first",
    "schedules": "Schedules",
    "sysadmin": "Declines, and asks first",
    "generate": "Generate tasks",
    "experimental": "How good is it?",
    "models": "Other models",
    "training": "Help train it",
    "outro": "Wrap up",
}

if __name__ == "__main__":
    common.build(SCENES, NARRATION, CHAPTERS, "10-assistant")
