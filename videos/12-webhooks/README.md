# Video 12: Webhooks

A 4-minute tutorial: the Webhooks page, making a token scoped to servers and a bundle, calling it
with curl (the `202` answer, picking tasks or servers in the call, and a refused `403`), Recent
calls and the run it started, wiring it to GitHub and CI, adding an outbound webhook (formats and
events), Send a test, an example receiver getting a run's signed posts, the JSON payload, and
checking `X-Gorun-Signature-256`. Same synthetic voice, pace and look as the other videos.

| File | What |
|---|---|
| `narration.py` | the spoken script, one entry per scene |
| `build.py` | scenes and slides; the shared rendering, voice and assembly code is in `../common.py` |
| `record.sh` | starts `gorun web` on `record/Gorunfile` under a made-up host and user name |
| `capture.mjs` | drives the web UI with Playwright, calls the token, runs the example receiver, and screenshots each step (run by `record.sh`) |
| `record/` | a small web fleet on local "servers" that only sleep, with a `deploy` bundle |

The screenshots are the real web UI, running the stand-in fleet, which the video labels "Demo run:
stand-in servers". Addresses on screen are shown as `https://gorun.example.com`.

## Rebuild

Needs ffmpeg, chromium, Go, unshare, node with `playwright-core`, a CUDA GPU and the `chatterbox-tts`
Python package (3.11).

```bash
PW=/path/with/playwright-core GORUN_SRC=/path/to/latest/gorun ./record.sh
python build.py                                  # output goes to build/ (gitignored)
```
