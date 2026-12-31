# Video 13: Fix and check

A 4-minute tutorial for people new to servers: a dry run (**Check only**) and reading its steps, a step
that fails, what went wrong and **Try again from here**, why every task needs a check and a verify
and the doctor's warnings about the ones without, and the regular check of a bundle (`watch = true`)
with its line on Live and its message. Same synthetic voice, pace and look as the other videos.

| File | What |
|---|---|
| `narration.py` | the spoken script, one entry per scene |
| `build.py` | scenes and slides; the shared rendering, voice and assembly code is in `../common.py` |
| `record.sh` | runs `gorun doctor --no-ssh` on `steps/`, then `gorun web` on `record/Gorunfile`, under a made-up host and user name |
| `capture.mjs` | drives the web UI with Playwright, screenshots each step, and keeps the regular check's post (run by `record.sh`) |
| `record/` | a small shop on local stand-ins: a step is done when its file is in the server's state folder, so checks, the failure and the fix really happen |
| `steps/` | the same two tasks without, and with, a check and a verify |

The screenshots are the real web UI, running the stand-in servers, which the video labels "Demo run:
stand-in servers". The full disk is a stand-in too: the task prints the error `cp` would.

## Rebuild

Needs ffmpeg, chromium, Go, unshare, node with `playwright-core`, a CUDA GPU and the `chatterbox-tts`
Python package (3.11).

```bash
PW=/path/with/playwright-core GORUN_SRC=/path/to/latest/gorun ./record.sh
python build.py                                  # output goes to build/ (gitignored)
```
