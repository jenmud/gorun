# Video 11: Start and check

A 5-minute tutorial: writing a new Gorunfile with `gorun init`, the built-in task library (`gorun add`,
and the Library page), one task with a part for each distribution run on a mixed fleet,
`gorun doctor --no-ssh` and its reasons, `gorun doctor`, and the web UI's Get started wizard. Same synthetic voice, pace and look as videos
[1](../01-what-is-gorun/) to [10](../10-assistant/).

| File | What |
|---|---|
| `narration.py` | the spoken script, one entry per scene |
| `build.py` | scenes and slides; the shared rendering, voice and assembly code is in `../common.py` |
| `record.sh` | runs gorun as a made-up user and host: `gorun init`, `gorun add`, `gorun add`, `gorun doctor --no-ssh`, a run of `demo/` and `gorun doctor`, then the web UI |
| `capture.mjs` | Playwright script run by `record.sh`: the Library, a task's parts, a run on Live, Lint and Doctor |
| `setup/` | the Get started screenshots, committed: they need a real SSH server (`SETUP_SSH_USER=deploy ./record.sh`, as root, records them again) |
| `demo/` | the mixed fleet: local stand-ins named Ubuntu, Rocky and Alpine with `distro`, whose tasks only echo what they would run |

The commands, their output and the pages are real. The servers are stand-ins on one machine, so the
video labels those screenshots "Demo run: stand-in servers", and doctor checks the one whose `distro`
matches the machine's (Ubuntu, from a stand-in os-release). The guided New Gorunfile form is the Help
page's capture (`cmd/web/static/help/init.webp`).

## Rebuild

Needs ffmpeg, chromium, Go, unshare, node with `playwright-core`, a CUDA GPU and the `chatterbox-tts`
Python package (3.11).

```bash
PW=/path/with/playwright-core ./record.sh
python build.py                                  # output goes to build/ (gitignored)
```
