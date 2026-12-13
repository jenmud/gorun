# Training the assistant's model

This folder fine-tunes the web UI assistant's model, Qwen3 4B Instruct 2507, on gorun: its
Gorunfile format, its concepts, and diagnosing runs. The result is a GGUF file, published at
[jenmud/gorun-qwen3-4b-GGUF](https://huggingface.co/jenmud/gorun-qwen3-4b-GGUF), which is gorun's
built-in model (`DefaultModel` in `internal/llm/download.go`). Try a new build before publishing
it with `GORUN_LLM_MODEL`:

```bash
GORUN_LLM_MODEL=$PWD/training/out/gorun-qwen3-4b-q4_k_m.gguf gorun web
```

It trains a QLoRA adapter (a small set of extra weights on a 4-bit copy of the model), so it
fits an 8 GB GPU: examples up to 3,072 tokens take about 5.2 GB, and up to 4,096 (`--max-len
4096`, which v7 used, as a run's record makes examples longer) about 7.6 GB, the most that fits;
4,608 runs out of memory. Longer examples are left out, and `train.py` says how many. On an RTX
2060 SUPER one epoch takes a few hours. An RTX 20 has no bf16 or
flash attention, so `train.py` trains in fp16 and keeps SDPA on its memory-efficient kernel; the
math kernel it would otherwise fall back to runs out of memory on the longest examples.

## The data

`seeds/` holds what the model learns from. All of it is written by hand from the docs:

| File | Holds |
|---|---|
| `generate.toml` | requests for tasks, each with tasks that load; `<<key>>` is filled in from each `params` table, and `families` names the distribution families the answer is written for (debian when left out), so it only lands in scenarios whose servers run those |
| `catalog.toml` | requests that one of gorun's tested catalog entries (`catalog/*.toml`) answers; the prompt shows the entry as a worked example and the answer is the entry written for the scenario's servers, so the model learns to build on it |
| `qa.toml` | questions about gorun, a few ways each, with answers from the docs |
| `failures.toml` | ways tasks fail: the error output, its cause and the fix |
| `outputs.toml` | what read-only commands (`df -h`, `docker ps`, …) print in simulated runs, and what it shows |
| `scope.toml` | questions to decline, things no context shows (said so, not guessed), and vague requests to ask about before writing tasks |
| `scenarios/*/Gorunfile` | Gorunfiles the examples happen in, besides the repository's recipes and examples |

`cmd/websrv/dataset_test.go` turns the seeds into conversations, behind the `dataset` build tag.
Every example goes through the real prompts: task requests through `GenerateTasks`, and
everything else through the Assistant tab's chat handler, with the Gorunfile loaded and runs
saved in a history database. So the model learns the exact context it gets in `gorun web`.

- It simulates runs (tasks fail, the ones that depend on them are skipped), saves them with each
  task's check, verify and duration as a real run records them, and writes the diagnosis from the
  failure catalogue.
- Answers about a run come only from its record, and only from the tasks the context it is sent
  shows: why tasks ran, their check, command and verify, the slowest ones (and that the record
  can't say where the time went), what they printed, a task the run doesn't have, and answers put
  right after the user says they are wrong. A quarter of these runs are saved with no Gorunfile
  loaded, as when runs come from another program, so the model learns not to fill in what the
  record leaves out.
- Answers about a Gorunfile (what a server runs, what depends on what) are worked out from the
  loaded config.
- Tasks and schedules in replies are checked with `gorun.ExtractTasks`, so every one learned
  loads. Schedule requests and changes are built from each Gorunfile's tasks and schedules.
- Questions carry the doc sections the chat handler finds for them (`docs/docs.go`), so the model
  learns to answer from them. A docs change reaches answers at once, but training on it again
  keeps the examples in step.
- About one example in eight is held out for the evaluation.

## What the model is for

Keep these in mind when writing seeds or picking real answers to train on:

- It is a senior Linux systems administrator for gorun: OS commands, mostly Linux (Ubuntu and
  Debian first), deployment, and parsing what commands print. Leave out general knowledge; a
  question outside gorun, Linux, servers and deployment is declined in one sentence.
- Accuracy over coverage. An answer states only what the context shows; when it can't, it says so
  and what would show it. No made-up output, commands, exit codes or timings.
- About a run, it reads the whole record (each task's check, command, verify, exit codes, stdout
  and stderr) and the whole Gorunfile (servers, groups, bundles, schedules).
- Tasks, servers and schedules it writes use Linux commands that are checked; when a request for
  them, or for a bundle or a Gorunfile, leaves out what they need, it asks first.

## Steps

```bash
cd training
uv sync                                     # Python 3.12, PyTorch with CUDA, transformers, peft, trl
HF_HUB_DISABLE_XET=1 HF_HOME=$PWD/.hf .venv/bin/hf download Qwen/Qwen3-4B-Instruct-2507
```

Build llama.cpp's quantizer, for the export (the tag gorun's built-in engine uses):

```bash
mkdir -p .llama.cpp && cd .llama.cpp
curl -fsSL https://github.com/ggml-org/llama.cpp/archive/refs/tags/b12359.tar.gz | tar -xz
cd llama.cpp-b12359 && cmake -B build -DLLAMA_CURL=OFF -DBUILD_SHARED_LIBS=OFF && cmake --build build --target llama-quantize -j
```

Then build the data, train, export and compare:

```bash
go test -tags dataset -run TestBuildDataset ./cmd/websrv     # from the repository root
HF_HOME=$PWD/.hf HF_HUB_OFFLINE=1 .venv/bin/python train.py  # writes out/adapter
HF_HOME=$PWD/.hf HF_HUB_OFFLINE=1 .venv/bin/python export.py # writes out/gorun-qwen3-4b-q4_k_m.gguf
GORUN_EVAL_MODEL=https://huggingface.co/unsloth/Qwen3-4B-Instruct-2507-GGUF/resolve/main/Qwen3-4B-Instruct-2507-Q4_K_M.gguf GORUN_EVAL_N=120 go test -tags dataset -run TestEvalModel -v -timeout 3h ./cmd/websrv
GORUN_EVAL_MODEL=$PWD/training/out/gorun-qwen3-4b-q4_k_m.gguf GORUN_EVAL_N=120 go test -tags dataset -run TestEvalModel -v -timeout 3h ./cmd/websrv
```

The evaluation asks the model each held-out example through gorun's own engine, the way
`gorun web` does, and scores the reply. Where the example wants tasks, they must load
(`ExtractTasks`, or `ExtractTaskEdits` where the example changes a task). Every word listed for the example must also appear, such as the failed task
and a word of the error. It prints a score per kind and writes the replies to
`out/eval-<model>.jsonl`.

To build on the last model rather than start from the base, keep its adapter and continue it at
a lower learning rate; v6 was v5's adapter trained one more epoch at 1e-4. Score the old model on
the new held-out set too, so the two are compared on the same questions:

```bash
HF_HOME=$PWD/.hf HF_HUB_OFFLINE=1 .venv/bin/python train.py --from-adapter out/adapter-v5 --out out/adapter-v6 --lr 1e-4
HF_HOME=$PWD/.hf HF_HUB_OFFLINE=1 .venv/bin/python export.py --adapter out/adapter-v6 --name gorun-qwen3-4b-v6
```

`.venv/`, `.hf/`, `.llama.cpp/`, `data/` and `out/` are ignored by git.

## Real questions from gorun web

The seeds are written by hand. Real questions, from people using the assistant, show what they
actually ask and where the model goes wrong. Turn on capture on the Assistant page's **Training
data** page (see [the web UI](../docs/web.md#training-data)), use the assistant for a while, then
**Export JSONL**. Each line is a whole chat, every question and reply, or an answer asked on its
own. It has `messages`, as `train.jsonl` does, and a `meta` saying what became of the answers,
with each reply's in `meta.turns`: `loaded` and `task_error`, `repaired`, `saved`, `feedback` (1
for 👍, -1 for 👎), `runs_passed` and `runs_failed`, how the tasks it wrote ran once saved, and
`tried`, when its tasks' checks were tried on a server before saving: each check's `result`
(`done`, `would run`, `broken` or `not run`), exit code and stderr. For a
chat, `meta.feedback` is its worst rating and the run counts are totals, so the filter below keeps
only chats with nothing marked wrong.

Read the export first: it holds your Gorunfile's hostnames and task output. Then keep the answers
that were right, and add them after building the data, since the build writes `data/train.jsonl`
afresh:

```bash
jq -c 'select(.meta.feedback >= 0 and (.meta.task_error // "") == "" and .meta.runs_failed == 0)
       | {id, kind, messages}' gorun-assistant-*.jsonl >> data/train.jsonl
```

A 👎 answer, or one whose tasks failed, is worth more as a new seed: write the right answer into
`seeds/` by hand, so every build learns it.

Check every answer against the context in its system message, not only its rating. A 👍 may be for
the first reply of a conversation whose last one is wrong, and a correction from the user can be
wrong too: the run's record decides. The questions and corrections in a chat show what people
ask for and where the model went wrong, even when no reply was rated. An export from before
v0.42 has a line for every reply, so one conversation can be several lines. Round 5's seeds
(`outputs.toml`, the `stats` and `inventory` scenarios, `api-summary`) came from a first export this way, and round 6's
corrections (the jq reports, line breaks, sudo and Docker questions) from the next.

## Publishing

Upload each build under a new file name, such as `gorun-qwen3-4b-v6-q4_k_m.gguf`: gorun keeps a
downloaded model by its file name and never downloads one it has, so a build uploaded over the old
name would never reach machines that have the old one. Then point `DefaultModel` at the new URL
with its SHA-256, and `DEFAULT_MODEL` in the Makefile at the same URL:

```bash
cp out/gorun-qwen3-4b-q4_k_m.gguf out/hf/gorun-qwen3-4b-v6-q4_k_m.gguf
sha256sum out/hf/gorun-qwen3-4b-v6-q4_k_m.gguf
HF_HOME=$PWD/.hf .venv/bin/hf upload jenmud/gorun-qwen3-4b-GGUF out/hf/gorun-qwen3-4b-v6-q4_k_m.gguf
HF_HOME=$PWD/.hf .venv/bin/hf upload jenmud/gorun-qwen3-4b-GGUF out/hf/README.md
```
